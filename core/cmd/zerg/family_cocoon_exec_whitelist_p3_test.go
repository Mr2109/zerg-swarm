package main

// family_cocoon_exec_whitelist_p3_test.go —— P3 · 3e「[[命令]] 白名单」的负控四格。
//
// 为什么单写一件：现有 `family_cocoon_exec_test.go` 只覆盖「未声明的命令被拒」一条，
// 而白名单是**唯一**挡住「茧里随便执行」的东西，它的绕过面必须逐条钉住：
//
//	① 宿主符号链接不许把「白名单外的路径」洗成白名单内的路径
//	   （`execAbsPath` 曾在**宿主**上 EvalSymlinks —— 宿主 /tmp/x 指向 /bin/echo，
//	    而茧内 /tmp/x 可以是任意程序 ⇒ 解析越过了沙箱边界，这是真绕过）；
//	② entry 必须是茧内绝对路径（相对名永远对不上，要**说清楚**而不是静默拒）；
//	③ 固定子命令（entry 长度 >1）必须逐字匹配前缀，不能只看 argv[0]；
//	④ 空 [[命令]] 段 ⇒ 全拒（老茧不默认放行）。
//
// 判据四格：正控（白名单内放行）· 负控×2（绕过/未声明）· 边界（前缀子命令）· 故障（契约漂移）。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/cocoon"
)

// p3ExecFixture —— 与 cceFixture 同形，只把契约体换成参数（白名单各面要不同的 [[命令]]）。
func p3ExecFixture(t *testing.T, specBody string) (*cocoon.FakeBackend, string) {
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
	specDir := filepath.Join(root, "spec")
	if err := os.MkdirAll(specDir, 0o755); err != nil {
		t.Fatal(err)
	}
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

const p3SpecHead = "[茧]\nname = \"c1\"\nimage = \"x\"\n\n[资源]\ncpu = 1\nmem_gb = 1\ndisk_gb = 1\n\n[[服务]]\nname = \"api\"\nentry = [\"sleep\", \"300\"]\n"

// ① 负控：宿主 symlink 不得洗白。
func TestWhitelistRejectsHostSymlinkLaundering(t *testing.T) {
	_, id := p3ExecFixture(t, p3SpecHead+"\n[[命令]]\nname = \"echo\"\nentry = [\"/bin/echo\"]\n")
	link := filepath.Join(t.TempDir(), "not-echo")
	if err := os.Symlink("/bin/echo", link); err != nil {
		t.Skipf("本机不能建 symlink：%v", err)
	}
	rc, _, errs := cceRun(t, "cocoon", "exec", id, "--yes", "--", link, "hi")
	if rc != exitUsage {
		t.Fatalf("① 宿主 symlink 应拒执（rc=2），得 rc=%d err=%q", rc, errs)
	}
	if !strings.Contains(errs, "白名单") {
		t.Fatalf("① 拒执要点名白名单，得 %q", errs)
	}
}

// 正控：契约里写链接自己的路径才放行（口径是**茧内路径**，不是宿主解析结果）。
func TestWhitelistOwnPathAllowed(t *testing.T) {
	be, id := p3ExecFixture(t, p3SpecHead+"\n[[命令]]\nname = \"echo\"\nentry = [\"/bin/echo\"]\n")
	be.Script([]string{"/bin/echo", "hi"}, cocoon.ExecResult{RC: 0, Stdout: []byte("hi\n")})
	if rc, _, errs := cceRun(t, "cocoon", "exec", id, "--yes", "--", "/bin/echo", "hi"); rc != 0 {
		t.Fatalf("正控：白名单内应放行，得 rc=%d err=%q", rc, errs)
	}
}

// ② 边界：entry 写成相对名 ⇒ 拒执且点名「绝对路径」。
func TestWhitelistRelativeEntryRefused(t *testing.T) {
	_, id := p3ExecFixture(t, p3SpecHead+"\n[[命令]]\nname = \"echo\"\nentry = [\"echo\"]\n")
	rc, _, errs := cceRun(t, "cocoon", "exec", id, "--yes", "--", "echo", "hi")
	if rc != exitUsage || !strings.Contains(errs, "绝对路径") {
		t.Fatalf("② 相对 entry 应 rc=2 且点名绝对路径，得 rc=%d err=%q", rc, errs)
	}
}

// ③ 边界：固定子命令逐字匹配。
func TestWhitelistFixedSubcommand(t *testing.T) {
	be, id := p3ExecFixture(t, p3SpecHead+"\n[[命令]]\nname = \"sh-c\"\nentry = [\"/bin/sh\", \"-c\"]\n")
	be.Script([]string{"/bin/sh", "-c", "echo ok"}, cocoon.ExecResult{RC: 0, Stdout: []byte("ok\n")})
	if rc, _, errs := cceRun(t, "cocoon", "exec", id, "--yes", "--", "/bin/sh", "-c", "echo ok"); rc != 0 {
		t.Fatalf("③ 前缀匹配应放行，得 rc=%d err=%q", rc, errs)
	}
	if rc, _, errs := cceRun(t, "cocoon", "exec", id, "--yes", "--", "/bin/sh", "-x"); rc != exitUsage {
		t.Fatalf("③ 子命令不同应拒，得 rc=%d err=%q", rc, errs)
	}
}

// ④ 负控：空白名单 ⇒ 全拒并给补法。
func TestWhitelistEmptySectionRefused(t *testing.T) {
	_, id := p3ExecFixture(t, p3SpecHead)
	rc, _, errs := cceRun(t, "cocoon", "exec", id, "--yes", "--", "/bin/echo", "hi")
	if rc != exitUsage || !strings.Contains(errs, "没有 [[命令]]") {
		t.Fatalf("④ 空白名单应拒且点名补法，得 rc=%d err=%q", rc, errs)
	}
}

// 故障：契约在起茧后被改一个字节 ⇒ 白名单不再作数（rc=8，不给结论）。
// 口径来源：meta.spec_sha 是起茧时的原始字节 sha256（speclock.go），漂移即拒。
func TestWhitelistDriftBlocks(t *testing.T) {
	body := p3SpecHead + "\n[[命令]]\nname = \"echo\"\nentry = [\"/bin/echo\"]\n"
	_, id := p3ExecFixture(t, body)
	dir := cocoonMetaDir(id)
	m, err := cocoonReadMeta(cocoon.MetaPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	sha, err := cocoon.LockSpec([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	m.SpecSHA = sha
	if err := cocoon.Save(cocoon.MetaPath(dir), m); err != nil {
		t.Fatal(err)
	}
	// 锁定之后改一个字节（注释也算：契约是字节凭据）。
	f, err := os.OpenFile(filepath.Join(m.SpecDir, cocoon.SpecFileName), os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("\n# drift\n")
	f.Close()
	rc, _, errs := cceRun(t, "cocoon", "exec", id, "--yes", "--", "/bin/echo", "hi")
	if rc != exitBlocked || !strings.Contains(errs, "漂移") {
		t.Fatalf("故障：契约漂移应 rc=8 且点名漂移，得 rc=%d err=%q", rc, errs)
	}
}
