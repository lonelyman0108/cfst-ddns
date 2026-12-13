package cfst

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/lonelyman0108/cfst-ddns/internal/store"
)

// Output 接收运行输出。
type Output interface {
	Line(s string)
	Progress(s string)
}

// RunOptions 为一次测速（单一 IP 类型）的参数。
type RunOptions struct {
	IPType  string // v4 / v6
	IPs     []string
	Config  store.SpeedTestConfig
	WorkDir string // 临时文件目录
	Tag     string // 临时文件名前缀
	// DownloadBudget 限制两阶段下载测速阶段的墙钟时间预算；<= 0 时使用 Config.EffectiveDownloadBudget()。
	DownloadBudget time.Duration
	// AfterPing 在两阶段测速完成全量延迟筛选后调用；返回非 nil 错误时立即中止，不进入下载测速阶段。
	AfterPing func([]store.SpeedResult) error
}

// BuildArgs 生成 cfst 参数。ipFile/outFile 由调用方提供。
// 附加参数放在前面，必须由程序控制的参数（-f/-o/-p）放在最后以覆盖同名参数。
func BuildArgs(c store.SpeedTestConfig, ipFile, outFile string) ([]string, error) {
	return buildArgs(c, nil, ipFile, outFile)
}

// BuildArgsForIPs 生成只测试指定 IP 的 cfst 参数。
func BuildArgsForIPs(c store.SpeedTestConfig, ips []string, outFile string) ([]string, error) {
	ips, err := normalizeIPs(ips)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, errors.New("精确 IP 列表为空")
	}
	return buildArgs(c, ips, "", outFile)
}

func normalizeIPs(ips []string) ([]string, error) {
	seen := make(map[string]struct{}, len(ips))
	out := make([]string, 0, len(ips))
	for _, raw := range ips {
		ip := strings.TrimSpace(raw)
		if ip == "" {
			continue
		}
		parsed := net.ParseIP(ip)
		if parsed == nil {
			return nil, fmt.Errorf("无效的 IP 地址: %s", ip)
		}
		ip = parsed.String()
		if _, ok := seen[ip]; ok {
			continue
		}
		seen[ip] = struct{}{}
		out = append(out, ip)
	}
	return out, nil
}

func buildArgs(c store.SpeedTestConfig, ips []string, ipFile, outFile string) ([]string, error) {
	var args []string
	extra, err := SplitArgs(c.ExtraArgs)
	if err != nil {
		return nil, err
	}
	if ips != nil {
		if err := validateExactExtraArgs(extra); err != nil {
			return nil, err
		}
	}
	args = append(args, extra...)
	intArg := func(flag string, v, def int) {
		if v > 0 && v != def {
			args = append(args, flag, strconv.Itoa(v))
		}
	}
	intArg("-n", c.Threads, 200)
	intArg("-t", c.PingTimes, 4)
	intArg("-dn", c.DownloadCount, 10)
	intArg("-dt", c.DownloadTime, 10)
	intArg("-tp", c.Port, 443)
	if u := strings.TrimSpace(c.URL); u != "" {
		args = append(args, "-url", u)
	}
	// 经代理测速时 TCP 握手由本地代理完成，只有 HTTPing 能测到真实链路延迟
	if c.Httping || c.IsProxy() {
		args = append(args, "-httping")
		if c.HttpingCode > 0 {
			args = append(args, "-httping-code", strconv.Itoa(c.HttpingCode))
		}
		if colo := strings.ReplaceAll(strings.TrimSpace(c.CFColo), " ", ""); colo != "" {
			args = append(args, "-cfcolo", strings.ToUpper(colo))
		}
	}
	intArg("-tl", c.MaxLatency, 9999)
	if c.MinLatency > 0 {
		args = append(args, "-tll", strconv.Itoa(c.MinLatency))
	}
	if c.MaxLossRate >= 0 && c.MaxLossRate < 1 {
		args = append(args, "-tlr", strconv.FormatFloat(c.MaxLossRate, 'f', -1, 64))
	}
	if c.MinSpeed > 0 {
		args = append(args, "-sl", strconv.FormatFloat(c.MinSpeed, 'f', -1, 64))
	}
	if c.DisableDownload {
		args = append(args, "-dd")
	}
	if c.AllIP {
		args = append(args, "-allip")
	}
	if len(ips) > 0 {
		args = append(args, "-ip", strings.Join(ips, ","))
	} else {
		args = append(args, "-f", ipFile)
	}
	args = append(args, "-o", outFile, "-p", "0")
	return args, nil
}

