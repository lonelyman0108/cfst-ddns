package api

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/lonelyman0108/cfst-ddns/internal/engine"
	"github.com/lonelyman0108/cfst-ddns/internal/i18n"
	"github.com/lonelyman0108/cfst-ddns/internal/provider"
	"github.com/lonelyman0108/cfst-ddns/internal/scheduler"
	"github.com/lonelyman0108/cfst-ddns/internal/store"
	"github.com/lonelyman0108/cfst-ddns/internal/verify"
)

type taskView struct {
	store.Task
	Running         bool               `json:"running"`
	NextRunAt       *time.Time         `json:"nextRunAt"`
	LastRun         *store.Run         `json:"lastRun"`
	HealthStatus    *store.HealthState `json:"healthStatus"`
	HealthNextRunAt *time.Time         `json:"healthNextRunAt"`
}

// DefaultTask 为新建任务的默认值。
func DefaultTask() store.Task {
	return store.Task{
		Enabled: true,
		Cron:    "0 */6 * * *",
		IPType:  "v4",
		SpeedTest: store.SpeedTestConfig{Threads: 200, PingTimes: 4, DownloadCount: 10, DownloadTime: 10,
			Port: 443, MaxLatency: 9999, MaxLossRate: 1, DownloadBudgetMinutes: store.DefaultDownloadBudgetMinutes,
			IPSource: "default", NetworkMode: store.NetworkDirect},
		HealthCheck: store.DefaultHealthCheckConfig(),
		Verify:      store.DefaultVerifyConfig(),
		Notify:      store.DefaultTaskNotifyConfig(),
		Update:      store.UpdatePolicy{RecordCount: 1, SkipUnchanged: true},
		Targets:     []store.Target{},
		NotifierIDs: []uint{},
	}
}

func (s *Server) lastRuns() map[uint]*store.Run {
	var runs []store.Run
	// 每个任务最近一次正式执行（不含试运行）
	s.Store.DB.Select(store.SummaryColumns).
		Where("id IN (?)", s.Store.DB.Model(&store.Run{}).Where("dry_run = ?", false).Select("MAX(id)").Group("task_id")).
		Find(&runs)
	out := map[uint]*store.Run{}
	for i := range runs {
		out[runs[i].TaskID] = &runs[i]
	}
	return out
}

func (s *Server) view(t store.Task, last map[uint]*store.Run) taskView {
	_, running := s.Engine.Running(t.ID)
	if t.Targets == nil {
		t.Targets = []store.Target{}
	}
	if t.NotifierIDs == nil {
		t.NotifierIDs = []uint{}
	}
	if t.SpeedTest.DownloadBudgetMinutes <= 0 {
		t.SpeedTest.DownloadBudgetMinutes = store.DefaultDownloadBudgetMinutes
	}
	t.HealthCheck = t.HealthCheck.WithDefaults()
	t.Verify = t.Verify.WithDefaults()
	t.Notify = t.Notify.WithDefaults()
	state, err := s.Store.GetHealthState(t.ID)
	if err != nil {
		state = &store.HealthState{TaskID: t.ID, Status: store.HealthStatusUnknown}
		s.Log.Warn("读取健康状态失败", "task", t.ID, "err", err)
	}
	return taskView{Task: t, Running: running, NextRunAt: s.Scheduler.Next(t.ID), LastRun: last[t.ID], HealthStatus: state, HealthNextRunAt: s.Scheduler.HealthNext(t.ID)}
}

func (s *Server) listTasks(c *gin.Context) {
	list, err := s.Store.ListTasks()
	if err != nil {
		dbFail(c, err)
		return
	}
	last := s.lastRuns()
	out := make([]taskView, 0, len(list))
	for _, t := range list {
		out = append(out, s.view(t, last))
	}
	c.JSON(http.StatusOK, out)
}

func (s *Server) taskDefaults(c *gin.Context) {
	c.JSON(http.StatusOK, s.view(DefaultTask(), nil))
}

func (s *Server) getTask(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	t, err := s.Store.GetTask(id)
	if err != nil {
		dbFail(c, err)
		return
	}
	c.JSON(http.StatusOK, s.view(*t, s.lastRuns()))
}

