// Package engine 负责任务执行：测速 → 选 IP → 同步 DNS → 通知 → 写历史。
package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/lonelyman0108/cfst-ddns/internal/cfst"
	"github.com/lonelyman0108/cfst-ddns/internal/i18n"
	"github.com/lonelyman0108/cfst-ddns/internal/logbus"
	"github.com/lonelyman0108/cfst-ddns/internal/netcheck"
	"github.com/lonelyman0108/cfst-ddns/internal/provider"
	"github.com/lonelyman0108/cfst-ddns/internal/store"
	"github.com/lonelyman0108/cfst-ddns/internal/verify"
	"gorm.io/gorm"
)

// ErrBusy 表示任务已在队列或运行中。
var ErrBusy = i18n.New("该任务已在执行队列中")

// Engine 串行执行任务（多个测速同时运行会互相抢占带宽，结果失真）。
type Engine struct {
	Store   *store.Store
	CFST    *cfst.Manager
	Hub     *logbus.Hub
	Log     *slog.Logger
	TempDir string
	// Probe 为测速前的网络自检，测试中可替换
	Probe           func(ctx context.Context, ipTypes []string, canary bool) []store.NetworkProbe
	ProviderFactory ProviderFactory
	HealthProbe     HealthProbe
	VerifyProbe     func(context.Context, string, store.VerifyConfig, int) verify.Result

	queue         chan job
	workMu        sync.Mutex
	healthPending map[uint]bool
	healthActive  map[uint]bool
	maintenance   bool

	mu      sync.Mutex
	pending map[uint]uint // task id → run id（排队或运行中）
	cancels map[uint]context.CancelFunc
	cancelQ map[uint]bool // 排队中被取消的 run
}

type job struct {
	kind          string
	taskID, runID uint
}

// Busy includes queued and active health work, which has no Run row.
func (e *Engine) Busy() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.maintenance || len(e.pending) > 0 || len(e.healthPending) > 0 || len(e.healthActive) > 0
}

// BeginMaintenance prevents new jobs while destructive configuration changes are applied.
func (e *Engine) BeginMaintenance() (func(), error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.maintenance || len(e.pending) > 0 || len(e.healthPending) > 0 || len(e.healthActive) > 0 {
		return nil, ErrBusy
	}
	e.maintenance = true
	return func() { e.mu.Lock(); e.maintenance = false; e.mu.Unlock() }, nil
}

func (e *Engine) EnqueueHealth(taskID uint) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.maintenance || e.healthPending[taskID] || e.healthActive[taskID] {
		return ErrBusy
	}
	task, err := e.Store.GetTask(taskID)
	if err != nil {
		return err
	}
	if !task.Enabled || !task.HealthCheck.Enabled {
		return nil
	}
	e.healthPending[taskID] = true
	select {
	case e.queue <- job{kind: "health", taskID: taskID}:
		return nil
	default:
		delete(e.healthPending, taskID)
		return ErrBusy
	}
}

func (e *Engine) executeJob(ctx context.Context, j job) {
	if j.kind != "health" {
		e.execute(ctx, j.runID)
		return
	}
	defer func() { e.mu.Lock(); delete(e.healthPending, j.taskID); e.mu.Unlock() }()
	result, err := e.HealthJob(ctx, j.taskID)
	if err != nil {
		e.Log.Warn("健康检查失败", "task", j.taskID, "err", err)
		return
	}
	if result.Recovered && ctx.Err() == nil {
		e.notifyHealthRecovered(j.taskID, &result.Check)
	}
	if result.TriggerFullRun && ctx.Err() == nil {
		runID, enqErr := e.enqueue(j.taskID, "health", false, result.CheckID)
		if enqErr != nil {
			e.Log.Warn("健康检查触发重测失败", "task", j.taskID, "err", enqErr)
			return
		}
		e.notifyHealthTriggered(j.taskID, &result.Check, runID, result.ConsecutiveFailures)
	}
}

// New 创建执行引擎。
func New(st *store.Store, m *cfst.Manager, hub *logbus.Hub, log *slog.Logger, tempDir string) *Engine {
	return &Engine{Store: st, CFST: m, Hub: hub, Log: log, TempDir: tempDir, Probe: netcheck.Probe,
		queue: make(chan job, 256), healthPending: map[uint]bool{}, healthActive: map[uint]bool{}, pending: map[uint]uint{}, cancels: map[uint]context.CancelFunc{}, cancelQ: map[uint]bool{}}
}

