package engine

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lonelyman0108/cfst-ddns/internal/logbus"
	"github.com/lonelyman0108/cfst-ddns/internal/notify"
	"github.com/lonelyman0108/cfst-ddns/internal/store"
)

var actionText = map[string]string{
	"create": "新建", "update": "更新", "delete": "删除", "skip": "未变化", "error": "失败",
}

var healthReasonLabels = map[string]string{
	"latency":       "延迟超过阈值",
	"speed":         "速度低于阈值",
	"unreachable":   "节点不可达",
	"verifyFailed":  "协议验证未通过",
	"timeout":       "检测超时",
	"noRecords":     "缺少 DNS 记录",
	"missingResult": "无测速结果",
}

func formatHealthReason(reason string) string {
	if label, ok := healthReasonLabels[reason]; ok {
		return fmt.Sprintf("%s（%s）", label, reason)
	}
	if reason == "" {
		return "未知原因"
	}
	return reason
}

// ClassifyRunEvent 将一次任务执行归类为细粒度通知事件。
func ClassifyRunEvent(run *store.Run) string {
	switch run.Status {
	case store.StatusSuccess:
		if run.Changed {
			return store.NotifyEventDNSUpdated
		}
		return store.NotifyEventIPUnchanged
	case store.StatusPartial:
		return store.NotifyEventPartialFailed
	case store.StatusFailed:
		switch run.MessageKey {
		case "noIP", "healthNoQualifiedIP":
			return store.NotifyEventNoQualifiedIP
		case "verifyFailed":
			return store.NotifyEventVerifyFailed
		case "proxyDetected":
			return store.NotifyEventProxyDetected
		default:
			return store.NotifyEventRunFailed
		}
	default:
		return store.NotifyEventRunFailed
	}
}

// EventLevel 返回通知事件对应的严重级别。
func EventLevel(event string) string {
	switch event {
	case store.NotifyEventDNSUpdated, store.NotifyEventHealthRecovered:
		return notify.LevelSuccess
	case store.NotifyEventIPUnchanged, store.NotifyEventUpdateAvailable:
		return notify.LevelInfo
	case store.NotifyEventPartialFailed, store.NotifyEventNoQualifiedIP, store.NotifyEventVerifyFailed,
		store.NotifyEventProxyDetected, store.NotifyEventHealthTriggered:
		return notify.LevelWarning
	default:
		return notify.LevelError
	}
}

func runEventTitle(event string, run *store.Run) string {
	switch event {
	case store.NotifyEventDNSUpdated:
		return "DNS 已变更"
	case store.NotifyEventIPUnchanged:
		return "IP 未变化"
	case store.NotifyEventPartialFailed:
		return "部分更新失败"
	case store.NotifyEventNoQualifiedIP:
		if run != nil && run.MessageKey == "healthNoQualifiedIP" {
			return "无达标 IP"
		}
		return "无可用 IP"
	case store.NotifyEventVerifyFailed:
		return "协议验证未通过"
	case store.NotifyEventProxyDetected:
		return "检测到代理拦截"
	default:
		return "执行失败"
	}
}

