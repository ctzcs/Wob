package updater

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"wob/internal/version"
)

// UpdateMode indicates how an update will be applied.
type UpdateMode string

const (
	ModeMyGoSigned    UpdateMode = "mygo_signed"
	ModeGitHubRelease UpdateMode = "github_release"
	ModeUnconfigured  UpdateMode = "unconfigured"
)

// AppInfo describes the running application version and update capabilities.
type AppInfo struct {
	Version        string     `json:"version"`
	OS             string     `json:"os"`
	Arch           string     `json:"arch"`
	GoVersion      string     `json:"goVersion"`
	Mode           UpdateMode `json:"mode"`
	SignedEnabled  bool       `json:"signedEnabled"`
	RolledBackFrom string     `json:"rolledBackFrom,omitempty"`
}

// UpdateInfo describes the result of checking for updates.
type UpdateInfo struct {
	Available      bool       `json:"available"`
	CurrentVersion string     `json:"currentVersion"`
	LatestVersion  string     `json:"latestVersion"`
	Notes          string     `json:"notes"`
	PublishedAt    string     `json:"publishedAt,omitempty"`
	ReleaseURL     string     `json:"releaseUrl,omitempty"`
	AssetName      string     `json:"assetName,omitempty"`
	AssetSize      int64      `json:"assetSize,omitempty"`
	Mode           UpdateMode `json:"mode"`
	CanAutoInstall bool       `json:"canAutoInstall"`
}

// UpdateProgress reports incremental download/install status to the frontend.
type UpdateProgress struct {
	Stage      string  `json:"stage"` // "downloading", "installing", "ready", "error"
	Downloaded int64   `json:"downloaded"`
	Total      int64   `json:"total"`
	Percent    float64 `json:"percent"`
	Message    string  `json:"message,omitempty"`
}

// InstallResult describes what the frontend should do after Install succeeds.
type InstallResult struct {
	InstalledVersion string `json:"installedVersion"`
	NeedsRelaunch    bool   `json:"needsRelaunch"`    // True for MyGo signed updates (call Relaunch)
	InstallerStarted bool   `json:"installerStarted"` // True when NSIS setup exe or exe swap was launched
	Message          string `json:"message"`
}

// Engine coordinates MyGo's native signed updater with a zero-rate-limit GitHub Releases updater.
type Engine struct {
	apiBaseURL string
	webBaseURL string
	httpClient *http.Client

	mu            sync.Mutex
	pendingSigned *mygo.Update
	pendingAsset  *githubAsset
	pendingLatest string
}

type releaseManifest struct {
	Version     string        `json:"version"`
	Tag         string        `json:"tag"`
	PublishedAt string        `json:"publishedAt"`
	ReleaseURL  string        `json:"releaseUrl"`
	Notes       string        `json:"notes"`
	Assets      []githubAsset `json:"assets"`
}

type githubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

type githubRelease struct {
	TagName     string        `json:"tag_name"`
	Name        string        `json:"name"`
	Body        string        `json:"body"`
	HTMLURL     string        `json:"html_url"`
	Draft       bool          `json:"draft"`
	Prerelease  bool          `json:"prerelease"`
	PublishedAt string        `json:"published_at"`
	Assets      []githubAsset `json:"assets"`
}

// NewEngine creates an updater engine targeting GitHub Releases (without relying on rate-limited APIs).
func NewEngine() *Engine {
	return &Engine{
		apiBaseURL: "https://api.github.com",
		webBaseURL: "https://github.com",
		httpClient: &http.Client{Timeout: 30 * time.Second},
	}
}

// CurrentVersion returns the running app's semantic version.
func CurrentVersion() string {
	if v := strings.TrimPrefix(strings.TrimSpace(mygo.App.Version()), "v"); v != "" {
		return v
	}
	return version.Normalized()
}

// CleanupPreviousBinary removes any leftover .exe.old file from a prior portable self-update.
func CleanupPreviousBinary() {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return
	}
	oldPath := exe + ".old"
	_ = os.Remove(oldPath)
}

// Info returns running app version, platform, and active updater mode.
func (e *Engine) Info(githubRepo string) AppInfo {
	signed := mygo.Updater.Enabled()
	mode := ModeUnconfigured
	if signed {
		mode = ModeMyGoSigned
	} else if strings.TrimSpace(githubRepo) != "" {
		mode = ModeGitHubRelease
	}
	return AppInfo{
		Version:        CurrentVersion(),
		OS:             runtime.GOOS,
		Arch:           runtime.GOARCH,
		GoVersion:      runtime.Version(),
		Mode:           mode,
		SignedEnabled:  signed,
		RolledBackFrom: mygo.Updater.RolledBack(),
	}
}

