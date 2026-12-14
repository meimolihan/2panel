package service

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/2panel-dev/2panel/internal/dto"
	"github.com/2panel-dev/2panel/internal/model"
	"github.com/2panel-dev/2panel/internal/repo"
	"github.com/2panel-dev/2panel/internal/scheduler"
)

// jobQueueState tracks the in-memory half of the "queue" concurrency policy.
// SQLite stores the visible counters; this map owns the actual waiting list so
// a process restart cannot leave phantom waiters behind.
type jobQueueState struct {
	mu       sync.Mutex
	waiting  map[uint]int
	requests map[uint]chan struct{}
}

var jobQueues = &jobQueueState{
	waiting:  make(map[uint]int),
	requests: make(map[uint]chan struct{}),
}

func normalizeConcurrencyPolicy(policy string) string {
	switch strings.TrimSpace(strings.ToLower(policy)) {
	case model.ConcurrencyParallel:
		return model.ConcurrencyParallel
	case model.ConcurrencyQueue:
		return model.ConcurrencyQueue
	case model.ConcurrencyReplace:
		return model.ConcurrencyReplace
	case "", model.ConcurrencySkip:
		return model.ConcurrencySkip
	default:
		return model.ConcurrencySkip
	}
}

func normalizeRetryBackoff(backoff string) string {
	if strings.TrimSpace(strings.ToLower(backoff)) == model.RetryBackoffExponential {
		return model.RetryBackoffExponential
	}
	return model.RetryBackoffFixed
}

func normalizeMisfirePolicy(policy string) string {
	switch strings.TrimSpace(strings.ToLower(policy)) {
	case model.MisfireLatest:
		return model.MisfireLatest
	case model.MisfireAll:
		return model.MisfireAll
	case "", model.MisfireSkip:
		return model.MisfireSkip
	default:
		return model.MisfireSkip
	}
}

func normalizeNotifyEvents(events string) string {
	allowed := map[string]bool{"success": true, "failure": true, "retry": true, "recovery": true}
	seen := map[string]bool{}
	var out []string
	for _, item := range strings.Split(events, ",") {
		item = strings.TrimSpace(strings.ToLower(item))
		if item == "" || !allowed[item] || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return strings.Join(out, ",")
}

func notifyEnabled(events, kind string) bool {
	events = normalizeNotifyEvents(events)
	if events == "" {
		// Legacy rows predate NotifyEvents: keep success + failure.
		return kind == "success" || kind == "failure"
	}
	for _, item := range strings.Split(events, ",") {
		if item == kind {
			return true
		}
	}
	return false
}

func parseIDList(raw string) []uint {
	var ids []uint
	seen := map[uint]bool{}
	for _, item := range strings.Split(raw, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		id, err := strconv.Atoi(item)
		if err != nil || id <= 0 || seen[uint(id)] {
			continue
		}
		seen[uint(id)] = true
		ids = append(ids, uint(id))
	}
	return ids
}

func joinIDList(ids []uint) string {
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, strconv.Itoa(int(id)))
	}
	return strings.Join(parts, ",")
}

// validateDependencies rejects unknown IDs and directed cycles. The graph is
// stored as parent -> children lists on each cronjob.
func validateDependencies(req dto.CronjobOperate) error {
	rawAll := strings.TrimSpace(req.OnSuccess + "," + req.OnFailure + "," + req.OnFinish)
	if strings.Trim(rawAll, ",") == "" {
		return nil
	}
	for _, raw := range []string{req.OnSuccess, req.OnFailure, req.OnFinish} {
		for _, id := range parseIDList(raw) {
			if id == req.ID {
				return fmt.Errorf("任务不能依赖自己")
			}
		}
	}
	proposed := map[uint][]uint{}
	if req.ID != 0 {
		proposed[req.ID] = append(parseIDList(req.OnSuccess), parseIDList(req.OnFailure)...)
		proposed[req.ID] = append(proposed[req.ID], parseIDList(req.OnFinish)...)
	}
	jobs, err := cronjobRepo.List()
	if err != nil {
		return err
	}
	for _, job := range jobs {
		if job.ID == req.ID {
			continue
		}
		proposed[job.ID] = append(parseIDList(job.OnSuccess), parseIDList(job.OnFailure)...)
		proposed[job.ID] = append(proposed[job.ID], parseIDList(job.OnFinish)...)
	}
	if req.ID == 0 {
		// Create path: use a synthetic node keyed by the largest ID + 1 only
		// for cycle detection; actual IDs are resolved after insert.
		synthetic := uint(1)
		for id := range proposed {
			if id >= synthetic {
				synthetic = id + 1
			}
		}
		proposed[synthetic] = append(parseIDList(req.OnSuccess), parseIDList(req.OnFailure)...)
		proposed[synthetic] = append(proposed[synthetic], parseIDList(req.OnFinish)...)
		return detectDependencyCycle(proposed, synthetic)
	}
	return detectDependencyCycle(proposed, req.ID)
}

