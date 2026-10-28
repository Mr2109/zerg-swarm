// ui_start_test.go —— A6 正门（`zerg ui start` · `cmdUIStart`）**真搬**后的**两态三面**回归牙。
//
// 为什么这么测（照 M2 口径 · 与 `build_wall_test.go` 同型）：进程内直调 `cmdUIStart`（不引真二进制、
// 不依赖构建），用**仓外合成夹具**给合成仓根，断言：
//
//	① **真搬不 exec 壳**：仓根里放一枚**毒壳**（打印 POISON / 退 42）⇒ 正门 stderr 若出现 POISON
//	   即证明实现仍在 exec 脚本（壳转账），本用例当红；
//	② **两态三面逐字同**：`scripts/build/start-zerg-ui.sh` 在盘 ⟷ 移出仓（退役态），正门
//	   rc/stdout/stderr 三面逐字同，且退役态**不得**退 8/2（旧壳转账正是靠 `os.Stat(脚本)` 退 8）；
//	③ **内化金标（三档 × 三面）**：真件已退场 ⇒ 逐档金标收成 Go 常量（见下 `uisGoldenScens`），照
//	   `atomic_write_test.go` / `pack_release_test.go` / `eval_run_all_test.go`。旧「与真脚本直跑逐字同」
//	   （恒 Skip）的对照面**已内化**为「Go 半现役行为现算再冻」。
//
// 哑化负控（"牙"）：把 `cmdUIStart` 改回「exec 脚本」或「一律 return 0 / 吞 stdout」⇒ ①②当场 FAIL
// 并给出本件行号（负控只在**仓外副本 / `-overlay`** 做，✗ 不在落仓件上做 —— 见 `zerg-m2-parallel-go-migration` 技能）。
//
// 另有一条**包装入口栅格**（`uiStartGateMain` · inproc 同签名）：与 `cmdUIStart` 三面逐字同（只转发、零新增语义）。
package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// uisSkeletonRepo —— 建最小合成仓根（带仓根判据件），返回其路径（已解符号链接 ⇒ 与脚本侧 `pwd` 同形）。
func uisSkeletonRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	if err := os.MkdirAll(filepath.Join(root, "core", "internal", "version"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "core", "internal", "version", "version.go"),
		[]byte("package version\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

// ── 包级单例：三种 bin 形状各一条固定仓根（进程内只造一次）────────────────────────
//
// 为什么（冷启税 · 分诊件 §1.2 实测复现 0.35/0.36 s 首 exec · 0.00 s 二次）：旧写法每个场景
// `uisSkeletonRepo(t)` = 新的 `t.TempDir()` ⇒ 新的 `bin/zerg-ui` 路径 ⇒ 首 exec 白付一笔冷启；
// 同一用例里 3 档 × 2 态 = 6 条新路径。
//
// 现在：三种形状各**一条**固定根（`sync.Once` 的 map），bin **建根时写一次**、之后一次不碰
// （同路径**重写内容**仍要付 0.23–0.32 s，故不重写）；场景之间只复位**数据面**
// （退役壳 stub ＋ ui.log，见 `uisRootReset`）。
//
// ★ 三根分开的理由：`uiStartBinRel` = `bin/zerg-ui` 是**固定相对路径** ⇒ 同一根里换 bin 形状
// 必然「同路径换内容」，那正是冷启税 + `os.Symlink` EEXIST 的来源。分开后每根的内容是**常量**。
// ★ 这些根**不**在 `t.Cleanup` 里删（删了下一档就没有 warm 路径了）；由 OS 的临时目录策略回收。
const (
	uisRootNoBin = "nobin" // 无 `bin/zerg-ui` ⇒「不可执行」档
	uisRootSleep = "sleep" // `bin/zerg-ui` = `/bin/sleep` 符号链接 ⇒「已在运行」档
	uisRootExit1 = "exit1" // `bin/zerg-ui` = 立刻退的 bash 脚本 ⇒「起来又退」档
)

var uisRoots = struct {
	sync.Mutex
	m   map[string]string
	err error
}{m: map[string]string{}}

// uisSingletonRoot —— 取（首次则造）指定形状的包级单例仓根。
func uisSingletonRoot(t *testing.T, key string) string {
	t.Helper()
	uisRoots.Lock()
	defer uisRoots.Unlock()
	if r, ok := uisRoots.m[key]; ok {
		return r
	}
	if uisRoots.err != nil {
		t.Fatalf("包级单例仓根（%s）建不起来：%v", key, uisRoots.err)
	}
	fail := func(err error) string {
		uisRoots.err = err
		t.Fatalf("包级单例仓根（%s）建不起来：%v", key, err)
		return ""
	}
	root, err := os.MkdirTemp("", "zerg-uis-"+key+"-")
	if err != nil {
		return fail(err)
	}
	if r, e := filepath.EvalSymlinks(root); e == nil {
		root = r
	}
	// 仓根判据件（与 uisSkeletonRepo 逐字同形）。
	if err := os.MkdirAll(filepath.Join(root, "core", "internal", "version"), 0o755); err != nil {
		return fail(err)
	}
	if err := os.WriteFile(filepath.Join(root, "core", "internal", "version", "version.go"),
		[]byte("package version\n"), 0o644); err != nil {
		return fail(err)
	}
	bin := filepath.Join(root, uiStartBinRel)
	switch key {
	case uisRootNoBin:
		// 什么都不放：`uiStartExecutable` 判假。
	case uisRootSleep:
		if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
			return fail(err)
		}
		// 拷贝二进制在 macOS 上会被签名策略杀掉 ⇒ 用符号链接（同 uisPrepAlreadyRunning 的注记）。
		if err := os.Symlink("/bin/sleep", bin); err != nil {
			return fail(err)
		}
	case uisRootExit1:
		if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
			return fail(err)
		}
		if err := os.WriteFile(bin, []byte(uisLaunchFailureBody), 0o755); err != nil {
			return fail(err)
		}
	default:
		return fail(errors.New("未知仓根形状：" + key))
	}
	uisRoots.m[key] = root
	return root
}

