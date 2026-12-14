// Package upgrade implements OTA (over-the-air) self-upgrade for the 2Panel
// single-binary distribution: it checks GitHub Releases for a newer version,
// downloads the asset for the current platform, verifies its SHA-256 and
// minisign signature, atomically swaps the running binary and restarts the
// service.
package upgrade

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	minisign "github.com/jedisct1/go-minisign"
	"golang.org/x/mod/semver"

	"github.com/2panel-dev/2panel/internal/dto"
)

// ---------------------------------------------------------------------------
// 发布源配置：与 install.sh 顶部的 GITHUB_OWNER / GITHUB_REPO 保持一致。
// ---------------------------------------------------------------------------
const (
	GitHubOwner = "meimolihan"
	GitHubRepo  = "2Panel"

	// AssetName is the release asset name pattern, e.g. 2panel_linux_amd64.
	AssetName = "2panel_linux_%s"
)

// githubMirrors 与 scripts/install.sh 保持一致的 GitHub 下载加速镜像。
// 末尾带斜杠，直接拼接完整 GitHub release URL；按顺序优先，全部失败回退原地址。
// 改动此处时请同步 scripts/install.sh 的 GITHUB_MIRRORS，保持两条升级路径一致。
var githubMirrors = []string{
	"https://ghfast.top/",
	"https://ghproxy.net/",
	"https://gh.xxooo.cf/",
	"https://v6.gh-proxy.org/",
	"https://githubproxy.cc/",
}

// candidateURLs 把一个 GitHub release URL 展开为「镜像优先 + 原地址兜底」的候选列表。
func candidateURLs(githubURL string) []string {
	urls := make([]string, 0, len(githubMirrors)+1)
	for _, prefix := range githubMirrors {
		urls = append(urls, prefix+githubURL)
	}
	return append(urls, githubURL)
}

// MinisignPublicKey 是发布资产签名所用的公钥（方案 D，防供应链篡改）。
// 将 `minisign -G` 生成的公钥文件（minisign.pub，含 untrusted comment 行的
// 完整两行内容）粘贴到此处即可启用签名校验，留空则仅做 SHA-256 完整性校验。
const MinisignPublicKey = ""

var (
	currentVersion = "v0.0.0"
	currentBuild   = "dev"
)

// SetVersion injects the ldflags-provided version/build at startup.
func SetVersion(version, build string) {
	currentVersion = version
	currentBuild = build
}

// CurrentVersion returns the running version (e.g. v1.2.3).
func CurrentVersion() string { return currentVersion }

// CurrentBuild returns the build id, or "dev" for local builds.
func CurrentBuild() string { return currentBuild }

// Enabled reports whether OTA upgrades are possible for this build. Dev builds
// and versions without a "v" release prefix must be updated manually.
func Enabled() bool {
	return currentBuild != "dev" && strings.HasPrefix(currentVersion, "v") && semver.IsValid(currentVersion)
}

// ---------------------------------------------------------------------------
// 更新检查：GitHub API releases/latest + 语义化版本比较（结果缓存 10 分钟）。
// ---------------------------------------------------------------------------

type release struct {
	Tag         string
	Body        string
	PublishedAt string
}

var (
	checkMu    sync.Mutex
	checkCache *dto.UpdateInfo
	checkTime  time.Time
)

const checkCacheTTL = 10 * time.Minute

// Check returns whether a newer release exists. It is safe for concurrent use.
func Check() (*dto.UpdateInfo, error) {
	checkMu.Lock()
	defer checkMu.Unlock()

	if checkCache != nil && time.Since(checkTime) < checkCacheTTL {
		return checkCache, nil
	}

	info := &dto.UpdateInfo{Current: currentVersion, Updatable: Enabled()}
	// 始终查询最新发布：开发构建（build=dev）也能看到更新提示，
	// 只是不能在线升级（Updatable=false 时前端会提示手动重新部署）。
	latest, err := fetchLatestRelease()
	if err != nil {
		return nil, err
	}
	info.Latest = latest.Tag
	info.PublishedAt = latest.PublishedAt
	info.Changelog = latest.Body
	if semver.IsValid(latest.Tag) && semver.Compare(latest.Tag, currentVersion) > 0 {
		info.HasUpdate = true
	}

	checkCache, checkTime = info, time.Now()
	return info, nil
}

