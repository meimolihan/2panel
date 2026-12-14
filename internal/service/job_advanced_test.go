package service

import (
	"testing"
	"time"

	"github.com/2panel-dev/2panel/internal/model"
)

func TestRetryDelay(t *testing.T) {
	if got := retryDelay(5, model.RetryBackoffFixed, 1); got != 5*time.Second {
		t.Fatalf("fixed delay = %s", got)
	}
	if got := retryDelay(2, model.RetryBackoffExponential, 1); got != 2*time.Second {
		t.Fatalf("exp attempt1 = %s", got)
	}
	if got := retryDelay(2, model.RetryBackoffExponential, 3); got != 8*time.Second {
		t.Fatalf("exp attempt3 = %s", got)
	}
	if got := retryDelay(90, model.RetryBackoffExponential, 5); got != 5*time.Minute {
		t.Fatalf("exp cap = %s", got)
	}
}

func TestDetectDependencyCycle(t *testing.T) {
	graph := map[uint][]uint{1: {2}, 2: {3}, 3: {1}}
	if err := detectDependencyCycle(graph, 1); err == nil {
		t.Fatal("cycle should be rejected")
	}
	ok := map[uint][]uint{1: {2}, 2: {3}}
	if err := detectDependencyCycle(ok, 1); err != nil {
		t.Fatalf("valid chain rejected: %v", err)
	}
}

func TestMissedRunTimesEvery(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	last := now.Add(-2 * time.Hour)
	job := model.Cronjob{
		BaseModel: model.BaseModel{CreatedAt: last.Add(-time.Hour)},
		Spec:      "@every 30m",
	}
	dues := missedRunTimes(job, now, last)
	if len(dues) != 4 {
		t.Fatalf("expected 4 missed runs, got %d: %v", len(dues), dues)
	}
}

func TestNotifyEventsDefaults(t *testing.T) {
	if !notifyEnabled("", "success") || !notifyEnabled("", "failure") {
		t.Fatal("legacy empty events must keep success+failure")
	}
	if notifyEnabled("", "retry") {
		t.Fatal("legacy empty events should not include retry")
	}
	if !notifyEnabled("failure,retry", "retry") || notifyEnabled("failure,retry", "success") {
		t.Fatal("explicit event mask not honoured")
	}
}