// Check inspects either MyGo's signed feed or the configured GitHub Releases repository.
func (e *Engine) Check(ctx context.Context, githubRepo string, includePrereleases bool) (UpdateInfo, error) {
	cur := CurrentVersion()

	if mygo.Updater.Enabled() {
		mygo.Updater.SetPrereleases(includePrereleases)
		up, err := mygo.Updater.Check(ctx)
		if err != nil {
			return UpdateInfo{CurrentVersion: cur, Mode: ModeMyGoSigned}, err
		}
		e.mu.Lock()
		e.pendingSigned = up
		e.pendingAsset = nil
		e.pendingLatest = ""
		e.mu.Unlock()
		if up == nil {
			return UpdateInfo{
				Available:      false,
				CurrentVersion: cur,
				LatestVersion:  cur,
				Mode:           ModeMyGoSigned,
				CanAutoInstall: true,
			}, nil
		}
		var dateStr string
		if !up.Date.IsZero() {
			dateStr = up.Date.Format(time.RFC3339)
		}
		return UpdateInfo{
			Available:      true,
			CurrentVersion: cur,
			LatestVersion:  strings.TrimPrefix(up.Version, "v"),
			Notes:          up.Notes,
			PublishedAt:    dateStr,
			Mode:           ModeMyGoSigned,
			CanAutoInstall: true,
		}, nil
	}

	repo := strings.TrimSpace(githubRepo)
	if repo == "" {
		return UpdateInfo{
			Available:      false,
			CurrentVersion: cur,
			LatestVersion:  cur,
			Mode:           ModeUnconfigured,
		}, errors.New("尚未配置更新源：请先填写 GitHub 仓库（如 username/Wob）或使用签名构建")
	}

	return e.checkGitHubRelease(ctx, repo, cur, includePrereleases)
}

func (e *Engine) checkGitHubRelease(ctx context.Context, repo, cur string, includePrereleases bool) (UpdateInfo, error) {
	rel, err := e.fetchGitHubRelease(ctx, repo, includePrereleases)
	if err != nil {
		return UpdateInfo{CurrentVersion: cur, Mode: ModeGitHubRelease}, err
	}
	latest := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
	available := CompareVersions(latest, cur) > 0
	asset := pickWindowsAsset(rel.Assets)

	e.mu.Lock()
	e.pendingSigned = nil
	if available && asset != nil {
		cp := *asset
		e.pendingAsset = &cp
		e.pendingLatest = latest
	} else {
		e.pendingAsset = nil
		e.pendingLatest = ""
	}
	e.mu.Unlock()

	info := UpdateInfo{
		Available:      available,
		CurrentVersion: cur,
		LatestVersion:  latest,
		Notes:          rel.Body,
		PublishedAt:    rel.PublishedAt,
		ReleaseURL:     rel.HTMLURL,
		Mode:           ModeGitHubRelease,
		CanAutoInstall: asset != nil,
	}
	if asset != nil {
		info.AssetName = asset.Name
		info.AssetSize = asset.Size
	}
	return info, nil
}

func (e *Engine) fetchGitHubRelease(ctx context.Context, repo string, includePrereleases bool) (*githubRelease, error) {
	if includePrereleases {
		rel, err := e.fetchGitHubAPIPrerelease(ctx, repo)
		if err == nil {
			return rel, nil
		}
		// If GitHub API returned 403/429 (rate limit), fall through to zero-rate-limit stable endpoints.
	}

	// Tier 1: Direct release manifest (`latest.json`) on github.com — zero API rate limit.
	if rel, err := e.fetchReleaseManifest(ctx, repo); err == nil && rel != nil {
		return rel, nil
	}

	// Tier 2: Inspect `https://github.com/<repo>/releases/latest` 302 redirect — zero API rate limit.
	if rel, err := e.fetchLatestViaRedirect(ctx, repo); err == nil && rel != nil {
		return rel, nil
	}

	// Tier 3: Fallback to GitHub REST API (subject to 60 req/hr unauthenticated IP rate limit).
	base := strings.TrimRight(e.apiBaseURL, "/")
	url := fmt.Sprintf("%s/repos/%s/releases/latest", base, repo)
	return e.getJSONRelease(ctx, url)
}