// Start 启动工作协程，并把上次异常退出遗留的执行标记为失败。
func (e *Engine) Start(ctx context.Context) {
	now := time.Now()
	e.Store.DB.Model(&store.Run{}).Where("status IN ?", []string{store.StatusQueued, store.StatusRunning}).
		Updates(map[string]any{"status": store.StatusFailed, "message": "服务重启，执行被中断", "message_key": "interrupted", "finished_at": now})
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case j := <-e.queue:
				e.executeJob(ctx, j)
			}
		}
	}()
}

// Enqueue 为任务创建一次执行并排队；dryRun 为试运行（只测速，不写 DNS、不通知）。
func (e *Engine) Enqueue(taskID uint, trigger string, dryRun bool) (uint, error) {
	return e.enqueue(taskID, trigger, dryRun, 0)
}

func (e *Engine) enqueue(taskID uint, trigger string, dryRun bool, checkID uint) (uint, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	task, err := e.Store.GetTask(taskID)
	if err != nil {
		return 0, err
	}
	if _, busy := e.pending[taskID]; busy || e.maintenance {
		return 0, ErrBusy
	}
	if len(e.queue) == cap(e.queue) {
		return 0, i18n.New("执行队列已满")
	}
	run := &store.Run{TaskID: task.ID, TaskName: task.Name, Trigger: trigger, DryRun: dryRun, Status: store.StatusQueued}
	if err := e.Store.DB.Transaction(func(tx *gorm.DB) error {
		var check store.HealthCheck
		if checkID != 0 {
			if err := tx.First(&check, checkID).Error; err != nil {
				return err
			}
			if !task.Enabled || !task.HealthCheck.Enabled || check.ConfigFingerprint != healthConfigFingerprint(task) {
				return ErrBusy
			}
			run.HealthCheckID, run.HealthReason = &check.ID, check.FailureReason
		}
		if err := tx.Create(run).Error; err != nil {
			return err
		}
		if checkID == 0 {
			return nil
		}
		until := time.Now().Add(time.Duration(task.HealthCheck.CooldownMinutes) * time.Minute)
		if err := tx.Model(&store.HealthState{}).Where("task_id = ?", taskID).Updates(map[string]any{"cooldown_until": until, "last_triggered_run_id": run.ID}).Error; err != nil {
			return err
		}
		return tx.Model(&check).Update("triggered_run_id", run.ID).Error
	}); err != nil {
		return 0, err
	}
	e.pending[taskID] = run.ID
	mode := ""
	if dryRun {
		mode = "，试运行"
	}
	e.Hub.Open(run.ID).Printf("任务「%s」已加入队列（触发方式: %s%s）", task.Name, trigger, mode)
	// All producers hold mu; capacity was reserved by the check above. The
	// worker only removes jobs, so this send cannot block or fail after commit.
	e.queue <- job{kind: "full", taskID: taskID, runID: run.ID}
	return run.ID, nil
}

// Running 返回任务当前排队或运行中的 run id。
func (e *Engine) Running(taskID uint) (uint, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	id, ok := e.pending[taskID]
	return id, ok || e.healthPending[taskID] || e.healthActive[taskID]
}

// Cancel 取消排队或运行中的执行。
func (e *Engine) Cancel(runID uint) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if c, ok := e.cancels[runID]; ok {
		c()
		return nil
	}
	for _, id := range e.pending {
		if id == runID {
			e.cancelQ[runID] = true
			return nil
		}
	}
	return i18n.New("执行不在运行中")
}

func (e *Engine) finishPending(run *store.Run) {
	e.mu.Lock()
	delete(e.pending, run.TaskID)
	delete(e.cancels, run.ID)
	delete(e.cancelQ, run.ID)
	e.mu.Unlock()
}

