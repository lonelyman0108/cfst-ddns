package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/lonelyman0108/cfst-ddns/internal/auth"
	"github.com/lonelyman0108/cfst-ddns/internal/cfst"
	"github.com/lonelyman0108/cfst-ddns/internal/engine"
	"github.com/lonelyman0108/cfst-ddns/internal/logbus"
	"github.com/lonelyman0108/cfst-ddns/internal/scheduler"
	"github.com/lonelyman0108/cfst-ddns/internal/schema"
	"github.com/lonelyman0108/cfst-ddns/internal/secret"
	"github.com/lonelyman0108/cfst-ddns/internal/store"
)

func healthServer(t *testing.T) (*Server, func(string, string, any) *httptest.ResponseRecorder, *store.Task) {
	t.Helper()
	dir := t.TempDir()
	box, err := secret.New("api-health")
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "db"), box)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	hub := logbus.NewHub()
	mgr := &cfst.Manager{Dir: dir, Log: log}
	eng := engine.New(st, mgr, hub, log, dir)
	sch := scheduler.New(st, eng, log)
	if err := sch.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sch.Stop)
	authSvc, err := auth.New(st)
	if err != nil {
		t.Fatal(err)
	}
	token, err := authSvc.Setup("test", "test-password")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Store: st, Engine: eng, Scheduler: sch, CFST: mgr, Hub: hub, Auth: authSvc, Log: log}
	acc := store.Account{Name: "cf", Provider: "cloudflare", Config: schema.Config{"apiToken": "test"}}
	if err := st.SaveAccount(&acc); err != nil {
		t.Fatal(err)
	}
	task := DefaultTask()
	task.Name = "health"
	task.Targets = []store.Target{{AccountID: acc.ID, Domain: "example.com", RR: "cdn"}}
	if err := st.DB.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	handler := s.Handler()
	request := func(method, path string, body any) *httptest.ResponseRecorder {
		var data []byte
		if body != nil {
			data, err = json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer "+token.Token)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	return s, request, &task
}

func TestHealthTaskDefaultsAndValidation(t *testing.T) {
	s, request, task := healthServer(t)
	if got := DefaultTask().HealthCheck; got.Enabled || got.IntervalMinutes != 10 || got.ConsecutiveFailures != 3 || got.CooldownMinutes != 30 {
		t.Fatalf("defaults=%+v", got)
	}
	task.HealthCheck = store.HealthCheckConfig{}
	if err := s.normalizeTask(task); err != nil {
		t.Fatal(err)
	}
	if task.HealthCheck.IntervalMinutes != 10 {
		t.Fatalf("legacy=%+v", task.HealthCheck)
	}
	cfg := store.HealthCheckConfig{Enabled: true, IntervalMinutes: 10, MaxLatency: 200, ConsecutiveFailures: 3, CooldownMinutes: 30}
	for _, mutate := range []func(*store.HealthCheckConfig){func(c *store.HealthCheckConfig) { c.IntervalMinutes = 0 }, func(c *store.HealthCheckConfig) { c.IntervalMinutes = 1441 }, func(c *store.HealthCheckConfig) { c.MaxLatency = 0 }, func(c *store.HealthCheckConfig) { c.MinSpeed = -1 }, func(c *store.HealthCheckConfig) { c.ConsecutiveFailures = 21 }, func(c *store.HealthCheckConfig) { c.CooldownMinutes = 10081 }} {
		task.HealthCheck = cfg
		mutate(&task.HealthCheck)
		w := request(http.MethodPut, fmt.Sprintf("/api/tasks/%d", task.ID), task)
		if w.Code != 400 {
			t.Fatalf("config=%+v response=%d %s", task.HealthCheck, w.Code, w.Body)
		}
	}
	task.HealthCheck = cfg
	task.HealthCheck.MaxLatency = math.NaN()
	if err := s.normalizeTask(task); err == nil {
		t.Fatal("NaN accepted")
	}
	task.HealthCheck = cfg
	task.HealthCheck.MinSpeed = math.Inf(1)
	if err := s.normalizeTask(task); err == nil {
		t.Fatal("Inf accepted")
	}
	task.HealthCheck = cfg
	task.HealthCheck.CooldownMinutes = 0
	if w := request(http.MethodPut, fmt.Sprintf("/api/tasks/%d", task.ID), task); w.Code != 200 {
		t.Fatalf("valid=%d %s", w.Code, w.Body)
	}
}

func TestHealthAPIHistoryLimitDefaultsCloneAndBusyGuards(t *testing.T) {
	s, request, task := healthServer(t)
	path := fmt.Sprintf("/api/tasks/%d/health", task.ID)
	w := request(http.MethodGet, path, nil)
	if w.Code != 200 {
		t.Fatalf("health=%d %s", w.Code, w.Body)
	}
	var empty map[string]json.RawMessage
	json.Unmarshal(w.Body.Bytes(), &empty)
	if string(empty["items"]) != "[]" || len(empty["state"]) == 0 {
		t.Fatalf("empty=%s", w.Body)
	}
	for i := 0; i < 205; i++ {
		s.Store.CreateHealthCheck(&store.HealthCheck{TaskID: task.ID, CheckedAt: time.Now().Add(time.Duration(i) * time.Second), Status: "unknown"})
	}
	for _, tc := range []struct {
		query string
		want  int
	}{{"", 50}, {"?limit=500", 200}, {"?limit=2", 2}} {
		w = request(http.MethodGet, path+tc.query, nil)
		var response struct{ Items []store.HealthCheck }
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		if len(response.Items) != tc.want || response.Items[0].CheckedAt.Before(response.Items[1].CheckedAt) || response.Items[0].Results == nil {
			t.Fatalf("history=%s", w.Body)
		}
	}
	s.Store.SaveHealthState(store.HealthState{TaskID: task.ID, ConsecutiveFailures: 3})
	w = request(http.MethodPost, fmt.Sprintf("/api/tasks/%d/clone", task.ID), nil)
	if w.Code != 200 {
		t.Fatalf("clone=%s", w.Body)
	}
	var clone taskView
	json.Unmarshal(w.Body.Bytes(), &clone)
	state, _ := s.Store.GetHealthState(clone.ID)
	if state.ConsecutiveFailures != 0 {
		t.Fatal("cloned runtime state")
	}
	task.HealthCheck = store.HealthCheckConfig{Enabled: true, IntervalMinutes: 10, MaxLatency: 100, ConsecutiveFailures: 3, CooldownMinutes: 30}
	s.Store.DB.Save(task)
	if err := s.Engine.EnqueueHealth(task.ID); err != nil {
		t.Fatal(err)
	}
	w = request(http.MethodDelete, fmt.Sprintf("/api/tasks/%d", task.ID), nil)
	if w.Code != 409 {
		t.Fatalf("delete active health=%d", w.Code)
	}
	backup := request(http.MethodGet, "/api/backup", nil)
	var b map[string]any
	json.Unmarshal(backup.Body.Bytes(), &b)
	w = request(http.MethodPost, "/api/backup/restore", b)
	if w.Code != 409 {
		t.Fatalf("restore active health=%d %s", w.Code, w.Body)
	}
}

func TestHealthBackupRoundtripAndLegacyCompatibility(t *testing.T) {
	s, request, task := healthServer(t)
	until := time.Now().Add(time.Hour)
	runID := uint(999)
	s.Store.SaveHealthState(store.HealthState{TaskID: task.ID, ConsecutiveFailures: 2, CooldownUntil: &until, LastTriggeredRunID: &runID})
	s.Store.CreateHealthCheck(&store.HealthCheck{TaskID: task.ID, CheckedAt: time.Now(), Status: "unhealthy", TriggeredRunID: &runID, Results: []store.HealthResult{{IP: "2606:4700::1", Status: "unhealthy", Reason: "latency"}}})
	w := request(http.MethodGet, "/api/backup", nil)
	var b map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}
	if b["healthStates"] == nil || b["healthChecks"] == nil {
		t.Fatalf("missing health backup: %s", w.Body)
	}
	w = request(http.MethodPost, "/api/backup/restore", b)
	if w.Code != 200 {
		t.Fatalf("restore=%d %s", w.Code, w.Body)
	}
	state, _ := s.Store.GetHealthState(task.ID)
	items, _ := s.Store.ListHealthChecks(task.ID, 50)
	if state.ConsecutiveFailures != 2 || state.CooldownUntil == nil || state.LastTriggeredRunID != nil || len(items) != 1 || items[0].TriggeredRunID != nil {
		t.Fatalf("state=%+v checks=%+v", state, items)
	}
	// Invalid backup must roll back the complete restore, including health history.
	bad := map[string]any{}
	for k, v := range b {
		bad[k] = v
	}
	bad["healthStates"] = []map[string]any{{"taskId": 12345}}
	w = request(http.MethodPost, "/api/backup/restore", bad)
	if w.Code == 200 {
		t.Fatal("orphan health state accepted")
	}
	items, _ = s.Store.ListHealthChecks(task.ID, 50)
	if len(items) != 1 {
		t.Fatal("restore failed to roll back history")
	}
	delete(b, "healthStates")
	delete(b, "healthChecks")
	tasks := b["tasks"].([]any)
	delete(tasks[0].(map[string]any), "healthCheck")
	// Legacy import can retain incomplete tasks in a disabled state.
	tasks[0].(map[string]any)["enabled"] = false
	tasks[0].(map[string]any)["targets"] = []any{}
	w = request(http.MethodPost, "/api/backup/restore", b)
	if w.Code != 200 {
		t.Fatalf("legacy restore=%d %s", w.Code, w.Body)
	}
	restored, _ := s.Store.GetTask(task.ID)
	if restored.HealthCheck.Enabled || restored.HealthCheck.IntervalMinutes != 10 || restored.Update.RecordCount != 1 {
		t.Fatalf("legacy task=%+v", restored)
	}
	items, _ = s.Store.ListHealthChecks(task.ID, 50)
	if len(items) != 0 {
		t.Fatal("old health history survived legacy restore")
	}
}

