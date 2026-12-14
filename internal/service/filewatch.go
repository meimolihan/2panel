package service

import (
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/2panel-dev/2panel/internal/database"
	"github.com/2panel-dev/2panel/internal/dto"
	"github.com/2panel-dev/2panel/internal/model"
	"github.com/2panel-dev/2panel/internal/repo"
	"github.com/2panel-dev/2panel/internal/scheduler"
)

// FileWatchService implements the file-change triggered conditional tasks,
// backed by fsnotify/inotify watchers managed by the scheduler Runner.
type FileWatchService struct{}

var fileWatchRepo repo.FileWatchRepo

// joinPaths flattens a path slice into the newline-separated storage form.
func joinPaths(paths []string) string {
	var cleaned []string
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if len(p) != 0 {
			cleaned = append(cleaned, p)
		}
	}
	return strings.Join(cleaned, "\n")
}

// splitPathsFromForm splits the stored newline-separated paths back into a
// slice for the JSON API.
func splitPathsFromForm(paths string) []string {
	var out []string
	for _, line := range strings.Split(paths, "\n") {
		if len(strings.TrimSpace(line)) != 0 {
			out = append(out, line)
		}
	}
	return out
}

// eventNames validates and normalizes the event slice into a comma-joined
// storage string, e.g. ["write","create"] -> "write,create". An empty slice is
// allowed here (size-only tasks have no fsnotify events); the "at least one
// trigger" rule lives in validateOperate.
func eventNames(events []string) (string, error) {
	if len(events) == 0 {
		return "", nil
	}
	seen := make(map[string]bool)
	var names []string
	for _, e := range events {
		e = strings.TrimSpace(e)
		switch e {
		case model.EventWrite, model.EventCreate, model.EventRemove:
			if !seen[e] {
				seen[e] = true
				names = append(names, e)
			}
		default:
			return "", fmt.Errorf("unsupported watch event: %s", e)
		}
	}
	if len(names) == 0 {
		return "", fmt.Errorf("the watch events are required")
	}
	return strings.Join(names, ","), nil
}

func eventNamesFromForm(events string) []string {
	var out []string
	for _, e := range strings.Split(events, ",") {
		e = strings.TrimSpace(e)
		if len(e) != 0 {
			out = append(out, e)
		}
	}
	return out
}

// normalizeSizeDeltaDir maps empty / legacy values to "any" so the size poller
// always sees one of model.SizeDirUp / SizeDirDown / SizeDirAny.
func normalizeSizeDeltaDir(dir string) string {
	switch dir {
	case model.SizeDirUp, model.SizeDirDown:
		return dir
	default:
		return model.SizeDirAny
	}
}

// normalizeModeFlags fills the two mode switches for payloads that predate
// them. A nil flag (field absent from the request) is inferred from the
// matching trigger configuration so existing API clients keep firing exactly
// as before (events set -> status mode on, size thresholds set -> capacity
// mode on). An explicit value is honoured as-is: "both modes off" then fails
// validation instead of being silently re-enabled.
func normalizeModeFlags(req *dto.FileWatchOperate) {
	if req.StatusEnabled == nil {
		v := len(req.Events) > 0
		req.StatusEnabled = &v
	}
	if req.CapacityEnabled == nil {
		v := req.SizeThreshold > 0 || req.SizeDelta > 0
		req.CapacityEnabled = &v
	}
}

// modeFlags resolves the two switch pointers after normalizeModeFlags.
func modeFlags(req dto.FileWatchOperate) (statusOn, capacityOn bool) {
	if req.StatusEnabled != nil {
		statusOn = *req.StatusEnabled
	}
	if req.CapacityEnabled != nil {
		capacityOn = *req.CapacityEnabled
	}
	return
}

