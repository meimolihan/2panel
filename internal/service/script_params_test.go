package service

import (
	"testing"

	"github.com/2panel-dev/2panel/internal/dto"
	"github.com/2panel-dev/2panel/internal/secure"
)

func TestResolveParamValues(t *testing.T) {
	defs := parseDefs(t, `[{"key":"target","type":"text","required":true},{"key":"token","type":"password","required":true},{"key":"mode","type":"select","options":["fast","safe"]}]`)
	values, redacted, err := resolveParamValues(defs, map[string]string{
		"target": "box",
		"token":  "secret",
		"mode":   "safe",
	})
	if err != nil {
		t.Fatal(err)
	}
	if values["token"] != "secret" {
		t.Fatal("password value not resolved")
	}
	if redacted["token"] == "secret" {
		t.Fatal("password leaked into snapshot")
	}

	if _, _, err := resolveParamValues(defs, map[string]string{"target": "x", "token": "y", "mode": "invalid"}); err == nil {
		t.Fatal("invalid select should fail")
	}
	if _, _, err := resolveParamValues(defs, map[string]string{"target": "x"}); err == nil {
		t.Fatal("missing required password should fail")
	}
}

func TestParamValueEncryptionRoundTrip(t *testing.T) {
	if err := secure.Init(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	raw := encodeParamValues(map[string]string{"token": "abc", "name": "d"})
	if raw == "" {
		t.Fatal("encode failed")
	}
	got := decodeParamValues(raw)
	if got["token"] != "abc" || got["name"] != "d" {
		t.Fatalf("decode = %#v", got)
	}
}

func TestDiffLines(t *testing.T) {
	lines := diffLines("a\nb\nc", "a\nx\nc")
	kinds := map[string]int{}
	for _, line := range lines {
		kinds[line.Kind]++
	}
	if kinds["del"] != 1 || kinds["add"] != 1 || kinds["keep"] != 2 {
		t.Fatalf("unexpected diff: %#v", lines)
	}
}

func parseDefs(t *testing.T, raw string) []dto.ScriptParamDef {
	t.Helper()
	defs, err := parseParamDefs(raw)
	if err != nil {
		t.Fatal(err)
	}
	return defs
}
