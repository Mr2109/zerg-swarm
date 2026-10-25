package main

// family_cocoon_exec_test.go —— `zerg cocoon exec` 的五条验收（示例虫茧报告 §3 P0 的验收判据）。
//
// 为什么用**进程内 FakeBackend**：假后端的实例表在**进程内存**里，而 CLI 的 open 与 exec 是两个进程
// ⇒ 命令行上跑 fake 必报「茧实例不存在: fake-1」（本会话已实测）。真执行体走 nsjail（仅 Linux），
// 故本机（darwin）能钉的边界就是：命令面解析 / 危险档闸 / 茧面判定 / 退出码透传 / 超时口径。
// ★ 退出码口径与示例虫茧原报告**不同**：这里透传子进程 rc（原报告要「子进程失败也返回 0」），
//   理由是那会造成假绿（调用方只看 rc 就会把失败当成功）。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/cocoon"
)

// cceRun —— 按真实 argv 造 invocation（`orig` 必须给：命令面按 `--` 切 argv）。
func cceRun(t *testing.T, argv ...string) (int, string, string) {
	t.Helper()
	inv := &invocation{path: []string{"cocoon", "exec"}, orig: argv}
	for _, a := range argv {
		if a == "--yes" {
			inv.yes = true
		}
		if a == "--json" {
			inv.jsonGiven = true
		}
	}
	var o, e strings.Builder
	rc := cmdCocoonExec(inv, &o, &e)
	return rc, o.String(), e.String()
}

