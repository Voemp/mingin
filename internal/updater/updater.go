package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultVersion is the fallback version when the executable has no embedded version.
	DefaultVersion = "0.1.0"
	// DefaultReleaseURL is the GitHub Releases API endpoint for nelan.
	DefaultReleaseURL = "https://api.github.com/repos/Voemp/nelan/releases/latest"
)

// Status represents the lifecycle state of the in-app updater.
type Status string

const (
	StatusIdle        Status = "idle"
	StatusChecking    Status = "checking"
	StatusUpToDate    Status = "up_to_date"
	StatusAvailable   Status = "available"
	StatusDownloading Status = "downloading"
	StatusReady       Status = "ready"
	StatusInstalling  Status = "installing"
	StatusError       Status = "error"
)

// State is a snapshot of the updater's current version, release info, download progress, and error state.
type State struct {
	CurrentVersion  string
	Status          Status
	LatestVersion   string
	ReleaseURL      string
	ReleaseNotes    string
	AssetName       string
	AssetURL        string
	AssetSize       int64
	DownloadedBytes int64
	TotalBytes      int64
	Progress        float32
	DownloadedPath  string
	Error           string
	LastCheckSilent bool
}

// Options configures a Manager instance.
type Options struct {
	CurrentVersion  string
	DownloadDir     string
	ReleaseURL      string
	HTTPClient      *http.Client
	GOOS            string
	GOARCH          string
	DirWritable     func() bool
	ApplyFunc       func(ctx context.Context, assetPath, assetName string) error
	OnExitForUpdate func()
	Logger          func(level string, msg string)
}

type githubRelease struct {
	TagName    string        `json:"tag_name"`
	HTMLURL    string        `json:"html_url"`
	Body       string        `json:"body"`
	Draft      bool          `json:"draft"`
	Prerelease bool          `json:"prerelease"`
	Assets     []githubAsset `json:"assets"`
}

type githubAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

// Manager coordinates checking GitHub releases, downloading verified update packages,
// and invoking the platform installer with multi-subscriber UI notifications.
type Manager struct {
	mu            sync.Mutex
	opts          Options
	state         State
	sha256SumsURL string
	subscribers   map[chan struct{}]struct{}
}

// NewManager creates an updater Manager with sensible defaults for missing options.
func NewManager(opts Options) *Manager {
	ver := normalizeVersion(opts.CurrentVersion)
	if ver == "" {
		ver = DefaultVersion
	}
	if strings.TrimSpace(opts.ReleaseURL) == "" {
		opts.ReleaseURL = DefaultReleaseURL
	}
	if opts.HTTPClient == nil {
		opts.HTTPClient = &http.Client{
			Transport: &http.Transport{
				Proxy:                 http.ProxyFromEnvironment,
				ResponseHeaderTimeout: 30 * time.Second,
				IdleConnTimeout:       90 * time.Second,
			},
		}
	}
	if strings.TrimSpace(opts.GOOS) == "" {
		opts.GOOS = runtime.GOOS
	}
	if strings.TrimSpace(opts.GOARCH) == "" {
		opts.GOARCH = runtime.GOARCH
	}
	if opts.DirWritable == nil {
		opts.DirWritable = isExeDirWritable
	}
	if strings.TrimSpace(opts.DownloadDir) == "" {
		opts.DownloadDir = filepath.Join(os.TempDir(), "nelan")
	}

	return &Manager{
		opts: opts,
		state: State{
			CurrentVersion: ver,
			Status:         StatusIdle,
		},
		subscribers: make(map[chan struct{}]struct{}),
	}
}