// uisLaunchFailureBody ——「起得来又立刻退」的那枚脚本（ps 名 ≠ `$BIN` ⇒ 回读必落空 ⇒ 失败支）。
const uisLaunchFailureBody = "#!/usr/bin/env bash\nexit 1\n"

// uisRootReset —— 场景之间只复位**数据面**：退役壳 stub（B 态会落回来）＋ ui.log。
// ★ 绝不动 `bin/zerg-ui`（动它 = 同路径换内容 ⇒ 冷启税回来）。
func uisRootReset(t *testing.T, root string) {
	t.Helper()
	_ = os.Remove(filepath.Join(root, filepath.FromSlash(uisShellRel)))
	_ = os.Remove(filepath.Join(root, "ui.log"))
}

// uisInstallShell —— 把 body 当 `scripts/build/start-zerg-ui.sh` 落进合成仓根（0755）。
func uisInstallShell(t *testing.T, root, body string) string {
	t.Helper()
	p := filepath.Join(root, "scripts", "build", "start-zerg-ui.sh")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// uisRunCmd —— 进程内直调 `cmdUIStart`（给合成仓根）⇒ rc / stdout / stderr。
func uisRunCmd(t *testing.T, root string, tail ...string) (int, string, string) {
	t.Helper()
	t.Setenv("ZERG_REPO", root)
	var out, errb bytes.Buffer
	inv := &invocation{
		path: []string{"ui", "start"},
		orig: append([]string{"ui", "start"}, tail...),
	}
	rc := cmdUIStart(inv, &out, &errb)
	return rc, out.String(), errb.String()
}

// uisRunGate —— 进程内直调包装入口 `uiStartGateMain` ⇒ rc / stdout / stderr。
func uisRunGate(t *testing.T, root string, tail ...string) (int, string, string) {
	t.Helper()
	t.Setenv("ZERG_REPO", root)
	var out, errb bytes.Buffer
	rc := uiStartGateMain(&out, &errb, tail)
	return rc, out.String(), errb.String()
}

// ① 真搬不 exec 壳 ＋ 退役态两态三面逐字同（★ 退役态不得退 8/2）。
func TestUiStartNotExecutableRetiredStateByteIdentical(t *testing.T) {
	root := uisSkeletonRepo(t)
	// 放一枚**毒壳**：实现若仍 exec 脚本 ⇒ stderr 出现 POISON、rc=42 ⇒ 本用例当红（= 仍是壳转账）。
	uisInstallShell(t, root, "#!/usr/bin/env bash\necho POISON-SHELL-RAN >&2\nexit 42\n")

	wantErr := "❌ UI 二进制不可执行: " + filepath.Join(root, uiStartBinRel) +
		"（先 cargo build --release -p zerg-ui → 拷到 bin/ → codesign -s - --force）\n"

	rc1, out1, err1 := uisRunCmd(t, root)
	if strings.Contains(err1, "POISON") {
		t.Fatalf("实现仍在 exec 脚本（stderr 出现 POISON ⇒ 仍是壳转账）：%q", err1)
	}
	if rc1 != exitFail || out1 != "" || err1 != wantErr {
		t.Fatalf("态①（壳在盘）期望 rc=%d · stdout 空 · stderr=%q；实得 rc=%d out=%q err=%q",
			exitFail, wantErr, rc1, out1, err1)
	}

	// 退役态：把壳移出仓 ⇒ 三面必须逐字同。
	if err := os.Remove(filepath.Join(root, "scripts", "build", "start-zerg-ui.sh")); err != nil {
		t.Fatal(err)
	}
	rc2, out2, err2 := uisRunCmd(t, root)
	if rc1 != rc2 || out1 != out2 || err1 != err2 {
		t.Fatalf("两态三面不逐字同：\n态① rc=%d out=%q err=%q\n态② rc=%d out=%q err=%q",
			rc1, out1, err1, rc2, out2, err2)
	}
	if rc2 == exitBlocked || rc2 == exitUsage {
		t.Fatalf("退役态**不得**退 8/2（旧壳转账靠 os.Stat(脚本) 退 8 的病）：rc=%d", rc2)
	}
}

// uisPrepAlreadyRunning —— 造「已经在运行」：真二进制（`/bin/sleep` 的**符号链接** —— 拷贝二进制在 macOS
// 上会被签名策略杀掉），argv[0] = `<root>/bin/zerg-ui` ⇒ 逐 PID 点名命中（同族 `.bak` 不会命中）。
// ★ `/bin/sleep` 不在 ⇒ fail-closed 硬错（✗ 不 Skip —— 本档金标必须真跑，缺前置即判不了）。
func uisPrepAlreadyRunning(t *testing.T, root string) func() {
	t.Helper()
	if _, err := os.Stat("/bin/sleep"); err != nil {
		t.Fatalf("前置失守：/bin/sleep 不在（already-running 档无替身可造）⇒ fail-closed（✗ 不 Skip）")
	}
	bin := filepath.Join(root, uiStartBinRel)
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatal(err)
	}
	// 包级单例根上这条符号链接**已在位**（`uisSingletonRoot` 建根时落的）⇒ 只认 EEXIST，
	// 不重建（重建 = 同一路径换 inode，无谓动作）。独立 `t.TempDir()` 档仍照旧造。
	if err := os.Symlink("/bin/sleep", bin); err != nil && !os.IsExist(err) {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "60")
	if err := cmd.Start(); err != nil {
		t.Fatalf("起 sleep 夹具失败（fail-closed · ✗ 不 Skip）：%v", err)
	}
	time.Sleep(300 * time.Millisecond) // 等它进进程表
	return func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
}

