package engine

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lonelyman0108/cfst-ddns/internal/cfst"
	"github.com/lonelyman0108/cfst-ddns/internal/logbus"
	"github.com/lonelyman0108/cfst-ddns/internal/notify"
	"github.com/lonelyman0108/cfst-ddns/internal/schema"
	"github.com/lonelyman0108/cfst-ddns/internal/store"
)

func TestClassifyRunEvent(t *testing.T) {
	cases := []struct {
		name string
		run  store.Run
		want string
	}{
		{"dns updated", store.Run{Status: store.StatusSuccess, Changed: true}, store.NotifyEventDNSUpdated},
		{"ip unchanged", store.Run{Status: store.StatusSuccess, Changed: false}, store.NotifyEventIPUnchanged},
		{"partial failed", store.Run{Status: store.StatusPartial}, store.NotifyEventPartialFailed},
		{"no ip", store.Run{Status: store.StatusFailed, MessageKey: "noIP"}, store.NotifyEventNoQualifiedIP},
		{"health no qualified ip", store.Run{Status: store.StatusFailed, MessageKey: "healthNoQualifiedIP"}, store.NotifyEventNoQualifiedIP},
		{"verify failed", store.Run{Status: store.StatusFailed, MessageKey: "verifyFailed"}, store.NotifyEventVerifyFailed},
		{"proxy detected", store.Run{Status: store.StatusFailed, MessageKey: "proxyDetected"}, store.NotifyEventProxyDetected},
		{"all failed", store.Run{Status: store.StatusFailed, MessageKey: "allFailed"}, store.NotifyEventRunFailed},
		{"unknown error", store.Run{Status: store.StatusFailed, Message: "cfst crashed"}, store.NotifyEventRunFailed},
	}
	for _, tc := range cases {
		if got := ClassifyRunEvent(&tc.run); got != tc.want {
			t.Fatalf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestTaskNotifyOverride(t *testing.T) {
	n := &store.Notifier{
		Enabled:             true,
		Events:              []string{store.NotifyEventDNSUpdated, store.NotifyEventRunFailed},
		DeduplicateFailures: false,
	}
	channelTask := &store.Task{Notify: store.DefaultTaskNotifyConfig()}
	if !shouldNotifyEvent(n, channelTask, store.NotifyEventDNSUpdated) || shouldNotifyEvent(n, channelTask, store.NotifyEventNoQualifiedIP) {
		t.Fatal("channel mode should use notifier events")
	}
	if effectiveDeduplicate(n, channelTask) {
		t.Fatal("channel mode should use notifier dedup")
	}

	on := true
	customTask := &store.Task{
		Notify: store.TaskNotifyConfig{
			Mode:                store.NotifyModeCustom,
			Events:              []string{store.NotifyEventNoQualifiedIP},
			DeduplicateFailures: &on,
		},
	}
	if shouldNotifyEvent(n, customTask, store.NotifyEventDNSUpdated) || !shouldNotifyEvent(n, customTask, store.NotifyEventNoQualifiedIP) {
		t.Fatal("custom mode should override notifier events")
	}
	if !effectiveDeduplicate(n, customTask) {
		t.Fatal("custom mode should override dedup to true")
	}

	off := false
	n.DeduplicateFailures = true
	customTask.Notify.DeduplicateFailures = &off
	if effectiveDeduplicate(n, customTask) {
		t.Fatal("custom mode should override dedup to false")
	}
	customTask.Notify.DeduplicateFailures = nil
	if !effectiveDeduplicate(n, customTask) {
		t.Fatal("custom mode with nil dedup should inherit notifier setting")
	}
}

type webhookCapture struct {
	mu       sync.Mutex
	payloads []map[string]string
	fail     atomic.Bool
}

func newWebhookCapture(t *testing.T) (*httptest.Server, *webhookCapture) {
	t.Helper()
	cap := &webhookCapture{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cap.fail.Load() {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		body, _ := io.ReadAll(r.Body)
		var m map[string]string
		_ = json.Unmarshal(body, &m)
		cap.mu.Lock()
		cap.payloads = append(cap.payloads, m)
		cap.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	return srv, cap
}

func (c *webhookCapture) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.payloads)
}

func (c *webhookCapture) last() map[string]string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.payloads) == 0 {
		return nil
	}
	return c.payloads[len(c.payloads)-1]
}

func webhookConfig(url string) schema.Config {
	return schema.Config{
		"url":          url,
		"method":       "POST",
		"contentType":  "json",
		"bodyTemplate": `{"title":"{{title}}","content":"{{content}}","event":"{{event}}","level":"{{level}}","status":"{{status}}"}`,
	}
}

func TestNotifyDeduplicationAndReset(t *testing.T) {
	e, task, _ := healthEngine(t)
	srvDedup, capDedup := newWebhookCapture(t)
	srvAll, capAll := newWebhookCapture(t)
	srvFailOnly, capFailOnly := newWebhookCapture(t)

	nDedup := store.Notifier{
		Name:                "dedup",
		Type:                "webhook",
		Enabled:             true,
		Events:              []string{store.NotifyEventDNSUpdated, store.NotifyEventNoQualifiedIP, store.NotifyEventProxyDetected},
		DeduplicateFailures: true,
		Config:              webhookConfig(srvDedup.URL),
	}
	nAll := store.Notifier{
		Name:                "all",
		Type:                "webhook",
		Enabled:             true,
		Events:              []string{store.NotifyEventDNSUpdated, store.NotifyEventNoQualifiedIP, store.NotifyEventProxyDetected},
		DeduplicateFailures: false,
		Config:              webhookConfig(srvAll.URL),
	}
	// 只订阅失败、不订阅成功，验证任务恢复成功时依然会重置该渠道的异常去重状态
	nFailOnly := store.Notifier{
		Name:                "fail-only",
		Type:                "webhook",
		Enabled:             true,
		Events:              []string{store.NotifyEventNoQualifiedIP, store.NotifyEventProxyDetected},
		DeduplicateFailures: true,
		Config:              webhookConfig(srvFailOnly.URL),
	}
	for _, n := range []*store.Notifier{&nDedup, &nAll, &nFailOnly} {
		if err := e.Store.SaveNotifier(n); err != nil {
			t.Fatal(err)
		}
	}
	task.NotifierIDs = []uint{nDedup.ID, nAll.ID, nFailOnly.ID}
	e.Store.DB.Save(task)

	rl := logbus.NewHub().Open(1)
	noIP := &store.Run{Status: store.StatusFailed, MessageKey: "noIP", Message: "无可用 IP"}
	proxyErr := &store.Run{Status: store.StatusFailed, MessageKey: "proxyDetected", Message: "检测到代理"}
	updated := &store.Run{Status: store.StatusSuccess, Changed: true, Message: "DNS 记录已更新"}

	// 第 1 次 no_qualified_ip：三者都发
	e.notify(task, noIP, rl)
	if capDedup.count() != 1 || capAll.count() != 1 || capFailOnly.count() != 1 {
		t.Fatalf("1st noIP counts=%d/%d/%d", capDedup.count(), capAll.count(), capFailOnly.count())
	}
	// 第 2、3 次 no_qualified_ip：开启去重的静默，未开启去重的继续发
	e.notify(task, noIP, rl)
	e.notify(task, noIP, rl)
	if capDedup.count() != 1 || capAll.count() != 3 || capFailOnly.count() != 1 {
		t.Fatalf("repeated noIP counts=%d/%d/%d", capDedup.count(), capAll.count(), capFailOnly.count())
	}
	// 异常类型切换为 proxy_detected：先模拟 dedup 渠道发送失败，验证失败不写入去重状态，下次仍重试
	capDedup.fail.Store(true)
	e.notify(task, proxyErr, rl)
	if capDedup.count() != 1 || capFailOnly.count() != 2 {
		t.Fatalf("proxy fail retry setup counts=%d/%d", capDedup.count(), capFailOnly.count())
	}
	capDedup.fail.Store(false)
	e.notify(task, proxyErr, rl)
	if capDedup.count() != 2 || capFailOnly.count() != 2 {
		t.Fatalf("proxy retry counts=%d/%d", capDedup.count(), capFailOnly.count())
	}
	// 同类 proxy_detected 再次出现：dedup 也静默
	e.notify(task, proxyErr, rl)
	if capDedup.count() != 2 {
		t.Fatalf("proxy should be deduplicated, got %d", capDedup.count())
	}

	// DNS 更新成功：dedup 收到更新通知（含静默次数说明），failOnly 不订阅更新但也必须被重置
	e.notify(task, updated, rl)
	if capDedup.count() != 3 || capFailOnly.count() != 2 {
		t.Fatalf("after recovery counts=%d/%d", capDedup.count(), capFailOnly.count())
	}
	if !strings.Contains(capDedup.last()["content"], "期间已静默同类异常 1 次") {
		t.Fatalf("expected suppressed note in recovery message, got %q", capDedup.last()["content"])
	}

	// 恢复后再次出现 proxy_detected：所有开启去重渠道均已重置，必须重新发送
	e.notify(task, proxyErr, rl)
	if capDedup.count() != 4 || capFailOnly.count() != 3 {
		t.Fatalf("after reset proxy counts=%d/%d", capDedup.count(), capFailOnly.count())
	}
}

func TestHealthEventsAndIndependentScopeDedup(t *testing.T) {
	e, task, _ := healthEngine(t)
	installHealthFakeCFST(t, e)
	srv, cap := newWebhookCapture(t)

	notifier := store.Notifier{
		Name:                "health-full",
		Type:                "webhook",
		Enabled:             true,
		DeduplicateFailures: true,
		Events: []string{
			store.NotifyEventNoQualifiedIP,
			store.NotifyEventHealthTriggered,
			store.NotifyEventHealthRecovered,
		},
		Config: webhookConfig(srv.URL),
	}
	if err := e.Store.SaveNotifier(&notifier); err != nil {
		t.Fatal(err)
	}
	task.NotifierIDs = []uint{notifier.ID}
	task.HealthCheck.ConsecutiveFailures = 2
	task.HealthCheck.CooldownMinutes = 0
	task.HealthCheck.MinSpeed = 20
	e.Store.DB.Save(task)

	setProbeSpeed := func(speed float64) {
		e.HealthProbe = func(context.Context, cfst.RunOptions, cfst.Output) ([]store.SpeedResult, error) {
			return []store.SpeedResult{{IP: "1.1.1.1", Latency: 50, Speed: speed}}, nil
		}
	}

	runHealthJob := func() {
		e.executeJob(context.Background(), job{kind: "health", taskID: task.ID})
		// 如果触发了完整测速，立刻执行队列中的完整测速
		select {
		case j := <-e.queue:
			e.executeJob(context.Background(), j)
		default:
		}
	}

	// 1. 偶发 1 次异常（未达阈值 2）后立即恢复健康：不应发任何异常或恢复通知
	setProbeSpeed(1)
	runHealthJob()
	setProbeSpeed(30)
	runHealthJob()
	if cap.count() != 0 {
		t.Fatalf("transient single failure should not notify, got %+v", cap.payloads)
	}

	// 2. 连续 2 次不健康触发重测，且重测结果无达标 IP：收到 1 次 health_triggered + 1 次 no_qualified_ip
	setProbeSpeed(1)
	runHealthJob()
	runHealthJob()
	if cap.count() != 2 {
		t.Fatalf("expected health_triggered + no_qualified_ip, got %d: %+v", cap.count(), cap.payloads)
	}
	if cap.payloads[0]["event"] != store.NotifyEventHealthTriggered || cap.payloads[0]["level"] != notify.LevelWarning {
		t.Fatalf("first event unexpected: %+v", cap.payloads[0])
	}
	if cap.payloads[1]["event"] != store.NotifyEventNoQualifiedIP || cap.payloads[1]["level"] != notify.LevelWarning {
		t.Fatalf("second event unexpected: %+v", cap.payloads[1])
	}

	// 3. 晚高峰持续异常，冷却为 0 再次触发重测并依然无达标 IP：health 轨道与 run 轨道各自独立去重，均静默！
	runHealthJob()
	if cap.count() != 2 {
		t.Fatalf("repeated health_triggered + no_qualified_ip should both be deduplicated, got %d: %+v", cap.count(), cap.payloads)
	}

	// 4. 恢复健康：收到 1 次 health_recovered，并包含静默次数说明
	setProbeSpeed(30)
	runHealthJob()
	if cap.count() != 3 || cap.last()["event"] != store.NotifyEventHealthRecovered || cap.last()["level"] != notify.LevelSuccess {
		t.Fatalf("expected health_recovered, got %d: %+v", cap.count(), cap.payloads)
	}
	if !strings.Contains(cap.last()["content"], "期间已静默同类异常 1 次") {
		t.Fatalf("expected suppressed count in health recovered message, got %q", cap.last()["content"])
	}

	// 5. 持续健康不再重复发恢复通知
	runHealthJob()
	if cap.count() != 3 {
		t.Fatalf("subsequent healthy check should not repeat recovery notification, got %d", cap.count())
	}

	// 验证 BuildHealthTriggeredMessage / BuildHealthRecoveredMessage 格式稳定
	now := time.Now()
	chk := &store.HealthCheck{
		CheckedAt:     now,
		FailureReason: "speed",
		Results: []store.HealthResult{
			{IP: "1.1.1.1", Latency: 42, Speed: 1.5, LatencyMeasured: true, SpeedMeasured: true, Status: store.HealthStatusUnhealthy, Reason: "speed"},
		},
	}
	trig := BuildHealthTriggeredMessage("CFST", task, chk, 99, 2)
	if trig.Event != store.NotifyEventHealthTriggered || !strings.Contains(trig.Content, "执行 #99") || !strings.Contains(trig.Content, "速度低于阈值") {
		t.Fatalf("unexpected triggered message: %+v", trig)
	}
}