// normalizeTask 校验并规范化任务字段。
func (s *Server) normalizeTask(t *store.Task) error { return normalizeTaskIn(s.Store, t) }

// normalizeTaskIn 使用指定的 Store（如事务）校验目标账号是否存在。
func normalizeTaskIn(st *store.Store, t *store.Task) error {
	if err := normalizeVerifyConfig(&t.Verify); err != nil {
		return err
	}
	if err := normalizeHealthConfig(&t.HealthCheck, t.Verify.Enabled); err != nil {
		return err
	}
	if err := normalizeTaskNotify(&t.Notify); err != nil {
		return err
	}
	t.Name = strings.TrimSpace(t.Name)
	if t.Name == "" {
		return i18n.New("任务名称不能为空")
	}
	t.Cron = strings.TrimSpace(t.Cron)
	if err := scheduler.Validate(t.Cron); err != nil {
		return err
	}
	switch t.IPType {
	case "v4", "v6", "both":
	default:
		return i18n.New("IP 类型必须为 v4、v6 或 both")
	}
	sp := &t.SpeedTest
	if sp.Threads < 0 || sp.Threads > 1000 {
		return i18n.New("延迟测速线程需在 1-1000 之间")
	}
	if sp.MaxLossRate < 0 || sp.MaxLossRate > 1 {
		return i18n.New("丢包率上限需在 0-1 之间")
	}
	if err := normalizeDownloadBudget(sp); err != nil {
		return err
	}
	if sp.NetworkMode != store.NetworkProxy {
		sp.NetworkMode = store.NetworkDirect
	} else {
		sp.Httping = true
	}
	if sp.IPSource != "custom" {
		sp.IPSource = "default"
	} else {
		if (t.IPType != "v6" && strings.TrimSpace(sp.IPv4Ranges) == "") ||
			(t.IPType != "v4" && strings.TrimSpace(sp.IPv6Ranges) == "") {
			return i18n.New("自定义 IP 段不能为空")
		}
	}
	if t.Update.RecordCount < 1 {
		t.Update.RecordCount = 1
	}
	if t.Update.RecordCount > 10 {
		return i18n.New("每种类型最多写入 10 条记录")
	}
	if len(t.Targets) == 0 {
		return i18n.New("至少需要一条目标记录")
	}
	seen := map[string]bool{}
	for i := range t.Targets {
		tg := &t.Targets[i]
		tg.Domain = strings.ToLower(strings.Trim(strings.TrimSpace(tg.Domain), "."))
		tg.RR = strings.TrimSpace(tg.RR)
		if tg.RR == "" {
			tg.RR = "@"
		}
		if tg.Domain == "" {
			return i18n.Errorf("第 %d 条目标记录的主域名不能为空", i+1)
		}
		acc, err := st.GetAccount(tg.AccountID)
		if err != nil {
			return i18n.Errorf("第 %d 条目标记录的 DNS 账号不存在", i+1)
		}
		if !provider.SupportsLine(acc.Provider, tg.Line) {
			return i18n.Errorf("第 %d 条目标记录的 DNS 服务商不支持线路 %q", i+1, tg.Line)
		}
		key := fmt.Sprintf("%d|%s|%s|%s", tg.AccountID, tg.RR, tg.Domain, tg.Line)
		if seen[key] {
			return i18n.Errorf("目标记录重复: %s.%s", tg.RR, tg.Domain)
		}
		seen[key] = true
	}
	if t.NotifierIDs == nil {
		t.NotifierIDs = []uint{}
	}
	return nil
}

func normalizeDownloadBudget(sp *store.SpeedTestConfig) error {
	if sp.DownloadBudgetMinutes == 0 {
		sp.DownloadBudgetMinutes = store.DefaultDownloadBudgetMinutes
	}
	if sp.DownloadBudgetMinutes < store.MinDownloadBudgetMinutes || sp.DownloadBudgetMinutes > store.MaxDownloadBudgetMinutes {
		return i18n.New("下载测速时间预算需在 1-90 分钟之间")
	}
	return nil
}