// cceFixture —— 造一个「running 状态的茧」＋ 一枚进程内 fake 实例，并把造后端出口换掉。
func cceFixture(t *testing.T) (*cocoon.FakeBackend, string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv(cocoonRootEnv, root)

	be := cocoon.NewFakeBackend()
	inst, err := be.Provision(context.Background(), &cocoon.Spec{})
	if err != nil {
		t.Fatalf("fake Provision 失败：%v", err)
	}
	id := "c1"
	dir := cocoonMetaDir(id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// 契约：白名单三件（/bin/echo · /bin/sh · /bin/sleep）—— exec 只放行这里列出的 entry。
	specDir := filepath.Join(root, "spec")
	if err := os.MkdirAll(specDir, 0o755); err != nil {
		t.Fatal(err)
	}
	specBody := "[茧]\nname = \"c1\"\nimage = \"x\"\n\n[资源]\ncpu = 1\nmem_gb = 1\ndisk_gb = 1\n\n[[服务]]\nname = \"api\"\nentry = [\"sleep\", \"300\"]\n\n[[命令]]\nname = \"echo\"\nentry = [\"/bin/echo\"]\n\n[[命令]]\nname = \"sh\"\nentry = [\"/bin/sh\"]\n\n[[命令]]\nname = \"sleep\"\nentry = [\"/bin/sleep\"]\n"
	if err := os.WriteFile(filepath.Join(specDir, cocoon.SpecFileName), []byte(specBody), 0o644); err != nil {
		t.Fatal(err)
	}
	m := cocoon.New(id, "", "")
	m.SpecDir = specDir
	m.Phase = cocoon.PhaseRunning
	m.Backend = cocoonBackendFake
	m.BackendInstance = inst.ID
	m.PID = os.Getpid()
	if err := cocoon.Save(cocoon.MetaPath(dir), m); err != nil {
		t.Fatalf("写 meta 失败：%v", err)
	}

	old := cocoonBackendFactory
	cocoonBackendFactory = func(string) (cocoon.Backend, error) { return be, nil }
	t.Cleanup(func() { cocoonBackendFactory = old })
	return be, id
}

func TestCocoonExec(t *testing.T) {
	be, id := cceFixture(t)

	// ① 正常：stdout 原样取回、rc=0
	be.Script([]string{"/bin/echo", "hi"}, cocoon.ExecResult{RC: 0, Stdout: []byte("hi\n")})
	rc, out, errs := cceRun(t, "cocoon", "exec", id, "--yes", "--", "/bin/echo", "hi")
	if rc != 0 {
		t.Fatalf("① 正常档应 rc=0，得 %d（stderr=%s）", rc, errs)
	}
	if !strings.Contains(out, "hi") {
		t.Fatalf("① stdout 应含 hi，得 %q", out)
	}

	// ② 子进程退 3 ⇒ **透传** rc=3（不是 0）
	be.Script([]string{"/bin/sh", "-c", "exit 3"}, cocoon.ExecResult{RC: 3})
	if rc, _, _ := cceRun(t, "cocoon", "exec", id, "--yes", "--", "/bin/sh", "-c", "exit 3"); rc != 3 {
		t.Fatalf("② 子进程退 3 应透传 rc=3，得 %d", rc)
	}

	// ③ 超时：rc=124 且人面点名超时
	be.Script([]string{"/bin/sleep", "5"}, cocoon.ExecResult{RC: 124, TimedOut: true})
	rc, out, _ = cceRun(t, "cocoon", "exec", id, "--yes", "--timeout", "1s", "--", "/bin/sleep", "5")
	if rc != 124 {
		t.Fatalf("③ 超时应 rc=124，得 %d", rc)
	}
	if !strings.Contains(out, "超时") {
		t.Fatalf("③ 人面应点名超时，得 %q", out)
	}

	// ④ 不存在的茧 ⇒ 虫族自己的错（rc=1，且 stdout 不吐业务行）
	if rc, _, errs := cceRun(t, "cocoon", "exec", "zz-nope", "--yes", "--", "/bin/echo", "x"); rc != exitFail || !strings.Contains(errs, "不存在") {
		t.Fatalf("④ 不存在的茧应 rc=1 且点名不存在，得 rc=%d err=%q", rc, errs)
	}

	// ⑥ 不在白名单的命令 ⇒ 拒执（rc=2 + 点名白名单）
	if rc, _, errs := cceRun(t, "cocoon", "exec", id, "--yes", "--", "/bin/cat", "/etc/hosts"); rc != exitUsage || !strings.Contains(errs, "白名单") {
		t.Fatalf("⑥ 未声明命令应 rc=2 且点名白名单，得 rc=%d err=%q", rc, errs)
	}

	// ⑤ 缺 --yes ⇒ 危险档拒执（rc=2）
	if rc, _, errs := cceRun(t, "cocoon", "exec", id, "--", "/bin/echo", "hi"); rc != exitUsage || !strings.Contains(errs, "D3 档") {
		t.Fatalf("⑤ 缺 --yes 应 rc=2 且点名危险档，得 rc=%d err=%q", rc, errs)
	}
}

// TestCocoonExecJSON —— 机器面：一行紧凑 JSON，含 items[0] 的六个键。
func TestCocoonExecJSON(t *testing.T) {
	be, id := cceFixture(t)
	be.Script([]string{"/bin/echo", "hi"}, cocoon.ExecResult{RC: 0, Stdout: []byte("hi\n")})

	inv := &invocation{path: []string{"cocoon", "exec"},
		orig:      []string{"cocoon", "exec", id, "--yes", "--json", "rc,stdout", "--", "/bin/echo", "hi"},
		jsonGiven: true, fields: []string{"rc", "stdout"}, yes: true}
	var o, e strings.Builder
	if rc := cmdCocoonExec(inv, &o, &e); rc != 0 {
		t.Fatalf("机器面应 rc=0，得 %d（%s）", rc, e.String())
	}
	line := strings.TrimSpace(o.String())
	if strings.Count(line, "\n") != 0 {
		t.Fatalf("--json 应只吐一行紧凑 JSON，得 %q", line)
	}
	for _, want := range []string{`"schema":"zerg/v1"`, `"kind":"CocoonExec"`, `"items":[`, `"rc":0`, `"timed_out":false`} {
		if !strings.Contains(line, want) {
			t.Fatalf("机器面应含 %s，得 %s", want, line)
		}
	}
}