func (e *Engine) fetchReleaseManifest(ctx context.Context, repo string) (*githubRelease, error) {
	web := strings.TrimRight(e.webBaseURL, "/")
	if web == "" {
		return nil, errors.New("webBaseURL empty")
	}
	manifestURL := fmt.Sprintf("%s/%s/releases/latest/download/latest.json", web, repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, manifestURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Wob/"+CurrentVersion())

	resp, err := e.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("manifest HTTP %d", resp.StatusCode)
	}

	var m releaseManifest
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		return nil, err
	}
	tag := strings.TrimSpace(m.Tag)
	if tag == "" && m.Version != "" {
		tag = "v" + strings.TrimPrefix(strings.TrimSpace(m.Version), "v")
	}
	if tag == "" {
		return nil, errors.New("manifest missing version/tag")
	}
	releaseURL := m.ReleaseURL
	if releaseURL == "" {
		releaseURL = fmt.Sprintf("%s/%s/releases/tag/%s", web, repo, tag)
	}
	return &githubRelease{
		TagName:     tag,
		Body:        m.Notes,
		HTMLURL:     releaseURL,
		PublishedAt: m.PublishedAt,
		Assets:      m.Assets,
	}, nil
}

func (e *Engine) fetchLatestViaRedirect(ctx context.Context, repo string) (*githubRelease, error) {
	web := strings.TrimRight(e.webBaseURL, "/")
	if web == "" {
		return nil, errors.New("webBaseURL empty")
	}
	latestURL := fmt.Sprintf("%s/%s/releases/latest", web, repo)

	noRedirectClient := &http.Client{
		Timeout: e.httpClient.Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodHead, latestURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Wob/"+CurrentVersion())

	resp, err := noRedirectClient.Do(req)
	if err != nil {
		return nil, err
	}
	resp.Body.Close()

	if resp.StatusCode < 300 || resp.StatusCode >= 400 {
		return nil, fmt.Errorf("latest redirect status %d", resp.StatusCode)
	}
	loc := strings.TrimSpace(resp.Header.Get("Location"))
	idx := strings.LastIndex(loc, "/releases/tag/")
	if idx < 0 {
		return nil, fmt.Errorf("unexpected redirect location %q", loc)
	}
	tag := strings.TrimSpace(loc[idx+len("/releases/tag/"):])
	if q := strings.IndexByte(tag, '?'); q >= 0 {
		tag = tag[:q]
	}
	tag = strings.Trim(tag, "/")
	if tag == "" {
		return nil, errors.New("empty release tag in redirect")
	}

	ver := strings.TrimPrefix(tag, "v")
	releaseURL := fmt.Sprintf("%s/%s/releases/tag/%s", web, repo, tag)

	// Probe standard Windows release assets directly on github.com (zero API rate limit).
	candidateNames := []string{
		"Wob.exe",
		fmt.Sprintf("wob-setup-%s-%s.exe", ver, runtime.GOARCH),
		fmt.Sprintf("wob-setup-%s-amd64.exe", ver),
	}
	var assets []githubAsset
	seen := make(map[string]bool)
	for _, name := range candidateNames {
		if seen[name] {
			continue
		}
		seen[name] = true
		dlURL := fmt.Sprintf("%s/%s/releases/download/%s/%s", web, repo, tag, name)
		if size, ok := e.probeAssetHEAD(ctx, dlURL); ok {
			assets = append(assets, githubAsset{
				Name:               name,
				BrowserDownloadURL: dlURL,
				Size:               size,
			})
			break
		}
	}

	return &githubRelease{
		TagName: tag,
		HTMLURL: releaseURL,
		Assets:  assets,
	}, nil
}

func (e *Engine) probeAssetHEAD(ctx context.Context, assetURL string) (int64, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, assetURL, nil)
	if err != nil {
		return 0, false
	}
	req.Header.Set("User-Agent", "Wob/"+CurrentVersion())
	resp, err := e.httpClient.Do(req)
	if err != nil {
		return 0, false
	}
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, false
	}
	return resp.ContentLength, true
}

func (e *Engine) fetchGitHubAPIPrerelease(ctx context.Context, repo string) (*githubRelease, error) {
	base := strings.TrimRight(e.apiBaseURL, "/")
	url := fmt.Sprintf("%s/repos/%s/releases?per_page=15", base, repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Wob/"+CurrentVersion())

	resp, err := e.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("未找到仓库 %s 或该仓库暂无 Release", repo)
	}
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return nil, errors.New("GitHub API 触发匿名限流 (HTTP 403/429)")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("GitHub API 返回 HTTP %d", resp.StatusCode)
	}

	var list []githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, err
	}
	var best *githubRelease
	for i := range list {
		r := &list[i]
		if r.Draft {
			continue
		}
		if best == nil || CompareVersions(r.TagName, best.TagName) > 0 {
			best = r
		}
	}
	if best == nil {
		return nil, fmt.Errorf("仓库 %s 暂无已发布的 Release", repo)
	}
	return best, nil
}