// uisPrepLaunchFailure —— 造「起得来又立刻退」：一枚立刻退的脚本；其 ps 名（`/usr/bin/env bash …`）≠ `$BIN`
// ⇒ 回读必落空 ⇒ 走失败支（睡 4 秒 + 日志尾部）。
func uisPrepLaunchFailure(t *testing.T, root string) func() {
	t.Helper()
	bin := filepath.Join(root, uiStartBinRel)
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatal(err)
	}
	// ★ 内容已在位 ⇒ **不重写**（同路径重写内容仍要付 0.23–0.32 s 冷启税，见件头单例注记）；
	// 不在位（独立 `t.TempDir()` 档）才写。两路落盘的字节完全相同。
	if b, err := os.ReadFile(bin); err == nil && string(b) == uisLaunchFailureBody {
		return func() {}
	}
	if err := os.WriteFile(bin, []byte(uisLaunchFailureBody), 0o755); err != nil {
		t.Fatal(err)
	}
	return func() {}
}

// ── 内化金标：旧 sh 对拍（恒 Skip · 零保护）的逐格金标收成 Go 常量（现算现冻 · ✗ 不臆造）──────
//
// ★ 金标计算式（✗ 不臆造 · 逐格由「Go 半现役行为现算」得到）：逐格「合成仓根 + 场景 prep ⇒
//   (rc, stdout, stderr)」由 `cmdUIStart` 现跑捕获（一次性现算、✗ 不落仓），冻成下表
//   `uisGoldenScens`；**本机时点/位置类量**在比对前归一化（✗ 不冻结 —— 因其本非常量）：
//     ① 夹具仓根（`t.TempDir()` 物理路径 + macOS `/var`⟷`/private/var` 符号链接）⇒ `<FX>`；
//     ② 已在运行档的 PID（真起 `/bin/sleep` 符号链接 ⇒ 逐 PID 点名命中）⇒ `<PID>`。
//
// 两态（✗ 不许 Skip）：A 态 = 合成仓根无壳（= 真仓现态）；B 态 = 把退役壳路径
//   `scripts/build/start-zerg-ui.sh` 的 stub 放回 ⇒ 两态对同一套金标逐字同命中（Go 真身 ✗ exec 脚本）。
//
// ★ 哑化负控（"牙" · 见交付读数）：`-overlay` 把 ui_start.go 的一条出口文案/退码臂哑化 ⇒ 本用例
//   **必 FAIL 且带行号**（✗ 不真改仓内源 · 免 `dev edit` 前的仓内污染）。

