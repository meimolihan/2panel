package upgrade

import (
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// apiReleaseJSON 是一个最小可用的 releases/latest 响应体。
const apiReleaseJSON = `{"tag_name":"v9.9.9","body":"changelog","published_at":"2026-01-01T00:00:00Z","draft":false,"prerelease":false}`

// atomFeed 是一个最小可用的 releases.atom 响应体。
const atomFeed = `<?xml version="1.0" encoding="UTF-8"?><feed xmlns="http://www.w3.org/2005/Atom"><entry><title>v8.8.8</title><link href="https://github.com/meimolihan/2Panel/releases/tag/v8.8.8"/><content type="html">&lt;p&gt;notes&lt;/p&gt;</content></entry></feed>`

func newResponder(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
}

// 首个镜像返回 HTML 错误页（200 但非 JSON），应自动切到下一个源取到合法数据。
func TestFetchLatestReleaseAPIFromSkipsBadMirror(t *testing.T) {
	bad := newResponder(t, http.StatusOK, "<html>502 Bad Gateway</html>")
	defer bad.Close()
	good := newResponder(t, http.StatusOK, apiReleaseJSON)
	defer good.Close()

	got, err := fetchLatestReleaseAPIFrom([]string{bad.URL, good.URL})
	if err != nil {
		t.Fatalf("应从第二个源拿到结果：%v", err)
	}
	if got.Tag != "v9.9.9" || got.Body != "changelog" || got.PublishedAt != "2026-01-01T00:00:00Z" {
		t.Errorf("解析结果不符：%+v", got)
	}
}

// 镜像被限流（403）后，原地址兜底应仍能取到结果。
func TestFetchLatestReleaseAPIFromFallsBackToOrigin(t *testing.T) {
	rateLimited := newResponder(t, http.StatusForbidden, "rate limited")
	defer rateLimited.Close()
	origin := newResponder(t, http.StatusOK, apiReleaseJSON)
	defer origin.Close()

	got, err := fetchLatestReleaseAPIFrom([]string{rateLimited.URL, origin.URL})
	if err != nil {
		t.Fatalf("应回退原地址取到结果：%v", err)
	}
	if got.Tag != "v9.9.9" {
		t.Errorf("Tag = %q, want v9.9.9", got.Tag)
	}
}

// 草稿/预发布应视为「无可用更新」，不继续后面的源。
func TestFetchLatestReleaseAPISkipsDraft(t *testing.T) {
	draft := newResponder(t, http.StatusOK, `{"tag_name":"v9.9.9","draft":true,"prerelease":false}`)
	defer draft.Close()
	stable := newResponder(t, http.StatusOK, apiReleaseJSON)
	defer stable.Close()

	got, err := fetchLatestReleaseAPIFrom([]string{draft.URL, stable.URL})
	if err != nil {
		t.Fatalf("草稿响应不应报错：%v", err)
	}
	if got.Tag != "" {
		t.Errorf("草稿应返回空 release，实际 %+v", got)
	}
}

// 全部镜像失败时，仅「原地址」（最后一个候选）的 404 才确认没有 release。
func TestFetchLatestReleaseAPIOriginNotFound(t *testing.T) {
	bad := newResponder(t, http.StatusInternalServerError, "boom")
	defer bad.Close()
	notFound := newResponder(t, http.StatusNotFound, "not found")
	defer notFound.Close()

	got, err := fetchLatestReleaseAPIFrom([]string{bad.URL, notFound.URL})
	if err != nil {
		t.Fatalf("原地址 404 应返回空 release：%v", err)
	}
	if got.Tag != "" {
		t.Errorf("应返回空 release，实际 %+v", got)
	}
}

// 镜像返回非 200，Atom 兜底应能解析订阅源。
func TestFetchLatestReleaseAtomFromSkipsBadMirror(t *testing.T) {
	bad := newResponder(t, http.StatusOK, "<html>error</html>")
	defer bad.Close()
	good := newResponder(t, http.StatusOK, atomFeed)
	defer good.Close()

	got, err := fetchLatestReleaseAtomFrom([]string{bad.URL, good.URL})
	if err != nil {
		t.Fatalf("应从第二个源解析 Atom：%v", err)
	}
	if got.Tag != "v8.8.8" || !strings.Contains(got.Body, "notes") {
		t.Errorf("Atom 解析结果不符：%+v", got)
	}
}

// tagFromLocation 应同时支持绝对 URL 与镜像拼出的相对路径。
func TestTagFromLocation(t *testing.T) {
	cases := map[string]string{
		"https://github.com/o/r/releases/tag/v1.2.3":            "v1.2.3",
		"/https://github.com/o/r/releases/tag/v1.4.0":           "v1.4.0",
		"https://mirror/https://github.com/o/r/releases/tag/v2.0.0?x=1": "v2.0.0",
		"https://github.com/o/r/tree/main":                       "",
	}
	for loc, want := range cases {
		if got := tagFromLocation(loc); got != want {
			t.Errorf("tagFromLocation(%q) = %q, want %q", loc, got, want)
		}
	}
}

// 重定向路径应跳过非重定向响应，从镜像返回的 302 Location 提取版本号。
func TestFetchReleaseRedirectFromSkipsBadSource(t *testing.T) {
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK) // 非重定向
		_, _ = w.Write([]byte("ok"))
	}))
	defer bad.Close()
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "/https://github.com/o/r/releases/tag/v7.7.7")
		w.WriteHeader(http.StatusFound)
	}))
	defer mirror.Close()

	got, err := fetchLatestReleaseRedirectFrom([]string{bad.URL, mirror.URL})
	if err != nil {
		t.Fatalf("应从重定向源提取版本号：%v", err)
	}
	if got.Tag != "v7.7.7" {
		t.Errorf("Tag = %q, want v7.7.7", got.Tag)
	}
}