// execute 执行一次任务，所有错误都记录在 run 中。
func (e *Engine) execute(parent context.Context, runID uint) {
	e.workMu.Lock()
	defer e.workMu.Unlock()
	var run store.Run
	if err := e.Store.DB.First(&run, runID).Error; err != nil {
		e.Log.Error("读取执行记录失败", "run", runID, "err", err)
		return
	}
	rl, ok := e.Hub.Get(runID)
	if !ok {
		rl = e.Hub.Open(runID)
	}
	defer e.Hub.Release(runID)
	defer e.finishPending(&run)

	ctx, cancel := context.WithTimeout(parent, 2*time.Hour)
	defer cancel()
	e.mu.Lock()
	canceled := e.cancelQ[runID]
	e.cancels[runID] = cancel
	e.mu.Unlock()

	start := time.Now()
	run.StartedAt = &start
	run.Status = store.StatusRunning
	e.Store.DB.Model(&run).Updates(map[string]any{"status": run.Status, "started_at": start})
	rl.Emit("status", run)

	var (
		task *store.Task
		err  error
	)
	if canceled {
		err = context.Canceled
	} else {
		task, err = e.Store.GetTask(run.TaskID)
	}
	if err == nil {
		err = e.runTask(ctx, task, &run, rl)
	}

	end := time.Now()
	run.FinishedAt = &end
	run.DurationMs = end.Sub(start).Milliseconds()
	switch {
	case errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled):
		run.Status = store.StatusCanceled
		setMessage(&run, "canceled", "已取消", nil)
		rl.Printf("执行已取消")
	case err != nil:
		run.Status = store.StatusFailed
		setMessage(&run, messageKeyOf(err), err.Error(), nil)
		rl.Printf("✗ 执行失败: %v", err)
	}
	rl.Printf("结束，耗时 %s", time.Duration(run.DurationMs)*time.Millisecond)

	if err == nil && !run.DryRun && run.Status == store.StatusSuccess && run.Changed {
		if resetErr := e.Store.DB.Model(&store.HealthState{}).Where("task_id = ?", run.TaskID).Update("consecutive_failures", 0).Error; resetErr != nil {
			e.Log.Warn("重置健康异常次数失败", "err", resetErr)
		}
	}
	if task != nil && run.Status != store.StatusCanceled && !run.DryRun {
		e.notify(task, &run, rl)
	}
	run.Log = rl.Text()
	if err := e.Store.DB.Save(&run).Error; err != nil {
		e.Log.Error("保存执行记录失败", "run", run.ID, "err", err)
	}
	e.Log.Info("任务执行结束", "task", run.TaskName, "run", run.ID, "status", run.Status, "message", run.Message)
	summary := run
	summary.Log, summary.Results, summary.Changes = "", nil, nil
	rl.Emit("done", summary)
}

// MaxStoredResults 为每种 IP 类型保存到执行记录的测速结果上限。
const MaxStoredResults = 100

func ipTypes(t string) []string {
	switch t {
	case "v6":
		return []string{"v6"}
	case "both":
		return []string{"v4", "v6"}
	default:
		return []string{"v4"}
	}
}

func recordType(ipType string) string {
	if ipType == "v6" {
		return "AAAA"
	}
	return "A"
}

// 有固定文案的整体失败原因；messageKeyOf 据此给出前端翻译用的代码。
var (
	errNoTargets           = errors.New("任务未配置目标记录")
	errNoIP                = errors.New("没有获得任何可用 IP，DNS 记录未修改")
	errHealthNoQualifiedIP = errors.New("未找到满足健康检查阈值的新 IP，DNS 记录未修改")
	errVerifyFailed        = errors.New("候选 IP 均未通过协议验证，DNS 记录未修改")
	errAllFailed           = errors.New("全部 DNS 记录更新失败")
	// 中文原文同时用于通知，附带处理建议
	errProxyDetected    = errors.New("检测到测速流量经过代理，DNS 记录未修改；如为有意经代理测速，请把任务的测速网络改为「经代理」")
	errLatencyAnomalous = errors.New("latency anomalous")
)

func taskDownloadBudget(ctx context.Context, cfg store.SpeedTestConfig, remainingTypes int) time.Duration {
	budget := cfg.EffectiveDownloadBudget()
	deadline, ok := ctx.Deadline()
	if !ok {
		return budget
	}
	// 预留给阶段 1、协议验证与 DNS 同步，避免双栈下前一类型耗尽全局超时
	const globalReserve = 5 * time.Minute
	rem := time.Until(deadline)
	if rem <= 0 {
		return 0
	}
	if remainingTypes < 1 {
		remainingTypes = 1
	}
	avail := rem - globalReserve
	if avail <= 0 {
		avail = rem / 2
	}
	share := avail / time.Duration(remainingTypes)
	if share < budget {
		if share <= 0 {
			return rem
		}
		return min(share, rem)
	}
	return budget
}