func normalizeVerifyConfig(cfg *store.VerifyConfig) error {
	*cfg = cfg.WithDefaults()
	cfg.Mode = strings.ToLower(strings.TrimSpace(cfg.Mode))
	switch cfg.Mode {
	case store.VerifyModeTLS, store.VerifyModeHTTP, store.VerifyModeWebSocket:
	default:
		return i18n.New("协议验证模式必须为 tls、http 或 websocket")
	}
	cfg.Host = strings.TrimSpace(cfg.Host)
	cfg.Path = strings.TrimSpace(cfg.Path)
	cfg.ExpectStatus = strings.TrimSpace(cfg.ExpectStatus)
	if cfg.Port < 0 || cfg.Port > 65535 {
		return i18n.New("协议验证端口需在 0-65535 之间")
	}
	if cfg.TimeoutSeconds < 1 || cfg.TimeoutSeconds > 30 {
		return i18n.New("协议验证超时时间需在 1-30 秒之间")
	}
	if cfg.MaxCandidates < 1 || cfg.MaxCandidates > 50 {
		return i18n.New("协议验证最大候选数需在 1-50 之间")
	}
	if cfg.Concurrency < 1 || cfg.Concurrency > 10 {
		return i18n.New("协议验证并发数需在 1-10 之间")
	}
	if _, err := verify.ParseExpectStatus(cfg.Mode, cfg.ExpectStatus); err != nil {
		return err
	}
	if cfg.Mode != store.VerifyModeTLS {
		if strings.ContainsAny(cfg.Path, " \t\r\n") {
			return i18n.New("协议验证路径不能包含空白字符")
		}
		cfg.Path = verify.NormalizePath(cfg.Path)
	} else if cfg.Path == "" {
		cfg.Path = "/"
	}
	if cfg.Host != "" && (strings.Contains(cfg.Host, "://") || strings.ContainsAny(cfg.Host, ":/ \t\r\n")) {
		return i18n.New("协议验证主机名格式无效，请填写域名（不含协议或路径）")
	}
	if cfg.Enabled && cfg.Host == "" {
		return i18n.New("启用协议验证时必须填写验证域名（SNI / Host）")
	}
	return nil
}

func normalizeTaskNotify(cfg *store.TaskNotifyConfig) error {
	*cfg = cfg.WithDefaults()
	cfg.Mode = strings.ToLower(strings.TrimSpace(cfg.Mode))
	switch cfg.Mode {
	case "", store.NotifyModeChannel:
		cfg.Mode = store.NotifyModeChannel
	case store.NotifyModeCustom:
	default:
		return i18n.New("任务通知模式必须为 channel 或 custom")
	}
	events, err := store.NormalizeNotifyEvents(cfg.Events, false)
	if err != nil {
		return err
	}
	cfg.Events = events
	return nil
}

func normalizeHealthConfig(cfg *store.HealthCheckConfig, verifyEnabled bool) error {
	*cfg = cfg.WithDefaults()
	if cfg.IntervalMinutes < 1 || cfg.IntervalMinutes > 1440 {
		return i18n.New("健康检查间隔需在 1-1440 分钟之间")
	}
	if math.IsNaN(cfg.MaxLatency) || math.IsInf(cfg.MaxLatency, 0) || math.IsNaN(cfg.MinSpeed) || math.IsInf(cfg.MinSpeed, 0) || cfg.MaxLatency < 0 || cfg.MinSpeed < 0 {
		return i18n.New("健康检查阈值必须为有限的非负数")
	}
	if cfg.Enabled && cfg.MaxLatency == 0 && cfg.MinSpeed == 0 && !verifyEnabled {
		return i18n.New("未启用协议验证时，健康检查至少需要一个延迟或速度阈值")
	}
	if cfg.ConsecutiveFailures < 1 || cfg.ConsecutiveFailures > 20 {
		return i18n.New("健康检查连续异常次数需在 1-20 之间")
	}
	if cfg.CooldownMinutes < 0 || cfg.CooldownMinutes > 10080 {
		return i18n.New("健康检查冷却时间需在 0-10080 分钟之间")
	}
	return nil
}

func (s *Server) taskHealth(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	if _, err := s.Store.GetTask(id); err != nil {
		dbFail(c, err)
		return
	}
	state, err := s.Store.GetHealthState(id)
	if err != nil {
		dbFail(c, err)
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	items, err := s.Store.ListHealthChecks(id, limit)
	if err != nil {
		dbFail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"state": state, "items": items})
}