// BuildMessage 生成执行结果通知。
func BuildMessage(prefix string, task *store.Task, run *store.Run) notify.Message {
	event := ClassifyRunEvent(run)
	title := strings.TrimSpace(fmt.Sprintf("%s %s - %s", strings.TrimSpace(prefix), runEventTitle(event, run), task.Name))

	var txt, md strings.Builder
	if run.Trigger == "health" {
		line := fmt.Sprintf("触发方式: 健康检查（%s）", run.HealthReason)
		if run.HealthCheckID != nil {
			line += fmt.Sprintf(" #%d", *run.HealthCheckID)
		}
		txt.WriteString(line + "\n")
		md.WriteString(line + "\n\n")
	}
	hasBest := run.BestIPv4 != "" || run.BestIPv6 != ""
	best := func(ipType, bestIP, label string) {
		writeResult := func(r store.SpeedResult) {
			line := fmt.Sprintf("%s: %s（%.0f ms / %.2f MB/s / %s）", label, r.IP, r.Latency, r.Speed, orNA(r.Colo))
			txt.WriteString(line + "\n")
			md.WriteString("- **" + label + "**: `" + r.IP + "` " + fmt.Sprintf("%.0f ms / %.2f MB/s / %s", r.Latency, r.Speed, orNA(r.Colo)) + "\n")
		}
		if bestIP != "" {
			for _, r := range run.Results {
				if r.IPType == ipType && r.IP == bestIP {
					writeResult(r)
					return
				}
			}
			txt.WriteString(fmt.Sprintf("%s: %s\n", label, bestIP))
			md.WriteString("- **" + label + "**: `" + bestIP + "`\n")
			return
		}
		if hasBest || run.Status == store.StatusFailed {
			return
		}
		for _, r := range run.Results {
			if r.IPType == ipType && r.Rank == 1 {
				writeResult(r)
				return
			}
		}
	}
	best("v4", run.BestIPv4, "最优 IPv4")
	best("v6", run.BestIPv6, "最优 IPv6")
	if run.Message != "" {
		txt.WriteString("结果: " + run.Message + "\n")
		md.WriteString("- **结果**: " + run.Message + "\n")
	}
	if len(run.Changes) > 0 {
		txt.WriteString("\n记录变更:\n")
		md.WriteString("\n**记录变更**\n\n")
		for _, c := range run.Changes {
			var detail string
			switch c.Action {
			case "update":
				detail = c.OldValue + " → " + c.NewValue
			case "create":
				detail = c.NewValue
			case "delete":
				detail = c.OldValue
			case "skip":
				detail = c.NewValue
			case "error":
				detail = c.Message
			}
			line := fmt.Sprintf("[%s] %s %s %s", actionText[c.Action], c.FQDN, c.Type, detail)
			txt.WriteString(line + "\n")
			md.WriteString("- " + line + "\n")
		}
	}
	ts := time.Now().Format("2006-01-02 15:04:05")
	if run.FinishedAt != nil {
		ts = run.FinishedAt.Format("2006-01-02 15:04:05")
	}
	dur := (time.Duration(run.DurationMs) * time.Millisecond).Round(time.Second)
	txt.WriteString(fmt.Sprintf("\n耗时: %s\n时间: %s", dur, ts))
	md.WriteString(fmt.Sprintf("\n耗时: %s  \n时间: %s", dur, ts))
	return notify.Message{
		Title:    title,
		Content:  txt.String(),
		Markdown: md.String(),
		Success:  run.Status == store.StatusSuccess,
		Event:    event,
		Level:    EventLevel(event),
	}
}

func formatHealthMetric(r store.HealthResult) string {
	parts := []string{}
	if r.LatencyMeasured || r.Latency > 0 {
		parts = append(parts, fmt.Sprintf("%.0f ms", r.Latency))
	}
	if r.SpeedMeasured || r.Speed > 0 {
		parts = append(parts, fmt.Sprintf("%.2f MB/s", r.Speed))
	}
	if r.Reason != "" {
		parts = append(parts, formatHealthReason(r.Reason))
	}
	if r.Detail != "" {
		parts = append(parts, r.Detail)
	}
	return strings.Join(parts, " / ")
}

// BuildHealthTriggeredMessage 生成健康检查异常并触发重测的通知。
func BuildHealthTriggeredMessage(prefix string, task *store.Task, check *store.HealthCheck, runID uint, consecutive int) notify.Message {
	title := strings.TrimSpace(fmt.Sprintf("%s 健康检查异常 - %s", strings.TrimSpace(prefix), task.Name))
	var txt, md strings.Builder
	summary := fmt.Sprintf("连续 %d 次健康检查异常，已触发重新测速（执行 #%d）", max(1, consecutive), runID)
	txt.WriteString("状态: " + summary + "\n")
	md.WriteString("- **状态**: " + summary + "\n")
	if check != nil && check.FailureReason != "" {
		reason := formatHealthReason(check.FailureReason)
		txt.WriteString("异常原因: " + reason + "\n")
		md.WriteString("- **异常原因**: " + reason + "\n")
	}
	if check != nil {
		var items []store.HealthResult
		for _, r := range check.Results {
			if r.Status == store.HealthStatusUnhealthy || (!r.Healthy && r.Status != store.HealthStatusSkipped && r.Status != store.HealthStatusUnknown) {
				items = append(items, r)
			}
		}
		if len(items) > 0 {
			txt.WriteString("\n异常明细:\n")
			md.WriteString("\n**异常明细**\n\n")
			limit := min(len(items), 10)
			for _, r := range items[:limit] {
				ip := r.IP
				if ip == "" {
					ip = r.TargetKey
				}
				metric := formatHealthMetric(r)
				if metric != "" {
					txt.WriteString(fmt.Sprintf("- %s（%s）\n", ip, metric))
					md.WriteString(fmt.Sprintf("- `%s` %s\n", ip, metric))
				} else {
					txt.WriteString(fmt.Sprintf("- %s\n", ip))
					md.WriteString(fmt.Sprintf("- `%s`\n", ip))
				}
			}
			if len(items) > limit {
				more := fmt.Sprintf("其余 %d 项已省略", len(items)-limit)
				txt.WriteString(more + "\n")
				md.WriteString("- " + more + "\n")
			}
		}
	}
	ts := time.Now().Format("2006-01-02 15:04:05")
	if check != nil && !check.CheckedAt.IsZero() {
		ts = check.CheckedAt.Local().Format("2006-01-02 15:04:05")
	}
	txt.WriteString("\n时间: " + ts)
	md.WriteString("\n时间: " + ts)
	return notify.Message{
		Title:    title,
		Content:  txt.String(),
		Markdown: md.String(),
		Success:  false,
		Event:    store.NotifyEventHealthTriggered,
		Level:    EventLevel(store.NotifyEventHealthTriggered),
	}
}

