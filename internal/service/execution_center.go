package service

import (
	"fmt"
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
)

type ExecutionService struct{}

func (u *ExecutionService) Search(search dto.ExecutionSearch) (int64, []dto.UnifiedRecord, error) {
	limit := search.PageSize
	if limit <= 0 {
		limit = 10
	}
	fetch := limit * (search.Page.Page + 2)
	if fetch > 500 {
		fetch = 500
	}

	var items []dto.UnifiedRecord
	if search.Kind == "" || search.Kind == "cronjob" {
		opts := []repo.DBOption{repo.WithOrderBy("created_at", "desc")}
		if search.Status != "" {
			opts = append(opts, repo.WithByStatus(search.Status))
		}
		if _, records, err := cronjobRepo.PageRecords(1, fetch, opts...); err == nil {
			nameMap := cronjobNames()
			for _, record := range records {
				items = append(items, dto.UnifiedRecord{
					Kind:       "cronjob",
					ID:         record.CronjobID,
					RecordID:   record.ID,
					TaskID:     record.TaskID,
					RootTaskID: record.RootTaskID,
					Name:       nameMap[record.CronjobID],
					Status:     record.Status,
					Trigger:    record.Trigger,
					Message:    record.Message,
					StartTime:  record.StartTime.Format("2006-01-02 15:04:05"),
					Interval:   record.Interval,
					CreatedAt:  record.CreatedAt,
				})
			}
		}
	}
	if search.Kind == "" || search.Kind == "filewatch" {
		opts := []repo.DBOption{repo.WithOrderBy("created_at", "desc")}
		if search.Status != "" {
			opts = append(opts, repo.WithByStatus(search.Status))
		}
		if _, records, err := fileWatchRepo.PageRecords(1, fetch, opts...); err == nil {
			for _, record := range records {
				items = append(items, dto.UnifiedRecord{
					Kind:      "filewatch",
					ID:        record.WatchID,
					RecordID:  record.ID,
					TaskID:    record.TaskID,
					Name:      record.WatchName,
					Status:    record.Status,
					Trigger:   "watch",
					Message:   record.Message,
					EventPath: record.EventPath,
					EventType: record.EventType,
					StartTime: record.StartTime.Format("2006-01-02 15:04:05"),
					Interval:  record.Interval,
					CreatedAt: record.CreatedAt,
				})
			}
		}
	}
	if search.Kind == "" || search.Kind == "script" {
		opts := []repo.DBOption{repo.WithOrderBy("created_at", "desc")}
		if search.Status != "" {
			opts = append(opts, repo.WithByStatus(search.Status))
		}
		if _, records, err := scriptRecordRepo.Page(1, fetch, opts...); err == nil {
			for _, record := range records {
				items = append(items, dto.UnifiedRecord{
					Kind:      "script",
					ID:        record.ScriptID,
					RecordID:  record.ID,
					TaskID:    record.TaskID,
					Name:      record.ScriptName,
					Status:    record.Status,
					Trigger:   "manual",
					Message:   record.Message,
					StartTime: record.StartTime.Format("2006-01-02 15:04:05"),
					Interval:  record.Interval,
					CreatedAt: record.CreatedAt,
				})
			}
		}
	}

	filtered := items[:0]
	from := parseTime(search.From)
	to := parseTime(search.To)
	for _, item := range items {
		if search.Info != "" && !strings.Contains(strings.ToLower(item.Name), strings.ToLower(search.Info)) &&
			!strings.Contains(strings.ToLower(item.Message), strings.ToLower(search.Info)) &&
			!strings.Contains(strings.ToLower(item.TaskID), strings.ToLower(search.Info)) {
			continue
		}
		if search.Status != "" && item.Status != search.Status {
			continue
		}
		if search.Trigger != "" && item.Trigger != search.Trigger {
			continue
		}
		if from != nil && item.CreatedAt.Before(*from) {
			continue
		}
		if to != nil && item.CreatedAt.After(*to) {
			continue
		}
		filtered = append(filtered, item)
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		return filtered[i].CreatedAt.After(filtered[j].CreatedAt)
	})
	total := int64(len(filtered))
	start := (search.Page.Page - 1) * limit
	if start < 0 {
		start = 0
	}
	if start >= len(filtered) {
		return total, []dto.UnifiedRecord{}, nil
	}
	end := start + limit
	if end > len(filtered) {
		end = len(filtered)
	}
	return total, filtered[start:end], nil
}

func (u *ExecutionService) Stats() (dto.ExecutionCenterStats, error) {
	stats := dto.ExecutionCenterStats{}
	now := time.Now()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	summary, err := cronjobRepo.Stats(start)
	if err == nil {
		stats.Running += summary.Executing
		stats.Queued += summary.Queued
		stats.TodaySuccess += summary.TodaySuccess
		stats.TodayFailed += summary.TodayFailed
	}

	var totals struct {
		Success int64
		Failed  int64
	}
	_ = database.DB.Model(&model.FileWatchRecord{}).
		Select(`COALESCE(SUM(CASE WHEN status = ? THEN 1 ELSE 0 END),0) AS success,
			COALESCE(SUM(CASE WHEN status = ? THEN 1 ELSE 0 END),0) AS failed`,
			model.StatusSuccess, model.StatusFailed).
		Where("start_time >= ?", start).Scan(&totals).Error
	stats.TodaySuccess += totals.Success
	stats.TodayFailed += totals.Failed
	totals = struct{ Success, Failed int64 }{}
	_ = database.DB.Model(&model.ScriptRecord{}).
		Select(`COALESCE(SUM(CASE WHEN status = ? THEN 1 ELSE 0 END),0) AS success,
			COALESCE(SUM(CASE WHEN status = ? THEN 1 ELSE 0 END),0) AS failed`,
			model.StatusSuccess, model.StatusFailed).
		Where("start_time >= ?", start).Scan(&totals).Error
	stats.TodaySuccess += totals.Success
	stats.TodayFailed += totals.Failed

	stats.Trend = executionTrend(now, 14)
	if _, failures, err := u.Search(dto.ExecutionSearch{
		Page:   dto.Page{Page: 1, PageSize: 5},
		Status: model.StatusFailed,
		From:   now.Add(-7 * 24 * time.Hour).Format(time.RFC3339),
	}); err == nil {
		stats.TopFailures = failures
	}
	return stats, nil
}