func (u *FileWatchService) SearchWithPage(search dto.SearchCronjob) (int64, []dto.FileWatchInfo, error) {
	var opts []repo.DBOption
	if len(search.Type) != 0 {
		opts = append(opts, repo.WithByType(search.Type))
	}
	opts = append(opts, repo.WithByLikeName(search.Info))
	opts = append(opts, repo.WithOrderBy(search.OrderBy, search.Order))

	total, watches, err := fileWatchRepo.Page(search.Page.Page, search.Page.PageSize, opts...)
	if err != nil {
		return 0, nil, err
	}
	ids := make([]uint, 0, len(watches))
	for _, watch := range watches {
		ids = append(ids, watch.ID)
	}
	recordMap, err := fileWatchRepo.RecordFirstBatch(ids)
	if err != nil {
		return 0, nil, err
	}
	items := make([]dto.FileWatchInfo, 0)
	for _, watch := range watches {
		items = append(items, u.toInfo(watch, recordMap[watch.ID]))
	}
	return total, items, nil
}

func (u *FileWatchService) toInfo(watch model.FileWatch, record model.FileWatchRecord) dto.FileWatchInfo {
	item := dto.FileWatchInfo{
		ID:                watch.ID,
		Name:              watch.Name,
		Paths:             splitPathsFromForm(watch.Paths),
		Events:            eventNamesFromForm(watch.Events),
		Comment:           watch.Comment,
		Executor:          watch.Executor,
		Script:            watch.Script,
		ScriptName:        watch.ScriptName,
		User:              watch.User,
		Debounce:          watch.Debounce,
		Timeout:           watch.Timeout,
		Status:            watch.Status,
		Watching:          scheduler.GetRunner().IsWatchingFileWatch(watch.ID),
		CreatedAt:         watch.CreatedAt,
		RetainCopies:      int(watch.RetainCopies),
		Recursive:         watch.Recursive,
		IncludePatterns:   watch.IncludePatterns,
		ExcludePatterns:   watch.ExcludePatterns,
		StableSeconds:     watch.StableSeconds,
		QueueLimit:        watch.QueueLimit,
		IgnoreHidden:      watch.IgnoreHidden,
		MinFileSize:       watch.MinFileSize,
		MaxFileSize:       watch.MaxFileSize,
		SizeThreshold:     watch.SizeThreshold,
		SizeDelta:         watch.SizeDelta,
		SizeInterval:      watch.SizeInterval,
		SizeDeltaDir:      watch.SizeDeltaDir,
		SizeStableSeconds: watch.SizeStableSeconds,
		StatusEnabled:     watch.StatusEnabled,
		CapacityEnabled:   watch.CapacityEnabled,
		NotifyEvents:      watch.NotifyEvents,
		NotifyChannels:    watch.NotifyChannels,
	}
	if record.ID != 0 {
		item.LastRecordStatus = record.Status
		item.LastRecordTime = record.StartTime.Format("2006-01-02 15:04:05")
	}
	return item
}

func (u *FileWatchService) Stats() (dto.CronjobStats, error) {
	stats := dto.CronjobStats{}
	now := time.Now()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	if err := database.DB.Model(&model.FileWatch{}).
		Select(`COUNT(*) AS total,
			COALESCE(SUM(CASE WHEN status = ? THEN 1 ELSE 0 END), 0) AS enabled`,
			model.StatusEnable).Scan(&stats).Error; err != nil {
		return stats, err
	}
	var records dto.CronjobStats
	if err := database.DB.Model(&model.FileWatchRecord{}).
		Select(`COALESCE(SUM(CASE WHEN status = ? AND start_time >= ? THEN 1 ELSE 0 END), 0) AS today_success,
			COALESCE(SUM(CASE WHEN status = ? AND start_time >= ? THEN 1 ELSE 0 END), 0) AS today_failed`,
			model.StatusSuccess, start, model.StatusFailed, start).Scan(&records).Error; err != nil {
		return stats, err
	}
	stats.TodaySuccess = records.TodaySuccess
	stats.TodayFailed = records.TodayFailed
	// "executing" for a conditional task means its inotify watcher is live
	// right now; count them via the scheduler rather than enabled-status only.
	runner := scheduler.GetRunner()
	if watches, err := fileWatchRepo.List(repo.WithByStatus(model.StatusEnable)); err == nil {
		for _, w := range watches {
			if runner.IsWatchingFileWatch(w.ID) {
				stats.Executing++
			}
		}
	}
	if done := stats.TodaySuccess + stats.TodayFailed; done > 0 {
		stats.TodayRate = math.Round(float64(stats.TodaySuccess)/float64(done)*1000) / 10
	}
	return stats, nil
}

