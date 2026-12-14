package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/lonelyman0108/cfst-ddns/internal/schema"
	"github.com/lonelyman0108/cfst-ddns/internal/store"
)

func TestNotifierGranularEventsAndLegacyCompat(t *testing.T) {
	_, request, _ := healthServer(t)

	// 1. 使用细粒度 events 创建通知渠道
	w := request(http.MethodPost, "/api/notifiers", map[string]any{
		"name":                "Bark 精准",
		"type":                "webhook",
		"enabled":             true,
		"config":              schema.Config{"url": "https://example.com/hook"},
		"events":              []string{store.NotifyEventRunFailed, store.NotifyEventDNSUpdated, store.NotifyEventHealthTriggered},
		"deduplicateFailures": true,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("create failed: %d %s", w.Code, w.Body)
	}
	var created store.Notifier
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if !created.DeduplicateFailures || len(created.Events) != 3 ||
		created.Events[0] != store.NotifyEventDNSUpdated ||
		created.Events[1] != store.NotifyEventRunFailed ||
		created.Events[2] != store.NotifyEventHealthTriggered {
		t.Fatalf("created=%+v", created)
	}
	// 同步旧布尔字段：仅 dns_updated -> onSuccess=true, onlyOnChange=true；run_failed -> onFailure=true；无 update -> onUpdate=false
	if !created.OnSuccess || !created.OnlyOnChange || !created.OnFailure || created.OnUpdate {
		t.Fatalf("legacy flags out of sync: %+v", created)
	}

	// 2. 非法事件名返回 400
	w = request(http.MethodPut, fmt.Sprintf("/api/notifiers/%d", created.ID), map[string]any{
		"name":    "Bark 精准",
		"enabled": true,
		"config":  schema.Config{"url": "https://example.com/hook"},
		"events":  []string{"not_an_event"},
	})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid event, got %d %s", w.Code, w.Body)
	}

	// 3. 兼容旧版请求（未传 events，只传 4 个 bool 字段）
	w = request(http.MethodPost, "/api/notifiers", map[string]any{
		"name":         "Legacy",
		"type":         "webhook",
		"enabled":      true,
		"config":       schema.Config{"url": "https://example.com/legacy"},
		"onSuccess":    true,
		"onFailure":    false,
		"onlyOnChange": true,
		"onUpdate":     true,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("legacy create failed: %d %s", w.Code, w.Body)
	}
	var legacy store.Notifier
	_ = json.Unmarshal(w.Body.Bytes(), &legacy)
	if len(legacy.Events) != 2 || legacy.Events[0] != store.NotifyEventDNSUpdated || legacy.Events[1] != store.NotifyEventUpdateAvailable {
		t.Fatalf("legacy events=%v", legacy.Events)
	}
}

func TestTaskNotifyPolicyAndBackupRestore(t *testing.T) {
	s, request, task := healthServer(t)

	// 创建一条新式渠道
	w := request(http.MethodPost, "/api/notifiers", map[string]any{
		"name":                "Primary",
		"type":                "webhook",
		"enabled":             true,
		"config":              schema.Config{"url": "https://example.com/p"},
		"events":              []string{store.NotifyEventDNSUpdated, store.NotifyEventRunFailed},
		"deduplicateFailures": true,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("create notifier: %d %s", w.Code, w.Body)
	}
	var nt store.Notifier
	_ = json.Unmarshal(w.Body.Bytes(), &nt)

	// 任务配置自定义通知覆盖
	dedupOff := false
	task.NotifierIDs = []uint{nt.ID}
	task.Notify = store.TaskNotifyConfig{
		Mode:                store.NotifyModeCustom,
		Events:              []string{store.NotifyEventHealthTriggered, store.NotifyEventDNSUpdated},
		DeduplicateFailures: &dedupOff,
	}
	w = request(http.MethodPut, fmt.Sprintf("/api/tasks/%d", task.ID), task)
	if w.Code != http.StatusOK {
		t.Fatalf("update task notify: %d %s", w.Code, w.Body)
	}
	var updated store.Task
	_ = json.Unmarshal(w.Body.Bytes(), &updated)
	if updated.Notify.Mode != store.NotifyModeCustom || len(updated.Notify.Events) != 2 ||
		updated.Notify.Events[0] != store.NotifyEventDNSUpdated || updated.Notify.DeduplicateFailures == nil || *updated.Notify.DeduplicateFailures {
		t.Fatalf("updated.Notify=%+v", updated.Notify)
	}

	// 任务级不允许订阅 update_available，也不允许未知 mode
	bad := updated
	bad.Notify.Events = []string{store.NotifyEventUpdateAvailable}
	if w := request(http.MethodPut, fmt.Sprintf("/api/tasks/%d", task.ID), bad); w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for task update_available, got %d %s", w.Code, w.Body)
	}
	bad.Notify = store.TaskNotifyConfig{Mode: "invalid"}
	if w := request(http.MethodPut, fmt.Sprintf("/api/tasks/%d", task.ID), bad); w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid mode, got %d %s", w.Code, w.Body)
	}

	// 写入一条运行态去重状态，确认备份导出包含新字段，恢复后清空运行态并完整恢复新字段
	_ = s.Store.SaveNotifyState(store.NotifyState{TaskID: task.ID, NotifierID: nt.ID, Scope: store.NotifyScopeRun, LastEvent: store.NotifyEventRunFailed, SuppressedCount: 2})

	bw := request(http.MethodGet, "/api/backup", nil)
	if bw.Code != http.StatusOK {
		t.Fatalf("backup: %d %s", bw.Code, bw.Body)
	}
	var bk map[string]any
	if err := json.Unmarshal(bw.Body.Bytes(), &bk); err != nil {
		t.Fatal(err)
	}
	rw := request(http.MethodPost, "/api/backup/restore", bk)
	if rw.Code != http.StatusOK {
		t.Fatalf("restore: %d %s", rw.Code, rw.Body)
	}
	stAfter, _ := s.Store.GetNotifyState(task.ID, nt.ID, store.NotifyScopeRun)
	if stAfter.LastEvent != "" || stAfter.SuppressedCount != 0 {
		t.Fatalf("restore should clear runtime notify state, got %+v", stAfter)
	}
	gotTask, err := s.Store.GetTask(task.ID)
	if err != nil || gotTask.Notify.Mode != store.NotifyModeCustom || len(gotTask.Notify.Events) != 2 {
		t.Fatalf("restored task=%+v err=%v", gotTask, err)
	}

	// 模拟恢复旧版备份（notifier 无 events，task 无 notify）
	oldNotifiers := bk["notifiers"].([]any)
	delete(oldNotifiers[0].(map[string]any), "events")
	delete(oldNotifiers[0].(map[string]any), "deduplicateFailures")
	oldTasks := bk["tasks"].([]any)
	delete(oldTasks[0].(map[string]any), "notify")
	rw = request(http.MethodPost, "/api/backup/restore", bk)
	if rw.Code != http.StatusOK {
		t.Fatalf("restore legacy backup: %d %s", rw.Code, rw.Body)
	}
	restoredNT, _ := s.Store.GetNotifier(nt.ID)
	if !restoredNT.Subscribes(store.NotifyEventDNSUpdated) || !restoredNT.Subscribes(store.NotifyEventRunFailed) {
		t.Fatalf("legacy backup notifier events not derived: %+v", restoredNT)
	}
	restoredTask, _ := s.Store.GetTask(task.ID)
	if restoredTask.Notify.Mode != store.NotifyModeChannel {
		t.Fatalf("legacy backup task notify mode=%q, want channel", restoredTask.Notify.Mode)
	}
}
