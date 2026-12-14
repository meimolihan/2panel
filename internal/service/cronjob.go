package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/2panel-dev/2panel/internal/database"
	"github.com/2panel-dev/2panel/internal/dto"
	"github.com/2panel-dev/2panel/internal/model"
	"github.com/2panel-dev/2panel/internal/repo"
	"github.com/2panel-dev/2panel/internal/scheduler"
	"github.com/robfig/cron/v3"
	"gorm.io/gorm"
)

type CronjobService struct{}

var cronjobRepo repo.CronjobRepo

// specParser is stateless and safe for concurrent use (robfig/cron's Parser
// holds no mutable state), so it is shared package-wide instead of being
// rebuilt on every spec parse.
var specParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)

func (u *CronjobService) SearchWithPage(search dto.SearchCronjob) (int64, []dto.CronjobInfo, error) {
	var opts []repo.DBOption
	if len(search.Type) != 0 {
		opts = append(opts, repo.WithByType(search.Type))
	}
	opts = append(opts, repo.WithByLikeName(search.Info))
	opts = append(opts, repo.WithOrderBy(search.OrderBy, search.Order))

	total, cronjobs, err := cronjobRepo.Page(search.Page.Page, search.Page.PageSize, opts...)
	if err != nil {
		return 0, nil, err
	}
	ids := make([]uint, 0, len(cronjobs))
	for _, cronjob := range cronjobs {
		ids = append(ids, cronjob.ID)
	}
	recordMap, err := cronjobRepo.RecordFirstBatch(ids)
	if err != nil {
		return 0, nil, err
	}
	items := make([]dto.CronjobInfo, 0)
	for _, cronjob := range cronjobs {
		item := u.toInfo(cronjob, recordMap[cronjob.ID])
		items = append(items, item)
	}
	return total, items, nil
}

// Stats aggregates dashboard numbers: total / enabled / executing cronjobs and
// today's execution success rate.
func (u *CronjobService) Stats() (dto.CronjobStats, error) {
	stats := dto.CronjobStats{}
	now := time.Now()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	summary, err := cronjobRepo.Stats(start)
	if err != nil {
		return stats, err
	}
	stats.Total = summary.Total
	stats.Enabled = summary.Enabled
	stats.Executing = summary.Executing
	stats.Queued = summary.Queued
	stats.TodaySuccess = summary.TodaySuccess
	stats.TodayFailed = summary.TodayFailed
	if done := stats.TodaySuccess + stats.TodayFailed; done > 0 {
		stats.TodayRate = math.Round(float64(stats.TodaySuccess)/float64(done)*1000) / 10
	}
	return stats, nil
}

func (u *CronjobService) LoadInfo(id uint) (dto.CronjobOperate, error) {
	cronjob, err := cronjobRepo.Get(repo.WithByID(id))
	if err != nil {
		return dto.CronjobOperate{}, err
	}
	return dto.CronjobOperate{
		ID:              cronjob.ID,
		Name:            cronjob.Name,
		Type:            cronjob.Type,
		Spec:            cronjob.Spec,
		SpecCustom:      cronjob.SpecCustom,
		Executor:        cronjob.Executor,
		Script:          cronjob.Script,
		ScriptName:      cronjob.ScriptName,
		User:            cronjob.User,
		URL:             cronjob.URL,
		ParamValues:     cronjob.ParamValues,
		NotifyEvents:    cronjob.NotifyEvents,
		RetryTimes:      cronjob.RetryTimes,
		Timeout:         cronjob.Timeout,
		RetainCopies:    int(cronjob.RetainCopies),
		CronjobAdvanced: advancedFromModel(cronjob),
		CronjobHTTP:     httpFromModel(cronjob),
	}, nil
}

