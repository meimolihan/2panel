package dto

import "time"

// UnifiedRecord is one row of the C3 execution center across cronjobs, file
// watches and library scripts.
type UnifiedRecord struct {
	Kind       string    `json:"kind"` // cronjob|filewatch|script
	ID         uint      `json:"id"`
	RecordID   uint      `json:"recordID"`
	TaskID     string    `json:"taskID"`
	RootTaskID string    `json:"rootTaskID"`
	Name       string    `json:"name"`
	Status     string    `json:"status"`
	Trigger    string    `json:"trigger"`
	Message    string    `json:"message"`
	EventPath  string    `json:"eventPath"`
	EventType  string    `json:"eventType"`
	StartTime  string    `json:"startTime"`
	Interval   float64   `json:"interval"`
	CreatedAt  time.Time `json:"createdAt"`
}

type ExecutionSearch struct {
	Page
	Info    string `json:"info"`
	Kind    string `json:"kind"`
	Status  string `json:"status"`
	Trigger string `json:"trigger"`
	From    string `json:"from"`
	To      string `json:"to"`
}

type ExecutionTrendPoint struct {
	Date    string  `json:"date"`
	Success int64   `json:"success"`
	Failed  int64   `json:"failed"`
	AvgMs   float64 `json:"avgMs"`
	P95Ms   float64 `json:"p95Ms"`
}

type ExecutionCenterStats struct {
	Running      int64                 `json:"running"`
	Queued       int64                 `json:"queued"`
	TodaySuccess int64                 `json:"todaySuccess"`
	TodayFailed  int64                 `json:"todayFailed"`
	Trend        []ExecutionTrendPoint `json:"trend"`
	TopFailures  []UnifiedRecord       `json:"topFailures"`
}

type LogSearchReq struct {
	Query string `json:"query"`
	Limit int    `json:"limit"`
}

type LogSearchHit struct {
	TaskID  string `json:"taskID"`
	LogPath string `json:"logPath"`
	Line    int    `json:"line"`
	Text    string `json:"text"`
}

type ExecutionActionReq struct {
	Kind   string `json:"kind"`
	ID     uint   `json:"id"`
	TaskID string `json:"taskID"`
}