func fetchLatestRelease() (*release, error) {
	// 三条检查路径都走「镜像优先 + 原地址兜底」，避免国内直连 GitHub 超时
	// 导致检查不到更新：
	//   1) GitHub API（可识别草稿/预发布，changelog 最完整）；
	//   2) releases.atom 订阅源（不受 API 限流影响）；
	//   3) releases/latest 重定向（下载型镜像普遍支持，从 Location 提取 tag）。
	// 每条路径内部各自轮询所有镜像 + 原地址，全失败才降级到下一条路径。
	r, apiErr := fetchLatestReleaseAPI()
	if apiErr == nil {
		return r, nil
	}
	ra, atomErr := fetchLatestReleaseAtom()
	if atomErr == nil {
		return ra, nil
	}
	rr, redirErr := fetchLatestReleaseRedirect()
	if redirErr == nil {
		return rr, nil
	}
	return nil, fmt.Errorf("全部更新源均失败（API: %v；Atom: %v；重定向: %v）", apiErr, atomErr, redirErr)
}

// checkAttemptTimeout 是检查更新时单个源的超时。检查更新应快速返回，不能
// 像二进制下载那样给每个源 15 秒——6 个候选串行最坏要 90 秒，用户无法接受。
const checkAttemptTimeout = 8 * time.Second

func fetchLatestReleaseAPI() (*release, error) {
	url := fmt.Sprintf("https://api.github.com/repos/%s/%s/releases/latest", GitHubOwner, GitHubRepo)
	return fetchLatestReleaseAPIFrom(candidateURLs(url))
}

// fetchLatestReleaseAPIFrom 依次尝试候选地址（镜像优先、原地址兜底），解析
// 第一个返回合法 release JSON 的响应。镜像的错误页/限流/网络错误都会跳到
// 下一个源；只有原地址（最后一个候选）的 404 才确认「尚未发布 release」。
func fetchLatestReleaseAPIFrom(candidates []string) (*release, error) {
	var lastErr error
	for i, u := range candidates {
		resp, err := get(u, checkAttemptTimeout)
		if err != nil {
			lastErr = err
			continue
		}
		code := resp.StatusCode
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		switch {
		case code == http.StatusNotFound:
			// 镜像可能误报 404，不作数；仅原地址的 404 才确认没有 release。
			if i == len(candidates)-1 {
				return &release{}, nil
			}
			lastErr = fmt.Errorf("GitHub API 返回 %d", code)
		case code != http.StatusOK:
			lastErr = fmt.Errorf("GitHub API 返回 %d", code)
		case readErr != nil:
			lastErr = readErr
		default:
			var raw struct {
				TagName     string `json:"tag_name"`
				Body        string `json:"body"`
				PublishedAt string `json:"published_at"`
				Draft       bool   `json:"draft"`
				Prerelease  bool   `json:"prerelease"`
			}
			if err := json.Unmarshal(body, &raw); err != nil {
				// ghproxy 类镜像偶尔返回 HTML 错误页，JSON 解析失败即换下一个源。
				lastErr = err
				continue
			}
			// 跳过草稿与预发布
			if raw.Draft || raw.Prerelease {
				return &release{}, nil
			}
			// 合法 JSON 但没有 tag（如镜像返回的 "{}"）视为无效源，继续轮询。
			if strings.TrimSpace(raw.TagName) == "" {
				lastErr = fmt.Errorf("GitHub API 响应缺少 tag_name（%s）", u)
				continue
			}
			return &release{Tag: raw.TagName, Body: raw.Body, PublishedAt: raw.PublishedAt}, nil
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("无可用更新源")
	}
	return nil, lastErr
}

func fetchLatestReleaseAtom() (*release, error) {
	url := fmt.Sprintf("https://github.com/%s/%s/releases.atom", GitHubOwner, GitHubRepo)
	return fetchLatestReleaseAtomFrom(candidateURLs(url))
}

// fetchLatestReleaseAtomFrom 与 API 路径一样走「镜像优先 + 原地址兜底」。
// 解析第一个返回合法 Atom 订阅的响应；错误页/限流/网络错误跳到下一个源。
func fetchLatestReleaseAtomFrom(candidates []string) (*release, error) {
	var lastErr error
	for _, u := range candidates {
		resp, err := get(u, checkAttemptTimeout)
		if err != nil {
			lastErr = err
			continue
		}
		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("GitHub Atom 返回 %d", resp.StatusCode)
			resp.Body.Close()
			continue
		}
		var feed struct {
			Entries []struct {
				Title     string `xml:"title"`
				Published string `xml:"published"`
				Content   string `xml:"content"`
				Link      struct {
					Href string `xml:"href,attr"`
				} `xml:"link"`
			} `xml:"entry"`
		}
		if err := xml.NewDecoder(resp.Body).Decode(&feed); err != nil {
			resp.Body.Close()
			lastErr = err
			continue
		}
		resp.Body.Close()
		if len(feed.Entries) == 0 {
			// HTML 错误页也可能被 xml 解析器当成空 feed；视为该源无效，
			// 继续轮询下一个镜像，而不是误判为「暂无 release」提前返回。
			lastErr = fmt.Errorf("Atom 订阅为空（%s）", u)
			continue
		}
		e := feed.Entries[0]
		tag := strings.TrimSpace(e.Title)
		if href := e.Link.Href; href != "" {
			// https://github.com/owner/repo/releases/tag/v1.2.3
			if i := strings.Index(href, "/releases/tag/"); i >= 0 {
				tag = strings.TrimSpace(href[i+len("/releases/tag/"):])
			}
		}
		return &release{Tag: tag, Body: stripHTML(e.Content), PublishedAt: e.Published}, nil
	}
	// 所有源都失败（网络错误/限流/错误页）才到这里：如实报错，让前端提示
	// 检查失败，而不是误报「已是最新版本」。
	if lastErr == nil {
		lastErr = fmt.Errorf("无可用 Atom 源")
	}
	return nil, lastErr
}