// State returns the latest updater state snapshot.
func (m *Manager) State() State {
	if m == nil {
		return State{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}

// Subscribe registers an independent buffered notification channel and an
// idempotent unsubscribe function.
func (m *Manager) Subscribe() (<-chan struct{}, func()) {
	if m == nil {
		return nil, func() {}
	}
	ch := make(chan struct{}, 1)
	m.mu.Lock()
	if m.subscribers == nil {
		m.subscribers = make(map[chan struct{}]struct{})
	}
	m.subscribers[ch] = struct{}{}
	m.mu.Unlock()

	var once sync.Once
	return ch, func() {
		once.Do(func() {
			m.mu.Lock()
			delete(m.subscribers, ch)
			m.mu.Unlock()
		})
	}
}

func (m *Manager) notifyLocked() {
	for ch := range m.subscribers {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (m *Manager) logf(level, format string, args ...any) {
	if m.opts.Logger != nil {
		m.opts.Logger(level, fmt.Sprintf(format, args...))
	}
}

// Check queries the configured release endpoint and reports availability.
func (m *Manager) Check(ctx context.Context) error {
	return m.check(ctx, false)
}

// CheckSilent performs a background startup update check without triggering
// non-actionable UI error or up-to-date toasts.
func (m *Manager) CheckSilent(ctx context.Context) error {
	return m.check(ctx, true)
}

func (m *Manager) check(ctx context.Context, silent bool) error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	switch m.state.Status {
	case StatusChecking, StatusDownloading, StatusInstalling:
		m.mu.Unlock()
		return nil
	}
	m.state.Status = StatusChecking
	m.state.Error = ""
	m.state.LastCheckSilent = silent
	m.notifyLocked()
	releaseURL := m.opts.ReleaseURL
	currentVer := m.state.CurrentVersion
	m.mu.Unlock()

	rel, err := m.fetchRelease(ctx, releaseURL)
	if err != nil {
		m.setCheckError(err, silent)
		return err
	}

	latestVer := normalizeVersion(rel.TagName)
	if latestVer == "" {
		err := errors.New("检查更新失败：远程版本标签为空")
		m.setCheckError(err, silent)
		return err
	}

	if CompareVersions(latestVer, currentVer) <= 0 {
		m.mu.Lock()
		m.state.Status = StatusUpToDate
		m.state.LatestVersion = latestVer
		m.state.ReleaseURL = rel.HTMLURL
		m.state.ReleaseNotes = rel.Body
		m.state.AssetName = ""
		m.state.AssetURL = ""
		m.state.AssetSize = 0
		m.state.DownloadedBytes = 0
		m.state.TotalBytes = 0
		m.state.Progress = 0
		m.state.DownloadedPath = ""
		m.state.Error = ""
		m.state.LastCheckSilent = silent
		m.sha256SumsURL = ""
		m.notifyLocked()
		m.mu.Unlock()
		m.logf("INFO", "当前已是最新版本 v%s", currentVer)
		return nil
	}

	writable := m.opts.DirWritable()
	asset, shaURL, err := matchReleaseAsset(rel.Assets, latestVer, m.opts.GOOS, m.opts.GOARCH, writable)
	if err != nil {
		m.setCheckError(err, silent)
		return err
	}

	m.mu.Lock()
	sameReady := m.state.Status == StatusReady &&
		m.state.LatestVersion == latestVer &&
		m.state.AssetName == asset.Name &&
		m.state.DownloadedPath != ""
	if sameReady {
		if _, statErr := os.Stat(m.state.DownloadedPath); statErr != nil {
			sameReady = false
		}
	}
	if !sameReady {
		m.state.Status = StatusAvailable
		m.state.DownloadedBytes = 0
		m.state.TotalBytes = asset.Size
		m.state.Progress = 0
		m.state.DownloadedPath = ""
	}
	m.state.LatestVersion = latestVer
	m.state.ReleaseURL = rel.HTMLURL
	m.state.ReleaseNotes = rel.Body
	m.state.AssetName = asset.Name
	m.state.AssetURL = asset.BrowserDownloadURL
	m.state.AssetSize = asset.Size
	m.state.Error = ""
	m.state.LastCheckSilent = silent
	m.sha256SumsURL = shaURL
	m.notifyLocked()
	m.mu.Unlock()

	m.logf("INFO", "发现新版本 v%s（%s）", latestVer, asset.Name)
	return nil
}

func (m *Manager) setCheckError(err error, silent bool) {
	m.mu.Lock()
	m.state.Status = StatusError
	m.state.Error = err.Error()
	m.state.LastCheckSilent = silent
	m.notifyLocked()
	m.mu.Unlock()
	if !silent {
		m.logf("WARN", "检查更新失败：%v", err)
	}
}

func (m *Manager) fetchRelease(ctx context.Context, releaseURL string) (githubRelease, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releaseURL, nil)
	if err != nil {
		return githubRelease{}, fmt.Errorf("构造更新检查请求失败：%w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "nelan/"+m.state.CurrentVersion)

	resp, err := m.opts.HTTPClient.Do(req)
	if err != nil {
		return githubRelease{}, fmt.Errorf("检查更新失败：%w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return githubRelease{}, fmt.Errorf("检查更新失败：HTTP %d", resp.StatusCode)
	}

	var rel githubRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&rel); err != nil {
		return githubRelease{}, fmt.Errorf("解析版本信息失败：%w", err)
	}
	return rel, nil
}

// Download streams the matched release asset into DownloadDir/updates/<version>/,
// verifies its SHA-256 digest against SHA256SUMS.txt when present, and transitions to StatusReady.
func (m *Manager) Download(ctx context.Context) error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	switch m.state.Status {
	case StatusChecking, StatusDownloading, StatusInstalling:
		m.mu.Unlock()
		return nil
	}
	if m.state.AssetURL == "" || m.state.AssetName == "" || m.state.LatestVersion == "" {
		m.mu.Unlock()
		return errors.New("没有可下载的更新包")
	}
	assetURL := m.state.AssetURL
	assetName := filepath.Base(m.state.AssetName)
	version := m.state.LatestVersion
	totalBytes := m.state.AssetSize
	shaURL := m.sha256SumsURL

	m.state.Status = StatusDownloading
	m.state.DownloadedBytes = 0
	m.state.TotalBytes = totalBytes
	m.state.Progress = 0
	m.state.DownloadedPath = ""
	m.state.Error = ""
	m.state.LastCheckSilent = false
	m.notifyLocked()
	m.mu.Unlock()

	failDownload := func(err error, partPath string) error {
		if partPath != "" {
			_ = os.Remove(partPath)
		}
		m.mu.Lock()
		m.state.Status = StatusError
		m.state.Error = err.Error()
		m.state.Progress = 0
		m.state.DownloadedBytes = 0
		m.state.DownloadedPath = ""
		m.state.LastCheckSilent = false
		m.notifyLocked()
		m.mu.Unlock()
		m.logf("ERROR", "下载更新失败：%v", err)
		return err
	}

	targetDir := filepath.Join(m.opts.DownloadDir, "updates", version)
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return failDownload(fmt.Errorf("创建更新目录失败：%w", err), "")
	}
	finalPath := filepath.Join(targetDir, assetName)
	partPath := finalPath + ".part"
	_ = os.Remove(partPath)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, assetURL, nil)
	if err != nil {
		return failDownload(fmt.Errorf("构造下载请求失败：%w", err), "")
	}
	req.Header.Set("User-Agent", "nelan/"+m.state.CurrentVersion)

	resp, err := m.opts.HTTPClient.Do(req)
	if err != nil {
		return failDownload(fmt.Errorf("下载更新失败：%w", err), "")
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return failDownload(fmt.Errorf("下载更新失败：HTTP %d", resp.StatusCode), "")
	}

	if resp.ContentLength > 0 {
		totalBytes = resp.ContentLength
	}

	outFile, err := os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return failDownload(fmt.Errorf("创建临时更新文件失败：%w", err), "")
	}

	hasher := sha256.New()
	mw := io.MultiWriter(outFile, hasher)
	buf := make([]byte, 32*1024)

	var written int64
	var lastProg float32 = -1
	lastNotify := time.Time{}

	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := mw.Write(buf[:n]); wErr != nil {
				_ = outFile.Close()
				return failDownload(fmt.Errorf("写入更新文件失败：%w", wErr), partPath)
			}
			written += int64(n)

			var prog float32
			if totalBytes > 0 {
				prog = float32(written) / float32(totalBytes)
				if prog > 1 {
					prog = 1
				}
			}
			now := time.Now()
			if prog-lastProg >= 0.01 || lastNotify.IsZero() || now.Sub(lastNotify) >= 80*time.Millisecond {
				lastProg = prog
				lastNotify = now
				m.mu.Lock()
				m.state.DownloadedBytes = written
				m.state.TotalBytes = totalBytes
				m.state.Progress = prog
				m.notifyLocked()
				m.mu.Unlock()
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = outFile.Close()
			return failDownload(fmt.Errorf("读取更新数据失败：%w", readErr), partPath)
		}
	}

	if err := outFile.Sync(); err != nil {
		_ = outFile.Close()
		return failDownload(fmt.Errorf("刷新更新文件失败：%w", err), partPath)
	}
	if err := outFile.Close(); err != nil {
		return failDownload(fmt.Errorf("关闭更新文件失败：%w", err), partPath)
	}

	if shaURL != "" {
		gotSum := hex.EncodeToString(hasher.Sum(nil))
		if err := m.verifySHA256(ctx, shaURL, assetName, gotSum); err != nil {
			return failDownload(err, partPath)
		}
	}

	_ = os.Remove(finalPath)
	if err := os.Rename(partPath, finalPath); err != nil {
		return failDownload(fmt.Errorf("保存更新文件失败：%w", err), partPath)
	}

	if totalBytes <= 0 {
		totalBytes = written
	}
	m.mu.Lock()
	m.state.Status = StatusReady
	m.state.DownloadedBytes = written
	m.state.TotalBytes = totalBytes
	m.state.Progress = 1
	m.state.DownloadedPath = finalPath
	m.state.Error = ""
	m.state.LastCheckSilent = false
	m.notifyLocked()
	m.mu.Unlock()

	m.logf("INFO", "更新包下载完成：%s (%d bytes)", assetName, written)
	return nil
}