// uisGoHalfRel —— 哨兵锚：Go 半（✗ 不锚已退场的壳 —— 一退役即失锚）。
const uisGoHalfRel = "core/cmd/zerg/ui_start.go"

// uisShellRel —— 已退场壳真身的仓根相对路径；「两态」就钉在它「在 / 不在盘」。
const uisShellRel = "scripts/build/start-zerg-ui.sh"

// uisSentinel —— 哨兵：上溯找 **Go 半**（本件真源 · 编译进测试二进制）。找不到 ⇒ fail-closed
// （✗ 不留 Skip）：旧版对上溯不到 sh 就 `t.Skipf`（恒 Skip · 零保护）—— 本改把它换成硬前置。
func uisSentinel(t *testing.T) string {
	t.Helper()
	want := filepath.FromSlash(uisGoHalfRel)
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("取 cwd 失败：%v", err)
	}
	for i := 0; i < 8; i++ {
		if st, e := os.Stat(filepath.Join(dir, want)); e == nil && st.Mode().IsRegular() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	t.Fatalf("哨兵失守：上溯未见 Go 半 %s（不是真仓树）", uisGoHalfRel)
	return ""
}

// uisIsFile —— 判在盘且是普通件（哨兵腿用）。
func uisIsFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

// uisRePid —— 归一本机 PID（已在运行档）；只命中文案里的 `PID <digits>`。
var uisRePid = regexp.MustCompile(`PID [0-9]+`)