func (u *CronjobService) toInfo(cronjob model.Cronjob, record model.JobRecord) dto.CronjobInfo {
	item := dto.CronjobInfo{
		ID:              cronjob.ID,
		Name:            cronjob.Name,
		Type:            cronjob.Type,
		Spec:            cronjob.Spec,
		SpecCustom:      cronjob.SpecCustom,
		Executor:        cronjob.Executor,
		Script:          cronjob.Script,
		ScriptName:      cronjob.ScriptName,
		User:            cronjob.User,
		URL:             cronjob.URL,
		ParamValues:     cronjob.ParamValues,
		NotifyEvents:    cronjob.NotifyEvents,
		RetryTimes:      cronjob.RetryTimes,
		Timeout:         cronjob.Timeout,
		IsExecuting:     cronjob.IsExecuting,
		RunningCount:    cronjob.RunningCount,
		QueuedCount:     cronjob.QueuedCount,
		Status:          cronjob.Status,
		CreatedAt:       cronjob.CreatedAt,
		RetainCopies:    int(cronjob.RetainCopies),
		CronjobAdvanced: advancedFromModel(cronjob),
		CronjobHTTP:     httpFromModel(cronjob),
	}
	if record.ID != 0 {
		item.LastRecordStatus = record.Status
		item.LastRecordTime = record.StartTime.Format("2006-01-02 15:04:05")
	}
	if next, err := u.nextRunTime(cronjob.Spec); err == nil && len(next) > 0 {
		item.NextRunTime = next[0]
	}
	return item
}

func (u *CronjobService) nextRunTime(spec string) ([]string, error) {
	now := time.Now()
	var next []string
	for _, s := range strings.Split(spec, "&&") {
		s = strings.TrimSpace(s)
		if len(s) == 0 {
			continue
		}
		times, err := u.nextRunTimeSingle(s, now)
		if err != nil {
			return nil, err
		}
		next = append(next, times...)
	}
	seen := make(map[string]bool)
	var uniq []string
	for _, t := range next {
		if !seen[t] {
			seen[t] = true
			uniq = append(uniq, t)
		}
	}
	sort.Strings(uniq)
	if len(uniq) > 5 {
		uniq = uniq[:5]
	}
	return uniq, nil
}

func (u *CronjobService) nextRunTimeSingle(spec string, now time.Time) ([]string, error) {
	var next []string
	if strings.HasPrefix(spec, "@every ") {
		normalized, err := scheduler.NormalizeEverySpec(spec)
		if err != nil {
			return nil, err
		}
		dur, err := time.ParseDuration(strings.TrimPrefix(normalized, "@every "))
		if err != nil {
			return nil, err
		}
		if dur < time.Second {
			dur = time.Second
		}
		for i := 0; i < 5; i++ {
			now = now.Add(dur)
			next = append(next, now.Format("2006-01-02 15:04:05"))
		}
		return next, nil
	}
	sched, err := specParser.Parse(spec)
	if err != nil {
		return nil, err
	}
	for i := 0; i < 5; i++ {
		nextTime := sched.Next(now)
		next = append(next, nextTime.Format("2006-01-02 15:04:05"))
		now = nextTime
	}
	return next, nil
}

func (u *CronjobService) LoadNextHandle(spec string) ([]string, error) {
	return u.nextRunTime(spec)
}

func (u *CronjobService) Create(req dto.CronjobOperate) error {
	if _, err := cronjobRepo.Get(repo.WithByName(req.Name)); err == nil {
		return fmt.Errorf("the cronjob name already exists")
	}
	if err := u.validateOperate(req); err != nil {
		return err
	}
	cronjob := model.Cronjob{
		Name:         req.Name,
		Type:         req.Type,
		Spec:         req.Spec,
		SpecCustom:   req.SpecCustom,
		Executor:     req.Executor,
		Script:       req.Script,
		ScriptName:   req.ScriptName,
		User:         req.User,
		URL:          req.URL,
		RetryTimes:   req.RetryTimes,
		Timeout:      req.Timeout,
		RetainCopies: uint64(req.RetainCopies),
		Status:       model.StatusEnable,
	}
	applyOperate(&cronjob, req)
	cronjob.Status = model.StatusEnable

	entryIDs, err := scheduler.GetRunner().Register(&cronjob, u.HandleJob)
	if err != nil {
		return fmt.Errorf("register cronjob failed: %v", err)
	}
	cronjob.EntryIDs = entryIDs
	if err := cronjobRepo.Create(&cronjob); err != nil {
		scheduler.GetRunner().Remove(entryIDs)
		return err
	}
	return nil
}