func detectDependencyCycle(graph map[uint][]uint, start uint) error {
	state := map[uint]int{}
	var visit func(uint) error
	visit = func(node uint) error {
		switch state[node] {
		case 1:
			return fmt.Errorf("任务依赖形成循环")
		case 2:
			return nil
		}
		state[node] = 1
		for _, next := range graph[node] {
			if err := visit(next); err != nil {
				return err
			}
		}
		state[node] = 2
		return nil
	}
	return visit(start)
}

// retryDelay returns the wait before the next attempt. Exponential uses the
// configured interval as the base (2s, 4s, ...) and is capped at five minutes.
func retryDelay(interval uint, backoff string, attempt uint) time.Duration {
	if interval == 0 {
		interval = 5
	}
	base := time.Duration(interval) * time.Second
	if normalizeRetryBackoff(backoff) != model.RetryBackoffExponential {
		return base
	}
	if attempt == 0 {
		attempt = 1
	}
	if attempt > 5 {
		attempt = 5
	}
	delay := base * time.Duration(1<<(attempt-1))
	if delay > 5*time.Minute {
		delay = 5 * time.Minute
	}
	return delay
}

// missedRunTimes returns schedule due-times inside the recovery window.
// The walk starts at the newest historical record (or CreatedAt) and stops at
// now, so a restart does not re-run ancient history outside the window.
func missedRunTimes(job model.Cronjob, now time.Time, lastRun time.Time) []time.Time {
	window := time.Duration(job.MisfireWindow) * time.Second
	if window <= 0 {
		window = 24 * time.Hour
	}
	from := lastRun
	if from.IsZero() || from.Before(job.CreatedAt) {
		from = job.CreatedAt
	}
	limit := now.Add(-window)
	if from.Before(limit) {
		from = limit
	}
	if !from.Before(now) {
		return nil
	}
	var dues []time.Time
	for _, spec := range strings.Split(job.Spec, "&&") {
		spec = strings.TrimSpace(spec)
		if spec == "" {
			continue
		}
		dues = append(dues, scheduleDueTimes(spec, from, now)...)
	}
	// Keep chronological order and cap a pathological catch-up burst.
	sortTimeSlice(dues)
	if len(dues) > 20 {
		dues = dues[len(dues)-20:]
	}
	return dues
}

func scheduleDueTimes(spec string, from, to time.Time) []time.Time {
	var out []time.Time
	if strings.HasPrefix(spec, "@every ") {
		normalized, err := scheduler.NormalizeEverySpec(spec)
		if err != nil {
			return nil
		}
		interval, err := time.ParseDuration(strings.TrimPrefix(normalized, "@every "))
		if err != nil || interval <= 0 {
			return nil
		}
		// Walk in interval-sized steps from the last observed run.
		t := from.Add(interval)
		for !t.After(to) {
			out = append(out, t)
			t = t.Add(interval)
			if len(out) > 50 {
				break
			}
		}
		return out
	}
	sched, err := specParser.Parse(spec)
	if err != nil {
		return nil
	}
	t := sched.Next(from)
	for !t.After(to) {
		out = append(out, t)
		t = sched.Next(t)
		if len(out) > 50 {
			break
		}
	}
	return out
}

func sortTimeSlice(items []time.Time) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j].Before(items[j-1]); j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}

// jobRuntime coordinates queue admission and keeps a cancel handle for the
// whole retry chain (not only the currently running attempt).
type jobRuntime struct {
	mu      sync.Mutex
	cancels map[string]context.CancelFunc
}

var jobRuntimes = &jobRuntime{cancels: make(map[string]context.CancelFunc)}

func (r *jobRuntime) register(rootTaskID string, cancel context.CancelFunc) {
	r.mu.Lock()
	r.cancels[rootTaskID] = cancel
	r.mu.Unlock()
}

func (r *jobRuntime) unregister(rootTaskID string) {
	r.mu.Lock()
	delete(r.cancels, rootTaskID)
	r.mu.Unlock()
}

func (r *jobRuntime) cancel(rootTaskID string) bool {
	r.mu.Lock()
	cancel, ok := r.cancels[rootTaskID]
	r.mu.Unlock()
	if ok {
		cancel()
	}
	return ok
}

func advancedFromModel(job model.Cronjob) dto.CronjobAdvanced {
	return dto.CronjobAdvanced{
		RetryInterval:     job.RetryInterval,
		RetryBackoff:      normalizeRetryBackoff(job.RetryBackoff),
		ConcurrencyPolicy: normalizeConcurrencyPolicy(job.ConcurrencyPolicy),
		MaxConcurrent:     job.MaxConcurrent,
		QueueLimit:        job.QueueLimit,
		QueueTimeout:      job.QueueTimeout,
		MisfirePolicy:     normalizeMisfirePolicy(job.MisfirePolicy),
		MisfireWindow:     job.MisfireWindow,
		OnSuccess:         job.OnSuccess,
		OnFailure:         job.OnFailure,
		OnFinish:          job.OnFinish,
	}
}

