package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/2panel-dev/2panel/internal/dto"
	"github.com/2panel-dev/2panel/internal/notify"
)

const (
	SettingNotifyChannels = "notify_channels"
	SettingNotifyPolicy   = "notify_policy"
)

type notifyAggregator struct {
	mu       sync.Mutex
	failures map[string][]dto.NotifyDispatchReq
	lastFail map[string]time.Time
}

var notifyAgg = notifyAggregator{
	failures: make(map[string][]dto.NotifyDispatchReq),
	lastFail: make(map[string]time.Time),
}

func (u *NotifyService) LoadChannels() ([]dto.NotifyChannelConfig, error) {
	setting, err := settingRepo.Get(SettingNotifyChannels)
	if err != nil {
		// Bark-only default keeps existing installations working.
		cfg := u.LoadConfig()
		return []dto.NotifyChannelConfig{{
			ID:      "bark",
			Name:    "Bark",
			Type:    "bark",
			Enabled: cfg.Enable,
		}}, nil
	}
	var channels []dto.NotifyChannelConfig
	if err := json.Unmarshal([]byte(setting.Value), &channels); err != nil {
		return nil, fmt.Errorf("解析通知渠道失败: %w", err)
	}
	return channels, nil
}

func (u *NotifyService) SaveChannels(channels []dto.NotifyChannelConfig) error {
	for i := range channels {
		channels[i].ID = strings.TrimSpace(channels[i].ID)
		if channels[i].ID == "" {
			channels[i].ID = fmt.Sprintf("%s-%d", channels[i].Type, i+1)
		}
		switch channels[i].Type {
		case "bark", "webhook", "telegram", "wecom", "feishu", "dingtalk":
		default:
			return fmt.Errorf("不支持的通知渠道类型: %s", channels[i].Type)
		}
		if channels[i].Enabled && channels[i].Type != "bark" {
			if strings.TrimSpace(channels[i].URL) == "" && strings.TrimSpace(channels[i].Token) == "" {
				return fmt.Errorf("渠道 [%s] 缺少 URL 或 Token", channels[i].Name)
			}
		}
	}
	raw, err := json.Marshal(channels)
	if err != nil {
		return err
	}
	return settingRepo.Set(SettingNotifyChannels, string(raw))
}

func (u *NotifyService) LoadPolicy() dto.NotifyPolicyConfig {
	policy := dto.NotifyPolicyConfig{
		FailureThreshold:          1,
		AggregateWindow:           300,
		SendRetry:                 true,
		SendRecovery:              true,
		Retries:                   2,
		AllowFailureDuringSilence: true,
	}
	setting, err := settingRepo.Get(SettingNotifyPolicy)
	if err != nil {
		return policy
	}
	_ = json.Unmarshal([]byte(setting.Value), &policy)
	return policy
}

func (u *NotifyService) SavePolicy(policy dto.NotifyPolicyConfig) error {
	if policy.FailureThreshold <= 0 {
		policy.FailureThreshold = 1
	}
	if policy.AggregateWindow <= 0 {
		policy.AggregateWindow = 300
	}
	if policy.Retries < 0 {
		policy.Retries = 0
	}
	if policy.Retries > 5 {
		policy.Retries = 5
	}
	if policy.SilenceEnabled {
		if !validHHMM(policy.SilenceStart) || !validHHMM(policy.SilenceEnd) {
			return fmt.Errorf("静默时段格式应为 HH:MM")
		}
	}
	raw, err := json.Marshal(policy)
	if err != nil {
		return err
	}
	return settingRepo.Set(SettingNotifyPolicy, string(raw))
}

func validHHMM(value string) bool {
	parts := strings.Split(value, ":")
	if len(parts) != 2 {
		return false
	}
	hour, err1 := strconv.Atoi(parts[0])
	minute, err2 := strconv.Atoi(parts[1])
	return err1 == nil && err2 == nil && hour >= 0 && hour < 24 && minute >= 0 && minute < 60
}