func (u *CronjobService) Update(id uint, req dto.CronjobOperate) error {
	cronjob, err := cronjobRepo.Get(repo.WithByID(id))
	if err != nil {
		return fmt.Errorf("cronjob not found")
	}
	if err := u.validateOperate(req); err != nil {
		return err
	}

	if cronjob.Status == model.StatusEnable {
		upCronjob := cronjob
		upCronjob.Spec = req.Spec
		// Register-before-swap: if the new registration fails, the old
		// entries stay in place and DB/scheduler never disagree. With the
		// old remove-first order a failed Register left entry_ids in the
		// DB while nothing was scheduled — the job silently stopped.
		newEntryIDs, err := scheduler.GetRunner().Register(&upCronjob, u.HandleJob)
		if err != nil {
			return fmt.Errorf("re-register cronjob failed: %v", err)
		}
		scheduler.GetRunner().Remove(cronjob.EntryIDs)
		cronjob.EntryIDs = newEntryIDs
	}

	vars := advancedVars(req)
	vars["name"] = req.Name
	vars["type"] = req.Type
	vars["spec"] = req.Spec
	vars["spec_custom"] = req.SpecCustom
	vars["executor"] = req.Executor
	vars["script"] = req.Script
	vars["script_name"] = req.ScriptName
	vars["user"] = req.User
	vars["url"] = req.URL
	vars["retry_times"] = req.RetryTimes
	vars["timeout"] = req.Timeout
	vars["retain_copies"] = req.RetainCopies
	vars["entry_ids"] = cronjob.EntryIDs
	if err := cronjobRepo.Update(id, vars); err != nil {
		return err
	}
	cronjob.RetainCopies = uint64(req.RetainCopies)
	u.removeExpiredLog(cronjob)
	return nil
}

func (u *CronjobService) UpdateStatus(id uint, status string) error {
	if status != model.StatusEnable && status != model.StatusDisable {
		return fmt.Errorf("无效的任务状态: %s", status)
	}
	cronjob, err := cronjobRepo.Get(repo.WithByID(id))
	if err != nil {
		return fmt.Errorf("cronjob not found")
	}
	entryIDs := cronjob.EntryIDs
	if status == model.StatusEnable {
		newEntryIDs, err := scheduler.GetRunner().Register(&cronjob, u.HandleJob)
		if err != nil {
			return fmt.Errorf("register cronjob failed: %v", err)
		}
		entryIDs = newEntryIDs
	} else {
		scheduler.GetRunner().Remove(cronjob.EntryIDs)
		entryIDs = ""
	}
	if err := cronjobRepo.Update(id, map[string]interface{}{
		"status":    status,
		"entry_ids": entryIDs,
	}); err != nil {
		// DB write failed: drop the entries just registered so a restart
		// cannot resurrect a job whose row still says disabled.
		if status == model.StatusEnable && entryIDs != "" {
			scheduler.GetRunner().Remove(entryIDs)
		}
		return err
	}
	return nil
}

func (u *CronjobService) Delete(req dto.CronjobBatchDelete) error {
	for _, id := range req.IDs {
		cronjob, err := cronjobRepo.Get(repo.WithByID(id))
		if err != nil {
			continue
		}
		scheduler.GetRunner().Remove(cronjob.EntryIDs)
		_ = os.RemoveAll(filepath.Join(scheduler.GetRunner().DataDir(), "task", cronjob.Name))
		if err := u.cleanRecord(id); err != nil {
			return err
		}
		if err := cronjobRepo.Delete(repo.WithByID(id)); err != nil {
			return err
		}
	}
	return nil
}

func (u *CronjobService) removeExpiredLog(cronjob model.Cronjob) {
	if cronjob.RetainCopies == 0 {
		return
	}
	// Only the newest RetainCopies+1 records can ever be removed, so there is
	// no need to load the whole history for pruning.
	records, err := cronjobRepo.ListRecordsLimit(int(cronjob.RetainCopies)+1,
		repo.WithByCronjobID(cronjob.ID), repo.WithOrderBy("created_at", "desc"))
	if err != nil {
		return
	}
	if uint64(len(records)) <= cronjob.RetainCopies {
		return
	}
	for _, record := range records[cronjob.RetainCopies:] {
		_ = os.RemoveAll(record.Records)
		_ = cronjobRepo.DeleteRecords(repo.WithByID(record.ID))
	}
}

func (u *CronjobService) cleanRecord(cronjobID uint) error {
	records, _ := cronjobRepo.ListRecords(repo.WithByCronjobID(cronjobID))
	for _, record := range records {
		_ = os.RemoveAll(record.Records)
	}
	return cronjobRepo.DeleteRecords(repo.WithByCronjobID(cronjobID))
}

