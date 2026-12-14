package service

import (
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/2panel-dev/2panel/internal/database"
	"github.com/2panel-dev/2panel/internal/model"
	"github.com/2panel-dev/2panel/internal/repo"
	"github.com/2panel-dev/2panel/internal/scheduler"
	"github.com/2panel-dev/2panel/internal/secure"
)

func TestRetryChainCreatesIndependentAttempts(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is required for this integration test")
	}
	dataDir := t.TempDir()
	if err := database.Init(filepath.Join(dataDir, "2panel.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	scheduler.Init(dataDir)
	if err := secure.Init(dataDir); err != nil {
		t.Fatal(err)
	}

	job := model.Cronjob{
		Name:           "retry-chain-test",
		Type:           model.TypeShell,
		Spec:           "@every 1h",
		Executor:       "bash",
		Script:         "echo attempt; exit 1",
		RetryTimes:     1,
		RetryInterval:  1,
		RetryBackoff:   model.RetryBackoffFixed,
		Status:         model.StatusEnable,
		RetainCopies:   10,
		NotifyEvents:   "",
	}
	if err := cronjobRepo.Create(&job); err != nil {
		t.Fatal(err)
	}

	svc := &CronjobService{}
	svc.Dispatch(&job, model.TriggerManual, "", 0)

	deadline := time.Now().Add(8 * time.Second)
	var records []model.JobRecord
	for time.Now().Before(deadline) {
		records, _ = cronjobRepo.ListRecords(repo.WithByCronjobID(job.ID))
		done := 0
		for _, rec := range records {
			if rec.Status == model.StatusSuccess || rec.Status == model.StatusFailed {
				done++
			}
		}
		if done >= 2 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(records) != 2 {
		t.Fatalf("expected 2 attempt records, got %d: %+v", len(records), records)
	}
	if records[0].Attempt == records[1].Attempt {
		t.Fatalf("attempts should differ: %+v", records)
	}
	if records[0].RootTaskID == "" || records[0].RootTaskID != records[1].RootTaskID {
		t.Fatalf("retry records must share root task id: %+v", records)
	}
	for _, rec := range records {
		if rec.Status != model.StatusFailed {
			t.Fatalf("attempt should fail: %+v", rec)
		}
	}
}
