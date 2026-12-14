package model

import "time"

// File watch event types. Each maps to a fsnotify.Op and is persisted as the
// user-friendly name used by the frontend checkboxes.
const (
	EventWrite  = "write"
	EventCreate = "create"
	EventRemove = "remove"

	// Directory-size trigger events, fired by the periodic size poller rather
	// than by fsnotify. The poller sums the watched directory trees and fires
	// when a configured threshold is crossed.
	EventSizeThreshold = "size-threshold"
	EventSizeDelta     = "size-delta"
)

// Size-delta direction filters. They decide which direction of change fires
// EventSizeDelta: growth only, shrink only, or both.
const (
	SizeDirUp   = "up"
	SizeDirDown = "down"
	SizeDirAny  = "any"
)

// IsSizeEvent reports whether the event type comes from the directory-size
// poller (no fsnotify, no stable-file wait).
func IsSizeEvent(eventType string) bool {
	return eventType == EventSizeThreshold || eventType == EventSizeDelta
}

// FileWatch is a conditional task triggered by file-system change events
// (inotify via fsnotify) on one or more watched paths.
//
// Paths holds one absolute path per line (file or directory). Events holds a
// comma-separated subset of write/create/remove. When an enabled watcher sees
// a matching event (after an optional debounce window) it asynchronously runs
// the configured command/script and records a FileWatchRecord with the full
// stdout/stderr log, mirroring the cronjob execution model.
//
// WatcherKey identifies the live inotify watcher inside the scheduler while
// the task is enabled and running; it is reset to "" when the watcher is
// stopped (disable/delete/restart) so the UI can always distinguish "enabled
// but not watching" from a leak.
type FileWatch struct {
	BaseModel

	Name    string `gorm:"not null;uniqueIndex" json:"name"`
	Paths   string `gorm:"type:text" json:"paths"`
	Events  string `gorm:"not null" json:"events"`
	Comment string `gorm:"type:text" json:"comment"`

	Executor string `gorm:"default:bash" json:"executor"`
	Script   string `gorm:"type:text" json:"script"`
	// ScriptName references a script from the script library; when set the
	// library content is resolved at run time.
	ScriptName string `json:"scriptName"`
	User       string `json:"user"`

	// Debounce is the trailing-debounce quiet period in seconds: events for
	// the same path keep postponing the run, which fires exactly once after
	// the path has been quiet for this long (a long write burst such as a big
	// file copy collapses into one settled run). 0 disables debouncing so
	// every accepted event triggers immediately.
	Debounce uint `json:"debounce"`
	Timeout  uint `json:"timeout"`

	// Recursive watches all subdirectories of a configured directory.
	Recursive bool `json:"recursive"`
	// IncludePatterns / ExcludePatterns are newline-separated glob rules.
	// Include empty means "match everything".
	IncludePatterns string `gorm:"type:text" json:"includePatterns"`
	ExcludePatterns string `gorm:"type:text" json:"excludePatterns"`
	// StableSeconds waits until size+mtime remain unchanged before execution.
	StableSeconds uint `json:"stableSeconds"`
	// QueueLimit caps concurrent/pending executions for one watch task.
	QueueLimit   uint  `json:"queueLimit"`
	IgnoreHidden bool  `json:"ignoreHidden"`
	MinFileSize  int64 `json:"minFileSize"`
	MaxFileSize  int64 `json:"maxFileSize"`

	// SizeThreshold (bytes) fires EventSizeThreshold when the total size of a
	// watched directory reaches or crosses the limit. Zero disables the check.
	SizeThreshold int64 `json:"sizeThreshold"`
	// SizeDelta (bytes) fires EventSizeDelta when the total size of a watched
	// directory changes by at least this amount since the last size trigger.
	// Zero disables the check.
	SizeDelta int64 `json:"sizeDelta"`
	// SizeInterval is the poll period in seconds for the size checks
	// (default 300 when zero).
	SizeInterval uint `json:"sizeInterval"`
	// SizeDeltaDir filters the delta trigger direction: SizeDirUp fires only
	// on growth (shrink is ignored), SizeDirDown only on shrink, SizeDirAny
	// (default) on both. In directional modes the baseline follows the
	// opposite direction, so growth is measured from the recent trough and
	// shrink from the recent peak.
	SizeDeltaDir string `gorm:"default:any" json:"sizeDeltaDir"`
	// SizeStableSeconds holds any size trigger back until the computed total
	// has stayed unchanged for this many seconds (0 fires as soon as the
	// condition holds). Suppresses transient spikes while files are still
	// being copied. Applies to both threshold and delta triggers.
	SizeStableSeconds uint `json:"sizeStableSeconds"`

	// StatusEnabled gates the file-event mode (write/create/remove): when off
	// the fsnotify watcher is not registered at all and event triggers never
	// fire, while the event configuration itself is kept. CapacityEnabled does
	// the same for the directory-size mode (threshold / delta poller). The two
	// switches are independent — either, both or (at save time) at least one
	// must be on.
	StatusEnabled   bool `gorm:"default:false" json:"statusEnabled"`
	CapacityEnabled bool `gorm:"default:false" json:"capacityEnabled"`

	NotifyEvents   string `json:"notifyEvents"`
	NotifyChannels string `json:"notifyChannels"`

	RetainCopies uint64 `json:"retainCopies"`

	Status     string `json:"status"`
	WatcherKey string `json:"watcherKey"`
}

// FileWatchRecord is a single execution triggered by a file-system event.
// Records holds the log file path written by the LogWriter (same layout as
// JobRecord.Records).
type FileWatchRecord struct {
	BaseModel

	WatchID   uint   `gorm:"index" json:"watchID"`
	WatchName string `json:"watchName"`
	TaskID    string `gorm:"index" json:"taskID"`
	EventPath string `json:"eventPath"`
	EventType string `json:"eventType"`
	// Status is declared before StartTime on purpose: GORM emits index
	// columns in field order, and status = ? must lead the composite index
	// for the planner to seek into it. Index names are distinct per table
	// because SQLite scopes index names across the whole database.
	Status    string    `gorm:"index:idx_watchrec_status_start" json:"status"`
	StartTime time.Time `gorm:"index:idx_watchrec_status_start" json:"startTime"`
	Interval  float64   `json:"interval"`
	Records   string    `json:"records"`
	Message   string    `json:"message"`
}