func (u *CronjobService) ClearRecords(cronjobID uint) error {
	return u.cleanRecord(cronjobID)
}

func (u *CronjobService) HandleOnce(id uint) error {
	cronjob, err := cronjobRepo.Get(repo.WithByID(id))
	if err != nil {
		return fmt.Errorf("cronjob not found")
	}
	u.Dispatch(&cronjob, model.TriggerManual, "", 0)
	return nil
}

func (u *CronjobService) HandleStop(id uint) error {
	record, err := cronjobRepo.RecordFirst(id)
	if err != nil {
		return fmt.Errorf("record not found")
	}
	if len(record.RootTaskID) > 0 {
		if jobRuntimes.cancel(record.RootTaskID) {
			return nil
		}
	}
	if len(record.TaskID) == 0 {
		return nil
	}
	scheduler.GetRunner().Stop(record.TaskID)
	return nil
}

// HandleJob is the cron entry point. Trigger is inferred as cron; dependency
// and misfire callers should use Dispatch directly.
func (u *CronjobService) HandleJob(cronjob *model.Cronjob) {
	u.Dispatch(cronjob, model.TriggerCron, "", 0)
}

// HandleTriggered starts a child job after its parent reaches a terminal state.
func (u *CronjobService) HandleTriggered(cronjob *model.Cronjob, trigger, parentTaskID string) {
	u.Dispatch(cronjob, trigger, parentTaskID, 0)
}

// Dispatch applies A2 concurrency policy, then runs the A1 retry chain.
func (u *CronjobService) Dispatch(job *model.Cronjob, trigger, parentTaskID string, parentRecordID uint) {
	cronjobItem, err := cronjobRepo.Get(repo.WithByID(job.ID))
	if err != nil {
		return
	}

	policy := normalizeConcurrencyPolicy(cronjobItem.ConcurrencyPolicy)
	if policy == model.ConcurrencyQueue {
		if err := waitQueueSlot(cronjobItem); err != nil {
			u.recordSkipped(cronjobItem, err, trigger, parentTaskID)
			return
		}
	}
	if policy == model.ConcurrencyReplace {
		if latest, err := cronjobRepo.RecordFirst(cronjobItem.ID); err == nil {
			if latest.Status == model.StatusWaiting || latest.Status == model.StatusRunning {
				scheduler.GetRunner().Stop(latest.TaskID)
				jobRuntimes.cancel(latest.RootTaskID)
				// Give the old chain a moment to release before claiming.
				time.Sleep(150 * time.Millisecond)
			}
		}
	}

	maxAttempts := cronjobItem.RetryTimes + 1
	record, err := cronjobRepo.StartRecord(cronjobItem.ID, policy, cronjobItem.MaxConcurrent, model.JobRecord{
		Trigger:      trigger,
		ParentTaskID: parentTaskID,
		MaxAttempts:  maxAttempts,
		Attempt:      1,
	})
	if err != nil {
		u.recordSkipped(cronjobItem, err, trigger, parentTaskID)
		return
	}
	if record.RootTaskID == "" {
		record.RootTaskID = record.TaskID
	}

	go u.executeChain(cronjobItem, record, trigger, parentTaskID, parentRecordID)
}