func TestVerifyConfigValidationAndBackupCompatibility(t *testing.T) {
	s, request, task := healthServer(t)
	def := DefaultTask().Verify
	if def.Enabled || def.Mode != store.VerifyModeWebSocket || def.Path != "/" || def.TimeoutSeconds != 5 || def.MaxCandidates != 15 || def.Concurrency != 5 {
		t.Fatalf("verify defaults=%+v", def)
	}

	// 仅启用协议验证时，健康检查可不配置延迟与速度阈值
	task.Verify = store.VerifyConfig{
		Enabled:        true,
		Mode:           store.VerifyModeWebSocket,
		Host:           "cdn.example.com",
		Path:           "ws",
		ExpectStatus:   "101, 400",
		TimeoutSeconds: 8,
		MaxCandidates:  15,
		Concurrency:    5,
	}
	task.HealthCheck = store.HealthCheckConfig{
		Enabled:             true,
		IntervalMinutes:     10,
		ConsecutiveFailures: 3,
		CooldownMinutes:     30,
	}
	w := request(http.MethodPut, fmt.Sprintf("/api/tasks/%d", task.ID), task)
	if w.Code != 200 {
		t.Fatalf("verify-only health should succeed: %d %s", w.Code, w.Body)
	}
	saved, _ := s.Store.GetTask(task.ID)
	if saved.Verify.Path != "/ws" {
		t.Fatalf("path not normalized: %+v", saved.Verify)
	}

	// 校验各类非法 VerifyConfig
	badCases := []func(*store.VerifyConfig){
		func(v *store.VerifyConfig) { v.Mode = "grpc" },
		func(v *store.VerifyConfig) { v.Host = "" },
		func(v *store.VerifyConfig) { v.Host = "https://cdn.example.com" },
		func(v *store.VerifyConfig) { v.Host = "cdn.example.com/ws" },
		func(v *store.VerifyConfig) { v.Host = "cdn.example.com:8443" },
		func(v *store.VerifyConfig) { v.Path = "/ws bad" },
		func(v *store.VerifyConfig) { v.Port = 70000 },
		func(v *store.VerifyConfig) { v.TimeoutSeconds = 0 },
		func(v *store.VerifyConfig) { v.TimeoutSeconds = 31 },
		func(v *store.VerifyConfig) { v.MaxCandidates = 51 },
		func(v *store.VerifyConfig) { v.Concurrency = 11 },
		func(v *store.VerifyConfig) { v.ExpectStatus = "999" },
	}
	for _, mutate := range badCases {
		bad := *saved
		mutate(&bad.Verify)
		w = request(http.MethodPut, fmt.Sprintf("/api/tasks/%d", task.ID), &bad)
		if w.Code != 400 {
			t.Fatalf("expected 400 for verify=%+v, got %d %s", bad.Verify, w.Code, w.Body)
		}
	}

	// 关闭 Verify 后，无阈值的健康检查仍应拒绝
	disabledVerify := *saved
	disabledVerify.Verify.Enabled = false
	w = request(http.MethodPut, fmt.Sprintf("/api/tasks/%d", task.ID), &disabledVerify)
	if w.Code != 400 {
		t.Fatalf("expected 400 when health has no thresholds and verify disabled, got %d", w.Code)
	}

	// 备份恢复保留 Verify，旧备份缺少 verify 字段时填充默认值
	backup := request(http.MethodGet, "/api/backup", nil)
	var b map[string]any
	if err := json.Unmarshal(backup.Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}
	w = request(http.MethodPost, "/api/backup/restore", b)
	if w.Code != 200 {
		t.Fatalf("restore with verify=%d %s", w.Code, w.Body)
	}
	restored, _ := s.Store.GetTask(task.ID)
	if !restored.Verify.Enabled || restored.Verify.Host != "cdn.example.com" {
		t.Fatalf("restored verify=%+v", restored.Verify)
	}

	tasks := b["tasks"].([]any)
	t0 := tasks[0].(map[string]any)
	delete(t0, "verify")
	t0["healthCheck"].(map[string]any)["enabled"] = false
	w = request(http.MethodPost, "/api/backup/restore", b)
	if w.Code != 200 {
		t.Fatalf("legacy restore without verify=%d %s", w.Code, w.Body)
	}
	restored, _ = s.Store.GetTask(task.ID)
	if restored.Verify.Enabled || restored.Verify.Mode != store.VerifyModeWebSocket || restored.Verify.TimeoutSeconds != 5 {
		t.Fatalf("legacy verify defaults=%+v", restored.Verify)
	}
}