// Exact probes reject controlled flags and positional arguments: Go's flag parser stops
// at a positional, so appending our own flags is insufficient protection.
func validateExactExtraArgs(args []string) error {
	values := map[string]bool{"n": true, "t": true, "dn": true, "dt": true, "tp": true, "url": true, "httping-code": true, "cfcolo": true, "tl": true, "tll": true, "tlr": true, "sl": true}
	bools := map[string]bool{"debug": true, "dd": true, "allip": true, "httping": true}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") {
			return fmt.Errorf("精确 IP 模式不允许附加位置参数: %s", arg)
		}
		name, _, assigned := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		if bools[name] {
			continue
		}
		if !values[name] {
			return fmt.Errorf("精确 IP 模式不允许附加参数: %s", arg)
		}
		if !assigned {
			i++
			if i >= len(args) {
				return fmt.Errorf("附加参数缺少值: %s", arg)
			}
		}
	}
	return nil
}

var (
	cfstValueFlags = map[string]bool{
		"n": true, "t": true, "dn": true, "dt": true, "tp": true, "url": true,
		"httping-code": true, "cfcolo": true, "tl": true, "tll": true, "tlr": true,
		"sl": true, "p": true, "f": true, "ip": true, "o": true,
	}
	cfstBoolFlags = map[string]bool{
		"debug": true, "dd": true, "allip": true, "httping": true, "v": true, "h": true,
	}
	healthProbeStripFlags = map[string]bool{
		"f": true, "ip": true, "o": true, "p": true,
		"tl": true, "tll": true, "tlr": true, "sl": true,
		"dd": true, "dn": true, "allip": true, "v": true, "h": true,
	}
	healthRunStripFlags = map[string]bool{
		"f": true, "ip": true, "o": true, "p": true,
		"tl": true, "tll": true, "tlr": true, "sl": true,
		"dd": true, "dn": true, "v": true, "h": true,
	}
	pingStageStripFlags = map[string]bool{
		"dd": true, "sl": true,
	}
	downloadBatchStripFlags = map[string]bool{
		"dd": true, "allip": true, "dn": true, "dt": true, "sl": true,
		"f": true, "ip": true, "o": true, "p": true,
	}
)

const (
	batchTargetWindow     = 200 * time.Second
	minBatchSize          = 5
	maxBatchSize          = 20
	batchGraceDuration    = 30 * time.Second
	parentDeadlineReserve = 5 * time.Minute
)

type effectiveParams struct {
	disableDownload bool
	minSpeed        float64
	downloadCount   int
	downloadTime    int
	debug           bool
}

func trimFlagPrefix(arg string) (string, bool) {
	if strings.HasPrefix(arg, "--") && len(arg) > 2 && arg[2] != '-' {
		return arg[2:], true
	}
	if strings.HasPrefix(arg, "-") && len(arg) > 1 && arg[1] != '-' {
		return arg[1:], true
	}
	return "", false
}

