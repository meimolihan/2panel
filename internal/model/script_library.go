package model

type ScriptLibrary struct {
	BaseModel

	Name        string `gorm:"not null;uniqueIndex" json:"name"`
	Description string `json:"description"`
	Script      string `gorm:"type:text" json:"script"`
	Groups      string `json:"groups"`

	// Params is a JSON array of parameter definitions:
	// [{"key":"target","label":"目标","type":"text","required":true,"default":""}]
	Params string `gorm:"type:text" json:"params"`
	// Env is a JSON object of environment variables. Values with type secret in
	// Params and raw values marked secret are stored encrypted.
	Env      string `gorm:"type:text" json:"env"`
	Executor string `json:"executor"`
	WorkDir  string `json:"workDir"`
	Timeout  uint   `json:"timeout"`

	NotifyEvents   string `json:"notifyEvents"`
	NotifyChannels string `json:"notifyChannels"`
	Version        uint   `json:"version"`
}

// ScriptVersion stores an immutable content snapshot for B4 diff/rollback.
type ScriptVersion struct {
	BaseModel

	ScriptID    uint   `gorm:"index" json:"scriptID"`
	Version     uint   `gorm:"index" json:"version"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Script      string `gorm:"type:text" json:"script"`
	Params      string `gorm:"type:text" json:"params"`
	Env         string `gorm:"type:text" json:"env"`
	Executor    string `json:"executor"`
	WorkDir     string `json:"workDir"`
	Timeout     uint   `json:"timeout"`
	ChangeNote  string `json:"changeNote"`
}