func messageKeyOf(err error) string {
	switch {
	case errors.Is(err, errNoTargets):
		return "noTargets"
	case errors.Is(err, errNoIP):
		return "noIP"
	case errors.Is(err, errHealthNoQualifiedIP):
		return "healthNoQualifiedIP"
	case errors.Is(err, errVerifyFailed):
		return "verifyFailed"
	case errors.Is(err, errAllFailed):
		return "allFailed"
	case errors.Is(err, errProxyDetected):
		return "proxyDetected"
	case errors.Is(err, errHealthSnapshot):
		return "healthSnapshot"
	}
	return ""
}

func (e *Engine) probeVerify(ctx context.Context, ip string, cfg store.VerifyConfig, defaultPort int) verify.Result {
	if e.VerifyProbe != nil {
		return e.VerifyProbe(ctx, ip, cfg, defaultPort)
	}
	return verify.Probe(ctx, ip, cfg, defaultPort)
}

// setMessage 同时记录中文原文（用于日志与通知）和供前端翻译的代码。
func setMessage(run *store.Run, key, zh string, args map[string]any) {
	run.Message, run.MessageKey, run.MessageArgs = zh, key, args
}

// runTask 为执行主体；返回的 error 表示整体失败，部分失败通过 run.Status 表达。
func (e *Engine) runTask(ctx context.Context, task *store.Task, run *store.Run, rl *logbus.RunLog) error {
	rl.Printf("开始执行任务「%s」，测速类型: %s，目标记录: %d 条", task.Name, task.IPType, len(task.Targets))
	if run.DryRun {
		rl.Printf("本次为试运行：只测速，不修改 DNS、不发送通知")
	} else if len(task.Targets) == 0 {
		return errNoTargets
	}
	count := task.Update.RecordCount
	if count <= 0 {
		count = 1
	}
	var healthCheck store.HealthCheck
	healthCounts := map[string]int{}
	healthTypeCounts := map[string]int{}
	if run.Trigger == "health" {
		if run.HealthCheckID == nil {
			return errHealthSnapshot
		}
		if err := e.Store.DB.First(&healthCheck, *run.HealthCheckID).Error; err != nil {
			return err
		}
		if !task.Enabled || !task.HealthCheck.Enabled || healthCheck.ConfigFingerprint != healthConfigFingerprint(task) {
			return errHealthSnapshot
		}
		healthCounts, healthTypeCounts = healthRequiredCountsByType(healthCheck.Results, ipTypes(task.IPType), count)
	}

	// 0. 网络自检
	if err := e.checkNetwork(ctx, task, run, rl); err != nil {
		return err
	}
	// 直连模式下的 TCPing 结果可以再按延迟分布判断一次，兜住放行了保留地址的透明代理
	checkLatency := !task.SpeedTest.IsProxy() && !task.SpeedTest.Httping

	// 1. 测速
	best := map[string][]string{} // ipType → 选中的 IP
	healthFilteredOut := false
	verifyFailed := false
	types := ipTypes(task.IPType)
	for idx, t := range types {
		typeCount := count
		runCfg := task.SpeedTest
		if run.Trigger == "health" {
			if n := healthTypeCounts[t]; n > typeCount {
				typeCount = n
			}
			runCfg = healthSelectionConfig(task, typeCount)
		}
		rl.Printf("━━ 开始 IPv%s 测速 ━━", strings.TrimPrefix(t, "v"))
		budget := taskDownloadBudget(ctx, runCfg, len(types)-idx)
		if cfgBudget := runCfg.EffectiveDownloadBudget(); budget > 0 && budget < cfgBudget && !runCfg.DisableDownload && runCfg.MinSpeed > 0 {
			rl.Printf("受单次任务总超时限制，IPv%s 下载测速预算由 %d 分钟收窄为 %s",
				strings.TrimPrefix(t, "v"), int(cfgBudget/time.Minute), budget.Round(time.Second))
		}
		var pingAnomaly bool
		res, err := e.CFST.Run(ctx, cfst.RunOptions{
			IPType:         t,
			Config:         runCfg,
			WorkDir:        e.TempDir,
			Tag:            fmt.Sprintf("run%d", run.ID),
			DownloadBudget: budget,
			AfterPing: func(pingRes []store.SpeedResult) error {
				if checkLatency && netcheck.LatencyAnomalous(pingRes) {
					pingAnomaly = true
					if run.ResultTotals == nil {
						run.ResultTotals = map[string]int{}
					}
					run.ResultTotals[t] = len(pingRes)
					run.Results = append(run.Results, pingRes[:min(len(pingRes), MaxStoredResults)]...)
					rl.Printf("✗ IPv%s 延迟异常：几乎全部低于 5 ms 且彼此接近，符合本地代理直接完成 TCP 握手的特征", strings.TrimPrefix(t, "v"))
					run.Network.ProxySuspected, run.Network.Reason = true, "latency"
					return errLatencyAnomalous
				}
				return nil
			},
		}, rl)
		if errors.Is(err, errLatencyAnomalous) || pingAnomaly {
			break
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			rl.Printf("✗ IPv%s 测速失败: %v", strings.TrimPrefix(t, "v"), err)
			continue
		}
		// 默认 IP 段可测出数千个结果，只保存排名靠前的部分，避免执行记录膨胀
		if run.ResultTotals == nil {
			run.ResultTotals = map[string]int{}
		}
		run.ResultTotals[t] = len(res)
		run.Results = append(run.Results, res[:min(len(res), MaxStoredResults)]...)
		if len(res) == 0 {
			if run.Trigger == "health" {
				healthFilteredOut = true
				rl.Printf("! IPv%s 测速没有满足健康检查阈值的候选，将保留现有记录", strings.TrimPrefix(t, "v"))
			} else {
				rl.Printf("! IPv%s 没有满足条件的 IP，将保留现有记录", strings.TrimPrefix(t, "v"))
			}
			continue
		}
		if checkLatency && netcheck.LatencyAnomalous(res) {
			rl.Printf("✗ IPv%s 延迟异常：几乎全部低于 5 ms 且彼此接近，符合本地代理直接完成 TCP 握手的特征", strings.TrimPrefix(t, "v"))
			run.Network.ProxySuspected, run.Network.Reason = true, "latency"
			break
		}
		if run.Trigger == "health" {
			qualified := []store.SpeedResult{}
			seen := map[string]bool{}
			for _, r := range res {
				if qualifiedReplacement(r, task) && !seen[r.IP] {
					qualified = append(qualified, r)
					seen[r.IP] = true
				}
			}
			if len(qualified) == 0 {
				healthFilteredOut = true
				rl.Printf("! IPv%s 测速返回 %d 个 IP，但没有满足健康检查阈值的候选，将保留现有记录", strings.TrimPrefix(t, "v"), len(res))
				continue
			}
			if len(qualified) < typeCount {
				rl.Printf("! IPv%s 满足健康检查阈值的 IP 为 %d 个（少于目标所需的 %d 个），将先采用已找到的合格 IP", strings.TrimPrefix(t, "v"), len(qualified), typeCount)
			} else {
				rl.Printf("✓ IPv%s 测速返回 %d 个 IP，其中 %d 个满足健康检查阈值", strings.TrimPrefix(t, "v"), len(res), len(qualified))
			}
			res = qualified
		}
		if task.Verify.Enabled {
			vcfg := task.Verify.WithDefaults()
			vport := vcfg.Port
			if vport <= 0 {
				vport = task.SpeedTest.Port
			}
			if vport <= 0 {
				vport = 443
			}
			rl.Printf("━━ IPv%s 协议验证（%s，Host: %s，端口: %d，最多尝试 %d 个） ━━",
				strings.TrimPrefix(t, "v"), vcfg.Mode, vcfg.Host, vport, min(len(res), vcfg.MaxCandidates))
			verified := verify.Filter(ctx, res, vcfg, task.SpeedTest.Port, typeCount, e.probeVerify, func(r verify.Result) {
				if r.OK {
					if r.Status > 0 {
						rl.Printf("✓ 验证通过: %s (%s HTTP %d, %s)", r.IP, vcfg.Mode, r.Status, r.Duration.Round(time.Millisecond))
					} else {
						rl.Printf("✓ 验证通过: %s (%s, %s)", r.IP, vcfg.Mode, r.Duration.Round(time.Millisecond))
					}
					return
				}
				rl.Printf("✗ 验证失败: %s [%s] %s", r.IP, r.Stage, r.Error)
			})
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if len(verified) == 0 {
				verifyFailed = true
				rl.Printf("! IPv%s 候选 IP 均未通过协议验证，将保留现有记录", strings.TrimPrefix(t, "v"))
				continue
			}
			if len(verified) < typeCount {
				rl.Printf("! IPv%s 通过协议验证的 IP 为 %d 个（少于目标所需的 %d 个），将先采用已通过验证的 IP", strings.TrimPrefix(t, "v"), len(verified), typeCount)
			}
			res = verified
		}
		for i := 0; i < len(res) && i < typeCount; i++ {
			best[t] = append(best[t], res[i].IP)
		}
		top := res[0]
		rl.Printf("✓ IPv%s 最优: %s  延迟 %.2f ms  速度 %.2f MB/s  地区 %s", strings.TrimPrefix(t, "v"), top.IP, top.Latency, top.Speed, top.Colo)
		if t == "v4" {
			run.BestIPv4 = top.IP
		} else {
			run.BestIPv6 = top.IP
		}
		if run.BestLatency == 0 {
			run.BestLatency, run.BestSpeed = top.Latency, top.Speed
		}
	}
	e.Store.DB.Model(run).Updates(map[string]any{"best_ipv4": run.BestIPv4, "best_ipv6": run.BestIPv6,
		"best_latency": run.BestLatency, "best_speed": run.BestSpeed})
	rl.Emit("status", *run)
	if run.Network.ProxySuspected {
		return errProxyDetected
	}
	if len(best) == 0 {
		if verifyFailed {
			return errVerifyFailed
		}
		if run.Trigger == "health" && healthFilteredOut {
			return errHealthNoQualifiedIP
		}
		return errNoIP
	}
	if run.DryRun {
		rl.Printf("试运行：跳过 DNS 同步与通知")
		run.Status = store.StatusSuccess
		setMessage(run, "dryRunDone", "试运行完成，未修改 DNS", nil)
		return nil
	}

	// 2. 同步 DNS
	allowedHealthTargets := map[string]bool{}
	if run.Trigger == "health" {
		latest, err := e.Store.GetTask(task.ID)
		if err != nil {
			return err
		}
		if !latest.Enabled || !latest.HealthCheck.Enabled || healthConfigFingerprint(latest) != healthCheck.ConfigFingerprint {
			return errHealthSnapshot
		}
		_, results, snapshots, err := e.collectCurrentIPs(ctx, task)
		if err != nil {
			return err
		}
		for _, r := range results {
			if r.Status == store.HealthStatusUnknown {
				return errHealthSnapshot
			}
		}
		for _, tg := range task.Targets {
			safe := !tg.Proxied
			for _, typ := range ipTypes(task.IPType) {
				key := healthTargetKey(tg, recordType(typ))
				expected, ok := healthCheck.TargetSnapshots[key]
				if !ok || snapshots[key] != expected {
					safe = false
				}
			}
			if safe {
				for _, typ := range ipTypes(task.IPType) {
					allowedHealthTargets[healthTargetKey(tg, recordType(typ))] = true
				}
			}
		}
		for _, r := range healthCheck.Results {
			if r.Status == store.HealthStatusSkipped {
				delete(allowedHealthTargets, r.TargetKey)
			}
		}
		if len(allowedHealthTargets) == 0 {
			return errHealthSnapshot
		}
	}
	rl.Printf("━━ 更新 DNS 记录 ━━")
	providers := map[uint]provider.Provider{}
	names := map[uint]string{}
	errCount, total := 0, 0
	for _, tg := range task.Targets {
		acc, err := e.Store.GetAccount(tg.AccountID)
		var p provider.Provider
		if err == nil {
			names[acc.ID] = acc.Name
			if p = providers[acc.ID]; p == nil {
				p, err = e.newProvider(acc.Provider, acc.Config)
				providers[acc.ID] = p
			}
		}
		for _, t := range ipTypes(task.IPType) {
			fqdn := provider.FQDN(tg.RR, tg.Domain)
			ch := store.DNSChange{AccountID: tg.AccountID, AccountName: names[tg.AccountID], FQDN: fqdn, Type: recordType(t)}
			if run.Trigger == "health" && !allowedHealthTargets[healthTargetKey(tg, recordType(t))] {
				ch.Action, ch.Message, ch.MessageKey = "skip", "健康检查目标已变化或已跳过，保留现有记录", "healthTargetChanged"
				run.Changes = append(run.Changes, ch)
				continue
			}
			if err != nil {
				ch.Action, ch.Message = "error", "DNS 账号不可用: "+err.Error()
				ch.MessageKey, ch.MessageArgs = "accountUnavailable", map[string]any{"error": err.Error()}
				run.Changes = append(run.Changes, ch)
				rl.Printf("✗ %s %s: %s", fqdn, ch.Type, ch.Message)
				errCount++
				total++
				continue
			}
			ips, ok := best[t]
			if !ok {
				ch.Action, ch.Message, ch.MessageKey = "skip", "无可用 IP，保留原记录", "keptNoIP"
				run.Changes = append(run.Changes, ch)
				continue
			}
			if run.Trigger == "health" {
				required := task.Update.RecordCount
				if n := healthCounts[healthTargetKey(tg, recordType(t))]; n > 0 {
					required = n
				}
				if required < 1 {
					required = 1
				}
				if len(ips) > required {
					ips = ips[:required]
				}
			}
			total++
			var expected []string
			if run.Trigger == "health" {
				expected = []string{healthCheck.TargetSnapshots[healthTargetKey(tg, recordType(t))]}
			}
			changes, serr := e.syncTarget(ctx, p, tg, recordType(t), ips, !task.Update.SkipUnchanged, expected...)
			for i := range changes {
				changes[i].AccountID, changes[i].AccountName = tg.AccountID, names[tg.AccountID]
				c := changes[i]
				switch c.Action {
				case "create":
					rl.Printf("✓ 新建 %s %s → %s", c.FQDN, c.Type, c.NewValue)
				case "update":
					rl.Printf("✓ 更新 %s %s: %s → %s", c.FQDN, c.Type, c.OldValue, c.NewValue)
				case "delete":
					rl.Printf("✓ 删除多余记录 %s %s %s", c.FQDN, c.Type, c.OldValue)
				case "skip":
					rl.Printf("= %s %s 未变化 (%s)", c.FQDN, c.Type, c.NewValue)
				case "error":
					rl.Printf("✗ %s %s: %s", c.FQDN, c.Type, c.Message)
				}
				if c.Action == "create" || c.Action == "delete" || (c.Action == "update" && c.OldValue != c.NewValue) {
					run.Changed = true
				}
			}
			run.Changes = append(run.Changes, changes...)
			if serr != nil {
				errCount++
				continue
			}
			if err := e.Store.UpsertRecordState(store.RecordState{TaskID: task.ID, AccountID: tg.AccountID, FQDN: fqdn,
				Type: recordType(t), Value: strings.Join(ips, ",")}); err != nil {
				e.Log.Warn("保存记录状态失败", "err", err)
			}
		}
	}

	switch {
	case total > 0 && errCount == total:
		return errAllFailed
	case errCount > 0:
		run.Status = store.StatusPartial
		setMessage(run, "partialFailed", fmt.Sprintf("%d/%d 条记录更新失败", errCount, total),
			map[string]any{"failed": errCount, "total": total})
	default:
		run.Status = store.StatusSuccess
		if run.Changed {
			setMessage(run, "dnsUpdated", "DNS 记录已更新", nil)
		} else {
			setMessage(run, "ipUnchanged", "IP 未变化", nil)
		}
	}
	return nil
}

