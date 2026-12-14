package dto

import "time"

type ScriptSearch struct {
	Page
	Info    string `json:"info"`
	GroupID uint   `json:"groupID"`
}

type ScriptOperate struct {
	ID          uint   `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Script      string `json:"script"`
	Groups      string `json:"groups"`

	Params         string `json:"params"`
	Env            string `json:"env"`
	Executor       string `json:"executor"`
	WorkDir        string `json:"workDir"`
	Timeout        uint   `json:"timeout"`
	NotifyEvents   string `json:"notifyEvents"`
	NotifyChannels string `json:"notifyChannels"`
	ChangeNote     string `json:"changeNote"`
	// Version is output-only: filled by LoadInfo so edit dialogs can show the
	// current script version before a new snapshot is taken on save.
	Version uint `json:"version"`
}

type ScriptInfo struct {
	ID          uint      `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Script      string    `json:"script"`
	GroupList   []uint    `json:"groupList"`
	GroupBelong []string  `json:"groupBelong"`
	CreatedAt   time.Time `json:"createdAt"`

	Params       string `json:"params"`
	Env          string `json:"env"`
	Executor     string `json:"executor"`
	WorkDir      string `json:"workDir"`
	Timeout      uint   `json:"timeout"`
	NotifyEvents string `json:"notifyEvents"`
	Version      uint   `json:"version"`
}

type ScriptRunReq struct {
	ID     uint              `json:"id"`
	Params map[string]string `json:"params"`
	// ValuesOverride is accepted by cronjob integrations and holds encrypted
	// or plain parameter values resolved at execution time.
	ValuesOverride string `json:"valuesOverride"`
}

type ScriptRunStopReq struct {
	TaskID string `json:"taskID"`
}

type ScriptLogReq struct {
	TaskID string `json:"taskID"`
	Offset int64  `json:"offset"`
}

type ScriptRecordSearch struct {
	Page
	ScriptID uint   `json:"scriptID"`
	Status   string `json:"status"`
}

type ScriptRecord struct {
	ID         uint    `json:"id"`
	ScriptID   uint    `json:"scriptID"`
	ScriptName string  `json:"scriptName"`
	TaskID     string  `json:"taskID"`
	StartTime  string  `json:"startTime"`
	Interval   float64 `json:"interval"`
	Status     string  `json:"status"`
	Message    string  `json:"message"`

	ParamSnapshot string `json:"paramSnapshot"`
	ScriptVersion uint   `json:"scriptVersion"`
}

type ScriptLog struct {
	Content string `json:"content"`
	Offset  int64  `json:"offset"`
	Status  string `json:"status"`
}
