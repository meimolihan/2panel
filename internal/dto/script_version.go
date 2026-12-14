package dto

import "strings"

// ScriptParamDef declares one runtime parameter for a library script.
type ScriptParamDef struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Type     string   `json:"type"` // text|number|boolean|select|password
	Required bool     `json:"required"`
	Default  string   `json:"default"`
	Options  []string `json:"options"`
}

// LabelOrDefault returns the UI label or the raw key when no label is set.
func (d ScriptParamDef) LabelOrDefault() string {
	if strings.TrimSpace(d.Label) != "" {
		return d.Label
	}
	return d.Key
}

// ScriptVersionInfo is one row of the version history list.
type ScriptVersionInfo struct {
	ID          uint   `json:"id"`
	ScriptID    uint   `json:"scriptID"`
	Version     uint   `json:"version"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Script      string `json:"script"`
	ChangeNote  string `json:"changeNote"`
	CreatedAt   string `json:"createdAt"`
}

// ScriptDiffLine is one changed line in the simple line diff.
type ScriptDiffLine struct {
	Kind string `json:"kind"` // keep|add|del
	Text string `json:"text"`
}

type ScriptDiff struct {
	FromVersion uint             `json:"fromVersion"`
	ToVersion   uint             `json:"toVersion"`
	Lines       []ScriptDiffLine `json:"lines"`
}