// fetchLatestReleaseRedirect 利用 releases/latest 的 302 重定向提取最新
// tag。下载型加速镜像（ghfast.top/ghproxy.net 等）通常不代理 api.github.com
// 与 releases.atom，却支持代理 releases/latest，因此这条路径能覆盖前两条
// 路径无法访问的镜像。Location 可能是绝对 URL 或镜像拼出的相对路径，统一
// 截取最后一个 "/tag/<version>" 片段。
func fetchLatestReleaseRedirect() (*release, error) {
	githubURL := fmt.Sprintf("https://github.com/%s/%s/releases/latest", GitHubOwner, GitHubRepo)
	return fetchLatestReleaseRedirectFrom(candidateURLs(githubURL))
}

func fetchLatestReleaseRedirectFrom(candidates []string) (*release, error) {
	var lastErr error
	for _, u := range candidates {
		req, err := http.NewRequest("GET", u, nil)
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("User-Agent", "2Panel-upgrade")
		// 不跟随重定向：我们要的就是 Location 里的版本号。
		client := &http.Client{
			Timeout: checkAttemptTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		loc := resp.Header.Get("Location")
		resp.Body.Close()
		switch resp.StatusCode {
		case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
			// 有效重定向
		default:
			lastErr = fmt.Errorf("releases/latest 返回 %d（%s）", resp.StatusCode, u)
			continue
		}
		if tag := tagFromLocation(loc); tag != "" {
			return &release{Tag: tag}, nil
		}
		lastErr = fmt.Errorf("releases/latest 重定向缺少版本号（%s → %q）", u, loc)
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("无可用重定向源")
	}
	return nil, lastErr
}

// tagFromLocation 从重定向地址中截取 /releases/tag/<version> 的 version。
func tagFromLocation(loc string) string {
	if i := strings.Index(loc, "/releases/tag/"); i >= 0 {
		tag := strings.TrimSpace(loc[i+len("/releases/tag/"):])
		// 去掉可能的查询串和后续路径
		if q := strings.IndexAny(tag, "?#/"); q >= 0 {
			tag = tag[:q]
		}
		return tag
	}
	return ""
}

func stripHTML(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		switch {
		case r == '<':
			in = true
		case r == '>':
			in = false
		case !in:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ---------------------------------------------------------------------------
// 升级执行：下载 → SHA-256 校验 → minisign 验签 → 备份 → 原子替换 → 重启。
// ---------------------------------------------------------------------------

type upgradeState struct {
	mu       sync.Mutex
	running  bool
	status   string // idle|downloading|verifying|swapping|restarting|done|error
	newVer   string
	logLines []string
}

var st upgradeState

// Status returns a snapshot for the frontend progress panel.
func Status() dto.UpgradeStatus {
	st.mu.Lock()
	defer st.mu.Unlock()
	return dto.UpgradeStatus{
		Running:    st.running,
		State:      st.status,
		NewVersion: st.newVer,
		Log:        append([]string(nil), st.logLines...),
	}
}

func setStatus(s string) {
	st.mu.Lock()
	st.status = s
	st.mu.Unlock()
}

func logf(format string, args ...interface{}) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.logLines = append(st.logLines, time.Now().Format("15:04:05")+" "+fmt.Sprintf(format, args...))
	if len(st.logLines) > 200 {
		st.logLines = st.logLines[len(st.logLines)-200:]
	}
}

// Perform starts the upgrade in a background goroutine and returns immediately
// so the HTTP request does not block for the whole download. Progress is
// reported through Status(). An error is returned only when an upgrade is
// already running or the build does not support OTA.
func Perform() error {
	st.mu.Lock()
	if st.running {
		st.mu.Unlock()
		return fmt.Errorf("升级已在执行中，请稍候")
	}
	if !Enabled() {
		st.mu.Unlock()
		return fmt.Errorf("当前为开发构建（build=dev），不支持在线升级，请手动重新部署")
	}
	st.running = true
	st.status = "downloading"
	st.newVer = ""
	st.logLines = nil
	st.mu.Unlock()

	go func() {
		defer func() {
			if r := recover(); r != nil {
				st.mu.Lock()
				st.running = false
				st.status = "error"
				st.mu.Unlock()
				logf("升级异常终止：%v", r)
			}
		}()
		if err := doUpgrade(); err != nil {
			st.mu.Lock()
			st.running = false
			st.status = "error"
			st.mu.Unlock()
			logf("升级失败：%v", err)
			return
		}
		st.mu.Lock()
		st.status = "restarting"
		st.mu.Unlock()
		logf("升级成功，正在重启服务…")
		restartService()
	}()
	return nil
}

// Restart 手动重启服务（systemd 或 nohup 后台模式）。
// 与升级互斥：升级进行中拒绝重启，手动重启挂起时也拒绝升级。
func Restart() error {
	st.mu.Lock()
	if st.running {
		st.mu.Unlock()
		return fmt.Errorf("升级正在进行中，无法重启，请稍候")
	}
	if st.status == "restarting" {
		st.mu.Unlock()
		return fmt.Errorf("服务正在重启中，请稍候")
	}
	st.status = "restarting"
	st.mu.Unlock()

	go func() {
		defer func() {
			if r := recover(); r != nil {
				logf("重启异常终止：%v", r)
			}
		}()
		logf("收到手动重启请求")
		restartService()
	}()
	return nil
}

func doUpgrade() error {
	info, err := Check()
	if err != nil {
		return err
	}
	if !info.HasUpdate {
		return fmt.Errorf("当前已是最新版本 %s", currentVersion)
	}
	st.mu.Lock()
	st.newVer = info.Latest
	st.mu.Unlock()

	cfg, err := loadConfig()
	if err != nil {
		return err
	}

	base := fmt.Sprintf("https://github.com/%s/%s/releases/latest/download/%s",
		GitHubOwner, GitHubRepo, fmt.Sprintf(AssetName, runtime.GOARCH))
	urls := candidateURLs(base)

	logf("开始升级到 %s", info.Latest)

	// 1. 先取期望 SHA-256（校验文件也走镜像轮询，避免原地址不可达时误判）
	setStatus("verifying")
	expected, err := fetchExpectedSHA256(base + ".sha256")
	if err != nil {
		return fmt.Errorf("获取 SHA-256 校验文件失败：%v", err)
	}
	logf("SHA-256 期望值 %s…", shortHash(expected))

	// 2. 逐镜像下载：每个候选都做魔数甄别 + SHA-256 校验，通过才接受，
	//    全部失败后原地址是候选列表最后一项，天然实现「回退原地址」。
	setStatus("downloading")
	tmp, err := os.CreateTemp(filepath.Dir(cfg.BinPath), ".2panel-update-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())

	downloaded, lastErr := false, error(nil)
	for _, u := range urls {
		logf("下载 %s", u)
		if err := downloadToFile(u, tmp); err != nil {
			lastErr = err
			logf("下载失败：%v，换源重试", err)
			continue
		}
		// 魔数甄别镜像返回的 HTML 错误页 / 截断文件（ELF: 7f 45 4c 46）
		if err := checkMagic(tmp.Name(), 0x7f, 0x45, 0x4c, 0x46); err != nil {
			lastErr = err
			logf("下载内容非预期：%v，换源重试", err)
			continue
		}
		sum, err := fileSHA256(tmp.Name())
		if err != nil {
			lastErr = err
			logf("读取校验值失败：%v，换源重试", err)
			continue
		}
		if !strings.EqualFold(sum, expected) {
			lastErr = fmt.Errorf("SHA-256 不符（预期 %s，实际 %s）", shortHash(expected), shortHash(sum))
			logf("SHA-256 校验失败，换源重试")
			continue
		}
		logf("SHA-256 校验通过")
		downloaded = true
		break
	}
	if !downloaded {
		return fmt.Errorf("所有镜像下载均失败：%v", lastErr)
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	// 3. minisign 签名校验（方案 D，可选）
	if MinisignPublicKey != "" {
		if err := verifyMinisign(tmp.Name(), base+".minisig"); err != nil {
			return err
		}
		logf("minisign 签名校验通过")
	} else {
		logf("未配置 minisign 公钥，跳过签名校验")
	}

	// 3. 备份当前二进制，然后原子替换
	setStatus("swapping")
	logf("备份当前二进制到 %s.bak", cfg.BinPath)
	if err := copyFile(cfg.BinPath, cfg.BinPath+".bak"); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0755); err != nil {
		return err
	}
	logf("替换二进制 %s", cfg.BinPath)
	if err := os.Rename(tmp.Name(), cfg.BinPath); err != nil {
		return fmt.Errorf("替换二进制失败：%v", err)
	}
	logf("二进制替换完成")
	return nil
}

func verifyMinisign(binPath, sigURL string) error {
	pub, err := minisign.DecodePublicKey(MinisignPublicKey)
	if err != nil {
		return fmt.Errorf("解析 minisign 公钥失败：%v", err)
	}
	var sig minisign.Signature
	gotSig := false
	var lastErr error
	for _, u := range candidateURLs(sigURL) {
		text, e := fetchText(u, 30*time.Second)
		if e != nil {
			lastErr = e
			continue
		}
		decoded, e := minisign.DecodeSignature(text)
		if e != nil {
			lastErr = e
			continue
		}
		sig = decoded
		gotSig = true
		break // 拿到格式正确的签名即采用
	}
	if !gotSig {
		return fmt.Errorf("下载签名文件失败：%v", lastErr)
	}
	message, err := os.ReadFile(binPath)
	if err != nil {
		return err
	}
	ok, err := pub.Verify(message, sig)
	if err != nil || !ok {
		return fmt.Errorf("签名校验失败，发布资产可能已被篡改，已中止（%v）", err)
	}
	return nil
}

// ---------------------------------------------------------------------------
// 服务重启：优先 systemd，否则 nohup 后台模式（延迟自杀 + 拉起新进程）。
// ---------------------------------------------------------------------------

func restartService() {
	cfg, err := loadConfig()
	if err != nil {
		logf("重启失败：无法确定服务配置：%v", err)
		return
	}
	if isSystemd() {
		time.Sleep(500 * time.Millisecond)
		go func() { _ = exec.Command("systemctl", "restart", "2panel").Run() }()
		logf("已触发 systemctl restart 2panel")
		return
	}
	// 后台运行模式：等待响应返回后杀掉自身，再由 helper 拉起新二进制。
	logf("以 nohup 模式重启（port=%s data=%s）", cfg.Port, cfg.DataDir)
	script := fmt.Sprintf(
		"sleep 1; kill -TERM %d 2>/dev/null; sleep 1; nohup %q -port %q -data %q >> %q/2panel.log 2>&1 &",
		os.Getpid(), cfg.BinPath, cfg.Port, cfg.DataDir, cfg.DataDir)
	cmd := exec.Command("sh", "-c", script)
	// 尽量脱离当前进程组，避免旧进程退出时信号级联到 helper。
	if setsid, err := exec.LookPath("setsid"); err == nil {
		cmd = exec.Command(setsid, "sh", "-c", script)
	}
	_ = cmd.Start()
}

func isSystemd() bool {
	if _, err := os.Stat("/run/systemd/system"); err != nil {
		return false
	}
	if _, err := exec.LookPath("systemctl"); err != nil {
		return false
	}
	if _, err := os.Stat("/etc/systemd/system/2panel.service"); err != nil {
		return false
	}
	return true
}

// installConfig mirrors the installation record written by install.sh.
type installConfig struct {
	BinPath string
	Port    string
	DataDir string
}

// loadConfig resolves the running installation. Priority: the installation
// record written by install.sh (/etc/2panel.conf, legacy /etc/2panel/config),
// then the current process command line, then sane defaults.
func loadConfig() (installConfig, error) {
	exe, err := os.Executable()
	if err != nil {
		return installConfig{}, err
	}
	cfg := installConfig{BinPath: exe, Port: flagFromArgs("-port", "8080"), DataDir: filepath.Join(filepath.Dir(exe), "data")}

	for _, path := range []string{"/etc/2panel.conf", "/etc/2panel/config"} {
		vals, err := readRecordFile(path)
		if err != nil {
			continue
		}
		if v := vals["BIN_PATH"]; v != "" {
			cfg.BinPath = v
		}
		if v := vals["PORT"]; v != "" {
			cfg.Port = v
		}
		if v := vals["DATA_DIR"]; v != "" {
			cfg.DataDir = v
		}
		break
	}
	return cfg, nil
}

// readRecordFile parses the KEY=VALUE installation record written by install.sh.
func readRecordFile(path string) (map[string]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	vals := make(map[string]string)
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if i := strings.Index(line, "="); i > 0 {
			vals[strings.TrimSpace(line[:i])] = strings.TrimSpace(line[i+1:])
		}
	}
	return vals, nil
}

func flagFromArgs(name, def string) string {
	args := os.Args[1:]
	for i := 0; i < len(args)-1; i++ {
		if args[i] == name {
			return args[i+1]
		}
		if strings.HasPrefix(args[i], name+"=") {
			return strings.TrimPrefix(args[i], name+"=")
		}
	}
	return def
}

// ---------------------------------------------------------------------------
// 下载与文件工具。
// ---------------------------------------------------------------------------

func get(url string, timeout time.Duration) (*http.Response, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "2Panel-upgrade")
	client := &http.Client{Timeout: timeout}
	return client.Do(req)
}

// downloadPerAttemptTimeout 是单个镜像源的连接+下载超时。源多了不能共用一个
// 长超时，否则某个卡住的镜像会拖垮整轮轮询；20 分钟留给整体升级太久了。
const downloadPerAttemptTimeout = 120 * time.Second

func downloadToFile(url string, f *os.File) error {
	resp, err := get(url, downloadPerAttemptTimeout)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	// 防御：拒绝超大文件
	if resp.ContentLength > 300<<20 {
		return fmt.Errorf("下载文件过大（%d 字节），已中止", resp.ContentLength)
	}
	// 重试同一临时文件前先清空，避免失败源的部分内容残留
	if err := f.Truncate(0); err != nil {
		return err
	}
	if _, err := f.Seek(0, 0); err != nil {
		return err
	}
	_, err = io.Copy(f, resp.Body)
	return err
}

// checkMagic 校验文件头魔数，用于甄别镜像返回的错误页或截断文件。
func checkMagic(path string, want ...byte) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	buf := make([]byte, len(want))
	if _, err := io.ReadFull(f, buf); err != nil {
		return fmt.Errorf("文件过短：%v", err)
	}
	if !bytes.Equal(buf, want) {
		return fmt.Errorf("文件头为 %x，期望 %x", buf, want)
	}
	return nil
}

// fetchExpectedSHA256 轮询镜像读取 .sha256 校验文件，取其中的十六进制摘要。
func fetchExpectedSHA256(githubURL string) (string, error) {
	var lastErr error
	for _, u := range candidateURLs(githubURL) {
		text, err := fetchText(u, 30*time.Second)
		if err != nil {
			lastErr = err
			continue
		}
		fields := strings.Fields(text)
		if len(fields) == 0 || len(fields[0]) != 64 {
			lastErr = fmt.Errorf("校验文件格式无效（%s）", u)
			continue
		}
		if _, err := hex.DecodeString(fields[0]); err != nil {
			lastErr = fmt.Errorf("校验文件含非法十六进制（%s）", u)
			continue
		}
		return fields[0], nil
	}
	return "", lastErr
}

func shortHash(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func fetchText(url string, timeout time.Duration) (string, error) {
	resp, err := get(url, timeout)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return string(b), err
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