// uisNormGolden —— 归一本机时点/位置类量（夹具仓根 / PID）⇒ 金标跨机可复现。
func uisNormGolden(s, fx string) string {
	if fx != "" {
		s = strings.ReplaceAll(s, fx, "<FX>")
	}
	return uisRePid.ReplaceAllString(s, "PID <PID>")
}

type uisGoldenCase struct {
	name    string
	rootKey string // 包级单例仓根的形状（nobin / sleep / exit1）—— ★ 每档自己的根，不共享内容
	prep    func(t *testing.T, root string) func()
	wantRC  int
	wantOut string // 现算自证（由 cmdUIStart 现跑捕获）· ✗ 手写猜
	wantErr string
}

// uisGoldenScens —— 金标真源（3 档 · 与旧对拍逐档同场景）。want* 由 `cmdUIStart` 现跑捕获
// （见段头金标计算式）。
func uisGoldenScens() []uisGoldenCase {
	return []uisGoldenCase{
		{name: "not-executable", rootKey: uisRootNoBin, prep: func(t *testing.T, root string) func() { return func() {} },
			wantRC: exitFail, wantOut: "",
			wantErr: "❌ UI 二进制不可执行: <FX>/bin/zerg-ui（先 cargo build --release -p zerg-ui → 拷到 bin/ → codesign -s - --force）\n"},
		{name: "already-running", rootKey: uisRootSleep, prep: uisPrepAlreadyRunning,
			wantRC: exitOK, wantOut: "ℹ️ UI 已在运行（PID <PID>）——不重复启动\n", wantErr: ""},
		{name: "launch-failure", rootKey: uisRootExit1, prep: uisPrepLaunchFailure,
			wantRC: exitFail, wantOut: "", wantErr: "❌ UI 启动失败——日志尾部:\n"},
	}
}

// uisRunGolden —— 逐档现建合成仓根、现跑 Go 半（cmdUIStart）、归一后与冻值逐字比；返回失配格数。
// plant 非 nil 时在跑前往合成仓根落「旧态」壳 stub（两态用）。
func uisRunGolden(t *testing.T, tag string, plant func(root string)) int {
	t.Helper()
	mism := 0
	for _, c := range uisGoldenScens() {
		// ★ 每档自己的**包级单例根**（形状由 c.rootKey 定）：路径只造一次 ⇒ bin 首 exec 的冷启税
		// 只付一次；档间只复位数据面（退役壳 stub / ui.log），断言仍逐档各比各的冻值。
		root := uisSingletonRoot(t, c.rootKey)
		uisRootReset(t, root)
		t.Setenv("ZERG_UI_LOG", filepath.Join(root, "ui.log"))
		// ★ ④ 的等待（脚本 `sleep 4`）对金标三面**无贡献**（launch-failure 档 ps 名 = `bash <path>`
		// ⇒ 永不命中 `zergUIPids` 的整路径口径，见 `uisLaunchFailureBody` 注记）⇒ 夹具内把测试旋钮
		// 按到 0（省 3×4 s）。**外部显式给了 `ZERG_UI_START_WAIT` 就不覆盖** ⇒ 负控（如 `60s`）照旧可跑：
		// `ZERG_UI_START_WAIT=60s go test -run TestUiStartGoldenInternalized` 当慢。
		// 缺省 4 s 一字未动（生产不设 env 即旧行为）· 旋钮本体由 `TestUiStartWaitKnob*` 守。
		if os.Getenv(uiStartWaitEnv) == "" {
			t.Setenv(uiStartWaitEnv, "0")
		}
		if plant != nil {
			plant(root)
		}
		cleanup := c.prep(t, root)
		rc, out, errb := uisRunCmd(t, root)
		cleanup()

		gotOut := uisNormGolden(out, root)
		gotErr := uisNormGolden(errb, root)
		if rc != c.wantRC {
			mism++
			t.Errorf("[%s/%s] rc=%d（冻值 %d）", tag, c.name, rc, c.wantRC)
		}
		if gotOut != c.wantOut {
			mism++
			t.Errorf("[%s/%s] stdout 漂移\n实得=%q\n冻值=%q", tag, c.name, gotOut, c.wantOut)
		}
		if gotErr != c.wantErr {
			mism++
			t.Errorf("[%s/%s] stderr 漂移\n实得=%q\n冻值=%q", tag, c.name, gotErr, c.wantErr)
		}
	}
	return mism
}

