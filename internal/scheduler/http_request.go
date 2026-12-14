package scheduler

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/2panel-dev/2panel/internal/model"
	"github.com/2panel-dev/2panel/internal/secure"
)

const maxHTTPBodyLog = 64 * 1024

func (r *Runner) runCurl(ctx context.Context, job *model.Cronjob, log *LogWriter) error {
	urls := strings.Split(job.URL, ",")
	for _, raw := range urls {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if err := executeHTTP(ctx, job, raw, log); err != nil {
			return err
		}
	}
	return nil
}

func executeHTTP(ctx context.Context, job *model.Cronjob, rawURL string, log *LogWriter) error {
	method := strings.ToUpper(strings.TrimSpace(job.HTTPMethod))
	if method == "" {
		method = http.MethodGet
	}
	var body io.Reader
	if job.HTTPBody != "" {
		body = strings.NewReader(job.HTTPBody)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil {
		return err
	}
	if err := applyHTTPHeaders(req, job.HTTPHeaders); err != nil {
		return err
	}
	if body != nil && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}

	client := &http.Client{
		Timeout: 0, // deadline comes from ctx (task timeout)
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return nil
		},
	}
	if job.HTTPInsecure {
		client.Transport = &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // explicit user opt-in
		}
	}

	log.Logf("handle HTTP %s %s", method, rawURL)
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	payload, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	elapsed := time.Since(start)
	if err != nil {
		return fmt.Errorf("read response failed: %w", err)
	}
	preview := payload
	if len(preview) > maxHTTPBodyLog {
		preview = preview[:maxHTTPBodyLog]
	}
	log.Logf("HTTP status=%d elapsed=%.2fs bytes=%d", resp.StatusCode, elapsed.Seconds(), len(payload))
	if len(preview) > 0 {
		log.Logf("response preview:\n%s", preview)
	}

	if err := assertHTTPStatus(job.HTTPExpectStatus, resp.StatusCode); err != nil {
		return err
	}
	return assertHTTPBody(job.HTTPAssert, resp.StatusCode, payload)
}

func applyHTTPHeaders(req *http.Request, raw string) error {
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(line), "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			return fmt.Errorf("invalid HTTP header line: %s", line)
		}
		req.Header.Set(strings.TrimSpace(key), strings.TrimSpace(value))
	}
	return nil
}

func assertHTTPStatus(spec string, status int) error {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		if status >= 200 && status < 400 {
			return nil
		}
		return fmt.Errorf("unexpected HTTP status %d", status)
	}
	// comma-separated codes or ranges: 200,204,300-399
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.Contains(part, "-") {
			parts := strings.SplitN(part, "-", 2)
			start, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
			end, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
			if err1 == nil && err2 == nil && status >= start && status <= end {
				return nil
			}
			continue
		}
		code, err := strconv.Atoi(part)
		if err == nil && status == code {
			return nil
		}
	}
	return fmt.Errorf("unexpected HTTP status %d (expected %s)", status, spec)
}

func assertHTTPBody(spec string, status int, body []byte) error {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return nil
	}
	if value, ok := strings.CutPrefix(spec, "status:"); ok {
		return assertHTTPStatus(strings.TrimSpace(value), status)
	}
	if value, ok := strings.CutPrefix(spec, "regex:"); ok {
		re, err := regexp.Compile(strings.TrimSpace(value))
		if err != nil {
			return fmt.Errorf("invalid HTTP assert regex: %w", err)
		}
		if !re.Match(body) {
			return fmt.Errorf("HTTP body does not match regex %q", value)
		}
		return nil
	}
	if value, ok := strings.CutPrefix(spec, "json:"); ok {
		return assertJSONExpr(strings.TrimSpace(value), body)
	}
	needle := strings.TrimPrefix(spec, "contains:")
	if !strings.Contains(string(body), needle) {
		return fmt.Errorf("HTTP body does not contain %q", needle)
	}
	return nil
}

// assertJSONExpr supports "path=value" and "path" (existence), where path uses
// dot notation such as data.ok or items.0.id.
func assertJSONExpr(expr string, body []byte) error {
	path, expected, hasExpected := strings.Cut(expr, "=")
	var root any
	if err := json.Unmarshal(body, &root); err != nil {
		return fmt.Errorf("HTTP body is not valid JSON: %w", err)
	}
	value, ok := lookupJSONPath(root, strings.TrimSpace(path))
	if !ok {
		return fmt.Errorf("JSON path %q not found", path)
	}
	if !hasExpected {
		return nil
	}
	actual := fmt.Sprint(value)
	if actual != strings.TrimSpace(expected) {
		return fmt.Errorf("JSON path %q = %s, expected %s", path, actual, expected)
	}
	return nil
}

func lookupJSONPath(root any, path string) (any, bool) {
	if path == "" || path == "$" {
		return root, true
	}
	path = strings.TrimPrefix(path, "$.")
	current := root
	for _, part := range strings.Split(path, ".") {
		switch node := current.(type) {
		case map[string]any:
			next, ok := node[part]
			if !ok {
				return nil, false
			}
			current = next
		case []any:
			idx, err := strconv.Atoi(part)
			if err != nil || idx < 0 || idx >= len(node) {
				return nil, false
			}
			current = node[idx]
		default:
			return nil, false
		}
	}
	return current, true
}

func decodeRuntimeParams(raw string) map[string]string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var stored map[string]string
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		return nil
	}
	return secure.DecryptMap(stored)
}