// DispatchNotification is the C1/C2 entry point. kind is success/failure/
// retry/recovery/info; channelIDs empty means every enabled channel.
func (u *NotifyService) DispatchNotification(kind, title, content, taskKey string, channelIDs []string) error {
	policy := u.LoadPolicy()
	if policy.SilenceEnabled && inSilenceWindow(policy, time.Now()) {
		if kind == "failure" && policy.AllowFailureDuringSilence {
			// urgent path continues
		} else {
			return nil
		}
	}
	if kind == "retry" && !policy.SendRetry {
		return nil
	}
	if kind == "recovery" && !policy.SendRecovery {
		return nil
	}

	if kind == "failure" && policy.FailureThreshold > 1 && taskKey != "" {
		status := notifyAgg.recordFailure(taskKey, dto.NotifyDispatchReq{
			Kind: kind, Title: title, Content: content, TaskKey: taskKey,
		}, policy)
		switch status {
		case notifyAggregateQueued:
			return nil
		case notifyAggregateReady:
			u.flushAggregated(taskKey, channelIDs)
			return nil
		}
	}
	if kind == "success" && taskKey != "" {
		if recovered := notifyAgg.markRecovered(taskKey); recovered && policy.SendRecovery {
			// Convert success after prior failures into an explicit recovery.
			kind = "recovery"
			title = "任务恢复"
			content = content + "\n（此前连续失败已恢复）"
		}
	}

	return u.sendToChannels(kind, title, content, channelIDs)
}