// plantUisShell —— B 态「旧态」：把退役壳路径 `scripts/build/start-zerg-ui.sh` 的合成 stub 落回合成仓根。
func plantUisShell(root string) {
	p := filepath.Join(root, filepath.FromSlash(uisShellRel))
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	_ = os.WriteFile(p, []byte("#!/bin/sh\n# [退役占位] scripts/build/start-zerg-ui.sh —— 真件已退场（Go 半承载）；stub 仅保夹具形状。\n"), 0o755)
}

// TestUiStartGoldenInternalized —— A 态（真仓 · 退役壳不在盘）金标自证
// （✗ 不 Skip · 逐格真断言 · ✗ 不放宽为「只判非空」）。
func TestUiStartGoldenInternalized(t *testing.T) {
	repo := uisSentinel(t) // 哨兵：锚 Go 半在盘 ⇒ fail-closed（✗ 不 Skip）
	if uisIsFile(filepath.Join(repo, filepath.FromSlash(uisShellRel))) {
		t.Fatalf("A 态前提破：退役壳竟在盘 %s（本件前提 = 内化后无壳）", uisShellRel)
	}
	if n := uisRunGolden(t, "A夹具无壳", nil); n != 0 {
		t.Fatalf("A 态金标失配 %d 格", n)
	}
}

// TestUiStartGoldenTwoStates —— 两态逐字同：A 态 = 合成仓根无壳（= 真仓现态）；B 态 = 把退役壳路径
// `scripts/build/start-zerg-ui.sh` 的 stub 放回 ⇒ 两态对同一套金标逐字同命中（✗ 不 Skip）。
func TestUiStartGoldenTwoStates(t *testing.T) {
	if n := uisRunGolden(t, "A夹具无壳", nil); n != 0 {
		t.Fatalf("A 态金标失配 %d 格", n)
	}
	if n := uisRunGolden(t, "B旧态有壳", plantUisShell); n != 0 {
		t.Fatalf("B 态金标失配 %d 格（壳在盘不得改判据结论）", n)
	}
}

// ④ 包装入口栅格：`uiStartGateMain` 与 `cmdUIStart` 三面逐字同（只转发 · 零新增语义）。
func TestUiStartGateMainForwardsCmdUIStart(t *testing.T) {
	root := uisSkeletonRepo(t)
	rcC, outC, errC := uisRunCmd(t, root)
	rcW, outW, errW := uisRunGate(t, root, "--not-a-flag", "x")
	if rcC != rcW || outC != outW || errC != errW {
		t.Fatalf("包装入口与 cmdUIStart 三面不同：\ncmd  rc=%d out=%q err=%q\ngate rc=%d out=%q err=%q",
			rcC, outC, errC, rcW, outW, errW)
	}
}