func (m *Manager) verifySHA256(ctx context.Context, shaURL, assetName, gotSum string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, shaURL, nil)
	if err != nil {
		return fmt.Errorf("构造校验文件请求失败：%w", err)
	}
	req.Header.Set("User-Agent", "nelan/"+m.state.CurrentVersion)

	resp, err := m.opts.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("下载校验文件失败：%w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载校验文件失败：HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("读取校验文件失败：%w", err)
	}

	expected, ok := parseSHA256Sums(string(body), assetName)
	if !ok {
		return fmt.Errorf("校验文件缺少 %s 的摘要记录", assetName)
	}
	if !strings.EqualFold(expected, gotSum) {
		return fmt.Errorf("更新包 SHA-256 校验失败：期望 %s，实际 %s", expected, gotSum)
	}
	return nil
}

func parseSHA256Sums(content, assetName string) (string, bool) {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		sum := strings.TrimSpace(fields[0])
		name := strings.TrimPrefix(strings.TrimSpace(fields[len(fields)-1]), "*")
		if filepath.Base(name) == assetName || name == assetName {
			return sum, true
		}
	}
	return "", false
}

// InstallAndRestart applies the downloaded update package and triggers OnExitForUpdate
// when an automated restart is scheduled.
func (m *Manager) InstallAndRestart(ctx context.Context) error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	if m.state.Status == StatusInstalling {
		m.mu.Unlock()
		return nil
	}
	canInstall := m.state.DownloadedPath != "" && (m.state.Status == StatusReady || m.state.Status == StatusError)
	if !canInstall {
		m.mu.Unlock()
		return errors.New("更新包尚未下载就绪")
	}
	assetPath := m.state.DownloadedPath
	assetName := m.state.AssetName
	m.state.Status = StatusInstalling
	m.state.Error = ""
	m.state.LastCheckSilent = false
	m.notifyLocked()
	m.mu.Unlock()

	var (
		shouldExit bool
		err        error
	)
	if m.opts.ApplyFunc != nil {
		err = m.opts.ApplyFunc(ctx, assetPath, assetName)
		shouldExit = err == nil
	} else {
		shouldExit, err = installPlatform(ctx, assetPath, assetName)
	}

	if err != nil {
		m.mu.Lock()
		m.state.Status = StatusError
		m.state.Error = err.Error()
		m.state.LastCheckSilent = false
		m.notifyLocked()
		m.mu.Unlock()
		m.logf("ERROR", "安装更新失败：%v", err)
		return err
	}

	if !shouldExit {
		// Manual installation path (e.g. macOS DMG opened in Finder).
		m.mu.Lock()
		m.state.Status = StatusReady
		m.state.Error = ""
		m.notifyLocked()
		m.mu.Unlock()
		return nil
	}

	m.logf("INFO", "已准备重启以应用更新：%s", assetName)
	if m.opts.OnExitForUpdate != nil {
		m.opts.OnExitForUpdate()
	}
	return nil
}