// BuildHealthRecoveredMessage 生成健康检查恢复正常的通知。
func BuildHealthRecoveredMessage(prefix string, task *store.Task, check *store.HealthCheck) notify.Message {
	title := strings.TrimSpace(fmt.Sprintf("%s 健康检查已恢复 - %s", strings.TrimSpace(prefix), task.Name))
	var txt, md strings.Builder
	txt.WriteString("状态: 当前 DNS 记录已恢复健康\n")
	md.WriteString("- **状态**: 当前 DNS 记录已恢复健康\n")
	if check != nil {
		var items []store.HealthResult
		for _, r := range check.Results {
			if r.Status == store.HealthStatusHealthy || r.Healthy {
				items = append(items, r)
			}
		}
		if len(items) > 0 {
			txt.WriteString("\n当前节点:\n")
			md.WriteString("\n**当前节点**\n\n")
			limit := min(len(items), 10)
			for _, r := range items[:limit] {
				metric := formatHealthMetric(r)
				if metric != "" {
					txt.WriteString(fmt.Sprintf("- %s（%s）\n", r.IP, metric))
					md.WriteString(fmt.Sprintf("- `%s` %s\n", r.IP, metric))
				} else {
					txt.WriteString(fmt.Sprintf("- %s\n", r.IP))
					md.WriteString(fmt.Sprintf("- `%s`\n", r.IP))
				}
			}
			if len(items) > limit {
				more := fmt.Sprintf("其余 %d 项已省略", len(items)-limit)
				txt.WriteString(more + "\n")
				md.WriteString("- " + more + "\n")
			}
		}
	}
	ts := time.Now().Format("2006-01-02 15:04:05")
	if check != nil && !check.CheckedAt.IsZero() {
		ts = check.CheckedAt.Local().Format("2006-01-02 15:04:05")
	}
	txt.WriteString("\n时间: " + ts)
	md.WriteString("\n时间: " + ts)
	return notify.Message{
		Title:    title,
		Content:  txt.String(),
		Markdown: md.String(),
		Success:  true,
		Event:    store.NotifyEventHealthRecovered,
		Level:    EventLevel(store.NotifyEventHealthRecovered),
	}
}

func appendSuppressedNote(msg notify.Message, suppressed int) notify.Message {
	if suppressed <= 0 {
		return msg
	}
	note := fmt.Sprintf("期间已静默同类异常 %d 次", suppressed)
	msg.Content += "\n" + note
	msg.Markdown += "  \n" + note
	return msg
}

func orNA(s string) string {
	if s == "" {
		return "N/A"
	}
	return s
}

// shouldNotifyEvent 判断某个渠道在当前任务配置下是否订阅了指定事件。
func shouldNotifyEvent(n *store.Notifier, task *store.Task, event string) bool {
	if !n.Enabled {
		return false
	}
	if task != nil && task.Notify.Mode == store.NotifyModeCustom {
		return slices.Contains(task.Notify.Events, event)
	}
	return n.Subscribes(event)
}

// shouldNotify 判断某个渠道是否需要接收此次执行结果（无任务级覆盖）。
func shouldNotify(n *store.Notifier, run *store.Run) bool {
	return shouldNotifyEvent(n, nil, ClassifyRunEvent(run))
}

func effectiveDeduplicate(n *store.Notifier, task *store.Task) bool {
	if task != nil && task.Notify.Mode == store.NotifyModeCustom && task.Notify.DeduplicateFailures != nil {
		return *task.Notify.DeduplicateFailures
	}
	return n.DeduplicateFailures
}

