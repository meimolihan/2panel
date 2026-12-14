package scheduler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/2panel-dev/2panel/internal/model"
)

func TestHTTPStatusAssertion(t *testing.T) {
	if err := assertHTTPStatus("200-299", 204); err != nil {
		t.Fatal(err)
	}
	if err := assertHTTPStatus("200,204", 201); err == nil {
		t.Fatal("201 should fail")
	}
	if err := assertHTTPStatus("", 500); err == nil {
		t.Fatal("default should reject 500")
	}
}

func TestHTTPBodyAssertion(t *testing.T) {
	body := []byte(`{"data":{"ok":true,"id":42}}`)
	if err := assertHTTPBody(`json:data.ok=true`, 200, body); err != nil {
		t.Fatal(err)
	}
	if err := assertHTTPBody(`json:data.id=7`, 200, body); err == nil {
		t.Fatal("wrong json value should fail")
	}
	if err := assertHTTPBody(`contains:ok`, 200, body); err != nil {
		t.Fatal(err)
	}
	if err := assertHTTPBody(`regex:"ok"\s*:\s*true`, 200, body); err != nil {
		t.Fatal(err)
	}
}

func TestExecuteHTTP(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		if r.Header.Get("X-Test") != "yes" {
			t.Error("missing header")
		}
		_, _ = w.Write([]byte(`{"status":"ready"}`))
	}))
	defer server.Close()

	log := newTestLog(t)
	job := &model.Cronjob{
		URL:              server.URL,
		Type:             model.TypeCurl,
		HTTPMethod:       "POST",
		HTTPHeaders:      "X-Test: yes",
		HTTPBody:         `{"hello":"world"}`,
		HTTPExpectStatus: "200",
		HTTPAssert:       `json:status=ready`,
	}
	if err := executeHTTP(context.Background(), job, server.URL, log); err != nil {
		t.Fatalf("executeHTTP: %v", err)
	}
}

func TestMatchPathPatterns(t *testing.T) {
	if !matchPathPatterns([]string{"**/*.log"}, "/var/log/app/debug.log") {
		t.Fatal("double-star include should match")
	}
	if matchPathPatterns([]string{"*.tmp"}, "/tmp/file.log") {
		t.Fatal("basename pattern should not match other file")
	}
	if !matchPathPatterns([]string{"*.tmp"}, "file.tmp") {
		t.Fatal("basename pattern should match")
	}
}

func newTestLog(t *testing.T) *LogWriter {
	t.Helper()
	writer, err := NewLogWriter(t.TempDir() + "/test.log")
	if err != nil {
		t.Fatalf("log writer: %v", err)
	}
	t.Cleanup(func() { _ = writer.Close() })
	return writer
}

func TestStringCuts(t *testing.T) {
	if got, ok := strings.CutPrefix("contains:x", "contains:"); !ok || got != "x" {
		t.Fatal("cut prefix")
	}
}