func matchReleaseAsset(assets []githubAsset, version, goos, goarch string, dirWritable bool) (githubAsset, string, error) {
	ver := normalizeVersion(version)
	var shaURL string
	byName := make(map[string]githubAsset, len(assets))
	for _, a := range assets {
		name := strings.TrimSpace(a.Name)
		if name == "" {
			continue
		}
		if name == "SHA256SUMS.txt" {
			shaURL = a.BrowserDownloadURL
		}
		byName[name] = a
	}

	switch goos {
	case "windows":
		zipName := fmt.Sprintf("nelan-%s-windows-%s.zip", ver, goarch)
		setupName := fmt.Sprintf("nelan-setup-%s-windows-%s.exe", ver, goarch)
		if dirWritable {
			if a, ok := byName[zipName]; ok && a.BrowserDownloadURL != "" {
				return a, shaURL, nil
			}
		}
		if a, ok := byName[setupName]; ok && a.BrowserDownloadURL != "" {
			return a, shaURL, nil
		}
		return githubAsset{}, shaURL, fmt.Errorf("未找到适配 Windows (%s) 的更新包", goarch)
	case "darwin":
		dmgName := fmt.Sprintf("nelan-%s-macos-%s.dmg", ver, goarch)
		if a, ok := byName[dmgName]; ok && a.BrowserDownloadURL != "" {
			return a, shaURL, nil
		}
		return githubAsset{}, shaURL, fmt.Errorf("未找到适配 macOS (%s) 的更新包", goarch)
	default:
		return githubAsset{}, shaURL, fmt.Errorf("当前系统 %s/%s 暂不支持自动更新", goos, goarch)
	}
}