// effectiveDownloadParams 按 buildArgs 的实际覆盖顺序解析出最终生效的下载测速关键参数。
func effectiveDownloadParams(c store.SpeedTestConfig) (effectiveParams, error) {
	p := effectiveParams{downloadCount: 10, downloadTime: 10}
	extra, err := SplitArgs(c.ExtraArgs)
	if err != nil {
		return p, err
	}
	for i := 0; i < len(extra); i++ {
		arg := extra[i]
		if arg == "--" {
			break
		}
		trimmed, ok := trimFlagPrefix(arg)
		if !ok {
			break
		}
		name, val, assigned := strings.Cut(trimmed, "=")
		switch {
		case cfstBoolFlags[name]:
			b := true
			if assigned {
				if parsed, err := strconv.ParseBool(val); err == nil {
					b = parsed
				}
			}
			switch name {
			case "dd":
				p.disableDownload = b
			case "debug":
				p.debug = b
			}
		case cfstValueFlags[name]:
			if !assigned {
				if i+1 >= len(extra) {
					continue
				}
				i++
				val = extra[i]
			}
			switch name {
			case "sl":
				if f, err := strconv.ParseFloat(val, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
					p.minSpeed = f
				}
			case "dn":
				if v, err := strconv.Atoi(val); err == nil {
					p.downloadCount = v
				}
			case "dt":
				if v, err := strconv.Atoi(val); err == nil {
					p.downloadTime = v
				}
			}
		default:
			// 未知扩展参数：若未用 = 赋值且后跟非 - 开头的取值，一并跳过，避免误截断后续已知参数
			if !assigned && i+1 < len(extra) && !strings.HasPrefix(extra[i+1], "-") {
				i++
			}
		}
	}
	if c.DownloadCount > 0 && c.DownloadCount != 10 {
		p.downloadCount = c.DownloadCount
	}
	if c.DownloadTime > 0 && c.DownloadTime != 10 {
		p.downloadTime = c.DownloadTime
	}
	if c.MinSpeed > 0 {
		p.minSpeed = c.MinSpeed
	}
	if c.DisableDownload {
		p.disableDownload = true
	}
	if p.downloadCount <= 0 {
		p.downloadCount = 10
	}
	if p.downloadTime <= 0 {
		p.downloadTime = 10
	}
	return p, nil
}

// stripExtraFlags 仅剔除指定 cfst 参数，其余参数（含未知扩展参数）原样保留。
func stripExtraFlags(raw string, strip map[string]bool) (string, error) {
	args, err := SplitArgs(raw)
	if err != nil {
		return "", err
	}
	var kept []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			for ; i < len(args); i++ {
				kept = append(kept, quoteArg(args[i]))
			}
			break
		}
		trimmed, ok := trimFlagPrefix(arg)
		if !ok {
			for ; i < len(args); i++ {
				kept = append(kept, quoteArg(args[i]))
			}
			break
		}
		name, _, assigned := strings.Cut(trimmed, "=")
		if strip[name] {
			if cfstValueFlags[name] && !assigned && i+1 < len(args) {
				i++
			}
			continue
		}
		kept = append(kept, quoteArg(arg))
		if cfstValueFlags[name] && !assigned && i+1 < len(args) {
			i++
			kept = append(kept, quoteArg(args[i]))
		} else if !cfstBoolFlags[name] && !cfstValueFlags[name] && !assigned && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
			// 未知扩展参数若后跟非 - 开头取值，视为其值一并保留，防止被误判为位置参数截断后续参数剥离
			i++
			kept = append(kept, quoteArg(args[i]))
		}
	}
	return strings.Join(kept, " "), nil
}

func calcBatchSize(downloadTimeSec int) int {
	if downloadTimeSec <= 0 {
		downloadTimeSec = 10
	}
	n := int(batchTargetWindow / (time.Duration(downloadTimeSec) * time.Second))
	return max(minBatchSize, min(maxBatchSize, n))
}

func formatChineseDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	d = d.Round(time.Second)
	mins := int(d / time.Minute)
	secs := int((d % time.Minute) / time.Second)
	switch {
	case mins > 0 && secs > 0:
		return fmt.Sprintf("%d 分 %d 秒", mins, secs)
	case mins > 0:
		return fmt.Sprintf("%d 分钟", mins)
	default:
		return fmt.Sprintf("%d 秒", secs)
	}
}

// FilterHealthExtraArgs strips conflicting flags from ExtraArgs for health probes or health-triggered runs.
func FilterHealthExtraArgs(raw string, probeOnly bool) string {
	if probeOnly {
		return FilterExtraArgs(raw, healthProbeStripFlags)
	}
	return FilterExtraArgs(raw, healthRunStripFlags)
}

