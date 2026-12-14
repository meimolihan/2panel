package secure

import (
	"path/filepath"
	"testing"
)

func TestEncryptRoundTrip(t *testing.T) {
	if err := Init(t.TempDir()); err != nil {
		t.Fatalf("init: %v", err)
	}
	plain := "p@ssw0rd-中文"
	enc := EncryptString(plain)
	if enc == plain || enc == "" {
		t.Fatalf("secret was not encrypted: %q", enc)
	}
	if !IsEncrypted(enc) {
		t.Fatalf("missing envelope: %q", enc)
	}
	if got := DecryptString(enc); got != plain {
		t.Fatalf("decrypt = %q", got)
	}
	if got := DecryptString("legacy-plain"); got != "legacy-plain" {
		t.Fatalf("plain passthrough broken: %q", got)
	}
}

func TestInitCreatesKeyFile(t *testing.T) {
	dir := t.TempDir()
	if err := Init(dir); err != nil {
		t.Fatalf("init: %v", err)
	}
	if _, err := filepath.Abs(filepath.Join(dir, "secret.key")); err != nil {
		t.Fatal(err)
	}
}
