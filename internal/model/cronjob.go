package model

import "time"

const (
	StatusEnable   = "enabled"
	StatusDisable  = "disabled"
	StatusPending  = "pending"
	StatusWaiting  = "waiting"
	StatusRunning  = "running"
	StatusSuccess  = "success"
	StatusFailed   = "failed"
	StatusUnexecut = "unexecuted"
)

const (
	TypeShell = "shell"
	TypeCurl  = "curl"
)

// Concurrency policies for scheduled / manually triggered cronjobs.
const (
	ConcurrencySkip     = "skip"
	ConcurrencyQueue    = "queue"
	ConcurrencyParallel = "parallel"
	ConcurrencyReplace  = "replace"
)

// Retry backoff strategies.
const (
	RetryBackoffFixed       = "fixed"
	RetryBackoffExponential = "exponential"
)

// Misfire recovery policies applied when the service starts after downtime.
const (
	MisfireSkip   = "skip"
	MisfireLatest = "latest"
	MisfireAll    = "all"
)

// Execution trigger sources recorded on JobRecord.
const (
	TriggerCron       = "cron"
	TriggerManual     = "manual"
	TriggerDependency = "dependency"
	TriggerMisfire    = "misfire"
)

type Cronjob struct {
	BaseModel

	Name       string `gorm:"not null;uniqueIndex" json:"name"`
	Type       string `gorm:"not null" json:"type"`
	Spec       string `gorm:"not null" json:"spec"`
	SpecCustom bool   `json:"specCustom"`

	Executor string `json:"executor"`
	Script   string `gorm:"type:text" json:"script"`
	// ScriptName references a script from the script library; when set the
	// library content is resolved at run time.
	ScriptName string `json:"scriptName"`
	User       string `json:"user"`
	URL        string `json:"url"`

	RetryTimes    uint   `json:"retryTimes"`
	RetryInterval uint   `json:"retryInterval"`
	RetryBackoff  string `json:"retryBackoff"`
	Timeout       uint   `json:"timeout"`

	ConcurrencyPolicy string `json:"concurrencyPolicy"`
	MaxConcurrent     uint   `json:"maxConcurrent"`
	QueueLimit        uint   `json:"queueLimit"`
	QueueTimeout      uint   `json:"queueTimeout"`

	MisfirePolicy string `json:"misfirePolicy"`
	MisfireWindow uint   `json:"misfireWindow"`

	// Dependency edges are comma-separated child cronjob IDs. Every child is
	// dispatched after this job reaches one of the matching final states.
	OnSuccess string `json:"onSuccess"`
	OnFailure string `json:"onFailure"`
	OnFinish  string `json:"onFinish"`

	// Full HTTP request definition used when Type is curl. URL keeps the
	// legacy comma-separated list; one request is issued per URL.
	HTTPMethod       string `json:"httpMethod"`
	HTTPHeaders      string `gorm:"type:text" json:"httpHeaders"`
	HTTPBody         string `gorm:"type:text" json:"httpBody"`
	HTTPExpectStatus string `json:"httpExpectStatus"`
	HTTPAssert       string `json:"httpAssert"`
	HTTPInsecure     bool   `json:"httpInsecure"`

	// ParamValues is a JSON object consumed by library scripts with declared
	// parameters. Secret values are encrypted at rest.
	ParamValues string `gorm:"type:text" json:"paramValues"`

	// NotifyEvents is a comma-separated subset of success,failure,retry,recovery.
	// Empty means the legacy success+failure behaviour.
	NotifyEvents string `json:"notifyEvents"`
	// NotifyChannels is a comma-separated list of channel IDs; empty means all
	// enabled channels.
	NotifyChannels string `json:"notifyChannels"`

	RetainCopies uint64 `json:"retainCopies"`

	IsExecuting  bool   `json:"isExecuting"`
	RunningCount uint   `json:"runningCount"`
	QueuedCount  uint   `json:"queuedCount"`
	Status       string `json:"status"`
	EntryIDs     string `json:"entryIDs"`
}

type JobRecord struct {
	BaseModel

	CronjobID uint   `gorm:"index" json:"cronjobID"`
	TaskID    string `gorm:"index" json:"taskID"`
	// Status is declared before StartTime on purpose: GORM emits index
	// columns in field order, and status = ? is an equality probe that must
	// lead the composite index for the planner to seek into it.
	Status    string    `gorm:"index:idx_jobrec_status_start" json:"status"`
	StartTime time.Time `gorm:"index:idx_jobrec_status_start" json:"startTime"`
	Interval  float64   `json:"interval"`
	Records   string    `json:"records"`
	Message   string    `json:"message"`

	// Attempt is 1-based. MaxAttempts includes the initial run plus retries.
	Attempt     uint   `json:"attempt"`
	MaxAttempts uint   `json:"maxAttempts"`
	Trigger     string `json:"trigger"`
	// RootTaskID links every retry attempt of one logical execution.
	RootTaskID string `gorm:"index" json:"rootTaskID"`
	// ParentTaskID links a dependency-triggered execution to its parent record.
	ParentTaskID string `json:"parentTaskID"`
}