// FilterExtraArgs retains known cfst flags not in strip, safely re-quoting values for SplitArgs.
func FilterExtraArgs(raw string, strip map[string]bool) string {
	args, err := SplitArgs(raw)
	if err != nil {
		return ""
	}
	var kept []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" || !strings.HasPrefix(arg, "-") {
			break
		}
		name, _, assigned := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		switch {
		case cfstBoolFlags[name]:
			if !strip[name] {
				kept = append(kept, quoteArg(arg))
			}
		case cfstValueFlags[name]:
			if strip[name] {
				if !assigned && i+1 < len(args) {
					i++
				}
				continue
			}
			kept = append(kept, quoteArg(arg))
			if !assigned && i+1 < len(args) {
				i++
				kept = append(kept, quoteArg(args[i]))
			}
		}
	}
	return strings.Join(kept, " ")
}

func quoteArg(s string) string {
	if s == "" {
		return `""`
	}
	if !strings.ContainsAny(s, " \t\n\r\"'") {
		return s
	}
	if !strings.ContainsRune(s, '"') {
		return `"` + s + `"`
	}
	if !strings.ContainsRune(s, '\'') {
		return `'` + s + `'`
	}
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		if r == '"' {
			b.WriteString(`"'"'"`)
		} else {
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// SplitArgs 按空白拆分参数，支持单/双引号。
func SplitArgs(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	var quote rune
	has := false
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote, has = r, true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if has {
				out = append(out, cur.String())
				cur.Reset()
				has = false
			}
		default:
			cur.WriteRune(r)
			has = true
		}
	}
	if quote != 0 {
		return nil, errors.New("附加参数中的引号未闭合")
	}
	if has {
		out = append(out, cur.String())
	}
	return out, nil
}

// Run 执行一次测速并返回结果（按 cfst 排序）。
// 当非精确 IP 模式且启用下载测速并设置了速度下限（-sl > 0）时，自动采用两阶段有界分批测速：
// 阶段 1 用 -dd 完成全量延迟筛选；阶段 2 在时间预算内按小批次运行下载测速并逐批回收达标 IP，
// 避免凑不满 -dn 导致长时间扫描超时后丢失全部结果。
func (m *Manager) Run(ctx context.Context, opt RunOptions, out Output) ([]store.SpeedResult, error) {
	if m.isInstalling() {
		return nil, errors.New("cfst 正在安装，请稍后")
	}
	if !m.Installed() {
		return nil, errors.New("cfst 未安装，请先在「cfst 管理」中安装")
	}
	if err := os.MkdirAll(opt.WorkDir, 0o755); err != nil {
		return nil, err
	}
	if opt.IPs != nil {
		return m.runOnce(ctx, opt.IPType, opt.IPs, "", opt.Config, opt.WorkDir, opt.Tag, out)
	}

	eff, err := effectiveDownloadParams(opt.Config)
	if err != nil {
		return nil, err
	}
	ipFile, cleanupIP, err := m.prepareIPFile(opt)
	if err != nil {
		return nil, err
	}
	if cleanupIP != nil {
		defer cleanupIP()
	}

	if eff.disableDownload || eff.minSpeed <= 0 {
		return m.runOnce(ctx, opt.IPType, nil, ipFile, opt.Config, opt.WorkDir, opt.Tag, out)
	}
	return m.runTwoStage(ctx, opt, ipFile, eff, out)
}