// ── ④ 等待（脚本 `sleep 4`）的**测试旋钮** `ZERG_UI_START_WAIT` ──────────────────────────────
//
// 为什么（实测）：④ 在两支金标用例里共吃 12.0 s（`Internalized` 4.38 s ＋ `TwoStates` 8.77 s），
// 而它对**金标三面无贡献**（launch-failure 档 ps 名 = `bash <path>` ⇒ 永不命中 `zergUIPids` 的整路径
// 口径）。旋钮只调「等多久」这一**非结论量**：缺省 4 s **一字未动**（生产不设 env 即旧行为）；
// 畸形值静默退回缺省（✗ 不报错、✗ 不改退码 —— 只此一个非结论量，不值得为它长出生产面没有的失败臂）。

// TestUiStartWaitKnobParsesEnv —— 旋钮的**解析面**：缺省 / 显式 / 零 / 毫秒 / 三种畸形值。
func TestUiStartWaitKnobParsesEnv(t *testing.T) {
	if uiStartWaitDefault != 4*time.Second {
		t.Fatalf("缺省值被改动：%v（必须与脚本 `sleep 4` 逐字同）", uiStartWaitDefault)
	}
	cases := []struct {
		name, val string
		want      time.Duration
	}{
		{"未设⇒缺省 4s", "", 4 * time.Second},
		{"显式 4s", "4s", 4 * time.Second},
		{"零", "0", 0},
		{"毫秒", "1500ms", 1500 * time.Millisecond},
		{"畸形 4sec⇒缺省", "4sec", 4 * time.Second},
		{"负数⇒缺省", "-1s", 4 * time.Second},
		{"纯空白⇒缺省", "   ", 4 * time.Second},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// 空串与「未设」对 `os.Getenv` 同义（`t.Setenv` 不提供 unset）。
			t.Setenv(uiStartWaitEnv, c.val)
			if got := uiStartWait(); got != c.want {
				t.Fatalf("%s=%q ⇒ %v（期望 %v）", uiStartWaitEnv, c.val, got, c.want)
			}
		})
	}
}

// TestUiStartWaitKnobWiredToSleep —— 旋钮必须**真接在** ④ 的 `time.Sleep` 上（不是摆设）：同一档
// （launch-failure）只改旋钮跑两遍 ⇒ 墙钟差 ≈ 旋钮差，且三面输出**逐字不变**。
func TestUiStartWaitKnobWiredToSleep(t *testing.T) {
	root := uisSingletonRoot(t, uisRootExit1)
	run := func(wait string) (time.Duration, int, string, string) {
		t.Helper()
		uisRootReset(t, root)
		t.Setenv("ZERG_UI_LOG", filepath.Join(root, "ui.log"))
		t.Setenv(uiStartWaitEnv, wait)
		uisPrepLaunchFailure(t, root)
		t0 := time.Now()
		rc, out, errb := uisRunCmd(t, root)
		return time.Since(t0), rc, out, errb
	}
	d0, rc0, out0, err0 := run("0")
	d300, rc300, out300, err300 := run("300ms")

	if rc0 != exitFail || rc300 != exitFail || out0 != out300 || err0 != err300 {
		t.Fatalf("旋钮改到了三面（只许改等待）：\n0     rc=%d out=%q err=%q\n300ms rc=%d out=%q err=%q",
			rc0, out0, err0, rc300, out300, err300)
	}
	if out0 != "" {
		t.Fatalf("失败档 stdout 应为空，实得 %q", out0)
	}
	// `time.Sleep` 保证「不短于」；差 250ms（<300ms 留 50ms 余量）即证等待真的由旋钮给。
	if d300-d0 < 250*time.Millisecond {
		t.Fatalf("旋钮没接在等待上：0 ⇒ %v，300ms ⇒ %v（差 %v < 250ms）", d0, d300, d300-d0)
	}
	// 上界给足余量（抗负载抖动），只拦「等待被当成 4s / 成了 0」这两档明确错误。
	if d0 > 2*time.Second || d300 > 5*time.Second {
		t.Fatalf("耗时离谱：0 ⇒ %v，300ms ⇒ %v（等待未被旋钮接管？）", d0, d300)
	}
}