func (u *CronjobService) executeChain(job model.Cronjob, first model.JobRecord, trigger, parentTaskID string, parentRecordID uint) {
	ctx, cancel := context.WithCancel(context.Background())
	rootTaskID := first.RootTaskID
	if rootTaskID == "" {
		rootTaskID = first.TaskID
	}
	jobRuntimes.register(rootTaskID, cancel)
	defer jobRuntimes.unregister(rootTaskID)
	defer cronjobRepo.FinishExecution(job.ID)

	finalStatus := model.StatusSuccess
	finalMessage := ""
	record := first
	for attempt := uint(1); attempt <= job.RetryTimes+1; attempt++ {
		if attempt > 1 {
			next := model.JobRecord{
				CronjobID:    job.ID,
				TaskID:       newTaskID(),
				RootTaskID:   rootTaskID,
				ParentTaskID: parentTaskID,
				StartTime:    time.Now(),
				Status:       model.StatusWaiting,
				Attempt:      attempt,
				MaxAttempts:  job.RetryTimes + 1,
				Trigger:      trigger,
				Message:      fmt.Sprintf("retry attempt %d/%d", attempt, job.RetryTimes+1),
			}
			if err := cronjobRepo.CreateAttemptRecord(&next); err != nil {
				finalStatus = model.StatusFailed
				finalMessage = err.Error()
				break
			}
			record = next
		}

		logPath := filepath.Join(scheduler.GetRunner().DataDir(), "log", record.TaskID+".log")
		logWriter, err := scheduler.NewLogWriter(logPath)
		if err != nil {
			cronjobRepo.EndRecord(record, model.StatusFailed, err.Error(), logPath)
			finalStatus = model.StatusFailed
			finalMessage = err.Error()
			break
		}

		logWriter.Logf("开始执行任务 [%s] %s（第 %d/%d 次，触发：%s）",
			job.Type, job.Name, attempt, job.RetryTimes+1, trigger)
		start := time.Now()
		runJob := job
		u.resolveScriptContent(&runJob)
		runErr := scheduler.GetRunner().RunJob(ctx, &runJob, &record, logWriter)
		elapsed := time.Since(start)
		if runErr != nil {
			cronjobRepo.EndRecord(record, model.StatusFailed, runErr.Error(), logPath)
			logWriter.LogLevelf("错误", "任务 [%s] 第 %d 次执行失败，耗时 %.2fs，错误: %v",
				job.Name, attempt, elapsed.Seconds(), runErr)
			finalStatus = model.StatusFailed
			finalMessage = runErr.Error()
			if attempt <= job.RetryTimes {
				delay := retryDelay(job.RetryInterval, job.RetryBackoff, attempt)
				logWriter.LogLevelf("重试", "将在 %.0f 秒后执行第 %d 次重试", delay.Seconds(), attempt+1)
				logWriter.Close()
				u.notifyJob(job, "retry", fmt.Sprintf(
					"任务：%s\n第 %d 次执行失败，%.0f 秒后重试\n错误：%v",
					job.Name, attempt, delay.Seconds(), runErr))
				select {
				case <-ctx.Done():
					cronjobRepo.EndRecord(record, model.StatusFailed, "cancelled before retry", logPath)
					finalMessage = "cancelled before retry"
					u.finishChain(job, finalStatus, finalMessage, rootTaskID, parentTaskID, parentRecordID)
					return
				case <-time.After(delay):
				}
				continue
			}
			logWriter.Close()
			break
		}

		cronjobRepo.EndRecord(record, model.StatusSuccess, "", logPath)
		logWriter.LogLevelf("成功", "任务 [%s] 第 %d 次执行成功，耗时 %.2fs", job.Name, attempt, elapsed.Seconds())
		logWriter.Close()
		finalStatus = model.StatusSuccess
		finalMessage = ""
		break
	}

	u.finishChain(job, finalStatus, finalMessage, rootTaskID, parentTaskID, parentRecordID)
}

func (u *CronjobService) finishChain(job model.Cronjob, status, message, rootTaskID, parentTaskID string, parentRecordID uint) {
	u.removeExpiredLog(job)
	switch status {
	case model.StatusSuccess:
		u.notifyJob(job, "success", fmt.Sprintf("任务：%s\n状态：成功", job.Name))
	case model.StatusFailed:
		u.notifyJob(job, "failure", fmt.Sprintf("任务：%s\n状态：失败\n错误：%s", job.Name, message))
	}
	u.dispatchDependents(job, status, rootTaskID)
}

func (u *CronjobService) notifyJob(job model.Cronjob, kind, body string) {
	if !notifyEnabled(job.NotifyEvents, kind) {
		return
	}
	title := "计划任务通知"
	switch kind {
	case "success":
		title = "计划任务成功"
	case "recovery":
		title = "计划任务恢复"
	case "retry":
		title = "计划任务准备重试"
	case "failure":
		title = "计划任务失败"
	}
	var channels []string
	for _, item := range strings.Split(job.NotifyChannels, ",") {
		if item = strings.TrimSpace(item); item != "" {
			channels = append(channels, item)
		}
	}
	notifyService.DispatchNotification(kind, title, body, fmt.Sprintf("cron:%d:%s", job.ID, job.Name), channels)
}