func (m *Manager) prepareIPFile(opt RunOptions) (string, func(), error) {
	ipFile := m.IPFile(opt.IPType)
	if opt.Config.IPSource == "custom" {
		ranges := opt.Config.IPv4Ranges
		if opt.IPType == "v6" {
			ranges = opt.Config.IPv6Ranges
		}
		ranges = strings.TrimSpace(strings.NewReplacer(",", "\n", "，", "\n").Replace(ranges))
		if ranges == "" {
			return "", nil, fmt.Errorf("自定义 IP 段（%s）为空", opt.IPType)
		}
		ipFile = filepath.Join(opt.WorkDir, fmt.Sprintf("%s-%s-ip.txt", opt.Tag, opt.IPType))
		if err := os.WriteFile(ipFile, []byte(ranges+"\n"), 0o644); err != nil {
			return "", nil, err
		}
		return ipFile, func() { _ = os.Remove(ipFile) }, nil
	}
	if _, err := os.Stat(ipFile); err != nil {
		return "", nil, fmt.Errorf("IP 段文件不存在: %s", ipFile)
	}
	return ipFile, nil, nil
}

func (m *Manager) runTwoStage(ctx context.Context, opt RunOptions, ipFile string, eff effectiveParams, out Output) ([]store.SpeedResult, error) {
	budget := opt.DownloadBudget
	if budget <= 0 {
		budget = opt.Config.EffectiveDownloadBudget()
	}

	// 阶段 1：全量延迟筛选（-dd），获取按丢包率与延迟排好序的候选 IP
	pingExtra, err := stripExtraFlags(opt.Config.ExtraArgs, pingStageStripFlags)
	if err != nil {
		return nil, err
	}
	pingCfg := opt.Config
	pingCfg.DisableDownload = true
	pingCfg.MinSpeed = 0
	pingCfg.ExtraArgs = pingExtra

	out.Line(fmt.Sprintf("已配置速度下限（%.2f MB/s），启用两阶段分批测速（下载阶段时间预算: %s）", eff.minSpeed, formatChineseDuration(budget)))
	out.Line("── 阶段 1：全量延迟筛选 ──")
	pingRes, err := m.runOnce(ctx, opt.IPType, nil, ipFile, pingCfg, opt.WorkDir, opt.Tag+"-ping", out)
	if err != nil {
		return nil, err
	}
	if len(pingRes) == 0 {
		return nil, nil
	}
	if opt.AfterPing != nil {
		if err := opt.AfterPing(pingRes); err != nil {
			return nil, err
		}
	}

	// 提取阶段 1 排好序且去重后的候选 IP
	candidates := make([]string, 0, len(pingRes))
	seenCand := make(map[string]struct{}, len(pingRes))
	for _, r := range pingRes {
		if r.IP == "" {
			continue
		}
		if _, ok := seenCand[r.IP]; ok {
			continue
		}
		seenCand[r.IP] = struct{}{}
		candidates = append(candidates, r.IP)
	}
	if len(candidates) == 0 {
		return nil, nil
	}

	// 阶段 2：按时间预算小批次下载测速并逐批回收达标 IP
	dlExtra, err := stripExtraFlags(opt.Config.ExtraArgs, downloadBatchStripFlags)
	if err != nil {
		return nil, err
	}
	dlCfg := opt.Config
	dlCfg.DisableDownload = false
	dlCfg.AllIP = false
	dlCfg.MinSpeed = eff.minSpeed
	dlCfg.DownloadTime = eff.downloadTime
	dlCfg.ExtraArgs = dlExtra

	targetCount := eff.downloadCount
	dt := time.Duration(eff.downloadTime) * time.Second
	baseBatchSize := calcBatchSize(eff.downloadTime)
	// 进入阶段 2 时扣除阶段 1 耗时，确保不超过父 context 预留安全余量后的剩余时间
	parentDL, hasParentDL := ctx.Deadline()
	if hasParentDL {
		if parentRem := time.Until(parentDL); parentRem > parentDeadlineReserve {
			if safeRem := parentRem - parentDeadlineReserve; safeRem < budget {
				budget = safeRem
			}
		}
	}
	deadline := m.currentTime().Add(budget)

	out.Line(fmt.Sprintf("── 阶段 2：分批下载测速（候选: %d 个，目标: %d 个，下限: %.2f MB/s，时间预算: %s） ──",
		len(candidates), targetCount, eff.minSpeed, formatChineseDuration(budget)))

	collected := make([]store.SpeedResult, 0, targetCount)
	seenCollected := make(map[string]struct{}, targetCount)
	offset := 0
	batchNo := 0
	stoppedByBudget := false

	for offset < len(candidates) && len(collected) < targetCount {
		// 父 context 已取消或过期时绝不吞错，避免下游（协议验证 / DNS 同步）复用已过期 ctx 报错
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}

		remainingBudget := deadline.Sub(m.currentTime())
		remainingCand := len(candidates) - offset
		size := min(baseBatchSize, remainingCand)
		maxByTime := int(remainingBudget / dt)
		if batchNo == 0 {
			if maxByTime <= 0 {
				size = 1
			} else if maxByTime < size {
				size = maxByTime
			}
		} else {
			if remainingBudget <= 0 || maxByTime <= 0 {
				stoppedByBudget = true
				break
			}
			if maxByTime < size {
				size = maxByTime
			}
		}

		batchNo++
		startIdx := offset
		batchIPs := candidates[startIdx : startIdx+size]
		offset += size
		remainingNeed := targetCount - len(collected)

		batchCfg := dlCfg
		batchCfg.DownloadCount = remainingNeed

		out.Line(fmt.Sprintf("下载测速第 %d 批（候选 %d–%d / %d，本批 %d 个，已达标 %d / %d，剩余预算 %s）",
			batchNo, startIdx+1, offset, len(candidates), size, len(collected), targetCount, formatChineseDuration(remainingBudget)))

		// 为单批设置独立硬超时，防止单批挂死并保证留给下游验证与 DNS 同步的父 ctx 仍健康
		batchTimeout := time.Duration(size)*dt + m.effectiveBatchGrace()
		if hasParentDL {
			if parentRem := time.Until(parentDL); parentRem > parentDeadlineReserve {
				if parentSafe := parentRem - parentDeadlineReserve; parentSafe < batchTimeout {
					batchTimeout = parentSafe
				}
			}
		}
		batchCtx, batchCancel := context.WithTimeout(ctx, batchTimeout)
		batchRes, err := m.runBatch(batchCtx, opt, batchCfg, batchIPs, batchNo, out)
		batchErr := batchCtx.Err()
		batchCancel()
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if errors.Is(batchErr, context.DeadlineExceeded) {
				if len(collected) > 0 {
					stoppedByBudget = true
					out.Line(fmt.Sprintf("! 第 %d 批下载测速超时，保留此前已测出的 %d 个达标 IP", batchNo, len(collected)))
					break
				}
				if deadline.Sub(m.currentTime()) <= 0 {
					stoppedByBudget = true
					break
				}
				out.Line(fmt.Sprintf("! 第 %d 批下载测速超时，继续尝试下一批候选", batchNo))
				continue
			}
			return nil, err
		}

		batchQualified := 0
		for _, r := range batchRes {
			// cfst 开启 -debug 且本批 0 达标时会把未达标 IP 全部写入 CSV，不能误计为达标结果
			// CSV 速度保留两位小数（float32 舍入），允许 0.005 容差防边界误杀
			if eff.debug && r.Speed+0.005 < eff.minSpeed {
				continue
			}
			if _, ok := seenCollected[r.IP]; ok {
				continue
			}
			seenCollected[r.IP] = struct{}{}
			collected = append(collected, r)
			batchQualified++
		}
		out.Line(fmt.Sprintf("第 %d 批完成：本批达标 %d 个，累计达标 %d / %d（已扫描 %d / %d）",
			batchNo, batchQualified, len(collected), targetCount, offset, len(candidates)))
	}

	switch {
	case stoppedByBudget && len(collected) > 0:
		out.Line(fmt.Sprintf("! 已达下载测速时间预算（%s），扫描 %d / %d 个候选，保留已找到的 %d 个达标 IP",
			formatChineseDuration(budget), offset, len(candidates), len(collected)))
	case stoppedByBudget:
		out.Line(fmt.Sprintf("! 已达下载测速时间预算（%s），扫描 %d / %d 个候选，未找到满足速度下限的 IP",
			formatChineseDuration(budget), offset, len(candidates)))
	case len(collected) >= targetCount:
		out.Line(fmt.Sprintf("✓ 下载测速完成：扫描 %d / %d 个候选，已凑够 %d 个达标 IP", offset, len(candidates), targetCount))
	default:
		out.Line(fmt.Sprintf("下载测速完成：扫描全部 %d 个候选，共找到 %d 个达标 IP", len(candidates), len(collected)))
	}

	if len(collected) == 0 {
		return nil, nil
	}
	sort.SliceStable(collected, func(i, j int) bool {
		if collected[i].Speed != collected[j].Speed {
			return collected[i].Speed > collected[j].Speed
		}
		if collected[i].LossRate != collected[j].LossRate {
			return collected[i].LossRate < collected[j].LossRate
		}
		return collected[i].Latency < collected[j].Latency
	})
	if len(collected) > targetCount {
		collected = collected[:targetCount]
	}
	for i := range collected {
		collected[i].Rank = i + 1
	}
	return collected, nil
}