func (u *FileWatchService) LoadInfo(id uint) (dto.FileWatchOperate, error) {
	watch, err := fileWatchRepo.Get(repo.WithByID(id))
	if err != nil {
		return dto.FileWatchOperate{}, err
	}
	return dto.FileWatchOperate{
		ID:                watch.ID,
		Name:              watch.Name,
		Paths:             splitPathsFromForm(watch.Paths),
		Events:            eventNamesFromForm(watch.Events),
		Comment:           watch.Comment,
		Executor:          watch.Executor,
		Script:            watch.Script,
		ScriptName:        watch.ScriptName,
		User:              watch.User,
		Debounce:          watch.Debounce,
		Timeout:           watch.Timeout,
		RetainCopies:      int(watch.RetainCopies),
		Recursive:         watch.Recursive,
		IncludePatterns:   watch.IncludePatterns,
		ExcludePatterns:   watch.ExcludePatterns,
		StableSeconds:     watch.StableSeconds,
		QueueLimit:        watch.QueueLimit,
		IgnoreHidden:      watch.IgnoreHidden,
		MinFileSize:       watch.MinFileSize,
		MaxFileSize:       watch.MaxFileSize,
		SizeThreshold:     watch.SizeThreshold,
		SizeDelta:         watch.SizeDelta,
		SizeInterval:      watch.SizeInterval,
		SizeDeltaDir:      watch.SizeDeltaDir,
		SizeStableSeconds: watch.SizeStableSeconds,
		StatusEnabled:     boolPtr(watch.StatusEnabled),
		CapacityEnabled:   boolPtr(watch.CapacityEnabled),
		NotifyEvents:      watch.NotifyEvents,
		NotifyChannels:    watch.NotifyChannels,
	}, nil
}

// boolPtr takes the address of a bool for DTO pointer fields.
func boolPtr(v bool) *bool { return &v }

func (u *FileWatchService) Create(req dto.FileWatchOperate) error {
	if _, err := fileWatchRepo.Get(repo.WithByName(req.Name)); err == nil {
		return fmt.Errorf("the file watch name already exists")
	}
	normalizeModeFlags(&req)
	if err := u.validateOperate(req); err != nil {
		return err
	}
	watch := model.FileWatch{
		Name:              req.Name,
		Paths:             joinPaths(req.Paths),
		Events:            strings.Join(req.Events, ","),
		Comment:           req.Comment,
		Executor:          req.Executor,
		Script:            req.Script,
		ScriptName:        req.ScriptName,
		User:              req.User,
		Debounce:          req.Debounce,
		Timeout:           req.Timeout,
		RetainCopies:      uint64(req.RetainCopies),
		Status:            model.StatusEnable,
		Recursive:         req.Recursive,
		IncludePatterns:   req.IncludePatterns,
		ExcludePatterns:   req.ExcludePatterns,
		StableSeconds:     req.StableSeconds,
		QueueLimit:        req.QueueLimit,
		IgnoreHidden:      req.IgnoreHidden,
		MinFileSize:       req.MinFileSize,
		MaxFileSize:       req.MaxFileSize,
		SizeThreshold:     req.SizeThreshold,
		SizeDelta:         req.SizeDelta,
		SizeInterval:      req.SizeInterval,
		SizeDeltaDir:      normalizeSizeDeltaDir(req.SizeDeltaDir),
		SizeStableSeconds: req.SizeStableSeconds,
		StatusEnabled:     *req.StatusEnabled,
		CapacityEnabled:   *req.CapacityEnabled,
		NotifyEvents:      req.NotifyEvents,
		NotifyChannels:    req.NotifyChannels,
	}
	if err := fileWatchRepo.Create(&watch); err != nil {
		return err
	}
	if err := u.register(&watch); err != nil {
		return err
	}
	return nil
}

