package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/lonelyman0108/cfst-ddns/internal/store"
)

func TestTaskDownloadBudgetShare(t *testing.T) {
	cfg30 := store.SpeedTestConfig{DownloadBudgetMinutes: 30}
	cfg90 := store.SpeedTestConfig{DownloadBudgetMinutes: 90}
	cfgDefault := store.SpeedTestConfig{} // 0 -> 默认 30m

	// 无 deadline 时直接返回配置生效值
	if got := taskDownloadBudget(context.Background(), cfgDefault, 1); got != 30*time.Minute {
		t.Fatalf("no deadline default=%v, want 30m", got)
	}

	// 全局 2 小时下，双栈 30m 各自完整保留 30m
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
	defer cancel()
	if got := taskDownloadBudget(ctx, cfg30, 2); got != 30*time.Minute {
		t.Fatalf("dual-stack 30m got=%v, want 30m", got)
	}

	// 全局 2 小时下，双栈配置 90m 时按剩余额度均分（约 57.5m），避免前一个类型饿死后一个类型
	got90 := taskDownloadBudget(ctx, cfg90, 2)
	if got90 < 56*time.Minute || got90 > 58*time.Minute {
		t.Fatalf("dual-stack 90m share got=%v, want ~57.5m", got90)
	}

	// 极短剩余时间（如 5s）下返回的预算绝不超过实际剩余时间
	shortCtx, shortCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shortCancel()
	gotShort := taskDownloadBudget(shortCtx, cfg30, 1)
	if gotShort <= 0 || gotShort > 5*time.Second {
		t.Fatalf("short deadline budget=%v, want in (0, 5s]", gotShort)
	}
}

func TestTwoStageAfterPingDetectsProxyAnomalyBeforeDownload(t *testing.T) {
	e, task, fp := healthEngine(t)
	installHealthFakeCFST(t, e)
	t.Setenv("FAKE_CFST_LOCAL", "1")
	t.Setenv("FAKE_CFST_ROWS", "10")

	task.IPType = "both"
	task.SpeedTest.MinSpeed = 5
	task.SpeedTest.DownloadCount = 5
	task.SpeedTest.DownloadBudgetMinutes = 30
	e.Store.DB.Save(task)

	id, err := e.Enqueue(task.ID, "manual", false)
	if err != nil {
		t.Fatal(err)
	}
	e.executeJob(context.Background(), <-e.queue)

	var run store.Run
	e.Store.DB.First(&run, id)
	if run.Status != store.StatusFailed || run.MessageKey != "proxyDetected" {
		t.Fatalf("expected proxyDetected failure, got status=%s key=%s msg=%s", run.Status, run.MessageKey, run.Message)
	}
	if run.Network == nil || !run.Network.ProxySuspected || run.Network.Reason != "latency" {
		t.Fatalf("network=%+v", run.Network)
	}
	if len(run.Results) == 0 || run.ResultTotals["v4"] != 10 {
		t.Fatalf("expected stage 1 ping results preserved for inspection, len=%d totals=%+v", len(run.Results), run.ResultTotals)
	}
	if strings.Contains(run.Log, "阶段 2：分批下载测速") {
		t.Fatalf("should abort before stage 2 download when ping latency is anomalous:\n%s", run.Log)
	}
	if strings.Contains(run.Log, "开始 IPv6 测速") {
		t.Fatalf("should skip IPv6 after IPv4 latency anomaly:\n%s", run.Log)
	}
	if fp.records["1"].Value != "1.1.1.1" {
		t.Fatalf("DNS should remain unchanged, got %+v", fp.records)
	}
}