// checkNetwork 在测速前做网络自检并写入 run.Network。
// 直连模式下保留地址握手成功即判定为误走代理；经代理模式只记录出口，并在出口变化时提示。
func (e *Engine) checkNetwork(ctx context.Context, task *store.Task, run *store.Run, rl *logbus.RunLog) error {
	proxy := task.SpeedTest.IsProxy()
	nc := &store.NetworkCheck{Mode: store.NetworkDirect}
	run.Network = nc
	if proxy {
		nc.Mode = store.NetworkProxy
		rl.Printf("━━ 网络自检（经代理模式，强制 HTTPing） ━━")
	} else {
		rl.Printf("━━ 网络自检（直连模式） ━━")
	}
	nc.Probes = e.Probe(ctx, ipTypes(task.IPType), !proxy)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var prev map[string]string
	if proxy {
		prev = e.lastEgress(task.ID, run.ID)
	}
	for _, p := range nc.Probes {
		v := "IPv" + strings.TrimPrefix(p.IPType, "v")
		if p.Intercepted {
			rl.Printf("✗ %s: 连上了公网不可达的保留地址，连接被本地代理 / TUN / 网关拦截", v)
			nc.ProxySuspected, nc.Reason = true, "intercepted"
		}
		if p.EgressIP == "" && p.ConnectMs == 0 {
			rl.Printf("! %s: 无法连通 Cloudflare（%s）", v, orNA(p.Error))
			continue
		}
		rl.Printf("%s: 握手 %.1f ms，Cloudflare 看到的出口 %s（%s / %s），本地出口 %s",
			v, p.ConnectMs, orNA(p.EgressIP), orNA(p.Loc), orNA(p.Colo), orNA(p.LocalIP))
		switch {
		case p.Intercepted:
		case !proxy && p.EgressMismatch():
			rl.Printf("! %s: 访问 Cloudflare 的出口与本地出口不一致，可能经过了代理或其他线路", v)
		case proxy && prev[p.IPType] != "" && p.EgressIP != "" && prev[p.IPType] != p.EgressIP:
			rl.Printf("! %s: 代理出口与上次不同（%s → %s），本次结果可能与之前不可比", v, prev[p.IPType], p.EgressIP)
		}
	}
	if nc.ProxySuspected {
		return errProxyDetected
	}
	return nil
}