func (u *FileWatchService) Update(id uint, req dto.FileWatchOperate) error {
	watch, err := fileWatchRepo.Get(repo.WithByID(id))
	if err != nil {
		return fmt.Errorf("file watch not found")
	}
	normalizeModeFlags(&req)
	if err := u.validateOperate(req); err != nil {
		return err
	}
	// stop the live watcher before touching config so the running entry never
	// observes a half-updated task
	scheduler.GetRunner().StopFileWatch(id)

	vars := map[string]interface{}{
		"name":                req.Name,
		"paths":               joinPaths(req.Paths),
		"events":              strings.Join(req.Events, ","),
		"comment":             req.Comment,
		"executor":            req.Executor,
		"script":              req.Script,
		"script_name":         req.ScriptName,
		"user":                req.User,
		"debounce":            req.Debounce,
		"timeout":             req.Timeout,
		"retain_copies":       req.RetainCopies,
		"recursive":           req.Recursive,
		"include_patterns":    req.IncludePatterns,
		"exclude_patterns":    req.ExcludePatterns,
		"stable_seconds":      req.StableSeconds,
		"queue_limit":         req.QueueLimit,
		"ignore_hidden":       req.IgnoreHidden,
		"min_file_size":       req.MinFileSize,
		"max_file_size":       req.MaxFileSize,
		"size_threshold":      req.SizeThreshold,
		"size_delta":          req.SizeDelta,
		"size_interval":       req.SizeInterval,
		"size_delta_dir":      normalizeSizeDeltaDir(req.SizeDeltaDir),
		"size_stable_seconds": req.SizeStableSeconds,
		"status_enabled":      *req.StatusEnabled,
		"capacity_enabled":    *req.CapacityEnabled,
		"notify_events":       normalizeNotifyEvents(req.NotifyEvents),
		"notify_channels":     req.NotifyChannels,
	}
	if err := fileWatchRepo.Update(id, vars); err != nil {
		return err
	}
	watch.Name = req.Name
	watch.Paths = joinPaths(req.Paths)
	watch.Events = strings.Join(req.Events, ",")
	watch.Executor = req.Executor
	watch.Script = req.Script
	watch.ScriptName = req.ScriptName
	watch.User = req.User
	watch.Debounce = req.Debounce
	watch.Timeout = req.Timeout
	watch.RetainCopies = uint64(req.RetainCopies)
	watch.Recursive = req.Recursive
	watch.IncludePatterns = req.IncludePatterns
	watch.ExcludePatterns = req.ExcludePatterns
	watch.StableSeconds = req.StableSeconds
	watch.QueueLimit = req.QueueLimit
	watch.IgnoreHidden = req.IgnoreHidden
	watch.MinFileSize = req.MinFileSize
	watch.MaxFileSize = req.MaxFileSize
	watch.SizeThreshold = req.SizeThreshold
	watch.SizeDelta = req.SizeDelta
	watch.SizeInterval = req.SizeInterval
	watch.SizeDeltaDir = normalizeSizeDeltaDir(req.SizeDeltaDir)
	watch.SizeStableSeconds = req.SizeStableSeconds
	watch.StatusEnabled = *req.StatusEnabled
	watch.CapacityEnabled = *req.CapacityEnabled
	watch.NotifyEvents = normalizeNotifyEvents(req.NotifyEvents)
	watch.NotifyChannels = req.NotifyChannels

	if watch.Status == model.StatusEnable {
		if err := u.register(&watch); err != nil {
			return err
		}
	}
	u.removeExpiredLog(watch)
	return nil
}

func (u *FileWatchService) UpdateStatus(id uint, status string) error {
	if status != model.StatusEnable && status != model.StatusDisable {
		return fmt.Errorf("无效的任务状态: %s", status)
	}
	watch, err := fileWatchRepo.Get(repo.WithByID(id))
	if err != nil {
		return fmt.Errorf("file watch not found")
	}
	// set the target status on the in-memory copy first so register() sees an
	// enabled task; the DB row is updated after the watcher starts/stopped.
	watch.Status = status
	if status == model.StatusEnable {
		if err := u.register(&watch); err != nil {
			return err
		}
	} else {
		// closing the watcher here releases the inotify fd immediately
		scheduler.GetRunner().StopFileWatch(id)
	}
	return fileWatchRepo.Update(id, map[string]interface{}{"status": status})
}

