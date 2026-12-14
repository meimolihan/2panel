package dto

import (
	"time"
)

type Page struct {
	Page     int `json:"page"`
	PageSize int `json:"pageSize"`
}

type SearchCronjob struct {
	Page
	Info    string `json:"info"`
	Type    string `json:"type"`
	OrderBy string `json:"orderBy"`
	Order   string `json:"order"`
}

// CronjobAdvanced carries the A-group execution settings shared by create and
// update payloads so old clients can omit every field and keep legacy defaults.
type CronjobAdvanced struct {
	RetryInterval     uint   `json:"retryInterval"`
	RetryBackoff      string `json:"retryBackoff"`
	ConcurrencyPolicy string `json:"concurrencyPolicy"`
	MaxConcurrent     uint   `json:"maxConcurrent"`
	QueueLimit        uint   `json:"queueLimit"`
	QueueTimeout      uint   `json:"queueTimeout"`
	MisfirePolicy     string `json:"misfirePolicy"`
	MisfireWindow     uint   `json:"misfireWindow"`
	OnSuccess         string `json:"onSuccess"`
	OnFailure         string `json:"onFailure"`
	OnFinish          string `json:"onFinish"`
}

// CronjobHTTP is the full HTTP request definition for curl tasks.
type CronjobHTTP struct {
	Method       string `json:"method"`
	Headers      string `json:"headers"`
	Body         string `json:"body"`
	ExpectStatus string `json:"expectStatus"`
	Assert       string `json:"assert"`
	Insecure     bool   `json:"insecure"`
}

type CronjobOperate struct {
	ID         uint   `json:"id"`
	Name       string `json:"name"`
	Type       string `json:"type"`
	Spec       string `json:"spec"`
	SpecCustom bool   `json:"specCustom"`

	Executor string `json:"executor"`
	Script   string `json:"script"`
	// ScriptName references a script from the script library.
	ScriptName     string `json:"scriptName"`
	User           string `json:"user"`
	URL            string `json:"url"`
	ParamValues    string `json:"paramValues"`
	NotifyEvents   string `json:"notifyEvents"`
	NotifyChannels string `json:"notifyChannels"`

	RetryTimes uint `json:"retryTimes"`
	Timeout    uint `json:"timeout"`

	RetainCopies int `json:"retainCopies"`

	CronjobAdvanced
	CronjobHTTP
}

type CronjobInfo struct {
	ID             uint   `json:"id"`
	Name           string `json:"name"`
	Type           string `json:"type"`
	Spec           string `json:"spec"`
	SpecCustom     bool   `json:"specCustom"`
	Executor       string `json:"executor"`
	Script         string `json:"script"`
	ScriptName     string `json:"scriptName"`
	User           string `json:"user"`
	URL            string `json:"url"`
	ParamValues    string `json:"paramValues"`
	NotifyEvents   string `json:"notifyEvents"`
	NotifyChannels string `json:"notifyChannels"`

	RetryTimes uint `json:"retryTimes"`
	Timeout    uint `json:"timeout"`

	IsExecuting  bool      `json:"isExecuting"`
	RunningCount uint      `json:"runningCount"`
	QueuedCount  uint      `json:"queuedCount"`
	Status       string    `json:"status"`
	CreatedAt    time.Time `json:"createdAt"`

	RetainCopies int `json:"retainCopies"`

	CronjobAdvanced
	CronjobHTTP

	LastRecordStatus string `json:"lastRecordStatus"`
	LastRecordTime   string `json:"lastRecordTime"`
	NextRunTime      string `json:"nextRunTime"`
}

type OperateByID struct {
	ID uint `json:"id"`
}

type CronjobSpec struct {
	Spec string `json:"spec"`
}

type CronjobBatchDelete struct {
	IDs []uint `json:"ids"`
}

type CronjobUpdateStatus struct {
	ID     uint   `json:"id"`
	Status string `json:"status"`
}

type SearchRecord struct {
	Page
	CronjobID  uint   `json:"cronjobID"`
	Status     string `json:"status"`
	Trigger    string `json:"trigger"`
	RootTaskID string `json:"rootTaskID"`
}

type Record struct {
	ID          uint      `json:"id"`
	CronjobID   uint      `json:"cronjobID"`
	TaskID      string    `json:"taskID"`
	RootTaskID  string    `json:"rootTaskID"`
	Trigger     string    `json:"trigger"`
	Attempt     uint      `json:"attempt"`
	MaxAttempts uint      `json:"maxAttempts"`
	StartTime   string    `json:"startTime"`
	Interval    float64   `json:"interval"`
	Status      string    `json:"status"`
	Message     string    `json:"message"`
	CreatedAt   time.Time `json:"createdAt"`
}

// RecordLogTailReq requests the log content appended since Offset (in bytes)
// for the given execution record, used by the live log viewer.
type RecordLogTailReq struct {
	ID     uint  `json:"id"`
	Offset int64 `json:"offset"`
}

// RecordLogTail holds the newly appended content, the next read offset and the
// current record status so the frontend knows when to stop polling.
type RecordLogTail struct {
	Content string `json:"content"`
	Offset  int64  `json:"offset"`
	Status  string `json:"status"`
}

type PageResult struct {
	Items interface{} `json:"items"`
	Total int64       `json:"total"`
}

// CronjobImport holds an array of cronjob payloads to create on import.
type CronjobImport struct {
	Data []CronjobOperate `json:"data"`
}

type CronjobImportResult struct {
	Created      int      `json:"created"`
	Skipped      int      `json:"skipped"`
	Failed       int      `json:"failed"`
	SkippedItems []string `json:"skippedItems"`
	FailedItems  []string `json:"failedItems"`
}

// ScriptOption is a lightweight entry for the cronjob editor's library select.
type ScriptOption struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
}

// CronjobStats aggregates lightweight dashboard numbers shown at the top of
// the cronjob list: totals, running count and today's success rate.
type CronjobStats struct {
	Total        int64   `json:"total"`
	Enabled      int64   `json:"enabled"`
	Executing    int64   `json:"executing"`
	Queued       int64   `json:"queued"`
	TodaySuccess int64   `json:"todaySuccess"`
	TodayFailed  int64   `json:"todayFailed"`
	TodayRate    float64 `json:"todayRate"`
}
