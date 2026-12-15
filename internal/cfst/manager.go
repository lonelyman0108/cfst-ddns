// Package cfst 管理 CloudflareSpeedTest 二进制（下载/版本/IP 段文件）并以子进程运行测速。
package cfst

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/lonelyman0108/cfst-ddns/internal/httpx"
	"github.com/lonelyman0108/cfst-ddns/internal/i18n"
)

const (
	repo = "XIU2/CloudflareSpeedTest"
	// FallbackVersion 在无法访问 GitHub API 时使用。
	FallbackVersion = "v2.3.5"
)

// Manager 管理 cfst 安装目录。
type Manager struct {
	Dir       string // 安装目录，如 data/cfst
	BundleDir string // 预置 cfst 目录（bundled 镜像），用于自动识别
	Mirror    func() string
	Busy      func() bool // 是否有任务排队或运行中（安装、导入前检查），可为 nil
	Log       *slog.Logger

	mu         sync.Mutex
	ipMu       sync.Mutex
	installing bool
	now        func() time.Time // 测试可注入时钟，为 nil 时使用 time.Now
	batchGrace time.Duration    // 测试可注入单批硬超时宽限，<= 0 时使用默认值
}

func (m *Manager) currentTime() time.Time {
	if m.now != nil {
		return m.now()
	}
	return time.Now()
}

func (m *Manager) effectiveBatchGrace() time.Duration {
	if m.batchGrace > 0 {
		return m.batchGrace
	}
	return batchGraceDuration
}

// Status 为安装状态。
type Status struct {
	Installed  bool   `json:"installed"`
	Version    string `json:"version"`
	Path       string `json:"path"`
	OS         string `json:"os"`
	Arch       string `json:"arch"`
	Asset      string `json:"asset"`
	Installing bool   `json:"installing"`
}

// Release 为 GitHub Release 摘要。
type Release struct {
	Tag            string    `json:"tag"`
	Name           string    `json:"name"`
	PublishedAt    time.Time `json:"publishedAt"`
	AssetAvailable bool      `json:"assetAvailable"`
}

func binName() string {
	if runtime.GOOS == "windows" {
		return "cfst.exe"
	}
	return "cfst"
}

// BinPath 返回二进制路径。
func (m *Manager) BinPath() string { return filepath.Join(m.Dir, binName()) }

// IPFile 返回 IP 段文件路径，kind 为 v4 或 v6。
func (m *Manager) IPFile(kind string) string {
	if kind == "v6" {
		return filepath.Join(m.Dir, "ipv6.txt")
	}
	return filepath.Join(m.Dir, "ip.txt")
}

func (m *Manager) defaultIPFile(kind string) string {
	return strings.TrimSuffix(m.IPFile(kind), ".txt") + ".default.txt"
}

// Installed 判断二进制是否存在。
func (m *Manager) Installed() bool {
	st, err := os.Stat(m.BinPath())
	return err == nil && !st.IsDir()
}