func (e *Engine) getJSONRelease(ctx context.Context, url string) (*githubRelease, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Wob/"+CurrentVersion())

	resp, err := e.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, errors.New("未找到正式版 Release（如刚发布请确认非草稿/非预发布）")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("GitHub API 返回 HTTP %d", resp.StatusCode)
	}

	var rel githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return nil, err
	}
	return &rel, nil
}

// Install downloads and installs the previously checked update, emitting progress updates.
func (e *Engine) Install(ctx context.Context, onProgress func(UpdateProgress)) (InstallResult, error) {
	e.mu.Lock()
	signed := e.pendingSigned
	asset := e.pendingAsset
	latest := e.pendingLatest
	e.mu.Unlock()

	if signed != nil {
		err := signed.Install(ctx, func(downloaded, total int64) {
			if onProgress != nil {
				pct := 0.0
				if total > 0 {
					pct = float64(downloaded) * 100 / float64(total)
				}
				onProgress(UpdateProgress{
					Stage:      "downloading",
					Downloaded: downloaded,
					Total:      total,
					Percent:    pct,
					Message:    "正在下载签名更新包...",
				})
			}
		})
		if err != nil {
			if onProgress != nil {
				onProgress(UpdateProgress{Stage: "error", Message: err.Error()})
			}
			return InstallResult{}, err
		}
		if onProgress != nil {
			onProgress(UpdateProgress{
				Stage:   "ready",
				Percent: 100,
				Message: "更新已就绪，点击重启即可生效",
			})
		}
		return InstallResult{
			InstalledVersion: strings.TrimPrefix(signed.Version, "v"),
			NeedsRelaunch:    true,
			Message:          "新版本已完成校验与安装，点击“立即重启”生效",
		}, nil
	}

	if asset == nil {
		return InstallResult{}, errors.New("没有可安装的待更新版本，请先点击“检查更新”")
	}

	return e.downloadAndApplyGitHubAsset(ctx, *asset, latest, onProgress)
}

func (e *Engine) downloadAndApplyGitHubAsset(
	ctx context.Context,
	asset githubAsset,
	latestVersion string,
	onProgress func(UpdateProgress),
) (InstallResult, error) {
	tmpDir := filepath.Join(os.TempDir(), "wob-update")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return InstallResult{}, err
	}
	dstPath := filepath.Join(tmpDir, filepath.Base(asset.Name))

	if err := e.downloadFile(ctx, asset.BrowserDownloadURL, dstPath, asset.Size, onProgress); err != nil {
		if onProgress != nil {
			onProgress(UpdateProgress{Stage: "error", Message: err.Error()})
		}
		return InstallResult{}, err
	}

	if onProgress != nil {
		onProgress(UpdateProgress{
			Stage:      "installing",
			Downloaded: asset.Size,
			Total:      asset.Size,
			Percent:    100,
			Message:    "下载完成，正在应用更新...",
		})
	}

	lower := strings.ToLower(asset.Name)
	// Case 1: NSIS setup installer -> launch it and exit current app.
	if strings.Contains(lower, "setup") && strings.HasSuffix(lower, ".exe") {
		cmd := exec.Command(dstPath)
		if err := cmd.Start(); err != nil {
			return InstallResult{}, fmt.Errorf("启动安装程序失败: %w", err)
		}
		go func() {
			time.Sleep(500 * time.Millisecond)
			mygo.App.Quit()
		}()
		return InstallResult{
			InstalledVersion: latestVersion,
			InstallerStarted: true,
			Message:          "已启动新版本安装程序，Wob 将自动退出以完成升级",
		}, nil
	}

	// Case 2: Standalone portable Wob.exe -> atomic Windows rename-swap + relaunch.
	if strings.HasSuffix(lower, ".exe") {
		if err := swapRunningExecutable(dstPath); err != nil {
			return InstallResult{}, err
		}
		if onProgress != nil {
			onProgress(UpdateProgress{
				Stage:   "ready",
				Percent: 100,
				Message: "更新完成，正在重启 Wob...",
			})
		}
		go func() {
			time.Sleep(400 * time.Millisecond)
			mygo.App.Relaunch()
		}()
		return InstallResult{
			InstalledVersion: latestVersion,
			InstallerStarted: true,
			Message:          "更新已替换完成，Wob 即将自动重启",
		}, nil
	}

	return InstallResult{}, fmt.Errorf("已下载 %s，但该格式不支持自动安装，请前往 Release 页面手动安装", asset.Name)
}