func executionTrend(now time.Time, days int) []dto.ExecutionTrendPoint {
	points := make([]dto.ExecutionTrendPoint, 0, days)
	for i := days - 1; i >= 0; i-- {
		day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -i)
		next := day.AddDate(0, 0, 1)
		point := dto.ExecutionTrendPoint{Date: day.Format("2006-01-02")}
		durations := []float64{}
		for _, source := range []struct {
			model any
		}{{model.JobRecord{}}, {model.FileWatchRecord{}}, {model.ScriptRecord{}}} {
			var rows []struct {
				Status   string
				Interval float64
			}
			table := ""
			switch source.model.(type) {
			case model.JobRecord:
				table = "job_records"
			case model.FileWatchRecord:
				table = "file_watch_records"
			case model.ScriptRecord:
				table = "script_records"
			}
			_ = database.DB.Table(table).Select("status, interval").
				Where("start_time >= ? AND start_time < ?", day, next).Scan(&rows).Error
			for _, row := range rows {
				switch row.Status {
				case model.StatusSuccess:
					point.Success++
				case model.StatusFailed:
					point.Failed++
				}
				if row.Interval > 0 {
					durations = append(durations, row.Interval)
				}
			}
		}
		if len(durations) > 0 {
			sort.Float64s(durations)
			sum := 0.0
			for _, value := range durations {
				sum += value
			}
			point.AvgMs = sum / float64(len(durations))
			idx := int(float64(len(durations)-1) * 0.95)
			point.P95Ms = durations[idx]
		}
		points = append(points, point)
	}
	return points
}

func (u *ExecutionService) Running() ([]dto.UnifiedRecord, error) {
	_, items, err := u.Search(dto.ExecutionSearch{Page: dto.Page{Page: 1, PageSize: 200}, Status: model.StatusWaiting})
	if err != nil {
		return nil, err
	}
	running := items[:0]
	for _, item := range items {
		if item.Status == model.StatusWaiting || item.Status == model.StatusRunning {
			running = append(running, item)
		}
	}
	return running, nil
}

func (u *ExecutionService) SearchLogs(req dto.LogSearchReq) ([]dto.LogSearchHit, error) {
	query := strings.TrimSpace(req.Query)
	if query == "" {
		return nil, fmt.Errorf("请输入日志搜索关键字")
	}
	limit := req.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	logDir := filepath.Join(scheduler.GetRunner().DataDir(), "log")
	entries, err := os.ReadDir(logDir)
	if err != nil {
		return nil, err
	}
	hits := make([]dto.LogSearchHit, 0)
	lower := strings.ToLower(query)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".log") {
			continue
		}
		content, err := os.ReadFile(filepath.Join(logDir, entry.Name()))
		if err != nil {
			continue
		}
		lines := strings.Split(string(content), "\n")
		for i, line := range lines {
			if strings.Contains(strings.ToLower(line), lower) {
				hits = append(hits, dto.LogSearchHit{
					TaskID:  strings.TrimSuffix(entry.Name(), ".log"),
					LogPath: filepath.Join(logDir, entry.Name()),
					Line:    i + 1,
					Text:    strings.TrimSpace(line),
				})
				if len(hits) >= limit {
					return hits, nil
				}
			}
		}
	}
	return hits, nil
}

func (u *ExecutionService) ExportLog(taskID string) (string, error) {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" || strings.ContainsAny(taskID, `/\`) {
		return "", fmt.Errorf("invalid task id")
	}
	path := filepath.Join(scheduler.GetRunner().DataDir(), "log", taskID+".log")
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("日志不存在")
	}
	return string(raw), nil
}

func (u *ExecutionService) Stop(req dto.ExecutionActionReq) error {
	switch req.Kind {
	case "cronjob":
		cronjobService := CronjobService{}
		return cronjobService.HandleStop(req.ID)
	case "script":
		scriptService := ScriptService{}
		return scriptService.StopRun(req.TaskID)
	default:
		return fmt.Errorf("unsupported execution kind: %s", req.Kind)
	}
}

func (u *ExecutionService) Rerun(req dto.ExecutionActionReq) error {
	switch req.Kind {
	case "cronjob":
		cronjobService := CronjobService{}
		return cronjobService.HandleOnce(req.ID)
	case "filewatch":
		svc := FileWatchService{}
		return svc.HandleOnce(req.ID)
	case "script":
		scriptService := ScriptService{}
		_, err := scriptService.Run(req.ID, nil)
		return err
	default:
		return fmt.Errorf("unsupported execution kind: %s", req.Kind)
	}
}

func cronjobNames() map[uint]string {
	out := map[uint]string{}
	if jobs, err := cronjobRepo.List(); err == nil {
		for _, job := range jobs {
			out[job.ID] = job.Name
		}
	}
	return out
}

func parseTime(value string) *time.Time {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, value); err == nil {
			return &t
		}
	}
	return nil
}
