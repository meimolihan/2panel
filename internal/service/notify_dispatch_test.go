package service

import (
	"testing"
	"time"

	"github.com/2panel-dev/2panel/internal/dto"
)

func TestInSilenceWindow(t *testing.T) {
	now := time.Date(2026, 12, 14, 23, 30, 0, 0, time.UTC)
	policy := dto.NotifyPolicyConfig{
		SilenceEnabled: true,
		SilenceStart:   "22:00",
		SilenceEnd:     "07:00",
	}
	if !inSilenceWindow(policy, now) {
		t.Fatal("23:30 should be inside overnight silence")
	}
	if inSilenceWindow(policy, time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)) {
		t.Fatal("noon should be outside silence")
	}
	policy.SilenceEnabled = false
	if inSilenceWindow(policy, now) {
		t.Fatal("disabled silence must not match")
	}
}

func TestNotifyAggregatorThreshold(t *testing.T) {
	notifyAgg.mu.Lock()
	notifyAgg.failures = map[string][]dto.NotifyDispatchReq{}
	notifyAgg.lastFail = map[string]time.Time{}
	notifyAgg.mu.Unlock()

	policy := dto.NotifyPolicyConfig{FailureThreshold: 3, AggregateWindow: 60}
	key := "cron:1:test"
	if notifyAgg.recordFailure(key, dto.NotifyDispatchReq{Content: "1"}, policy) != notifyAggregateQueued {
		t.Fatal("first failure should queue")
	}
	if notifyAgg.recordFailure(key, dto.NotifyDispatchReq{Content: "2"}, policy) != notifyAggregateQueued {
		t.Fatal("second failure should queue")
	}
	if notifyAgg.recordFailure(key, dto.NotifyDispatchReq{Content: "3"}, policy) != notifyAggregateReady {
		t.Fatal("third failure should be ready")
	}
	if !notifyAgg.markRecovered(key) {
		t.Fatal("pending failures should report recovery")
	}
}