func (e *Engine) downloadFile(
	ctx context.Context,
	url, dstPath string,
	expectedSize int64,
	onProgress func(UpdateProgress),
) error {
	client := &http.Client{Timeout: 10 * time.Minute}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Wob/"+CurrentVersion())

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("下载更新失败: HTTP %d", resp.StatusCode)
	}

	total := resp.ContentLength
	if total <= 0 {
		total = expectedSize
	}

	partPath := dstPath + ".part"
	f, err := os.Create(partPath)
	if err != nil {
		return err
	}
	defer func() {
		f.Close()
		_ = os.Remove(partPath)
	}()

	buf := make([]byte, 32*1024)
	var downloaded int64
	lastEmit := time.Time{}

	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				return werr
			}
			downloaded += int64(n)
			if onProgress != nil && (time.Since(lastEmit) >= 80*time.Millisecond || rerr == io.EOF) {
				lastEmit = time.Now()
				pct := 0.0
				if total > 0 {
					pct = float64(downloaded) * 100 / float64(total)
				}
				onProgress(UpdateProgress{
					Stage:      "downloading",
					Downloaded: downloaded,
					Total:      total,
					Percent:    pct,
					Message:    "正在从 GitHub 下载新版本...",
				})
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	_ = os.Remove(dstPath)
	return os.Rename(partPath, dstPath)
}

func swapRunningExecutable(newExePath string) error {
	curExe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("定位当前程序路径失败: %w", err)
	}
	oldPath := curExe + ".old"
	_ = os.Remove(oldPath)

	// Windows allows renaming a running executable, then copying the new binary into its original path.
	if err := os.Rename(curExe, oldPath); err != nil {
		return fmt.Errorf("无法替换当前程序（目录可能无写权限）: %w", err)
	}
	if err := copyFile(newExePath, curExe); err != nil {
		_ = os.Rename(oldPath, curExe)
		return fmt.Errorf("写入新版本程序失败: %w", err)
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func pickWindowsAsset(assets []githubAsset) *githubAsset {
	var portableExe *githubAsset
	var setupExe *githubAsset
	for i := range assets {
		a := &assets[i]
		name := strings.ToLower(a.Name)
		if !strings.HasSuffix(name, ".exe") {
			continue
		}
		if strings.Contains(name, "arm64") && runtime.GOARCH != "arm64" {
			continue
		}
		if strings.Contains(name, "setup") {
			setupExe = a
		} else {
			portableExe = a
		}
	}
	// Prefer standalone Wob.exe if running portable, otherwise setup installer.
	if portableExe != nil {
		return portableExe
	}
	return setupExe
}

// CompareVersions compares two semver strings (e.g. "v0.2.0" vs "0.1.0", "0.2.0-beta.2" vs "0.2.0-beta.10").
// Returns 1 if a > b, -1 if a < b, 0 if equal.
func CompareVersions(a, b string) int {
	pa := parseSemver(a)
	pb := parseSemver(b)
	for i := 0; i < 3; i++ {
		if pa.nums[i] != pb.nums[i] {
			if pa.nums[i] > pb.nums[i] {
				return 1
			}
			return -1
		}
	}
	if pa.pre == pb.pre {
		return 0
	}
	if pa.pre == "" {
		return 1
	}
	if pb.pre == "" {
		return -1
	}
	return comparePrerelease(pa.pre, pb.pre)
}

type semver struct {
	nums [3]int
	pre  string
}

func parseSemver(raw string) semver {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "v")
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	var out semver
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		out.pre = s[idx+1:]
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	for i := 0; i < len(parts) && i < 3; i++ {
		n, _ := strconv.Atoi(parts[i])
		out.nums[i] = n
	}
	return out
}

func comparePrerelease(a, b string) int {
	pa := strings.Split(a, ".")
	pb := strings.Split(b, ".")
	n := max(len(pa), len(pb))
	for i := 0; i < n; i++ {
		if i >= len(pa) {
			return -1
		}
		if i >= len(pb) {
			return 1
		}
		if pa[i] == pb[i] {
			continue
		}
		na, erra := strconv.Atoi(pa[i])
		nb, errb := strconv.Atoi(pb[i])
		if erra == nil && errb == nil {
			if na > nb {
				return 1
			}
			return -1
		}
		if pa[i] > pb[i] {
			return 1
		}
		return -1
	}
	return 0
}
