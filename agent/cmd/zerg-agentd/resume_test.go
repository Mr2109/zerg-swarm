// resume_test.go —— 换件续驻件的口径钉子（2026-11-06）：
// 落盘可回读、成功后才删（读完不删）、0 枚清旧件、超龄不续、`ZERG_ENGINE_RESUME=off` 一处关停、
// 以及「拒绝也走 nil error」⇒ 只认回应 ok=true。
package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/agent/internal/backend"
)

func resumeDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("ZERG_ENGINE_RESUME", filepath.Join(dir, "engine-resume.json"))
	return dir
}

func TestResumeSnapshotRoundTripKeepsFileUntilCleared(t *testing.T) {
	resumeDir(t)
	want := []backend.ResidentEngine{
		{Model: "ornith-1.5-35b", Port: 9400, Argv: []string{"llama-server", "-m", "/x/model.gguf", "--port", "9400"}},
		{Model: "second-egg", Port: 9401},
	}
	saveResumeSnapshot(want)

	for i := 0; i < 2; i++ { // 读完不删：新进程被打断后下一趟还能再续
		got := readResumeSnapshot()
		if len(got) != 2 {
			t.Fatalf("第 %d 次回读枚数 = %d，期望 2", i+1, len(got))
		}
		if got[0].Model != want[0].Model || got[0].Port != want[0].Port || len(got[0].Argv) != len(want[0].Argv) {
			t.Fatalf("第一枚回读不符：%+v", got[0])
		}
	}
	clearResumeSnapshot()
	if got := readResumeSnapshot(); len(got) != 0 {
		t.Fatalf("clear 之后仍回读 %d 枚", len(got))
	}
}

func TestResumeSnapshotEmptyClearsStaleFile(t *testing.T) {
	dir := resumeDir(t)
	saveResumeSnapshot([]backend.ResidentEngine{{Model: "old", Port: 9400}})
	saveResumeSnapshot(nil)
	if _, err := os.Stat(filepath.Join(dir, "engine-resume.json")); !os.IsNotExist(err) {
		t.Fatalf("0 枚时应清掉旧件，实际 stat err=%v", err)
	}
}

func TestResumeSnapshotStaleIgnored(t *testing.T) {
	dir := resumeDir(t)
	old := time.Now().Add(-2 * resumeStaleAfter).UTC().Format(time.RFC3339)
	doc := `{"schema":"` + resumeSchema + `","saved_at":"` + old + `","by":"agentd-exit","engines":[{"model":"m","port":9400}]}`
	if err := os.WriteFile(filepath.Join(dir, "engine-resume.json"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := readResumeSnapshot(); len(got) != 0 {
		t.Fatalf("超龄快照仍被续驻：%d 枚", len(got))
	}
}

func TestResumeSnapshotOffSwitch(t *testing.T) {
	resumeDir(t)
	saveResumeSnapshot([]backend.ResidentEngine{{Model: "m", Port: 9400}})
	t.Setenv("ZERG_ENGINE_RESUME", "off")
	if got := readResumeSnapshot(); len(got) != 0 {
		t.Fatalf("off 档仍回读了 %d 枚", len(got))
	}
}

func TestRespOK(t *testing.T) {
	if respOK(nil) || respOK(map[string]interface{}{"ok": false, "code": "reject"}) {
		t.Fatal("拒绝回应被判成成功")
	}
	if !respOK(map[string]interface{}{"ok": true, "port": 9400}) {
		t.Fatal("ok=true 被判成失败")
	}
}