// sendToChannels performs the plain fan-out without any aggregation or policy
// gating. flushAggregated uses it so the aggregated summary is not re-queued by
// the very aggregation path it is flushing.
func (u *NotifyService) sendToChannels(kind, title, content string, channelIDs []string) error {
	policy := u.LoadPolicy()
	channels, err := u.LoadChannels()
	if err != nil {
		return err
	}
	selected := map[string]bool{}
	for _, id := range channelIDs {
		selected[strings.TrimSpace(id)] = true
	}
	var errs []string
	for _, channel := range channels {
		if !channel.Enabled {
			continue
		}
		if len(selected) > 0 && !selected[channel.ID] {
			continue
		}
		if err := sendWithRetry(channel, kind, title, content, policy.Retries); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", channel.Name, err))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return nil
}

func sendWithRetry(channel dto.NotifyChannelConfig, kind, title, content string, retries int) error {
	if retries < 0 {
		retries = 0
	}
	var err error
	for attempt := 0; attempt <= retries; attempt++ {
		err = sendChannel(channel, kind, title, content)
		if err == nil {
			return nil
		}
		if attempt < retries {
			time.Sleep(time.Duration(attempt+1) * 300 * time.Millisecond)
		}
	}
	return err
}

func sendChannel(channel dto.NotifyChannelConfig, kind, title, content string) error {
	switch channel.Type {
	case "bark":
		// A bark channel with its own URL pushes straight to that server
		// (Bark JSON API: POST {"title","body","group"}). Only when no URL is
		// configured does it fall back to the legacy global Bark settings.
		if strings.TrimSpace(channel.URL) != "" {
			level := "active"
			switch kind {
			case "success", "recovery":
				level = "timeSensitive"
			case "failure":
				level = "critical"
			}
			return postJSON(channel, map[string]string{
				"title": title, "body": content, "group": "2panel", "level": level,
			}, nil)
		}
		level := notify.LevelInfo
		switch kind {
		case "success", "recovery":
			level = notify.LevelSuccess
		case "failure":
			level = notify.LevelError
		}
		return notify.Notify(level, title, content, "", "", channel.Name, false)
	case "webhook":
		payload := map[string]string{"kind": kind, "title": title, "content": content, "source": "2panel"}
		return postJSON(channel, payload, nil)
	case "wecom":
		return postJSON(channel, map[string]any{"msgtype": "text", "text": map[string]string{"content": title + "\n" + content}}, nil)
	case "feishu":
		return postJSON(channel, map[string]any{"msg_type": "text", "content": map[string]string{"text": title + "\n" + content}}, nil)
	case "dingtalk":
		return postJSON(channel, map[string]any{"msgtype": "text", "text": map[string]string{"content": title + "\n" + content}}, nil)
	case "telegram":
		if strings.TrimSpace(channel.Token) == "" || strings.TrimSpace(channel.ChatID) == "" {
			return fmt.Errorf("telegram 需要 token 与 chatID")
		}
		url := "https://api.telegram.org/bot" + channel.Token + "/sendMessage"
		return postJSON(dto.NotifyChannelConfig{
			URL:     url,
			Timeout: channel.Timeout,
		}, map[string]any{"chat_id": channel.ChatID, "text": title + "\n" + content}, nil)
	default:
		return fmt.Errorf("unsupported channel type: %s", channel.Type)
	}
}

func postJSON(channel dto.NotifyChannelConfig, payload any, _ map[string]string) error {
	if strings.TrimSpace(channel.URL) == "" {
		return fmt.Errorf("webhook URL is empty")
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	timeout := time.Duration(channel.Timeout) * time.Second
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	client := &http.Client{Timeout: timeout}
	req, err := http.NewRequest(http.MethodPost, channel.URL, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if channel.Secret != "" {
		req.Header.Set("X-2Panel-Token", channel.Secret)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("http %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

func inSilenceWindow(policy dto.NotifyPolicyConfig, now time.Time) bool {
	if !policy.SilenceEnabled {
		return false
	}
	start := parseHHMM(policy.SilenceStart, now)
	end := parseHHMM(policy.SilenceEnd, now)
	if start == nil || end == nil {
		return false
	}
	current := now.Hour()*60 + now.Minute()
	s := start.Hour()*60 + start.Minute()
	e := end.Hour()*60 + end.Minute()
	if s == e {
		return false
	}
	if s < e {
		return current >= s && current < e
	}
	return current >= s || current < e
}

func parseHHMM(value string, now time.Time) *time.Time {
	parts := strings.Split(value, ":")
	if len(parts) != 2 {
		return nil
	}
	hour, err1 := strconv.Atoi(parts[0])
	minute, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return nil
	}
	t := time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, now.Location())
	return &t
}

func (a *notifyAggregator) recordFailure(taskKey string, payload dto.NotifyDispatchReq, policy dto.NotifyPolicyConfig) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	if last, ok := a.lastFail[taskKey]; ok && now.Sub(last) > time.Duration(policy.AggregateWindow)*time.Second {
		a.failures[taskKey] = nil
	}
	a.failures[taskKey] = append(a.failures[taskKey], payload)
	a.lastFail[taskKey] = now
	if len(a.failures[taskKey]) < policy.FailureThreshold {
		return notifyAggregateQueued
	}
	return notifyAggregateReady
}

const (
	notifyAggregateQueued = iota
	notifyAggregateReady
	notifyAggregatePassthrough
)

func (a *notifyAggregator) takeFailures(taskKey string) []dto.NotifyDispatchReq {
	a.mu.Lock()
	defer a.mu.Unlock()
	items := a.failures[taskKey]
	delete(a.failures, taskKey)
	delete(a.lastFail, taskKey)
	return items
}

func (a *notifyAggregator) markRecovered(taskKey string) bool {
	a.mu.Lock()
	hadFailures := len(a.failures[taskKey]) > 0
	delete(a.failures, taskKey)
	delete(a.lastFail, taskKey)
	a.mu.Unlock()
	return hadFailures
}

// flushAggregated sends one summary after threshold is reached.
func (u *NotifyService) flushAggregated(taskKey string, channelIDs []string) {
	items := notifyAgg.takeFailures(taskKey)
	if len(items) == 0 {
		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, "任务：%s\n聚合失败次数：%d\n", taskKey, len(items))
	for i, item := range items {
		if i >= 5 {
			fmt.Fprintf(&b, "…其余 %d 条已省略\n", len(items)-5)
			break
		}
		fmt.Fprintf(&b, "- %s\n", strings.ReplaceAll(item.Content, "\n", " "))
	}
	_ = u.sendToChannels("failure", "任务连续失败聚合告警", b.String(), channelIDs)
}
