// events_test.go — AppendEvent / VerifyEvents / RebuildCache 单测。
//
// 覆盖任务 task-1797253184041336000 判据：
//  ① 追加两条后 VerifyEvents 通过；
//  ② 改其中一条 ⇒ VerifyEvents 报断链（err 非空、errors.Is ErrEventsCorrupt）；
//  ③ RebuildCache 能从事件重建 current。
package cocoon

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tmpEventsPath — 建临时目录，返回 events.jsonl 路径。
func tmpEventsPath(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	return filepath.Join(dir, EventsFileName)
}

// mustAppend — 追加一条事件，失败即 t.Fatal。
func mustAppend(t *testing.T, path string, e *AppEvent) *AppEvent {
	t.Helper()
	got, err := AppendEvent(path, e)
	if err != nil {
		t.Fatalf("AppendEvent(kind=%s): %v", e.Kind, err)
	}
	return got
}

// TestAppendTwoThenVerify — 追加两条后 VerifyEvents 通过（判据①）。
func TestAppendTwoThenVerify(t *testing.T) {
	p := tmpEventsPath(t)

	e1 := mustAppend(t, p, &AppEvent{
		Kind:    EventDeployRequested,
		Version: "1.0.0",
		Actor:   "tester",
	})
	if e1 == nil {
		t.Fatal("AppendEvent 返回 nil")
	}
	if e1.Seq != 1 {
		t.Errorf("首条 seq 应为 1，实为 %d", e1.Seq)
	}
	if e1.PrevSHA != EventsEmptyPrevSHA {
		t.Errorf("链头 prev_sha 应为空，实为 %q", e1.PrevSHA)
	}

	e2 := mustAppend(t, p, &AppEvent{
		Kind:    EventStarted,
		Version: "1.0.0",
		Actor:   "tester",
	})
	if e2 == nil {
		t.Fatal("AppendEvent 第二条返回 nil")
	}
	if e2.Seq != 2 {
		t.Errorf("第二条 seq 应为 2，实为 %d", e2.Seq)
	}
	if e2.PrevSHA == "" {
		t.Error("第二条 prev_sha 不应为空")
	}
	if e2.PrevSHA == e1.PrevSHA {
		t.Error("两条 prev_sha 不应相同")
	}

	n, err := VerifyEvents(p)
	if err != nil {
		t.Fatalf("VerifyEvents: %v", err)
	}
	if n != 2 {
		t.Errorf("VerifyEvents 应返回 2 条，实为 %d", n)
	}
}

// TestVerifyDetectsTamperedLine — 改其中一条 ⇒ VerifyEvents 报断链（判据②）。
func TestVerifyDetectsTamperedLine(t *testing.T) {
	p := tmpEventsPath(t)

	mustAppend(t, p, &AppEvent{Kind: EventDeployRequested, Version: "1.0.0"})
	mustAppend(t, p, &AppEvent{Kind: EventStarted, Version: "1.0.0"})

	// 读全文，改第二行的 version（模拟篡改）。
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("读 events.jsonl: %v", err)
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	if len(lines) < 2 {
		t.Fatalf("期望 ≥2 行，实为 %d", len(lines))
	}

	// 篡改第二行：改 version。
	var ev2 AppEvent
	if err := json.Unmarshal([]byte(lines[1]), &ev2); err != nil {
		t.Fatalf("解析第二行 JSON: %v", err)
	}
	ev2.Version = "9.9.9-tampered"
	tampered, err := json.Marshal(&ev2)
	if err != nil {
		t.Fatalf("重新 marshal 篡改行: %v", err)
	}
	lines[1] = string(tampered)

	// 写回。
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatalf("写回篡改文件: %v", err)
	}

	// 验链：应报错、且 wraps ErrEventsCorrupt。
	_, err = VerifyEvents(p)
	if err == nil {
		t.Fatal("篡改后 VerifyEvents 应报错，实为 nil")
	}
	if !errors.Is(err, ErrEventsCorrupt) {
		t.Errorf("篡改后 err 应 wraps ErrEventsCorrupt，实为: %v", err)
	}
}

// TestRebuildCacheFromEvents — RebuildCache 能从事件重建 current（判据③）。
func TestRebuildCacheFromEvents(t *testing.T) {
	p := tmpEventsPath(t)

	mustAppend(t, p, &AppEvent{Kind: EventDeployRequested, Version: "1.0.0", Actor: "alice"})
	mustAppend(t, p, &AppEvent{Kind: EventApproved, Version: "1.0.0", Actor: "bob"})
	mustAppend(t, p, &AppEvent{Kind: EventStarted, Version: "1.0.0", Actor: "system"})

	c, err := RebuildCache(p)
	if err != nil {
		t.Fatalf("RebuildCache: %v", err)
	}
	if c == nil {
		t.Fatal("RebuildCache 返回 nil")
	}
	if c.Total != 3 {
		t.Errorf("Total 应为 3，实为 %d", c.Total)
	}
	if c.LastSeq != 3 {
		t.Errorf("LastSeq 应为 3，实为 %d", c.LastSeq)
	}
	if c.LastKind != EventStarted {
		t.Errorf("LastKind 应为 %q，实为 %q", EventStarted, c.LastKind)
	}
	if c.Current == nil {
		t.Fatal("Current 不应为 nil")
	}
	if c.Current.Kind != EventStarted {
		t.Errorf("Current.Kind 应为 %q，实为 %q", EventStarted, c.Current.Kind)
	}
	if c.Current.Version != "1.0.0" {
		t.Errorf("Current.Version 应为 1.0.0，实为 %q", c.Current.Version)
	}
}

// TestAppendEventNilEvent — 追加 nil 事件应报错。
func TestAppendEventNilEvent(t *testing.T) {
	p := tmpEventsPath(t)
	_, err := AppendEvent(p, nil)
	if err == nil {
		t.Fatal("AppendEvent(nil) 应报错")
	}
}

// TestAppendEventEmptyPath — 空路径应报错。
func TestAppendEventEmptyPath(t *testing.T) {
	_, err := AppendEvent("", &AppEvent{Kind: EventStarted})
	if err == nil {
		t.Fatal("AppendEvent 空路径应报错")
	}
}

// TestVerifyEventsEmptyFile — 空文件 VerifyEvents 应返回 0 条无错。
func TestVerifyEventsEmptyFile(t *testing.T) {
	p := tmpEventsPath(t)
	// 不追加任何事件，直接验。
	n, err := VerifyEvents(p)
	if err != nil {
		t.Fatalf("空文件 VerifyEvents: %v", err)
	}
	if n != 0 {
		t.Errorf("空文件应返回 0 条，实为 %d", n)
	}
}

