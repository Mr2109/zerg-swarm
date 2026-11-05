package main

// family_cocoon_status_test.go —— `cocoon status` 的两态：活着（真 pid）/ 死了（不存在的 pid）。
// ★ 这条判据的价值就在「phase 会滞后」：夹具里 phase 一律 running，只有 pid 变。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/cocoon"
)

func ccsFixture(t *testing.T, pid int) string {
	t.Helper()
	root := t.TempDir()
	// ★ 用 t.Setenv：它把「原值 / 原本不存在」记进 t.Cleanup 随用例精确还原 ——
	//   手写 save/restore 只要漏一条分支，就把 env 泄给同包后跑的用例（假红温床）。
	t.Setenv(cocoonRootEnv, root)
	id := "c1"
	dir := cocoonMetaDir(id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	m := cocoon.New(id, "", "")
	m.Phase = cocoon.PhaseRunning // ★ 故意：phase 说在跑
	m.Backend = cocoonBackendFake
	m.PID = pid
	if err := cocoon.Save(cocoon.MetaPath(dir), m); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestCocoonStatus(t *testing.T) {
	// ① 真 pid（自己）⇒ alive=true
	id := ccsFixture(t, os.Getpid())
	inv := &invocation{path: []string{"cocoon", "status"}, orig: []string{"cocoon", "status", id, "--json", "alive,pid_alive"}}
	inv.jsonGiven = true
	inv.fields = []string{"alive", "pid_alive"}
	var o, e strings.Builder
	if rc := cmdCocoonStatus(inv, &o, &e); rc != 0 {
		t.Fatalf("① 应 rc=0（判成功），得 %d（%s）", rc, e.String())
	}
	if out := o.String(); !strings.Contains(out, `"alive":"true"`) {
		t.Fatalf("① 真 pid 应 alive=true，得 %s", out)
	}

	// ② 不存在的 pid ⇒ phase 仍 running，但 alive=false（这正是 inspect 判不出的那件事）
	id2 := ccsFixture(t, 999999)
	inv2 := &invocation{path: []string{"cocoon", "status"}, orig: []string{"cocoon", "status", id2, "--json", "alive,phase"}}
	inv2.jsonGiven = true
	inv2.fields = []string{"alive", "phase"}
	var o2, e2 strings.Builder
	if rc := cmdCocoonStatus(inv2, &o2, &e2); rc != 0 {
		t.Fatalf("② 应 rc=0，得 %d（%s）", rc, e2.String())
	}
	out2 := o2.String()
	if !strings.Contains(out2, `"alive":"false"`) || !strings.Contains(out2, `"phase":"running"`) {
		t.Fatalf("② 死 pid 应 alive=false 且 phase 仍 running，得 %s", out2)
	}
	_ = filepath.Join
}