func (u *FileWatchService) Delete(req dto.CronjobBatchDelete) error {
	for _, id := range req.IDs {
		watch, err := fileWatchRepo.Get(repo.WithByID(id))
		if err != nil {
			continue
		}
		scheduler.GetRunner().StopFileWatch(id)
		_ = os.RemoveAll(filepath.Join(scheduler.GetRunner().DataDir(), "task", "watch", watch.Name))
		if err := u.cleanRecord(id); err != nil {
			return err
		}
		if err := fileWatchRepo.Delete(repo.WithByID(id)); err != nil {
			return err
		}
	}
	return nil
}

// register starts the inotify watcher for an enabled task and records the
// watcher key so the list view can tell "enabled but not watching".
func (u *FileWatchService) register(watch *model.FileWatch) error {
	if watch.Status != model.StatusEnable {
		return nil
	}
	if err := scheduler.GetRunner().StartFileWatch(watch, u.HandleWatch); err != nil {
		return fmt.Errorf("register file watch failed: %v", err)
	}
	return fileWatchRepo.Update(watch.ID, map[string]interface{}{"watcher_key": fmt.Sprintf("watch-%d", watch.ID)})
}

var watchRunLimits = struct {
	mu     sync.Mutex
	active map[uint]int
}{active: make(map[uint]int)}

// HandleWatch runs the task's command once for a matching file event and
// records a FileWatchRecord with a full stdout/stderr log. Invoked by the
// watcher loop synchronously; the execution itself runs in a goroutine.
func (u *FileWatchService) HandleWatch(watch *model.FileWatch, eventType, eventPath string) {
	watchItem, err := fileWatchRepo.Get(repo.WithByID(watch.ID))
	if err != nil {
		return
	}

	limit := int(watchItem.QueueLimit)
	if limit <= 0 {
		limit = 4
	}
	watchRunLimits.mu.Lock()
	if watchRunLimits.active[watchItem.ID] >= limit {
		watchRunLimits.active[watchItem.ID]++
		watchRunLimits.mu.Unlock()
		record := model.FileWatchRecord{
			WatchID:   watchItem.ID,
			WatchName: watchItem.Name,
			TaskID:    newTaskID(),
			EventPath: eventPath,
			EventType: eventType,
			StartTime: time.Now(),
			Status:    model.StatusUnexecut,
			Message:   "watch queue is full",
		}
		_ = fileWatchRepo.CreateRecord(&record)
		watchRunLimits.mu.Lock()
		watchRunLimits.active[watchItem.ID]--
		if watchRunLimits.active[watchItem.ID] <= 0 {
			delete(watchRunLimits.active, watchItem.ID)
		}
		watchRunLimits.mu.Unlock()
		return
	}
	watchRunLimits.active[watchItem.ID]++
	watchRunLimits.mu.Unlock()
	releaseSlot := func() {
		watchRunLimits.mu.Lock()
		watchRunLimits.active[watchItem.ID]--
		if watchRunLimits.active[watchItem.ID] <= 0 {
			delete(watchRunLimits.active, watchItem.ID)
		}
		watchRunLimits.mu.Unlock()
	}

	go func() {
		defer releaseSlot()
		if eventType != model.EventRemove && !model.IsSizeEvent(eventType) && watchItem.StableSeconds > 0 {
			scheduler.WaitForStableFile(eventPath, watchItem.StableSeconds)
		}
		record := model.FileWatchRecord{
			WatchID:   watchItem.ID,
			WatchName: watchItem.Name,
			TaskID:    newTaskID(),
			EventPath: eventPath,
			EventType: eventType,
			StartTime: time.Now(),
			Status:    model.StatusWaiting,
		}
		if err := fileWatchRepo.CreateRecord(&record); err != nil {
			return
		}
		logPath := filepath.Join(scheduler.GetRunner().DataDir(), "log", record.TaskID+".log")
		logWriter, err := scheduler.NewLogWriter(logPath)
		if err != nil {
			fileWatchRepo.UpdateRecord(record.ID, map[string]interface{}{
				"records": logPath, "status": model.StatusFailed, "message": err.Error(),
			})
			u.removeExpiredLog(watchItem)
			return
		}

		defer logWriter.Close()
		defer u.removeExpiredLog(watchItem)
		logWriter.Logf("文件监控触发任务 [%s] %s（%s: %s）", eventType, watchItem.Name, eventType, eventPath)
		start := time.Now()
		runWatch := watchItem
		u.resolveScriptContent(&runWatch)
		err = scheduler.GetRunner().RunWatchJob(&runWatch, eventType, eventPath, logWriter)
		interval := time.Since(start).Seconds()
		if err != nil {
			fileWatchRepo.UpdateRecord(record.ID, map[string]interface{}{
				"records": logPath, "status": model.StatusFailed, "message": err.Error(),
				"interval": interval,
			})
			logWriter.LogLevelf("错误", "任务 [%s] 执行失败，耗时 %.2fs，错误: %v", watchItem.Name, interval, err)
			if notifyEnabled(watchItem.NotifyEvents, "failure") {
				notifyService.DispatchNotification("failure", "文件监控任务失败",
					fmt.Sprintf("任务：%s\n事件：%s\n路径：%s\n错误：%v", watchItem.Name, eventType, eventPath, err),
					fmt.Sprintf("watch:%d:%s", watchItem.ID, watchItem.Name), splitChannels(watchItem.NotifyChannels))
			}
			return
		}
		fileWatchRepo.UpdateRecord(record.ID, map[string]interface{}{
			"records": logPath, "status": model.StatusSuccess, "message": "", "interval": interval,
		})
		logWriter.LogLevelf("成功", "任务 [%s] 执行成功，耗时 %.2fs", watchItem.Name, interval)
		if notifyEnabled(watchItem.NotifyEvents, "success") {
			notifyService.DispatchNotification("success", "文件监控任务成功",
				fmt.Sprintf("任务：%s\n事件：%s\n路径：%s\n耗时：%.2fs", watchItem.Name, eventType, eventPath, interval),
				fmt.Sprintf("watch:%d:%s", watchItem.ID, watchItem.Name), splitChannels(watchItem.NotifyChannels))
		}
	}()
}