func (m *Manager) runBatch(ctx context.Context, opt RunOptions, cfg store.SpeedTestConfig, ips []string, batchNo int, out Output) ([]store.SpeedResult, error) {
	batchTag := fmt.Sprintf("%s-b%d", opt.Tag, batchNo)
	batchIPFile := filepath.Join(opt.WorkDir, fmt.Sprintf("%s-%s-ip.txt", batchTag, opt.IPType))
	if err := os.WriteFile(batchIPFile, []byte(strings.Join(ips, "\n")+"\n"), 0o644); err != nil {
		return nil, err
	}
	defer os.Remove(batchIPFile)
	return m.runOnce(ctx, opt.IPType, nil, batchIPFile, cfg, opt.WorkDir, batchTag, out)
}

func (m *Manager) runOnce(ctx context.Context, ipType string, ips []string, ipFile string, cfg store.SpeedTestConfig, workDir, tag string, out Output) ([]store.SpeedResult, error) {
	outFile := filepath.Join(workDir, fmt.Sprintf("%s-%s.csv", tag, ipType))
	_ = os.Remove(outFile)
	defer os.Remove(outFile)

	var args []string
	var err error
	if ips != nil {
		args, err = BuildArgsForIPs(cfg, ips, outFile)
	} else {
		args, err = BuildArgs(cfg, ipFile, outFile)
	}
	if err != nil {
		return nil, err
	}
	out.Line("$ cfst " + strings.Join(args, " "))

	cmd := exec.CommandContext(ctx, m.BinPath(), args...)
	cmd.Dir = m.Dir
	cmd.Env = withoutProxyEnv(os.Environ())
	cmd.WaitDelay = 5 * time.Second
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("启动 cfst 失败: %w", err)
	}
	done := make(chan struct{})
	go func() {
		pump(pr, out)
		close(done)
	}()
	err = cmd.Wait()
	pw.Close()
	<-done
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, fmt.Errorf("cfst 异常退出: %w", err)
	}
	f, err := os.ReadFile(outFile)
	if err != nil {
		// 没有任何 IP 满足条件时 cfst 不会生成文件
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("读取测速结果失败: %w", err)
	}
	return ParseCSV(f, ipType)
}