func (u *CronjobService) dispatchDependents(job model.Cronjob, status, parentTaskID string) {
	list := job.OnFinish
	if status == model.StatusSuccess {
		list = strings.TrimSpace(strings.Trim(strings.TrimSpace(job.OnSuccess)+","+strings.TrimSpace(job.OnFinish), ","))
	} else {
		list = strings.TrimSpace(strings.Trim(strings.TrimSpace(job.OnFailure)+","+strings.TrimSpace(job.OnFinish), ","))
	}
	for _, id := range parseIDList(list) {
		child, err := cronjobRepo.Get(repo.WithByID(id))
		if err != nil || child.Status != model.StatusEnable {
			continue
		}
		// Self/cycle guards are enforced at save time; still never launch self.
		if child.ID == job.ID {
			continue
		}
		u.Dispatch(&child, model.TriggerDependency, parentTaskID, 0)
	}
}

// recordSkipped records an "unexecuted" marker when the job could not start
// because the concurrency policy rejected it, and prunes the job's history.
func (u *CronjobService) recordSkipped(cronjob model.Cronjob, cause error, trigger, parentTaskID string) {
	message := cause.Error()
	if errors.Is(cause, repo.ErrJobExecuting) {
		message = "the cronjob is executing, please wait"
	}
	rec := model.JobRecord{
		CronjobID:    cronjob.ID,
		TaskID:       newTaskID(),
		RootTaskID:   newTaskID(),
		ParentTaskID: parentTaskID,
		StartTime:    time.Now(),
		Status:       model.StatusUnexecut,
		Trigger:      trigger,
		Attempt:      1,
		MaxAttempts:  cronjob.RetryTimes + 1,
		Message:      message,
	}
	_ = cronjobRepo.CreateRecord(&rec)
	u.removeExpiredLog(cronjob)
}

func (u *CronjobService) SearchRecords(search dto.SearchRecord) (int64, []dto.Record, error) {
	var opts []repo.DBOption
	if search.CronjobID != 0 {
		opts = append(opts, repo.WithByCronjobID(search.CronjobID))
	}
	if len(search.Status) != 0 {
		opts = append(opts, repo.WithByStatus(search.Status))
	}
	if len(search.Trigger) != 0 {
		opts = append(opts, func(g *gorm.DB) *gorm.DB {
			return g.Where("trigger = ?", search.Trigger)
		})
	}
	if len(search.RootTaskID) != 0 {
		opts = append(opts, repo.WithByRootTaskID(search.RootTaskID))
	}
	total, records, err := cronjobRepo.PageRecords(search.Page.Page, search.Page.PageSize, opts...)
	if err != nil {
		return 0, nil, err
	}
	items := make([]dto.Record, 0)
	for _, record := range records {
		items = append(items, dto.Record{
			ID:          record.ID,
			CronjobID:   record.CronjobID,
			TaskID:      record.TaskID,
			RootTaskID:  record.RootTaskID,
			Trigger:     record.Trigger,
			Attempt:     record.Attempt,
			MaxAttempts: record.MaxAttempts,
			StartTime:   record.StartTime.Format("2006-01-02 15:04:05"),
			Interval:    record.Interval,
			Status:      record.Status,
			Message:     record.Message,
			CreatedAt:   record.CreatedAt,
		})
	}
	return total, items, nil
}