// HandleOnce triggers the task's command manually (without a file event), for
// the "立即执行" button. Only possible when no run is currently pending.
func (u *FileWatchService) HandleOnce(id uint) error {
	watch, err := fileWatchRepo.Get(repo.WithByID(id))
	if err != nil {
		return fmt.Errorf("file watch not found")
	}
	u.HandleWatch(&watch, model.EventCreate, "(manual)")
	return nil
}

func (u *FileWatchService) removeExpiredLog(watch model.FileWatch) {
	if watch.RetainCopies == 0 {
		return
	}
	records, err := fileWatchRepo.ListRecordsLimit(int(watch.RetainCopies)+1, repo.WithByWatchID(watch.ID))
	if err != nil {
		return
	}
	if uint64(len(records)) <= watch.RetainCopies {
		return
	}
	for _, record := range records[watch.RetainCopies:] {
		_ = os.RemoveAll(record.Records)
		_ = fileWatchRepo.DeleteRecords(repo.WithByID(record.ID))
	}
}

func (u *FileWatchService) cleanRecord(watchID uint) error {
	records, _ := fileWatchRepo.ListRecords(repo.WithByWatchID(watchID))
	for _, record := range records {
		_ = os.RemoveAll(record.Records)
	}
	return fileWatchRepo.DeleteRecords(repo.WithByWatchID(watchID))
}

func (u *FileWatchService) ClearRecords(watchID uint) error {
	var opts []repo.DBOption
	if watchID != 0 {
		opts = append(opts, repo.WithByWatchID(watchID))
	}
	records, _ := fileWatchRepo.ListRecords(opts...)
	for _, record := range records {
		_ = os.RemoveAll(record.Records)
	}
	return fileWatchRepo.DeleteRecords(opts...)
}

func (u *FileWatchService) SearchRecords(search dto.SearchFileWatchRecord) (int64, []dto.FileWatchRecord, error) {
	var opts []repo.DBOption
	if search.WatchID != 0 {
		opts = append(opts, repo.WithByWatchID(search.WatchID))
	}
	if len(search.Status) != 0 {
		opts = append(opts, repo.WithByStatus(search.Status))
	}
	total, records, err := fileWatchRepo.PageRecords(search.Page.Page, search.Page.PageSize, opts...)
	if err != nil {
		return 0, nil, err
	}
	items := make([]dto.FileWatchRecord, 0)
	for _, record := range records {
		items = append(items, dto.FileWatchRecord{
			ID:        record.ID,
			WatchID:   record.WatchID,
			WatchName: record.WatchName,
			TaskID:    record.TaskID,
			EventPath: record.EventPath,
			EventType: record.EventType,
			StartTime: record.StartTime.Format("2006-01-02 15:04:05"),
			Interval:  record.Interval,
			Status:    record.Status,
			Message:   record.Message,
			CreatedAt: record.CreatedAt,
		})
	}
	return total, items, nil
}

