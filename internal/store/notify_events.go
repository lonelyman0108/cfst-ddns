package store

import (
	"slices"
	"strings"

	"github.com/lonelyman0108/cfst-ddns/internal/i18n"
)

const (
	// 任务执行结果事件
	NotifyEventDNSUpdated    = "dns_updated"
	NotifyEventIPUnchanged   = "ip_unchanged"
	NotifyEventPartialFailed = "partial_failed"
	NotifyEventNoQualifiedIP = "no_qualified_ip"
	NotifyEventVerifyFailed  = "verify_failed"
	NotifyEventProxyDetected = "proxy_detected"
	NotifyEventRunFailed     = "run_failed"

	// 健康检查事件
	NotifyEventHealthTriggered = "health_triggered"
	NotifyEventHealthRecovered = "health_recovered"

	// 系统事件（仅通知渠道级）
	NotifyEventUpdateAvailable = "update_available"

	// 去重状态轨道
	NotifyScopeRun    = "run"
	NotifyScopeHealth = "health"

	// 任务通知策略模式
	NotifyModeChannel = "channel"
	NotifyModeCustom  = "custom"
)

// AllNotifyEvents 为全部支持的通知事件（规范顺序）。
var AllNotifyEvents = []string{
	NotifyEventDNSUpdated,
	NotifyEventIPUnchanged,
	NotifyEventPartialFailed,
	NotifyEventNoQualifiedIP,
	NotifyEventVerifyFailed,
	NotifyEventProxyDetected,
	NotifyEventRunFailed,
	NotifyEventHealthTriggered,
	NotifyEventHealthRecovered,
	NotifyEventUpdateAvailable,
}

// TaskNotifyEvents 为任务级允许配置的事件（不含系统级新版本提醒）。
var TaskNotifyEvents = []string{
	NotifyEventDNSUpdated,
	NotifyEventIPUnchanged,
	NotifyEventPartialFailed,
	NotifyEventNoQualifiedIP,
	NotifyEventVerifyFailed,
	NotifyEventProxyDetected,
	NotifyEventRunFailed,
	NotifyEventHealthTriggered,
	NotifyEventHealthRecovered,
}

// FailureRunNotifyEvents 为任务执行异常类事件。
var FailureRunNotifyEvents = []string{
	NotifyEventPartialFailed,
	NotifyEventNoQualifiedIP,
	NotifyEventVerifyFailed,
	NotifyEventProxyDetected,
	NotifyEventRunFailed,
}

// DefaultNotifierEvents 返回新建通知渠道的推荐默认事件（除 IP 未变化外全部事件）。
func DefaultNotifierEvents() []string {
	return []string{
		NotifyEventDNSUpdated,
		NotifyEventPartialFailed,
		NotifyEventNoQualifiedIP,
		NotifyEventVerifyFailed,
		NotifyEventProxyDetected,
		NotifyEventRunFailed,
		NotifyEventHealthTriggered,
		NotifyEventHealthRecovered,
		NotifyEventUpdateAvailable,
	}
}

// DefaultTaskNotifyConfig 返回任务默认的通知策略（沿用各绑定渠道设置）。
func DefaultTaskNotifyConfig() TaskNotifyConfig {
	return TaskNotifyConfig{
		Mode:   NotifyModeChannel,
		Events: []string{},
	}
}

// WithDefaults 为历史任务或零值补齐默认通知策略。
func (c TaskNotifyConfig) WithDefaults() TaskNotifyConfig {
	if c.Mode == "" {
		c.Mode = NotifyModeChannel
	}
	if c.Events == nil {
		c.Events = []string{}
	}
	return c
}

// IsFailureNotifyEvent 判断事件是否属于异常事件（参与连续同类异常去重）。
func IsFailureNotifyEvent(event string) bool {
	switch event {
	case NotifyEventPartialFailed, NotifyEventNoQualifiedIP, NotifyEventVerifyFailed,
		NotifyEventProxyDetected, NotifyEventRunFailed, NotifyEventHealthTriggered:
		return true
	}
	return false
}

// NotifyEventScope 返回事件所属的去重轨道。
func NotifyEventScope(event string) string {
	switch event {
	case NotifyEventDNSUpdated, NotifyEventIPUnchanged, NotifyEventPartialFailed,
		NotifyEventNoQualifiedIP, NotifyEventVerifyFailed, NotifyEventProxyDetected, NotifyEventRunFailed:
		return NotifyScopeRun
	case NotifyEventHealthTriggered, NotifyEventHealthRecovered:
		return NotifyScopeHealth
	default:
		return ""
	}
}

// NormalizeNotifyEvents 校验、去重并按规范顺序返回事件列表。
func NormalizeNotifyEvents(events []string, allowSystem bool) ([]string, error) {
	allowed := TaskNotifyEvents
	if allowSystem {
		allowed = AllNotifyEvents
	}
	set := make(map[string]bool, len(events))
	for _, raw := range events {
		ev := strings.TrimSpace(raw)
		if ev == "" {
			continue
		}
		if !slices.Contains(allowed, ev) {
			return nil, i18n.Errorf("不支持的通知事件: %s", ev)
		}
		set[ev] = true
	}
	out := make([]string, 0, len(set))
	for _, ev := range allowed {
		if set[ev] {
			out = append(out, ev)
		}
	}
	return out, nil
}

// LegacyEventsFromFlags 将旧版布尔开关无损映射为细粒度事件列表。
func LegacyEventsFromFlags(onSuccess, onFailure, onlyOnChange, onUpdate bool) []string {
	events := []string{}
	if onSuccess {
		events = append(events, NotifyEventDNSUpdated)
		if !onlyOnChange {
			events = append(events, NotifyEventIPUnchanged)
		}
	}
	if onFailure {
		events = append(events, FailureRunNotifyEvents...)
	}
	if onUpdate {
		events = append(events, NotifyEventUpdateAvailable)
	}
	return events
}

// EffectiveEvents 返回通知渠道实际生效的事件列表；历史未设置 Events（nil）时按旧开关推导。
func (n *Notifier) EffectiveEvents() []string {
	if n.Events == nil {
		return LegacyEventsFromFlags(n.OnSuccess, n.OnFailure, n.OnlyOnChange, n.OnUpdate)
	}
	out := make([]string, len(n.Events))
	copy(out, n.Events)
	return out
}

// Subscribes 判断通知渠道是否订阅了指定事件。
func (n *Notifier) Subscribes(event string) bool {
	return slices.Contains(n.EffectiveEvents(), event)
}

// SyncLegacyFlags 根据 Events 反向同步旧版布尔字段以保持兼容。
func (n *Notifier) SyncLegacyFlags() {
	if n.Events == nil {
		n.Events = LegacyEventsFromFlags(n.OnSuccess, n.OnFailure, n.OnlyOnChange, n.OnUpdate)
	}
	hasDNSUpdated := slices.Contains(n.Events, NotifyEventDNSUpdated)
	hasIPUnchanged := slices.Contains(n.Events, NotifyEventIPUnchanged)
	n.OnSuccess = hasDNSUpdated || hasIPUnchanged
	n.OnlyOnChange = hasDNSUpdated && !hasIPUnchanged
	n.OnFailure = false
	for _, ev := range FailureRunNotifyEvents {
		if slices.Contains(n.Events, ev) {
			n.OnFailure = true
			break
		}
	}
	n.OnUpdate = slices.Contains(n.Events, NotifyEventUpdateAvailable)
}