func (u *CronjobService) LoadRecordLog(id uint) string {
	path, err := u.recordLogPath(id)
	if err != nil {
		return ""
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(content)
}

// recordLogPath returns the log file path for an execution record. While a
// task is running the record's `records` field is still empty, so the path is
// derived from the taskID instead.
func (u *CronjobService) recordLogPath(id uint) (string, error) {
	record, err := cronjobRepo.GetRecord(repo.WithByID(id))
	if err != nil {
		return "", fmt.Errorf("record not found")
	}
	if record.Records != "" {
		return record.Records, nil
	}
	return filepath.Join(scheduler.GetRunner().DataDir(), "log", record.TaskID+".log"), nil
}

// ReadRecordLogTail returns the log content appended since the given byte
// offset plus the next offset and the record status. The frontend polls this
// endpoint while a task is running to render a live log view.
func (u *CronjobService) ReadRecordLogTail(req dto.RecordLogTailReq) (dto.RecordLogTail, error) {
	record, err := cronjobRepo.GetRecord(repo.WithByID(req.ID))
	if err != nil {
		return dto.RecordLogTail{}, fmt.Errorf("record not found")
	}
	result := dto.RecordLogTail{Offset: req.Offset, Status: record.Status}
	if req.Offset < 0 {
		result.Offset = 0
	}
	path := record.Records
	if path == "" {
		path = filepath.Join(scheduler.GetRunner().DataDir(), "log", record.TaskID+".log")
	}
	f, err := os.Open(path)
	if err != nil {
		return result, nil
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return result, nil
	}
	size := stat.Size()
	if result.Offset > size {
		result.Offset = size
	}
	if _, err := f.Seek(result.Offset, io.SeekStart); err != nil {
		return result, nil
	}
	content, _ := io.ReadAll(f)
	result.Content = string(content)
	result.Offset = size
	return result, nil
}

// Export returns all cronjobs as importable payloads (created timestamps and
// runtime state are stripped so a re-import creates fresh entries).
func (u *CronjobService) Export() ([]dto.CronjobOperate, error) {
	cronjobs, err := cronjobRepo.List()
	if err != nil {
		return nil, err
	}
	items := make([]dto.CronjobOperate, 0)
	for _, cronjob := range cronjobs {
		items = append(items, dto.CronjobOperate{
			ID:              cronjob.ID,
			Name:            cronjob.Name,
			Type:            cronjob.Type,
			Spec:            cronjob.Spec,
			SpecCustom:      cronjob.SpecCustom,
			Executor:        cronjob.Executor,
			Script:          cronjob.Script,
			ScriptName:      cronjob.ScriptName,
			User:            cronjob.User,
			URL:             cronjob.URL,
			ParamValues:     cronjob.ParamValues,
			NotifyEvents:    cronjob.NotifyEvents,
			RetryTimes:      cronjob.RetryTimes,
			Timeout:         cronjob.Timeout,
			RetainCopies:    int(cronjob.RetainCopies),
			CronjobAdvanced: advancedFromModel(cronjob),
			CronjobHTTP:     httpFromModel(cronjob),
		})
	}
	return items, nil
}

// Import creates cronjobs from an exported payload. Existing names are
// skipped and per-item spec errors are counted so a partial import succeeds.
func (u *CronjobService) Import(req dto.CronjobImport) (dto.CronjobImportResult, error) {
	result := dto.CronjobImportResult{}
	for _, item := range req.Data {
		if _, err := cronjobRepo.Get(repo.WithByName(item.Name)); err == nil {
			result.Skipped++
			result.SkippedItems = append(result.SkippedItems, item.Name)
			continue
		}
		if item.Type == "" {
			item.Type = model.TypeShell
		}
		if item.Executor == "" {
			item.Executor = "bash"
		}
		if item.RetainCopies == 0 {
			item.RetainCopies = 7
		}
		item.ID = 0
		if err := u.Create(item); err != nil {
			result.Failed++
			result.FailedItems = append(result.FailedItems, item.Name)
			continue
		}
		result.Created++
	}
	return result, nil
}

// ScriptOptions lists the library scripts for the cronjob editor's select.
func (u *CronjobService) ScriptOptions() ([]dto.ScriptOption, error) {
	return scriptService.Options()
}

// resolveScriptContent fills the script content from the script library when
// the cronjob references a library script by name. Library-level environment
// variables and parameter defaults are merged into the job's runtime values.
func (u *CronjobService) resolveScriptContent(cronjob *model.Cronjob) {
	if len(cronjob.ScriptName) == 0 {
		return
	}
	script, err := scriptService.GetByName(cronjob.ScriptName)
	if err != nil {
		if content := scriptService.ResolveByName(cronjob.ScriptName); len(content) != 0 {
			cronjob.Script = content
		}
		return
	}
	cronjob.Script = script.Script
	defs, _ := parseParamDefs(script.Params)
	values, _, err := resolveParamValues(defs, decodeParamValues(cronjob.ParamValues))
	if err != nil {
		// Missing required values should fail at execution with a clear message.
		values = decodeParamValues(cronjob.ParamValues)
	}
	for k, v := range decodeEnvMap(script.Env) {
		if _, ok := values[k]; !ok {
			values[k] = v
		}
	}
	cronjob.ParamValues = encodeParamValues(values)
}

// validateOperate performs server-side validation of a create/update payload.
// The dto struct tags carry no binding framework, so every rule is enforced
// here rather than relying on tags that are never evaluated.
func (u *CronjobService) validateOperate(req dto.CronjobOperate) error {
	if len(strings.TrimSpace(req.Name)) == 0 {
		return fmt.Errorf("the cronjob name is required")
	}
	switch req.Type {
	case model.TypeShell:
		if len(strings.TrimSpace(req.Script)) == 0 && len(strings.TrimSpace(req.ScriptName)) == 0 {
			return fmt.Errorf("the shell script is required")
		}
	case model.TypeCurl:
		if len(strings.TrimSpace(req.URL)) == 0 {
			return fmt.Errorf("the curl url is required")
		}
		if req.Method != "" {
			switch strings.ToUpper(strings.TrimSpace(req.Method)) {
			case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
			default:
				return fmt.Errorf("unsupported HTTP method: %s", req.Method)
			}
		}
	default:
		return fmt.Errorf("unsupported cronjob type: %s", req.Type)
	}
	if req.RetryBackoff != "" && normalizeRetryBackoff(req.RetryBackoff) != strings.ToLower(strings.TrimSpace(req.RetryBackoff)) {
		return fmt.Errorf("unsupported retry backoff: %s", req.RetryBackoff)
	}
	if normalizeConcurrencyPolicy(req.ConcurrencyPolicy) == model.ConcurrencyParallel && req.MaxConcurrent > 32 {
		return fmt.Errorf("max concurrent cannot exceed 32")
	}
	if err := validateDependencies(req); err != nil {
		return err
	}
	return u.validateSpec(req.Spec)
}

func (u *CronjobService) validateSpec(spec string) error {
	for _, s := range strings.Split(spec, "&&") {
		s = strings.TrimSpace(s)
		if len(s) == 0 {
			continue
		}
		if strings.HasPrefix(s, "@every ") {
			if _, err := scheduler.NormalizeEverySpec(s); err != nil {
				return err
			}
			continue
		}
		if _, err := specParser.Parse(s); err != nil {
			return err
		}
	}
	return nil
}

// RestoreCronjobs re-registers all enabled cronjobs in the scheduler after
// the service restarts. It also resets the runtime state that a previous
// process crash may have left behind: a stuck is_executing flag would
// otherwise block the job forever, and in-flight records would stay "waiting".
// Callers are responsible for stopping the scheduler first (ResetEntries).
func RestoreCronjobs() {
	database.DB.Model(&model.Cronjob{}).Updates(map[string]interface{}{
		"is_executing":  false,
		"running_count": 0,
		"queued_count":  0,
	})
	database.DB.Model(&model.JobRecord{}).Where("status = ?", model.StatusWaiting).
		Updates(map[string]interface{}{"status": model.StatusFailed, "message": "interrupted by service restart"})

	var cronjobSvc CronjobService
	cronjobs, err := cronjobRepo.List(repo.WithByStatus(model.StatusEnable))
	if err != nil {
		return
	}
	for i := range cronjobs {
		cronjob := cronjobs[i]
		entryIDs, err := scheduler.GetRunner().Register(&cronjob, cronjobSvc.HandleJob)
		if err != nil {
			// Surface restore failures: a silently skipped registration
			// means the job never triggers and no log would say why.
			log.Printf("restore cronjob [%s] schedule failed: %v", cronjob.Name, err)
			continue
		}
		_ = cronjobRepo.Update(cronjob.ID, map[string]interface{}{"entry_ids": entryIDs})
		go cronjobSvc.CatchUpMissed(cronjob)
	}
}

// CatchUpMissed implements A3. It reconstructs due-times that occurred while
// the process was down and applies the configured misfire policy.
func (u *CronjobService) CatchUpMissed(job model.Cronjob) {
	policy := normalizeMisfirePolicy(job.MisfirePolicy)
	if policy == model.MisfireSkip {
		return
	}
	records, err := cronjobRepo.ListRecordsLimit(1, repo.WithByCronjobID(job.ID))
	var last time.Time
	if err == nil && len(records) > 0 {
		last = records[0].StartTime
	}
	dues := missedRunTimes(job, time.Now(), last)
	if len(dues) == 0 {
		return
	}
	if policy == model.MisfireLatest {
		dues = dues[len(dues)-1:]
	}
	for range dues {
		clone := job
		u.Dispatch(&clone, model.TriggerMisfire, "", 0)
	}
}