func (u *FileWatchService) LoadRecordLog(id uint) string {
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

func (u *FileWatchService) recordLogPath(id uint) (string, error) {
	record, err := fileWatchRepo.GetRecord(repo.WithByID(id))
	if err != nil {
		return "", fmt.Errorf("record not found")
	}
	if record.Records != "" {
		return record.Records, nil
	}
	return filepath.Join(scheduler.GetRunner().DataDir(), "log", record.TaskID+".log"), nil
}

// ReadRecordLogTail mirrors the cronjob live-log viewer for file-watch records.
func (u *FileWatchService) ReadRecordLogTail(req dto.RecordLogTailReq) (dto.RecordLogTail, error) {
	record, err := fileWatchRepo.GetRecord(repo.WithByID(req.ID))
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

func (u *FileWatchService) resolveScriptContent(watch *model.FileWatch) {
	if len(watch.ScriptName) == 0 {
		return
	}
	if content := scriptService.ResolveByName(watch.ScriptName); len(content) != 0 {
		watch.Script = content
	}
}

// ScriptOptions lists the library scripts for the file-watch editor's select.
func (u *FileWatchService) ScriptOptions() ([]dto.ScriptOption, error) {
	return scriptService.Options()
}

func (u *FileWatchService) validateOperate(req dto.FileWatchOperate) error {
	if len(strings.TrimSpace(req.Name)) == 0 {
		return fmt.Errorf("the file watch name is required")
	}
	if len(joinPaths(req.Paths)) == 0 {
		return fmt.Errorf("至少需要一个监控路径")
	}
	names, err := eventNames(req.Events)
	if err != nil {
		return err
	}
	if req.SizeThreshold < 0 || req.SizeDelta < 0 {
		return fmt.Errorf("目录大小阈值不能为负数")
	}
	switch req.SizeDeltaDir {
	case "", model.SizeDirAny, model.SizeDirUp, model.SizeDirDown:
	default:
		return fmt.Errorf("变化方向无效：%s", req.SizeDeltaDir)
	}
	statusOn, capacityOn := modeFlags(req)
	if !statusOn && !capacityOn {
		return fmt.Errorf("请至少开启一种监控模式（状态监控或容量监控）")
	}
	if statusOn && names == "" {
		return fmt.Errorf("状态监控已开启，请至少选择一种触发事件")
	}
	if capacityOn && req.SizeThreshold <= 0 && req.SizeDelta <= 0 {
		return fmt.Errorf("容量监控已开启，请设置大小阈值或变化阈值")
	}
	if len(strings.TrimSpace(req.Script)) == 0 && len(strings.TrimSpace(req.ScriptName)) == 0 {
		return fmt.Errorf("the shell script is required")
	}
	return nil
}

// RestoreFilewatches re-registers all enabled file-watch tasks after a service
// restart. Any watcher key left over from a previous process is cleared so the
// UI switch state stays consistent. Callers must have scheduler.Init done.
func RestoreFilewatches() {
	database.DB.Model(&model.FileWatch{}).
		Where("status = ?", model.StatusEnable).Update("watcher_key", "")

	var fwSvc FileWatchService
	watches, err := fileWatchRepo.List(repo.WithByStatus(model.StatusEnable))
	if err != nil {
		return
	}
	for i := range watches {
		watch := watches[i]
		if err := fwSvc.register(&watch); err != nil {
			continue
		}
	}
}

// ensureFileWatchesIdle is used by the restore path to reject a restore while
// a file-watch execution is in flight.
func ensureFileWatchesIdle() error {
	var count int64
	if err := database.DB.Model(&model.FileWatchRecord{}).
		Where("status = ?", model.StatusWaiting).Count(&count).Error; err == nil && count > 0 {
		return fmt.Errorf("有文件监控任务正在执行，请稍后再还原")
	}
	return nil
}