// Version 返回已安装版本。
func (m *Manager) Version() string {
	b, err := os.ReadFile(filepath.Join(m.Dir, "VERSION"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// Status 返回当前状态。
func (m *Manager) Status() Status {
	m.mu.Lock()
	installing := m.installing
	m.mu.Unlock()
	asset, _ := AssetName(runtime.GOOS, runtime.GOARCH, goarm())
	return Status{Installed: m.Installed(), Version: m.Version(), Path: m.BinPath(),
		OS: runtime.GOOS, Arch: runtime.GOARCH, Asset: asset, Installing: installing}
}

// goarm 读取编译时的 GOARM（仅 arm 架构有意义）。
func goarm() string {
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			if s.Key == "GOARM" {
				return strings.SplitN(s.Value, ",", 2)[0]
			}
		}
	}
	return "7"
}

// AssetName 返回对应平台的发布包文件名（与旧版 install.sh 规则一致）。
func AssetName(goos, goarch, arm string) (string, error) {
	var arch string
	switch goarch {
	case "amd64", "arm64", "386", "mips", "mipsle", "mips64", "mips64le":
		arch = goarch
	case "arm":
		if arm == "" {
			arm = "7"
		}
		arch = "armv" + arm
	default:
		return "", i18n.Errorf("不支持的 CPU 架构: %s", goarch)
	}
	switch goos {
	case "linux":
		return "cfst_linux_" + arch + ".tar.gz", nil
	case "windows", "darwin":
		return "cfst_" + goos + "_" + arch + ".zip", nil
	default:
		return "", i18n.Errorf("不支持的操作系统: %s", goos)
	}
}

// MirrorURL 按镜像规则改写 GitHub 下载地址：
// 含 {url} 时替换为完整地址（ghproxy 风格），否则替换 https://github.com 前缀。
func MirrorURL(mirror, rawURL string) string {
	mirror = strings.TrimSpace(mirror)
	if mirror == "" {
		return rawURL
	}
	if strings.Contains(mirror, "{url}") {
		return strings.ReplaceAll(mirror, "{url}", rawURL)
	}
	return strings.TrimRight(mirror, "/") + strings.TrimPrefix(rawURL, "https://github.com")
}

// Releases 查询 GitHub Releases。
func (m *Manager) Releases(ctx context.Context) ([]Release, error) {
	resp, err := httpx.Do(ctx, httpx.Request{URL: "https://api.github.com/repos/" + repo + "/releases?per_page=20",
		Header: map[string]string{"Accept": "application/vnd.github+json"}})
	if err != nil {
		return nil, i18n.Errorf("访问 GitHub API 失败: %w", err)
	}
	if !resp.OK() {
		if resp.Status == http.StatusForbidden && strings.Contains(strings.ToLower(string(resp.Body)), "rate limit") {
			return nil, i18n.New("GitHub API 请求频率受限，请稍后重试")
		}
		var apiErr struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(resp.Body, &apiErr) == nil && strings.TrimSpace(apiErr.Message) != "" {
			return nil, i18n.Errorf("GitHub API 返回 HTTP %d: %s", resp.Status, strings.TrimSpace(apiErr.Message))
		}
		return nil, i18n.Errorf("GitHub API 返回 HTTP %d: %s", resp.Status, httpx.Snippet(resp.Body))
	}
	var raw []struct {
		TagName     string    `json:"tag_name"`
		Name        string    `json:"name"`
		PublishedAt time.Time `json:"published_at"`
		Draft       bool      `json:"draft"`
		Prerelease  bool      `json:"prerelease"`
		Assets      []struct {
			Name string `json:"name"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(resp.Body, &raw); err != nil {
		return nil, err
	}
	asset, _ := AssetName(runtime.GOOS, runtime.GOARCH, goarm())
	var out []Release
	for _, r := range raw {
		if r.Draft {
			continue
		}
		ok := false
		for _, a := range r.Assets {
			if a.Name == asset {
				ok = true
			}
		}
		out = append(out, Release{Tag: r.TagName, Name: r.Name, PublishedAt: r.PublishedAt, AssetAvailable: ok})
	}
	return out, nil
}

// latestTag 获取最新版本号，失败时依次尝试 releases/latest 重定向与内置版本。
func (m *Manager) latestTag(ctx context.Context) string {
	resp, err := httpx.Do(ctx, httpx.Request{URL: "https://api.github.com/repos/" + repo + "/releases/latest", Retries: 1})
	if err == nil && resp.OK() {
		var r struct {
			TagName string `json:"tag_name"`
		}
		if json.Unmarshal(resp.Body, &r) == nil && r.TagName != "" {
			return r.TagName
		}
	}
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	req, _ := http.NewRequestWithContext(ctx, http.MethodHead, "https://github.com/"+repo+"/releases/latest", nil)
	if r, err := client.Do(req); err == nil {
		r.Body.Close()
		if loc := r.Header.Get("Location"); strings.Contains(loc, "/tag/") {
			return loc[strings.LastIndex(loc, "/")+1:]
		}
	}
	m.Log.Warn("无法获取 cfst 最新版本，使用内置版本", "version", FallbackVersion)
	return FallbackVersion
}

// Install 下载并安装指定版本（"latest" 或空表示最新）。
func (m *Manager) Install(ctx context.Context, version string) (string, error) {
	done, err := m.begin()
	if err != nil {
		return "", err
	}
	defer done()

	if version == "" || version == "latest" {
		version = m.latestTag(ctx)
	}
	asset, err := AssetName(runtime.GOOS, runtime.GOARCH, goarm())
	if err != nil {
		return "", err
	}
	raw := fmt.Sprintf("https://github.com/%s/releases/download/%s/%s", repo, version, asset)
	url := MirrorURL(m.Mirror(), raw)
	m.Log.Info("下载 cfst", "version", version, "url", url)

	dctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	resp, err := httpx.Do(dctx, httpx.Request{URL: url, Retries: 2})
	if err != nil {
		return "", i18n.Errorf("下载失败（国内网络建议在设置中配置 GitHub 镜像）: %w", err)
	}
	if !resp.OK() {
		return "", i18n.Errorf("下载失败: HTTP %d %s", resp.Status, url)
	}
	files, err := extract(asset, resp.Body)
	if err != nil {
		return "", i18n.Errorf("解压失败: %w", err)
	}
	if err := m.installFiles(files, version); err != nil {
		return "", err
	}
	m.Log.Info("cfst 安装完成", "version", version)
	return version, nil
}

// extract 从压缩包中取出所需文件（忽略目录层级）。
func extract(asset string, data []byte) (map[string][]byte, error) {
	want := map[string]string{"cfst": "bin", "cfst.exe": "bin", "CloudflareST": "bin", "CloudflareST.exe": "bin",
		"ip.txt": "ip.txt", "ipv6.txt": "ipv6.txt"}
	out := map[string][]byte{}
	take := func(name string, r io.Reader) error {
		key, ok := want[filepath.Base(name)]
		if !ok {
			return nil
		}
		b, err := io.ReadAll(io.LimitReader(r, MaxUploadSize+1))
		if err != nil {
			return err
		}
		if len(b) > MaxUploadSize {
			return i18n.Errorf("%s 超过 64MB", filepath.Base(name))
		}
		out[key] = b
		return nil
	}
	if strings.HasSuffix(asset, ".zip") {
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, err
		}
		for _, f := range zr.File {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			err = take(f.Name, rc)
			rc.Close()
			if err != nil {
				return nil, err
			}
		}
	} else {
		gz, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		tr := tar.NewReader(gz)
		for {
			h, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			if h.Typeflag == tar.TypeReg {
				if err := take(h.Name, tr); err != nil {
					return nil, err
				}
			}
		}
	}
	if out["bin"] == nil {
		return nil, i18n.New("压缩包中未找到 cfst 可执行文件")
	}
	return out, nil
}

func (m *Manager) installFiles(files map[string][]byte, version string) error {
	if err := os.MkdirAll(m.Dir, 0o755); err != nil {
		return err
	}
	// 先写临时文件再重命名，避免运行中的测速读到半个文件
	tmp := m.BinPath() + ".new"
	if err := os.WriteFile(tmp, files["bin"], 0o755); err != nil {
		return err
	}
	if err := os.Rename(tmp, m.BinPath()); err != nil {
		return i18n.Errorf("替换可执行文件失败，请确认无测速任务正在运行: %w", err)
	}
	m.ipMu.Lock()
	defer m.ipMu.Unlock()
	baselines := map[string][]byte{}
	if b, ok := files["ip.txt"]; ok {
		baselines["v4"] = b
	}
	if b, ok := files["ipv6.txt"]; ok {
		baselines["v6"] = b
	}
	m.ensureLegacyIPMigratedLocked(baselines)
	for _, kind := range []string{"v4", "v6"} {
		name := "ip.txt"
		if kind == "v6" {
			name = "ipv6.txt"
		}
		data, ok := files[name]
		if !ok || CountIPLines(string(data)) == 0 {
			continue
		}
		if err := writeAtomic(m.defaultIPFile(kind), data, 0o644); err != nil {
			return err
		}
	}
	if err := m.ensureIPFilesLocked(); err != nil {
		return err
	}
	return writeAtomic(filepath.Join(m.Dir, "VERSION"), []byte(version+"\n"), 0o644)
}

// writeAtomic 先写随机临时文件再重命名，避免并发写同一临时路径产生竞态。
func writeAtomic(path string, data []byte, perm os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmp)
		}
	}()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Chmod(perm); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// InstallFromDir 从预置目录（bundled 镜像）复制安装。
func (m *Manager) InstallFromDir(dir string) error {
	files := map[string][]byte{}
	for key, name := range map[string]string{"bin": "cfst", "ip.txt": "ip.txt", "ipv6.txt": "ipv6.txt"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			if key == "bin" {
				return err
			}
			continue
		}
		files[key] = b
	}
	version := "bundled"
	if b, err := os.ReadFile(filepath.Join(dir, "VERSION")); err == nil {
		version = strings.TrimSpace(string(b))
	}
	return m.installFiles(files, version)
}

// CountIPLines 统计非空且非注释（# 开头）的有效 IP 段行数。
func CountIPLines(s string) int {
	n := 0
	for _, l := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(l); t != "" && !strings.HasPrefix(t, "#") {
			n++
		}
	}
	return n
}

func normalizeIPText(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
}

func builtinDefaultIP(kind string) string {
	if kind == "v6" {
		return defaultIPv6
	}
	return defaultIPv4
}

// isLegacyUnmodifiedIPFile 判断自定义文件是否仅为旧版本自动复制的默认 IP 段副本。
func (m *Manager) isLegacyUnmodifiedIPFile(kind string, raw []byte) bool {
	cur := normalizeIPText(string(raw))
	if cur == "" {
		return true
	}
	if def, err := os.ReadFile(m.defaultIPFile(kind)); err == nil && cur == normalizeIPText(string(def)) {
		return true
	}
	return cur == normalizeIPText(builtinDefaultIP(kind))
}

func (m *Manager) ipMigrationMarker() string {
	return filepath.Join(m.Dir, ".ip-default-migrated")
}

// ensureIPFilesLocked 在缺少 cfst 自带默认 IP 段文件或文件无有效行时写入内置默认值。
// 调用方须持有 m.ipMu。
func (m *Manager) ensureIPFilesLocked() error {
	if err := os.MkdirAll(m.Dir, 0o755); err != nil {
		return err
	}
	for _, kind := range []string{"v4", "v6"} {
		defPath := m.defaultIPFile(kind)
		if b, err := os.ReadFile(defPath); err == nil && CountIPLines(string(b)) > 0 {
			continue
		}
		if err := writeAtomic(defPath, []byte(builtinDefaultIP(kind)), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// ensureIPFiles 在缺少 cfst 自带默认 IP 段文件或无有效行时写入内置默认值（不预填用户自定义文件）。
func (m *Manager) ensureIPFiles() error {
	m.ipMu.Lock()
	defer m.ipMu.Unlock()
	return m.ensureIPFilesLocked()
}

// ensureLegacyIPMigratedLocked 对旧版安装目录执行一次性迁移（调用方须持有 m.ipMu）：
// 若尚未写入迁移标记且 ip.txt / ipv6.txt 仅为未改动的默认 IP 段副本，自动清理以切换为默认留空模式；
// 并确保默认文件 *.default.txt 完整落盘，避免清空自定义后执行测速缺失默认文件。
func (m *Manager) ensureLegacyIPMigratedLocked(extraBaselines map[string][]byte) {
	if _, err := os.Stat(m.Dir); err != nil {
		return
	}
	marker := m.ipMigrationMarker()
	if _, err := os.Stat(marker); err == nil {
		return
	}
	for _, kind := range []string{"v4", "v6"} {
		customPath := m.IPFile(kind)
		raw, err := os.ReadFile(customPath)
		if err != nil {
			continue
		}
		matchesExtra := false
		if base, ok := extraBaselines[kind]; ok && normalizeIPText(string(raw)) == normalizeIPText(string(base)) {
			matchesExtra = true
		}
		if m.isLegacyUnmodifiedIPFile(kind, raw) || matchesExtra {
			defPath := m.defaultIPFile(kind)
			if existing, readErr := os.ReadFile(defPath); (readErr != nil || CountIPLines(string(existing)) == 0) && CountIPLines(string(raw)) > 0 {
				_ = writeAtomic(defPath, raw, 0o644)
			}
			_ = os.Remove(customPath)
		}
	}
	_ = m.ensureIPFilesLocked()
	_ = writeAtomic(marker, []byte("1\n"), 0o644)
}

// resolveDefaultIPFile 返回默认来源（ipSource=default）应使用的 IP 段文件路径。
// 优先返回有效的用户自定义文件，否则自动兜底并返回 cfst 自带默认文件。
func (m *Manager) resolveDefaultIPFile(kind string) (string, error) {
	m.ipMu.Lock()
	defer m.ipMu.Unlock()
	m.ensureLegacyIPMigratedLocked(nil)
	customFile := m.IPFile(kind)
	if b, err := os.ReadFile(customFile); err == nil && CountIPLines(string(b)) > 0 {
		return customFile, nil
	}
	defFile := m.defaultIPFile(kind)
	if b, err := os.ReadFile(defFile); err == nil && CountIPLines(string(b)) > 0 {
		return defFile, nil
	}
	if err := m.ensureIPFilesLocked(); err != nil {
		return "", err
	}
	if b, err := os.ReadFile(defFile); err == nil && CountIPLines(string(b)) > 0 {
		return defFile, nil
	}
	return "", fmt.Errorf("IP 段文件不存在: %s", defFile)
}

// ReadIPFile 读取用户自定义 IP 段文件；未配置或无有效行时返回空串（表示使用 cfst 自带 IP 段）。
func (m *Manager) ReadIPFile(kind string) (string, error) {
	m.ipMu.Lock()
	defer m.ipMu.Unlock()
	m.ensureLegacyIPMigratedLocked(nil)
	b, err := os.ReadFile(m.IPFile(kind))
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if CountIPLines(string(b)) == 0 {
		return "", nil
	}
	return string(b), nil
}

// ReadDefaultIPFile 读取 cfst 自带的默认 IP 段；未落盘默认文件时回退内置官方 IP 段。
func (m *Manager) ReadDefaultIPFile(kind string) (string, error) {
	m.ipMu.Lock()
	defer m.ipMu.Unlock()
	m.ensureLegacyIPMigratedLocked(nil)
	b, err := os.ReadFile(m.defaultIPFile(kind))
	if err == nil && CountIPLines(string(b)) > 0 {
		return string(b), nil
	}
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	return builtinDefaultIP(kind), nil
}

// WriteIPFile 保存用户自定义 IP 段文件；内容无有效行时清空自定义文件并恢复使用 cfst 自带 IP 段。
func (m *Manager) WriteIPFile(kind, content string) error {
	m.ipMu.Lock()
	defer m.ipMu.Unlock()
	if err := os.MkdirAll(m.Dir, 0o755); err != nil {
		return err
	}
	m.ensureLegacyIPMigratedLocked(nil)
	if CountIPLines(content) == 0 {
		if err := os.Remove(m.IPFile(kind)); err != nil && !os.IsNotExist(err) {
			return err
		}
		return m.ensureIPFilesLocked()
	}
	content = strings.ReplaceAll(content, "\r\n", "\n")
	if !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	return writeAtomic(m.IPFile(kind), []byte(content), 0o644)
}

// ResetIPFile 清空用户自定义 IP 段，恢复使用 cfst 自带默认 IP 段。
func (m *Manager) ResetIPFile(kind string) (string, error) {
	m.ipMu.Lock()
	defer m.ipMu.Unlock()
	m.ensureLegacyIPMigratedLocked(nil)
	if err := os.Remove(m.IPFile(kind)); err != nil && !os.IsNotExist(err) {
		return "", err
	}
	if _, err := os.Stat(m.Dir); err == nil {
		if err := m.ensureIPFilesLocked(); err != nil {
			return "", err
		}
	}
	return "", nil
}