func (s *Server) createTask(c *gin.Context) {
	t := DefaultTask()
	if !bind(c, &t) {
		return
	}
	t.ID = 0
	if err := s.normalizeTask(&t); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if err := s.Store.DB.Create(&t).Error; err != nil {
		dbFail(c, err)
		return
	}
	s.Scheduler.Sync(&t)
	c.JSON(http.StatusOK, s.view(t, nil))
}

func (s *Server) updateTask(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	old, err := s.Store.GetTask(id)
	if err != nil {
		dbFail(c, err)
		return
	}
	t := *old
	if !bind(c, &t) {
		return
	}
	t.ID, t.CreatedAt = old.ID, old.CreatedAt
	if err := s.normalizeTask(&t); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if err := s.Store.DB.Save(&t).Error; err != nil {
		dbFail(c, err)
		return
	}
	s.Store.DB.Model(&store.Run{}).Where("task_id = ?", t.ID).Update("task_name", t.Name)
	s.Scheduler.Sync(&t)
	c.JSON(http.StatusOK, s.view(t, s.lastRuns()))
}

func (s *Server) setTaskEnabled(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if !bind(c, &req) {
		return
	}
	t, err := s.Store.GetTask(id)
	if err != nil {
		dbFail(c, err)
		return
	}
	t.Enabled = req.Enabled
	if err := s.Store.DB.Model(t).Update("enabled", req.Enabled).Error; err != nil {
		dbFail(c, err)
		return
	}
	s.Scheduler.Sync(t)
	c.JSON(http.StatusOK, s.view(*t, s.lastRuns()))
}

func (s *Server) deleteTask(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	if _, running := s.Engine.Running(id); running {
		failMsg(c, http.StatusConflict, "任务正在执行，请先取消")
		return
	}
	release, err := s.Engine.BeginMaintenance()
	if err != nil {
		failMsg(c, http.StatusConflict, "任务正在执行，请先取消")
		return
	}
	defer release()
	if err := s.Store.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&store.Task{}, id).Error; err != nil {
			return err
		}
		for _, model := range []any{&store.RecordState{}, &store.HealthState{}, &store.HealthCheck{}, &store.NotifyState{}} {
			if err := tx.Where("task_id = ?", id).Delete(model).Error; err != nil {
				return err
			}
		}
		return tx.Model(&store.Run{}).Where("task_id = ?", id).Update("health_check_id", nil).Error
	}); err != nil {
		dbFail(c, err)
		return
	}
	s.Scheduler.Remove(id)
	okJSON(c)
}

func (s *Server) cloneTask(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	t, err := s.Store.GetTask(id)
	if err != nil {
		dbFail(c, err)
		return
	}
	n := *t
	n.ID = 0
	n.Name = i18n.Sprintf(lang(c), "%s (副本)", t.Name)
	n.Enabled = false
	n.CreatedAt, n.UpdatedAt = time.Time{}, time.Time{}
	if err := s.Store.DB.Create(&n).Error; err != nil {
		dbFail(c, err)
		return
	}
	c.JSON(http.StatusOK, s.view(n, nil))
}

func (s *Server) enqueue(c *gin.Context, id uint, trigger string, dryRun bool) {
	runID, err := s.Engine.Enqueue(id, trigger, dryRun)
	if errors.Is(err, engine.ErrBusy) {
		fail(c, http.StatusConflict, err)
		return
	}
	if err != nil {
		dbFail(c, err)
		return
	}
	s.Log.Info("任务已触发", "task", id, "run", runID, "trigger", trigger, "dryRun", dryRun)
	c.JSON(http.StatusOK, gin.H{"runId": runID})
}

func (s *Server) runTask(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	// 请求体可省略；{dryRun: true} 表示试运行
	var req struct {
		DryRun bool `json:"dryRun"`
	}
	if !bindOptional(c, &req) {
		return
	}
	s.enqueue(c, id, "manual", req.DryRun)
}

func (s *Server) cronPreview(c *gin.Context) {
	times, err := scheduler.Preview(c.Query("expr"), 5)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	out := make([]string, 0, len(times))
	for _, t := range times {
		out = append(out, t.Format(time.RFC3339))
	}
	c.JSON(http.StatusOK, gin.H{"next": out})
}