// lastEgress 返回该任务上一次经代理执行时各 IP 类型的出口。
func (e *Engine) lastEgress(taskID, runID uint) map[string]string {
	var runs []store.Run
	e.Store.DB.Select("id", "network").Where("task_id = ? AND id < ? AND network IS NOT NULL", taskID, runID).
		Order("id DESC").Limit(1).Find(&runs)
	out := map[string]string{}
	if len(runs) == 0 || runs[0].Network == nil || runs[0].Network.Mode != store.NetworkProxy {
		return out
	}
	for _, p := range runs[0].Network.Probes {
		out[p.IPType] = p.EgressIP
	}
	return out
}

// syncTarget 同步一条目标记录的一种类型；返回变更明细，error 表示该目标失败。
func (e *Engine) syncTarget(ctx context.Context, p provider.Provider, tg store.Target, typ string, ips []string, force bool, expected ...string) ([]store.DNSChange, error) {
	fqdn := provider.FQDN(tg.RR, tg.Domain)
	rr := strings.TrimSpace(tg.RR)
	if rr == "" {
		rr = "@"
	}
	fail := func(err error) ([]store.DNSChange, error) {
		return []store.DNSChange{{FQDN: fqdn, Type: typ, Action: "error", NewValue: strings.Join(ips, ","), Message: err.Error()}}, err
	}
	cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	all, err := p.ListRecords(cctx, tg.Domain, rr, typ)
	if err != nil {
		return fail(fmt.Errorf("查询现有记录失败: %w", err))
	}
	var existing []provider.Record
	for _, r := range all {
		if matchesTarget(r, tg, typ) {
			existing = append(existing, r)
		}
	}
	if len(expected) > 0 {
		if tg.Proxied || recordFingerprint(existing) != expected[0] {
			return fail(errHealthSnapshot)
		}
		for _, r := range existing {
			if r.Proxied {
				return fail(errHealthSnapshot)
			}
		}
	}
	plan := MakePlan(existing, ips)
	tmpl := provider.Record{Name: rr, Type: typ, TTL: tg.TTL, Proxied: tg.Proxied, Line: tg.Line}

	var out []store.DNSChange
	var firstErr error
	record := func(action string, old, nv string, err error) {
		c := store.DNSChange{FQDN: fqdn, Type: typ, Action: action, OldValue: old, NewValue: nv}
		if err != nil {
			c.Action, c.Message = "error", err.Error()
			if firstErr == nil {
				firstErr = err
			}
		}
		out = append(out, c)
	}
	for _, r := range plan.Keep {
		if force {
			nr := tmpl
			nr.ID, nr.Value = r.ID, r.Value
			record("update", r.Value, r.Value, p.UpdateRecord(cctx, tg.Domain, nr))
		} else {
			record("skip", r.Value, r.Value, nil)
		}
	}
	for _, u := range plan.Updates {
		nr := tmpl
		nr.ID, nr.Value = u.Record.ID, u.NewValue
		record("update", u.Record.Value, u.NewValue, p.UpdateRecord(cctx, tg.Domain, nr))
	}
	for _, v := range plan.Creates {
		nr := tmpl
		nr.Value = v
		record("create", "", v, p.CreateRecord(cctx, tg.Domain, nr))
	}
	for _, r := range plan.Deletes {
		record("delete", r.Value, "", p.DeleteRecord(cctx, tg.Domain, r))
	}
	return out, firstErr
}

// TempDirFor 返回数据目录下的临时目录。
func TempDirFor(dataDir string) string { return filepath.Join(dataDir, "tmp") }