func TestCandidateURLs(t *testing.T) {
	raw := "https://github.com/owner/repo/releases/latest/download/2panel_linux_amd64"
	got := candidateURLs(raw)

	if len(got) != len(githubMirrors)+1 {
		t.Fatalf("候选数 = %d，期望 %d", len(got), len(githubMirrors)+1)
	}
	for i, prefix := range githubMirrors {
		if !strings.HasPrefix(got[i], prefix) || !strings.HasSuffix(got[i], raw) {
			t.Errorf("候选[%d] = %q，应为镜像 %q + 原 URL", i, got[i], prefix)
		}
	}
	if got[len(got)-1] != raw {
		t.Errorf("最后一项应回退原地址，实际 %q", got[len(got)-1])
	}
}

func TestCheckMagic(t *testing.T) {
	dir := t.TempDir()

	elf := filepath.Join(dir, "elf.bin")
	if err := os.WriteFile(elf, []byte{0x7f, 0x45, 0x4c, 0x46, 0x02, 0x01}, 0644); err != nil {
		t.Fatal(err)
	}
	if err := checkMagic(elf, 0x7f, 0x45, 0x4c, 0x46); err != nil {
		t.Errorf("合法 ELF 应通过魔数校验：%v", err)
	}

	html := filepath.Join(dir, "error.html")
	if err := os.WriteFile(html, []byte("<html>404 Not Found</html>"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := checkMagic(html, 0x7f, 0x45, 0x4c, 0x46); err == nil {
		t.Error("HTML 错误页应被魔数校验拒绝")
	}

	short := filepath.Join(dir, "short.bin")
	if err := os.WriteFile(short, []byte{0x7f, 0x45}, 0644); err != nil {
		t.Fatal(err)
	}
	if err := checkMagic(short, 0x7f, 0x45, 0x4c, 0x46); err == nil {
		t.Error("截断文件应被魔数校验拒绝")
	}
}

func TestShortHash(t *testing.T) {
	sum := hex.EncodeToString(make([]byte, 32))
	if got := shortHash(sum); len(got) != 12 {
		t.Errorf("shortHash 应截为 12 位，实际 %d 位：%q", len(got), got)
	}
	if got := shortHash("abc"); got != "abc" {
		t.Errorf("短字符串应原样返回，实际 %q", got)
	}
}