func TestDownloadBudgetValidationViewAndBackupCompatibility(t *testing.T) {
	s, request, task := healthServer(t)
	if got := DefaultTask().SpeedTest.DownloadBudgetMinutes; got != store.DefaultDownloadBudgetMinutes {
		t.Fatalf("default downloadBudgetMinutes=%d, want %d", got, store.DefaultDownloadBudgetMinutes)
	}

	// 存量数据库记录缺少该字段（值为 0）时，读取与克隆接口均返回默认 30 分钟
	task.SpeedTest.DownloadBudgetMinutes = 0
	s.Store.DB.Save(task)
	w := request(http.MethodGet, fmt.Sprintf("/api/tasks/%d", task.ID), nil)
	if w.Code != 200 {
		t.Fatalf("get task=%d %s", w.Code, w.Body)
	}
	var view taskView
	if err := json.Unmarshal(w.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.SpeedTest.DownloadBudgetMinutes != store.DefaultDownloadBudgetMinutes {
		t.Fatalf("view downloadBudgetMinutes=%d, want %d", view.SpeedTest.DownloadBudgetMinutes, store.DefaultDownloadBudgetMinutes)
	}
	w = request(http.MethodPost, fmt.Sprintf("/api/tasks/%d/clone", task.ID), nil)
	if w.Code != 200 {
		t.Fatalf("clone legacy task=%d %s", w.Code, w.Body)
	}
	var cloned taskView
	if err := json.Unmarshal(w.Body.Bytes(), &cloned); err != nil {
		t.Fatal(err)
	}
	if cloned.SpeedTest.DownloadBudgetMinutes != store.DefaultDownloadBudgetMinutes {
		t.Fatalf("cloned downloadBudgetMinutes=%d, want %d", cloned.SpeedTest.DownloadBudgetMinutes, store.DefaultDownloadBudgetMinutes)
	}

	// POST 创建任务：非法预算拒绝，0 自动归一化为 30
	newTask := *task
	newTask.ID = 0
	newTask.Name = "create-budget-bad"
	newTask.SpeedTest.DownloadBudgetMinutes = 91
	if w := request(http.MethodPost, "/api/tasks", &newTask); w.Code != 400 {
		t.Fatalf("POST budget=91 got %d, want 400", w.Code)
	}
	newTask.Name = "create-budget-zero"
	newTask.SpeedTest.DownloadBudgetMinutes = 0
	w = request(http.MethodPost, "/api/tasks", &newTask)
	if w.Code != 200 {
		t.Fatalf("POST budget=0 got %d %s", w.Code, w.Body)
	}
	var createdView taskView
	_ = json.Unmarshal(w.Body.Bytes(), &createdView)
	if createdView.SpeedTest.DownloadBudgetMinutes != store.DefaultDownloadBudgetMinutes {
		t.Fatalf("POST budget=0 saved=%d, want %d", createdView.SpeedTest.DownloadBudgetMinutes, store.DefaultDownloadBudgetMinutes)
	}

	// 小数 JSON 应返回 400
	var rawMap map[string]any
	bTask, _ := json.Marshal(task)
	_ = json.Unmarshal(bTask, &rawMap)
	rawMap["speedTest"].(map[string]any)["downloadBudgetMinutes"] = 30.5
	if w := request(http.MethodPut, fmt.Sprintf("/api/tasks/%d", task.ID), rawMap); w.Code != 400 {
		t.Fatalf("PUT float budget=30.5 got %d, want 400", w.Code)
	}

	// 更新时 0 自动归一化为 30，1 和 90 合法，-1 和 91 拒绝
	for _, tc := range []struct {
		in       int
		wantCode int
		wantVal  int
	}{
		{0, 200, 30},
		{1, 200, 1},
		{45, 200, 45},
		{90, 200, 90},
		{-1, 400, 0},
		{91, 400, 0},
	} {
		upd := *task
		upd.SpeedTest.DownloadBudgetMinutes = tc.in
		w = request(http.MethodPut, fmt.Sprintf("/api/tasks/%d", task.ID), &upd)
		if w.Code != tc.wantCode {
			t.Fatalf("budget=%d got status %d (%s), want %d", tc.in, w.Code, w.Body, tc.wantCode)
		}
		if tc.wantCode == 200 {
			saved, _ := s.Store.GetTask(task.ID)
			if saved.SpeedTest.DownloadBudgetMinutes != tc.wantVal {
				t.Fatalf("budget=%d saved=%d, want %d", tc.in, saved.SpeedTest.DownloadBudgetMinutes, tc.wantVal)
			}
		}
	}

	// 备份/恢复保留自定义预算；旧备份缺省该字段自动补 30；非法预算回滚
	upd := *task
	upd.SpeedTest.DownloadBudgetMinutes = 45
	if w := request(http.MethodPut, fmt.Sprintf("/api/tasks/%d", task.ID), &upd); w.Code != 200 {
		t.Fatalf("setup budget=45 failed: %d %s", w.Code, w.Body)
	}
	backup := request(http.MethodGet, "/api/backup", nil)
	var b map[string]any
	if err := json.Unmarshal(backup.Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}
	if w := request(http.MethodPost, "/api/backup/restore", b); w.Code != 200 {
		t.Fatalf("restore=%d %s", w.Code, w.Body)
	}
	restored, _ := s.Store.GetTask(task.ID)
	if restored.SpeedTest.DownloadBudgetMinutes != 45 {
		t.Fatalf("restored budget=%d, want 45", restored.SpeedTest.DownloadBudgetMinutes)
	}

	// 非法预算备份拒绝恢复且回滚
	badTasks := b["tasks"].([]any)
	badTasks[0].(map[string]any)["speedTest"].(map[string]any)["downloadBudgetMinutes"] = 99
	if w := request(http.MethodPost, "/api/backup/restore", b); w.Code == 200 {
		t.Fatal("invalid downloadBudgetMinutes backup should be rejected")
	}
	restored, _ = s.Store.GetTask(task.ID)
	if restored.SpeedTest.DownloadBudgetMinutes != 45 {
		t.Fatalf("rollback failed, budget=%d", restored.SpeedTest.DownloadBudgetMinutes)
	}

	// 旧备份缺省字段时恢复为默认 30
	delete(badTasks[0].(map[string]any)["speedTest"].(map[string]any), "downloadBudgetMinutes")
	if w := request(http.MethodPost, "/api/backup/restore", b); w.Code != 200 {
		t.Fatalf("legacy restore=%d %s", w.Code, w.Body)
	}
	restored, _ = s.Store.GetTask(task.ID)
	if restored.SpeedTest.DownloadBudgetMinutes != store.DefaultDownloadBudgetMinutes {
		t.Fatalf("legacy restored budget=%d, want %d", restored.SpeedTest.DownloadBudgetMinutes, store.DefaultDownloadBudgetMinutes)
	}
}