func (e *Engine) dispatchTaskEvent(task *store.Task, event string, msg notify.Message, logf func(string, ...any)) {
	isFailure := store.IsFailureNotifyEvent(event)
	scope := store.NotifyEventScope(event)

	// 正常或恢复事件先读取各渠道曾静默的次数，再统一重置该任务对应轨道的异常状态（即使未订阅成功通知也必须重置）。
	suppressedByNotifier := map[uint]int{}
	if !isFailure && scope != "" && e.Store != nil {
		for _, id := range task.NotifierIDs {
			if st, err := e.Store.GetNotifyState(task.ID, id, scope); err == nil && st.SuppressedCount > 0 {
				suppressedByNotifier[id] = st.SuppressedCount
			}
		}
		scopes := []string{scope}
		if event == store.NotifyEventDNSUpdated {
			scopes = append(scopes, store.NotifyScopeHealth)
		}
		if err := e.Store.ResetNotifyStates(task.ID, scopes...); err != nil && e.Log != nil {
			e.Log.Warn("重置通知去重状态失败", "task", task.ID, "err", err)
		}
	}

	if len(task.NotifierIDs) == 0 {
		return
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	for _, id := range task.NotifierIDs {
		n, err := e.Store.GetNotifier(id)
		if err != nil {
			if logf != nil {
				logf("! 通知渠道 #%d 不存在，已跳过", id)
			}
			continue
		}
		if !shouldNotifyEvent(n, task, event) {
			continue
		}
		if isFailure && scope != "" && effectiveDeduplicate(n, task) {
			state, stateErr := e.Store.GetNotifyState(task.ID, n.ID, scope)
			if stateErr == nil && state.LastEvent == event {
				state.SuppressedCount++
				if saveErr := e.Store.SaveNotifyState(*state); saveErr != nil && e.Log != nil {
					e.Log.Warn("保存通知静默计数失败", "task", task.ID, "notifier", n.ID, "err", saveErr)
				}
				if logf != nil {
					logf("= 通知「%s」已静默（连续同类异常第 %d 次）", n.Name, state.SuppressedCount+1)
				} else if e.Log != nil {
					e.Log.Info("健康检查通知已静默", "task", task.Name, "notifier", n.Name, "event", event, "suppressed", state.SuppressedCount)
				}
				continue
			}
		}
		outMsg := appendSuppressedNote(msg, suppressedByNotifier[n.ID])
		wg.Add(1)
		go func(n *store.Notifier, m notify.Message) {
			defer wg.Done()
			err := Send(n, m)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if logf != nil {
					logf("✗ 通知「%s」发送失败: %v", n.Name, err)
				} else if e.Log != nil {
					e.Log.Warn("健康检查通知发送失败", "task", task.Name, "notifier", n.Name, "event", event, "err", err)
				}
				return
			}
			if isFailure && scope != "" {
				if saveErr := e.Store.SaveNotifyState(store.NotifyState{
					TaskID:          task.ID,
					NotifierID:      n.ID,
					Scope:           scope,
					LastEvent:       event,
					SuppressedCount: 0,
					LastNotifiedAt:  time.Now(),
				}); saveErr != nil && e.Log != nil {
					e.Log.Warn("保存通知去重状态失败", "task", task.ID, "notifier", n.ID, "err", saveErr)
				}
			}
			if logf != nil {
				logf("✓ 通知「%s」已发送", n.Name)
			} else if e.Log != nil {
				e.Log.Info("健康检查通知已发送", "task", task.Name, "notifier", n.Name, "event", event)
			}
		}(n, outMsg)
	}
	wg.Wait()
}

func (e *Engine) notify(task *store.Task, run *store.Run, rl *logbus.RunLog) {
	event := ClassifyRunEvent(run)
	msg := BuildMessage(e.Store.GetSettings().NotifyTitlePrefix, task, run)
	var logf func(string, ...any)
	if rl != nil {
		logf = rl.Printf
	}
	e.dispatchTaskEvent(task, event, msg, logf)
}

func (e *Engine) notifyHealthTriggered(taskID uint, check *store.HealthCheck, runID uint, consecutive int) {
	task, err := e.Store.GetTask(taskID)
	if err != nil {
		return
	}
	msg := BuildHealthTriggeredMessage(e.Store.GetSettings().NotifyTitlePrefix, task, check, runID, consecutive)
	e.dispatchTaskEvent(task, store.NotifyEventHealthTriggered, msg, nil)
}

func (e *Engine) notifyHealthRecovered(taskID uint, check *store.HealthCheck) {
	task, err := e.Store.GetTask(taskID)
	if err != nil {
		return
	}
	msg := BuildHealthRecoveredMessage(e.Store.GetSettings().NotifyTitlePrefix, task, check)
	e.dispatchTaskEvent(task, store.NotifyEventHealthRecovered, msg, nil)
}

// Send 通过一个渠道发送消息。
func Send(n *store.Notifier, msg notify.Message) error {
	nt, err := notify.New(n.Type, n.Config)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return nt.Send(ctx, msg)
}