// withoutProxyEnv 去掉代理环境变量，测速必须直接连到被测 IP。
func withoutProxyEnv(env []string) []string {
	out := env[:0:0]
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		switch strings.ToUpper(k) {
		case "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY":
			continue
		}
		out = append(out, kv)
	}
	return out
}

var (
	ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
	// barStart 匹配 cfst 进度条开头的计数器，如 "12 / 64 ["
	barStart = regexp.MustCompile(`\d+ / \d+ \[`)
)

// lastBar 在多个进度条首尾相接时只保留最后一个。
// cfst 使用的 pb/v3 在输出不是终端时不加 \r，每 200ms 直接追加一整条进度条。
func lastBar(s string) string {
	locs := barStart.FindAllStringIndex(s, -1)
	if len(locs) > 1 {
		return s[locs[len(locs)-1][0]:]
	}
	return s
}

func clean(s string) string {
	return strings.TrimSpace(lastBar(ansi.ReplaceAllString(s, "")))
}

// barTail 匹配进度条「]」之后以多个空格隔开的下一段文字。
var barTail = regexp.MustCompile(`^(.*?\][^\n]*?)\s{2,}(\S.*)$`)

// splitBarLine 拆开首尾相接的「最后一条进度条 + 下一行日志」。
// cfst 结束进度条时不换行，紧接着输出的提示（如「开始下载测速」）会与之同处一行。
// 只有后半段含文字时才拆分，避免把进度条尾部的纯数字当成新行。
func splitBarLine(s string) []string {
	if !barStart.MatchString(s) {
		return []string{s}
	}
	m := barTail.FindStringSubmatch(s)
	if m == nil || !strings.ContainsFunc(m[2], unicode.IsLetter) {
		return []string{s}
	}
	return []string{strings.TrimSpace(m[1]), m[2]}
}