func httpFromModel(job model.Cronjob) dto.CronjobHTTP {
	return dto.CronjobHTTP{
		Method:       strings.ToUpper(strings.TrimSpace(job.HTTPMethod)),
		Headers:      job.HTTPHeaders,
		Body:         job.HTTPBody,
		ExpectStatus: job.HTTPExpectStatus,
		Assert:       job.HTTPAssert,
		Insecure:     job.HTTPInsecure,
	}
}

func advancedVars(req dto.CronjobOperate) map[string]interface{} {
	return map[string]interface{}{
		"retry_interval":     req.RetryInterval,
		"retry_backoff":      normalizeRetryBackoff(req.RetryBackoff),
		"concurrency_policy": normalizeConcurrencyPolicy(req.ConcurrencyPolicy),
		"max_concurrent":     req.MaxConcurrent,
		"queue_limit":        req.QueueLimit,
		"queue_timeout":      req.QueueTimeout,
		"misfire_policy":     normalizeMisfirePolicy(req.MisfirePolicy),
		"misfire_window":     req.MisfireWindow,
		"on_success":         strings.TrimSpace(req.OnSuccess),
		"on_failure":         strings.TrimSpace(req.OnFailure),
		"on_finish":          strings.TrimSpace(req.OnFinish),
		"http_method":        strings.ToUpper(strings.TrimSpace(req.Method)),
		"http_headers":       req.Headers,
		"http_body":          req.Body,
		"http_expect_status": strings.TrimSpace(req.ExpectStatus),
		"http_assert":        strings.TrimSpace(req.Assert),
		"http_insecure":      req.Insecure,
		"param_values":       strings.TrimSpace(req.ParamValues),
		"notify_events":      normalizeNotifyEvents(req.NotifyEvents),
		"notify_channels":    strings.TrimSpace(req.NotifyChannels),
	}
}

func applyOperate(job *model.Cronjob, req dto.CronjobOperate) {
	job.Name = req.Name
	job.Type = req.Type
	job.Spec = req.Spec
	job.SpecCustom = req.SpecCustom
	job.Executor = req.Executor
	job.Script = req.Script
	job.ScriptName = req.ScriptName
	job.User = req.User
	job.URL = req.URL
	job.RetryTimes = req.RetryTimes
	job.RetryInterval = req.RetryInterval
	job.RetryBackoff = normalizeRetryBackoff(req.RetryBackoff)
	job.Timeout = req.Timeout
	job.ConcurrencyPolicy = normalizeConcurrencyPolicy(req.ConcurrencyPolicy)
	job.MaxConcurrent = req.MaxConcurrent
	job.QueueLimit = req.QueueLimit
	job.QueueTimeout = req.QueueTimeout
	job.MisfirePolicy = normalizeMisfirePolicy(req.MisfirePolicy)
	job.MisfireWindow = req.MisfireWindow
	job.OnSuccess = strings.TrimSpace(req.OnSuccess)
	job.OnFailure = strings.TrimSpace(req.OnFailure)
	job.OnFinish = strings.TrimSpace(req.OnFinish)
	job.HTTPMethod = strings.ToUpper(strings.TrimSpace(req.Method))
	job.HTTPHeaders = req.Headers
	job.HTTPBody = req.Body
	job.HTTPExpectStatus = strings.TrimSpace(req.ExpectStatus)
	job.HTTPAssert = strings.TrimSpace(req.Assert)
	job.HTTPInsecure = req.Insecure
	job.ParamValues = strings.TrimSpace(req.ParamValues)
	job.NotifyEvents = normalizeNotifyEvents(req.NotifyEvents)
	job.NotifyChannels = strings.TrimSpace(req.NotifyChannels)
	job.RetainCopies = uint64(req.RetainCopies)
}

// waitQueueSlot parks a "queue" policy trigger until a slot is free or the
// queue timeout expires. The actual claim still happens in StartRecord.
func waitQueueSlot(job model.Cronjob) error {
	limit := int(job.QueueLimit)
	if limit <= 0 {
		limit = 8
	}
	timeout := time.Duration(job.QueueTimeout) * time.Second
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	start := time.Now()
	for {
		busy, err := cronjobRepo.IsBusy(job.ID)
		if err != nil {
			return err
		}
		if !busy {
			return nil
		}
		if time.Since(start) >= timeout {
			return fmt.Errorf("排队等待超时")
		}

		jobQueues.mu.Lock()
		if jobQueues.waiting[job.ID] >= limit {
			jobQueues.mu.Unlock()
			return repo.ErrQueueFull
		}
		jobQueues.waiting[job.ID]++
		cronjobRepo.AdjustQueued(int(job.ID), 1)
		jobQueues.mu.Unlock()

		time.Sleep(250 * time.Millisecond)

		jobQueues.mu.Lock()
		jobQueues.waiting[job.ID]--
		jobQueues.mu.Unlock()
		cronjobRepo.AdjustQueued(int(job.ID), -1)
	}
}