func normalizeVersion(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	v = strings.TrimPrefix(v, "V")
	return v
}

type parsedSemver struct {
	nums [3]int
	pre  []string
}

func parseSemver(raw string) parsedSemver {
	s := normalizeVersion(raw)
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	var prePart string
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		prePart = s[idx+1:]
		s = s[:idx]
	}
	var out parsedSemver
	parts := strings.Split(s, ".")
	for i := 0; i < len(parts) && i < 3; i++ {
		n, err := strconv.Atoi(parts[i])
		if err == nil && n >= 0 {
			out.nums[i] = n
		}
	}
	if prePart != "" {
		out.pre = strings.Split(prePart, ".")
	}
	return out
}

func isASCIIDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func compareUnsignedNumericStrings(a, b string) int {
	a = strings.TrimLeft(a, "0")
	b = strings.TrimLeft(b, "0")
	if len(a) != len(b) {
		if len(a) < len(b) {
			return -1
		}
		return 1
	}
	return strings.Compare(a, b)
}

// CompareVersions compares two SemVer strings (with optional leading "v" and "-prerelease" suffix).
// It returns -1 if a < b, 0 if a == b, and +1 if a > b.
func CompareVersions(a, b string) int {
	pa := parseSemver(a)
	pb := parseSemver(b)

	for i := range 3 {
		if pa.nums[i] != pb.nums[i] {
			if pa.nums[i] < pb.nums[i] {
				return -1
			}
			return 1
		}
	}

	if len(pa.pre) == 0 && len(pb.pre) == 0 {
		return 0
	}
	if len(pa.pre) == 0 {
		return 1
	}
	if len(pb.pre) == 0 {
		return -1
	}

	n := min(len(pa.pre), len(pb.pre))
	for i := range n {
		ia, ib := pa.pre[i], pb.pre[i]
		numA, numB := isASCIIDigits(ia), isASCIIDigits(ib)
		switch {
		case numA && numB:
			if cmp := compareUnsignedNumericStrings(ia, ib); cmp != 0 {
				return cmp
			}
		case numA && !numB:
			return -1
		case !numA && numB:
			return 1
		default:
			if cmp := strings.Compare(ia, ib); cmp != 0 {
				return cmp
			}
		}
	}

	if len(pa.pre) < len(pb.pre) {
		return -1
	}
	if len(pa.pre) > len(pb.pre) {
		return 1
	}
	return 0
}