// pump 把输出拆分为日志行与进度行：以 \n 结尾的是日志；以 \r 结尾，
// 或暂时没有换行的尾部（非终端模式下的进度条）作为进度行，限流推送。
func pump(r io.Reader, out Output) {
	var buf []byte
	var last time.Time
	progress := func(s string) {
		if s = clean(s); s != "" && time.Since(last) >= 300*time.Millisecond {
			last = time.Now()
			out.Progress(s)
		}
	}
	chunk := make([]byte, 32*1024)
	for {
		n, err := r.Read(chunk)
		buf = append(buf, chunk[:n]...)
		for {
			i := bytes.IndexAny(buf, "\r\n")
			if i < 0 {
				break
			}
			seg := string(buf[:i])
			if buf[i] == '\n' {
				if line := clean(seg); line != "" {
					for _, l := range splitBarLine(line) {
						out.Line(l)
					}
				}
			} else {
				progress(seg)
			}
			buf = buf[i+1:]
		}
		if err != nil {
			if line := clean(string(buf)); line != "" {
				out.Line(line)
			}
			return
		}
		if len(buf) > 0 && barStart.Match(buf) {
			progress(string(buf))
			// 无换行的进度条会不断累积，只保留最后一条
			if len(buf) > 16*1024 {
				buf = []byte(lastBar(string(buf)))
			}
		}
	}
}

// ParseCSV 解析 cfst 结果文件（兼容 6 列与带地区码的 7 列格式）。
func ParseCSV(data []byte, ipType string) ([]store.SpeedResult, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("解析测速结果失败: %w", err)
	}
	if len(rows) == 0 || len(rows[0]) < 6 {
		return nil, errors.New("测速结果 CSV 缺少表头")
	}
	var out []store.SpeedResult
	for i, row := range rows {
		if i == 0 {
			continue
		}
		if len(row) < 6 {
			return nil, fmt.Errorf("测速结果第 %d 行不完整", i+1)
		}
		metrics := make([]float64, 5)
		for j := range metrics {
			value, err := strconv.ParseFloat(strings.TrimSpace(row[j+1]), 64)
			if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
				return nil, fmt.Errorf("测速结果第 %d 行包含无效指标", i+1)
			}
			metrics[j] = value
		}
		ip := net.ParseIP(strings.TrimSpace(row[0]))
		if ip == nil {
			return nil, fmt.Errorf("测速结果第 %d 行包含无效 IP", i+1)
		}
		res := store.SpeedResult{IPType: ipType, Rank: len(out) + 1, IP: ip.String(),
			Sent: int(metrics[0]), Received: int(metrics[1]), LossRate: metrics[2], Latency: metrics[3], Speed: metrics[4]}
		if len(row) > 6 {
			res.Colo = strings.TrimSpace(row[6])
		}
		if res.IP != "" {
			out = append(out, res)
		}
	}
	return out, nil
}
