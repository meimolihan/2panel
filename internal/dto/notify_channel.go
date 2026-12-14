package dto

// NotifyChannelConfig describes one outbound notification destination.
// Supported types: bark, webhook, telegram, wecom, feishu, dingtalk.
type NotifyChannelConfig struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	Enabled bool   `json:"enabled"`

	URL    string `json:"url"`
	Secret string `json:"secret"`
	Token  string `json:"token"`
	ChatID string `json:"chatID"`
	// Timeout seconds; default 8.
	Timeout int `json:"timeout"`
}

// NotifyPolicyConfig controls silence windows, aggregation and retry.
type NotifyPolicyConfig struct {
	SilenceEnabled bool   `json:"silenceEnabled"`
	SilenceStart   string `json:"silenceStart"` // HH:MM
	SilenceEnd     string `json:"silenceEnd"`   // HH:MM
	// FailureThreshold aggregates N failures in AggregateWindow into one alert.
	FailureThreshold int  `json:"failureThreshold"`
	AggregateWindow  int  `json:"aggregateWindow"` // seconds
	SendRetry        bool `json:"sendRetry"`
	SendRecovery     bool `json:"sendRecovery"`
	Retries          int  `json:"retries"`
	// AllowFailureDuringSilence keeps urgent failure alerts audible.
	AllowFailureDuringSilence bool `json:"allowFailureDuringSilence"`
}

// NotifyDispatchReq sends one message through selected channels.
type NotifyDispatchReq struct {
	Kind     string   `json:"kind"` // success|failure|retry|recovery|info
	Title    string   `json:"title"`
	Content  string   `json:"content"`
	TaskKey  string   `json:"taskKey"`
	Channels []string `json:"channels"`
}
