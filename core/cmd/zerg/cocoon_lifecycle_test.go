package main

// cocoon_lifecycle_test.go —— 虫茧生命周期五条（`open|close|ls|inspect|bind` · C1）的成对负控测试件。
//
// 四格（每一格都带负控 —— 哑化对应判据即红）：
//
//	① 登记面  `TestCocoonLifecycleRegistered` / `TestCocoonOpenRegistered`：
//	   五条在册 · runner 非 nil · usage 里承诺的旗标真能被解析面认（`--purge` 解析 case 在）
//	   · `cocoon open` 不再 `refuses`（真跑已开放）· 卵包四条（pack|info|verify|xfer）一个字节没动。
//	② 全链    `TestCocoonOpenLsCloseChain`：open → ls → bind → inspect → close（留盘）→ ls → close --purge
//	   全链走 FakeBackend；逐段读盘对拍（meta.phase / 端口 / 墓碑 / 目录在不在）。
//	③ 用法面  `TestCocoonOpenUsageFace` / `TestCocoonCloseUsageFace` / `TestCocoonInspectUsageFace`：
//	   缺参 · 多参 · 路径出允许根 · 契约缺/坏 · id 不存在 · `--purge` 缺 `--confirm` ·
//	   `--confirm` 值不等（**零删除**）· 终态的茧不能再 bind。
//	④ 只读面  `TestCocoonInspectReadOnly` / `TestCocoonLsDoesNotListOrphans`：
//	   inspect 不写盘（连锁件都不建 —— 整棵树逐件 sha256 对拍）· 令牌只出脱敏形 ·
//	   ls 不把「有目录无 meta」的孤儿列成茧 · `open --dry-run` 零副作用。
//	⑤ 契约哈希锁（判据 9）`TestCocoonSpecDriftOpenRefused` / `TestCocoonSpecDriftInspectReports`：
//	   改一行 cocoon.toml ⇒ `open` 拒（退 1 · 带期望/实得前 8 位 · 零写入 · dry-run 同拒）；
//	   `inspect` 报 drift 但 rc=0 且不写盘（整树对拍）· 没有锁值的老茧 ⇒ unlocked。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/cocoon"
	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// ccLifeSpec — 最小可过契约（无 readiness ⇒ 起完即就绪；假后端不起监听，故不能声明 readiness 端口探测）。
const ccLifeSpec = `[茧]
name   = "shop"
image  = "python:3.12-slim"
digest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
net    = "host"   # 有 [[端口]] ⇒ 必须显式要 host（T5：缺省 none = 断网档）

[[服务]]
name  = "api"
entry = ["uvicorn", "app:api"]

[[端口]]
inner = 8000
host  = "auto"
bind  = "127.0.0.1"

[资源]
cpu     = 1
mem_gb  = 2
disk_gb = 10
`

// ccLifeSetup —— 沙箱：项目目录（含 cocoon.toml）+ 独立状态根 + 允许根。
func ccLifeSetup(t *testing.T) (proj, root string) {
	t.Helper()
	base := t.TempDir()
	proj = filepath.Join(base, "proj")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatalf("建项目目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(proj, cocoon.SpecFileName), []byte(ccLifeSpec), 0o644); err != nil {
		t.Fatalf("写 cocoon.toml 失败: %v", err)
	}
	root = filepath.Join(base, "cocoons")
	t.Setenv(cocoonRootEnv, root)
	t.Setenv(cocoonAllowRootsEnv, base)
	t.Setenv(cocoonBackendEnv, cocoonBackendFake)
	t.Setenv(cocoonTokenEnv, "")
	t.Setenv(cocoonAIBaseEnv, "")
	// 替身档也钉空：开发机若导出了 ZERG_COCOON_STUB_SRC，`open` 会多一条挂载 ⇒
	// 「挂载表恰好两条」这类判据会因环境而红（不是代码错，是夹具没封口）。
	t.Setenv(cocoonStubSrcEnv, "")
	return proj, root
}

// ccLifeRun —— 造一个 invocation 直接跑命令（不走进程，便于 FakeBackend 同进程共享实例账）。
func ccLifeRun(t *testing.T, fn func(*invocation, io.Writer, io.Writer) int,
	path []string, args []string, fields []string, kv map[string]string) (int, string, string) {
	t.Helper()
	inv := &invocation{path: path, args: args}
	if len(fields) > 0 {
		inv.jsonGiven = true
		inv.fields = fields
	}
	for k, v := range kv {
		switch k {
		case "--confirm":
			inv.confirm, inv.confirmGiven = v, true
		case "--dry-run":
			inv.dryRun = true
		default:
			inv.kvSet(k, v)
		}
	}
	var o, e strings.Builder
	rc := fn(inv, &o, &e)
	return rc, o.String(), e.String()
}

// ccLifeRows —— 从包封里取 items（机器面恒数组）。
func ccLifeRows(t *testing.T, out string) []map[string]any {
	t.Helper()
	var env struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("--json 输出不是合法包封：%v\n%s", err, out)
	}
	return env.Items
}

func ccLifeCell(row map[string]any, k string) string {
	v, ok := row[k]
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// ccLifeSnap —— 整棵树的逐件 sha256（判「有没有写盘」用：内容 + 路径集合；✗ 不看 atime）。
func ccLifeSnap(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(dir, p)
		if rerr != nil {
			return rerr
		}
		if d.IsDir() {
			out[rel] = "dir"
			return nil
		}
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		sum := sha256.Sum256(b)
		out[rel] = hex.EncodeToString(sum[:])
		return nil
	})
	if err != nil {
		t.Fatalf("快照 %s 失败: %v", dir, err)
	}
	return out
}

func ccLifeDiffSnap(t *testing.T, before, after map[string]string) {
	t.Helper()
	for k, v := range after {
		if before[k] != v {
			t.Errorf("盘上多了/改了 %q（before=%q after=%q）", k, before[k], v)
		}
	}
	for k := range before {
		if _, ok := after[k]; !ok {
			t.Errorf("盘上少了 %q", k)
		}
	}
}

// ccLifeMetaPhase — 读盘上某茧的 phase（直接读 meta，不经命令面）。
func ccLifeMetaPhase(t *testing.T, root, id string) (cocoon.Phase, bool) {
	t.Helper()
	m, err := cocoon.Load(cocoon.MetaPath(filepath.Join(root, id)))
	if err != nil {
		return "", false
	}
	return m.Phase, true
}

// ── ① 登记面 ────────────────────────────────────────────────────────────

func TestCocoonLifecycleRegistered(t *testing.T) {
	wantFlag := map[string][]string{
		"cocoon open":    {"--dry-run", "--json"},
		"cocoon close":   {"--purge", "--confirm=", "--json"},
		"cocoon ls":      {"--json"},
		"cocoon inspect": {"--json"},
		"cocoon bind":    {"--json"},
	}
	seen := map[string]bool{}
	for _, c := range catalog() {
		j := strings.Join(c.path, " ")
		flags, ok := wantFlag[j]
		if !ok {
			continue
		}
		seen[j] = true
		if c.run == nil {
			t.Fatalf("%s 在册但 run 为 nil", j)
		}
		if c.refuses {
			t.Errorf("%s 仍标 refuses（五条已真跑开放）", j)
		}
		for _, f := range flags {
			if !strings.Contains(c.usage, f) {
				t.Errorf("%s 的 usage 没宣告 %q：%s", j, f, c.usage)
			}
		}
	}
	for j := range wantFlag {
		if !seen[j] {
			t.Fatalf("%s 不在命令树里", j)
		}
	}
	// `open` 的字段表必须与 runner 真能出的字段对得上（空字段表 ⇒ `--json` 会被 dispatch 当说明面拒）。
	for _, c := range catalog() {
		if strings.Join(c.path, " ") == "cocoon open" && len(c.fields) == 0 {
			t.Fatal("`cocoon open` 没有字段表 ⇒ --json 会被当说明面拒（2）")
		}
	}
}

func TestCocoonOpenRegistered(t *testing.T) {
	// ★ 卵包四条（A12 归名）一个字节没动：仍 passthrough + 挂 cmdCocoonEgg。
	for _, sub := range []string{"pack", "info", "verify", "xfer"} {
		var hit *command
		for _, c := range catalog() {
			if len(c.path) == 2 && c.path[0] == "cocoon" && c.path[1] == sub {
				hit = c
			}
		}
		if hit == nil {
			t.Fatalf("`cocoon %s` 不在册（卵包四条被本单挪动了）", sub)
		}
		if !hit.passthrough || runnerName(hit.run) != runnerName(cmdCocoonEgg) {
			t.Errorf("`cocoon %s` 的转发面被动过（passthrough=%t runner=%s）", sub, hit.passthrough, runnerName(hit.run))
		}
	}
	// ★ `--purge` 必须在解析面有专用 case（只登记旗标、解析器不认 ⇒ 一带就「未知旗标」= 命令不可用）。
	got := parseInvocationForTest(t, []string{"cocoon", "close", "--purge", "--confirm=x"})
	if len(got.unknown) > 0 {
		t.Fatalf("`--purge` 没上解析户口（unknown=%v）⇒ 命令等于不可用", got.unknown)
	}
	if !got.hasFlag("--purge") {
		t.Fatal("`--purge` 解析后 hasFlag 为假（kv 没写进去）")
	}
}

// parseInvocationForTest —— 走真解析面（不猜）。
func parseInvocationForTest(t *testing.T, args []string) *invocation {
	t.Helper()
	inv, err := parseInvocation(args)
	if err != nil {
		t.Fatalf("解析 %v 失败: %v", args, err)
	}
	return inv
}

// ── ② open → ls → close 全链（FakeBackend）────────────────────────────────

func TestCocoonOpenLsCloseChain(t *testing.T) {
	proj, root := ccLifeSetup(t)

	rc, out, errs := ccLifeRun(t, cmdCocoonOpen, []string{"cocoon", "open"}, []string{proj},
		[]string{"id", "phase", "pid", "ports", "egg", "backend", "dir"}, nil)
	if rc != exitOK {
		t.Fatalf("open rc=%d 期望 0 · stderr=%s", rc, errs)
	}
	rows := ccLifeRows(t, out)
	if len(rows) != 1 {
		t.Fatalf("open 应出 1 行，得 %d：%s", len(rows), out)
	}
	id := ccLifeCell(rows[0], "id")
	if id == "" {
		t.Fatalf("open 没给茧 id：%s", out)
	}
	if got := ccLifeCell(rows[0], "phase"); got != string(cocoon.PhaseRunning) {
		t.Errorf("open 后 phase=%q 期望 running", got)
	}
	if got := ccLifeCell(rows[0], "backend"); got != cocoonBackendFake {
		t.Errorf("backend=%q 期望 %q（假后端要如实署名）", got, cocoonBackendFake)
	}
	if ports := ccLifeCell(rows[0], "ports"); !strings.Contains(ports, "8000→") {
		t.Errorf("ports=%q 没含 8000→<宿主>（端口没回写 meta）", ports)
	}
	// 读盘对拍：meta 真源真落了 running + 端口。
	m, err := cocoon.Load(cocoon.MetaPath(filepath.Join(root, id)))
	if err != nil {
		t.Fatalf("meta 读不到：%v", err)
	}
	if m.Phase != cocoon.PhaseRunning || len(m.Ports) != 1 {
		t.Fatalf("meta 与输出不符：phase=%s ports=%v", m.Phase, m.Ports)
	}

	// ls：只读 meta 真源。
	rc, out, errs = ccLifeRun(t, cmdCocoonLs, []string{"cocoon", "ls"}, nil,
		[]string{"id", "phase", "ports", "egg"}, nil)
	if rc != exitOK {
		t.Fatalf("ls rc=%d · %s", rc, errs)
	}
	lsRows := ccLifeRows(t, out)
	if len(lsRows) != 1 || ccLifeCell(lsRows[0], "id") != id {
		t.Fatalf("ls 没列出刚起的茧：%s", out)
	}
	if got := ccLifeCell(lsRows[0], "egg"); got != "—" {
		t.Errorf("未绑卵的茧 egg 应印 —，得 %q", got)
	}

	// bind → inspect 看得到。
	rc, _, errs = ccLifeRun(t, cmdCocoonBind, []string{"cocoon", "bind"}, []string{id, "example-35b"},
		[]string{"id", "egg"}, nil)
	if rc != exitOK {
		t.Fatalf("bind rc=%d · %s", rc, errs)
	}
	rc, out, errs = ccLifeRun(t, cmdCocoonInspect, []string{"cocoon", "inspect"}, []string{id}, nil, nil)
	if rc != exitOK {
		t.Fatalf("inspect rc=%d · %s", rc, errs)
	}
	if !strings.Contains(out, "example-35b") {
		t.Fatalf("inspect 没显示绑定的卵：\n%s", out)
	}
	// ★ AI 注入面的真源是**契约 `[茧.ai]`**，不是"绑了卵"：本格契约没写那一段 ⇒ inspect
	// 必须如实印 `—` 并说清为什么（旧行为拿 m.Egg 编一个形状，等于把 open 从没做过的事
	// 报成"已注入"）。两态都判：**出现** base 就红、**没出现** 也必须给出理由。
	if strings.Contains(out, cocoon.EnvAIBase) {
		t.Fatalf("契约没开 [茧.ai] 却印了 %s（把没注入的东西报成已注入）：\n%s", cocoon.EnvAIBase, out)
	}
	if !strings.Contains(out, "契约未开 [茧.ai].enabled") {
		t.Fatalf("inspect 该说清 AI 面为何是 —：\n%s", out)
	}
	if !strings.Contains(out, "peer_identity") && !strings.Contains(out, "对端身份=none") {
		t.Errorf("inspect 没印对端身份强度（假后端必须是 none，✗ 不冒充 strong）：\n%s", out)
	}

	// close（留盘）→ phase gone，目录还在。
	rc, _, errs = ccLifeRun(t, cmdCocoonClose, []string{"cocoon", "close"}, []string{id}, nil, nil)
	if rc != exitOK {
		t.Fatalf("close rc=%d · %s", rc, errs)
	}
	if ph, ok := ccLifeMetaPhase(t, root, id); !ok || ph != cocoon.PhaseGone {
		t.Fatalf("close 后 meta.phase=%q 期望 gone", ph)
	}
	if _, err := os.Stat(filepath.Join(root, id)); err != nil {
		t.Fatalf("close 不带 --purge 应**留盘**，目录却不见了：%v", err)
	}
	// ls 仍列它（留盘 = 真源还在）。
	_, out, _ = ccLifeRun(t, cmdCocoonLs, []string{"cocoon", "ls"}, nil, []string{"id", "phase"}, nil)
	if !strings.Contains(out, id) {
		t.Fatalf("留盘的茧（phase=gone）应仍能从 ls 读到：%s", out)
	}

	// --purge 缺 --confirm ⇒ 退 2 且**零删除**。
	rc, _, errs = ccLifeRun(t, cmdCocoonClose, []string{"cocoon", "close"}, []string{id}, nil,
		map[string]string{"--purge": "true"})
	if rc != exitUsage {
		t.Fatalf("`--purge` 缺 confirm rc=%d 期望 2 · %s", rc, errs)
	}
	if _, err := os.Stat(filepath.Join(root, id)); err != nil {
		t.Fatalf("缺 confirm 时目录被删了（**零删除**被破坏）：%v", err)
	}
	// --confirm 值不等 ⇒ 同样拒执、零删除。
	rc, _, _ = ccLifeRun(t, cmdCocoonClose, []string{"cocoon", "close"}, []string{id}, nil,
		map[string]string{"--purge": "true", "--confirm": "别的-id"})
	if rc != exitUsage {
		t.Fatalf("`--confirm` 值不等 rc=%d 期望 2", rc)
	}
	if _, err := os.Stat(filepath.Join(root, id)); err != nil {
		t.Fatalf("confirm 不匹配时目录被删了：%v", err)
	}
	// 正确 confirm ⇒ 删净 + 墓碑。
	rc, out, errs = ccLifeRun(t, cmdCocoonClose, []string{"cocoon", "close"}, []string{id},
		[]string{"id", "phase", "purged", "deleted_files", "tombstone"}, map[string]string{"--purge": "true", "--confirm": id})
	if rc != exitOK {
		t.Fatalf("--purge 正确档 rc=%d · %s", rc, errs)
	}
	rows = ccLifeRows(t, out)
	if got := ccLifeCell(rows[0], "purged"); got != "true" {
		t.Errorf("purged=%q 期望 true", got)
	}
	if _, err := os.Stat(filepath.Join(root, id)); !os.IsNotExist(err) {
		t.Fatalf("--purge 后目录仍在（err=%v）", err)
	}
	tomb := cocoon.FlatMetaPath(root, id)
	if _, err := os.Stat(tomb); err != nil {
		t.Fatalf("--purge 后墓碑不在（先墓碑再删这一条没落）：%v", err)
	}
	// ls 不再列它（目录没了、meta 成了墓碑）。
	_, out, _ = ccLifeRun(t, cmdCocoonLs, []string{"cocoon", "ls"}, nil, []string{"id"}, nil)
	if strings.Contains(out, id) {
		t.Fatalf("删净的茧仍出现在 ls 里（把墓碑当成了活茧）：%s", out)
	}
}

// ── ③ 用法面（缺参 / 出允许根 / 契约坏 / id 不存在 / purge 缺 confirm）──────

func TestCocoonOpenUsageFace(t *testing.T) {
	proj, root := ccLifeSetup(t)

	// 缺参 / 多参 ⇒ 2，stdout 零字节。
	if rc, out, _ := ccLifeRun(t, cmdCocoonOpen, []string{"cocoon", "open"}, nil, nil, nil); rc != exitUsage || out != "" {
		t.Fatalf("缺参 rc=%d out=%q 期望 2/空", rc, out)
	}
	if rc, _, _ := ccLifeRun(t, cmdCocoonOpen, []string{"cocoon", "open"}, []string{proj, proj}, nil, nil); rc != exitUsage {
		t.Fatalf("多参 rc=%d 期望 2", rc)
	}
	// 目录不存在 ⇒ 2。
	if rc, _, _ := ccLifeRun(t, cmdCocoonOpen, []string{"cocoon", "open"},
		[]string{filepath.Join(proj, "nope")}, nil, nil); rc != exitUsage {
		t.Fatalf("目录不存在 rc=%d 期望 2", rc)
	}
	// 出允许根 ⇒ 2（realpath 后校验）：另起一棵临时树、不给它进允许根。
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, cocoon.SpecFileName), []byte(ccLifeSpec), 0o644); err != nil {
		t.Fatalf("写外部契约失败: %v", err)
	}
	rc, _, errs := ccLifeRun(t, cmdCocoonOpen, []string{"cocoon", "open"}, []string{outside}, nil, nil)
	if rc != exitUsage || !strings.Contains(errs, "允许根") {
		t.Fatalf("出允许根 rc=%d 期望 2 且判词含「允许根」· %s", rc, errs)
	}
	// 符号链接逃逸：链接指向允许根外 ⇒ 同样拒（realpath 之后判）。
	link := filepath.Join(proj, "escape")
	if err := os.Symlink(outside, link); err == nil {
		if rc, _, _ := ccLifeRun(t, cmdCocoonOpen, []string{"cocoon", "open"}, []string{link}, nil, nil); rc != exitUsage {
			t.Fatalf("符号链接逃逸 rc=%d 期望 2", rc)
		}
	}
	// 缺 cocoon.toml ⇒ 1（读不到 ≠ 用法错）。
	empty := filepath.Join(t.TempDir(), "empty")
	if err := os.MkdirAll(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(cocoonAllowRootsEnv, filepath.Dir(empty)+string(os.PathListSeparator)+filepath.Dir(proj))
	if rc, _, _ := ccLifeRun(t, cmdCocoonOpen, []string{"cocoon", "open"}, []string{empty}, nil, nil); rc != exitFail {
		t.Fatalf("缺契约 rc=%d 期望 1", rc)
	}
	// 契约非法（明文密钥）⇒ 2。
	bad := filepath.Join(filepath.Dir(empty), "bad")
	if err := os.MkdirAll(bad, 0o755); err != nil {
		t.Fatal(err)
	}
	badSpec := strings.Replace(ccLifeSpec, "[资源]", "[环境]\nAPI_TOKEN = \"sk-live-123\"\n\n[资源]", 1)
	if err := os.WriteFile(filepath.Join(bad, cocoon.SpecFileName), []byte(badSpec), 0o644); err != nil {
		t.Fatal(err)
	}
	if rc, _, _ := ccLifeRun(t, cmdCocoonOpen, []string{"cocoon", "open"}, []string{bad}, nil, nil); rc != exitUsage {
		t.Fatalf("明文密钥契约 rc=%d 期望 2（解析必拒）", rc)
	}
	// 全程零副作用：上面所有失败档都不该在状态根里留下茧。
	if entries, err := os.ReadDir(root); err == nil && len(entries) != 0 {
		t.Fatalf("失败档在状态根里留了 %d 个条目（应零写入）", len(entries))
	}
}

func TestCocoonCloseUsageFace(t *testing.T) {
	proj, root := ccLifeSetup(t)
	// 起一个真茧（后面验「缺 confirm ⇒ 零删除、phase 不变」）。
	rc, out, errs := ccLifeRun(t, cmdCocoonOpen, []string{"cocoon", "open"}, []string{proj},
		[]string{"id", "phase"}, nil)
	if rc != exitOK {
		t.Fatalf("open rc=%d · %s", rc, errs)
	}
	id := ccLifeCell(ccLifeRows(t, out)[0], "id")

	if rc, _, _ := ccLifeRun(t, cmdCocoonClose, []string{"cocoon", "close"}, nil, nil, nil); rc != exitUsage {
		t.Fatalf("close 缺参 rc=%d 期望 2", rc)
	}
	if rc, _, _ := ccLifeRun(t, cmdCocoonClose, []string{"cocoon", "close"}, []string{"../x"}, nil, nil); rc != exitUsage {
		t.Fatalf("close 路径分隔符 id rc=%d 期望 2", rc)
	}
	if rc, _, _ := ccLifeRun(t, cmdCocoonClose, []string{"cocoon", "close"}, []string{"no-such-cocoon"}, nil, nil); rc != exitFail {
		t.Fatalf("close 不存在的 id rc=%d 期望 1", rc)
	}
	// --purge 缺 confirm ⇒ 2，且**盘上什么都没动**（phase 仍 running · 目录仍在）。
	before := ccLifeSnap(t, root)
	rc, _, errs = ccLifeRun(t, cmdCocoonClose, []string{"cocoon", "close"}, []string{id}, nil,
		map[string]string{"--purge": "true"})
	if rc != exitUsage || !strings.Contains(errs, "--confirm") {
		t.Fatalf("--purge 缺 confirm rc=%d 期望 2 且判词点名 --confirm · %s", rc, errs)
	}
	ccLifeDiffSnap(t, before, ccLifeSnap(t, root))
	if ph, _ := ccLifeMetaPhase(t, root, id); ph != cocoon.PhaseRunning {
		t.Fatalf("缺 confirm 时 meta 被改了：phase=%s", ph)
	}
	// --confirm 值不等 ⇒ 2，同样零副作用。
	rc, _, _ = ccLifeRun(t, cmdCocoonClose, []string{"cocoon", "close"}, []string{id}, nil,
		map[string]string{"--purge": "true", "--confirm": id + "-x"})
	if rc != exitUsage {
		t.Fatalf("confirm 值不等 rc=%d 期望 2", rc)
	}
	ccLifeDiffSnap(t, before, ccLifeSnap(t, root))
}

func TestCocoonInspectUsageFace(t *testing.T) {
	proj, root := ccLifeSetup(t)
	if rc, _, _ := ccLifeRun(t, cmdCocoonInspect, []string{"cocoon", "inspect"}, nil, nil, nil); rc != exitUsage {
		t.Fatal("inspect 缺参应退 2")
	}
	if rc, _, _ := ccLifeRun(t, cmdCocoonInspect, []string{"cocoon", "inspect"}, []string{"../x"}, nil, nil); rc != exitUsage {
		t.Fatal("inspect 非法 id 应退 2")
	}
	if rc, _, _ := ccLifeRun(t, cmdCocoonInspect, []string{"cocoon", "inspect"}, []string{"no-such"}, nil, nil); rc != exitFail {
		t.Fatal("inspect 不存在的 id 应退 1")
	}
	// bind 用法面：缺一个参数 ⇒ 2；空卵名 ⇒ 2。
	if rc, _, _ := ccLifeRun(t, cmdCocoonBind, []string{"cocoon", "bind"}, []string{"x"}, nil, nil); rc != exitUsage {
		t.Fatal("bind 缺参应退 2")
	}
	// 终态的茧不许再绑。
	gone := cocoon.New("gone-1", "", "t")
	if err := gone.SetPhase(cocoon.PhaseGone); err != nil {
		t.Fatalf("造 gone meta 失败: %v", err)
	}
	if err := cocoon.Save(cocoon.MetaPath(filepath.Join(root, "gone-1")), gone); err != nil {
		t.Fatalf("落 gone meta 失败: %v", err)
	}
	if rc, _, _ := ccLifeRun(t, cmdCocoonBind, []string{"cocoon", "bind"}, []string{"gone-1", "example-35b-v2"}, nil, nil); rc != exitFail {
		t.Fatalf("终态茧 bind rc=%d 期望 1", rc)
	}
	_ = proj
}

// ── ⑤ 判据 9（v2 §E）：契约哈希锁 —— open 拒 / inspect 报 ────────────────────
//
// 两格（互为对照：同一份改动，写面拒、观察面报）：
//
//	① `TestCocoonSpecDriftOpenRefused`：起一个茧 → 改一行 `cocoon.toml` → 再 `open` ⇒
//	   退 1 + 判词点「漂移」+ 期望/实得各前 8 位（完整 64 位不许出现）· 状态根零写入 ·
//	   `--dry-run` 同拒 · **改回去能过**（负控：拒的是哈希不符，不是「第二次 open 一律拒」）。
//	② `TestCocoonSpecDriftInspectReports`：同一现场 `inspect` ⇒ **rc=0** 报 `drift` ·
//	   锁定值/现值两格都出 · 整棵树（状态根 + 项目目录）逐件 sha256 前后相同（不写盘）·
//	   改回去 ⇒ `ok` · 没有 `spec_sha` 的老茧 ⇒ `unlocked`（✗ 不当成一致）。

func TestCocoonSpecDriftOpenRefused(t *testing.T) {
	proj, root := ccLifeSetup(t)
	specPath := filepath.Join(proj, cocoon.SpecFileName)

	rc, out, errs := ccLifeRun(t, cmdCocoonOpen, []string{"cocoon", "open"}, []string{proj},
		[]string{"id", "phase"}, nil)
	if rc != exitOK {
		t.Fatalf("首个 open rc=%d · %s", rc, errs)
	}
	id := ccLifeCell(ccLifeRows(t, out)[0], "id")

	// 锁必须真落盘两格：只有 sha 没有目录 ⇒ inspect 回读不到契约（那一格就成摆设）。
	m, err := cocoon.Load(cocoon.MetaPath(filepath.Join(root, id)))
	if err != nil {
		t.Fatalf("meta 读不到：%v", err)
	}
	real, rerr := filepath.EvalSymlinks(proj)
	if rerr != nil {
		t.Fatalf("realpath(%s) 失败: %v", proj, rerr)
	}
	wantSHA, _ := cocoon.LockSpec([]byte(ccLifeSpec))
	if m.SpecSHA != wantSHA {
		t.Fatalf("meta.spec_sha 与契约字节的 sha256 不符：得 %q 要 %q", m.SpecSHA, wantSHA)
	}
	if m.SpecDir != real {
		t.Fatalf("meta.spec_dir 应是契约目录的 realpath %q，得 %q", real, m.SpecDir)
	}

	// 改一行（仍是合法契约：只动资源数 —— 免得拒因落在 spec_invalid 上，那样这一格就没证明漂移）。
	modified := strings.Replace(ccLifeSpec, "mem_gb  = 2", "mem_gb  = 3", 1)
	if modified == ccLifeSpec {
		t.Fatal("夹具没改到（mem_gb 那一行不在 ccLifeSpec 里）")
	}
	if err := os.WriteFile(specPath, []byte(modified), 0o644); err != nil {
		t.Fatal(err)
	}
	nowSHA, _ := cocoon.LockSpec([]byte(modified))
	if nowSHA == wantSHA {
		t.Fatal("改了一行，锁值却没变（漂移判据会全哑）")
	}

	before := ccLifeSnap(t, root)
	rc, out, errs = ccLifeRun(t, cmdCocoonOpen, []string{"cocoon", "open"}, []string{proj}, nil, nil)
	if rc != exitFail {
		t.Fatalf("改过契约再 open 应退 1，得 rc=%d · stderr=%s", rc, errs)
	}
	if out != "" {
		t.Fatalf("被拒的 open 不该往 stdout 写东西（会被人当成功读数）：%q", out)
	}
	for _, want := range []string{"漂移", cocoon.SpecShort(wantSHA), cocoon.SpecShort(nowSHA)} {
		if !strings.Contains(errs, want) {
			t.Errorf("stderr 没含 %q（期望与实得的前 8 位都要印）：%s", want, errs)
		}
	}
	// ★ 完整 64 位一个都不许出现（指纹不进 stderr）。
	for _, full := range []string{wantSHA, nowSHA} {
		if strings.Contains(errs, full) {
			t.Fatalf("stderr 里出现了完整哈希 %q：%s", full, errs)
		}
	}
	// 零副作用：拒在分配 id / 写 meta 之前 ⇒ 状态根一个条目都不许多。
	ccLifeDiffSnap(t, before, ccLifeSnap(t, root))
	if entries, rerr := os.ReadDir(root); rerr != nil || len(entries) != 1 {
		t.Fatalf("被拒的 open 在状态根里留了条目（应零写入）：%d 条 · %v", len(entries), rerr)
	}

	// `--dry-run` 同拒：干跑放行、真跑才拒 ⇒ 计划件就是在骗人。
	if rc, _, _ := ccLifeRun(t, cmdCocoonOpen, []string{"cocoon", "open"}, []string{proj}, nil,
		map[string]string{"--dry-run": "true"}); rc != exitFail {
		t.Fatalf("漂移时 `--dry-run` 也须退 1（干跑与真跑同一判据），得 %d", rc)
	}

	// 负控：改回原样 ⇒ 能过。证明「拒」是哈希不符，不是「第二次 open 一律拒」。
	if err := os.WriteFile(specPath, []byte(ccLifeSpec), 0o644); err != nil {
		t.Fatal(err)
	}
	rc, out, errs = ccLifeRun(t, cmdCocoonOpen, []string{"cocoon", "open"}, []string{proj},
		[]string{"id", "phase"}, nil)
	if rc != exitOK {
		t.Fatalf("契约改回原样后 open 应放行，得 rc=%d · %s", rc, errs)
	}
	if got := ccLifeCell(ccLifeRows(t, out)[0], "id"); got == id || got == "" {
		t.Fatalf("第二次 open 应分配新 id（得 %q，首个是 %q）", got, id)
	}
}

func TestCocoonSpecDriftInspectReports(t *testing.T) {
	proj, root := ccLifeSetup(t)
	specPath := filepath.Join(proj, cocoon.SpecFileName)

	rc, out, errs := ccLifeRun(t, cmdCocoonOpen, []string{"cocoon", "open"}, []string{proj},
		[]string{"id"}, nil)
	if rc != exitOK {
		t.Fatalf("open rc=%d · %s", rc, errs)
	}
	id := ccLifeCell(ccLifeRows(t, out)[0], "id")

	m, err := cocoon.Load(cocoon.MetaPath(filepath.Join(root, id)))
	if err != nil {
		t.Fatalf("meta 读不到：%v", err)
	}
	locked := m.SpecSHA
	if locked == "" {
		t.Fatal("open 没把 spec_sha 写进 meta（判据 9 的锁值没落盘）")
	}

	// 一致时先验 ok（正控：drift 不是写死的）。
	rc, out, errs = ccLifeRun(t, cmdCocoonInspect, []string{"cocoon", "inspect"}, []string{id},
		[]string{"spec_lock", "spec_sha"}, nil)
	if rc != exitOK {
		t.Fatalf("inspect rc=%d · %s", rc, errs)
	}
	if got := ccLifeCell(ccLifeRows(t, out)[0], "spec_lock"); got != "ok" {
		t.Fatalf("契约未改时 spec_lock 应为 ok，得 %q：%s", got, out)
	}

	// 改一行。
	modified := strings.Replace(ccLifeSpec, "mem_gb  = 2", "mem_gb  = 3", 1)
	if err := os.WriteFile(specPath, []byte(modified), 0o644); err != nil {
		t.Fatal(err)
	}
	nowSHA, _ := cocoon.LockSpec([]byte(modified))

	// ★ 快照两棵树：状态根 + 项目目录（inspect 一句「只读」要按整树对拍，不是看单个文件）。
	rootBefore := ccLifeSnap(t, root)
	projBefore := ccLifeSnap(t, proj)

	rc, out, errs = ccLifeRun(t, cmdCocoonInspect, []string{"cocoon", "inspect"}, []string{id},
		[]string{"spec_lock", "spec_sha", "spec_now"}, nil)
	if rc != exitOK {
		t.Fatalf("inspect 报漂移时必须 rc=0（观察面不拒：拒了就没法看别的），得 %d · %s", rc, errs)
	}
	row := ccLifeRows(t, out)[0]
	if got := ccLifeCell(row, "spec_lock"); got != "drift" {
		t.Fatalf("spec_lock=%q 期望 drift：%s", got, out)
	}
	if got := ccLifeCell(row, "spec_sha"); got != locked {
		t.Errorf("spec_sha=%q 期望锁定值 %q", got, locked)
	}
	if got := ccLifeCell(row, "spec_now"); got != nowSHA {
		t.Errorf("spec_now=%q 期望现值 %q", got, nowSHA)
	}
	// 不写盘：前后整树逐件 sha256 相同（连 meta.json.lock 都不许被建出来）。
	ccLifeDiffSnap(t, rootBefore, ccLifeSnap(t, root))
	ccLifeDiffSnap(t, projBefore, ccLifeSnap(t, proj))
	if _, err := os.Stat(cocoon.MetaPath(filepath.Join(root, id)) + ".lock"); err != nil {
		// 锁件是 open 时 Save 建的（本来就该在）—— 这里只确认 inspect 没把它「重建」成异常形态。
		t.Logf("（锁件状态：%v）", err)
	}

	// 人面也报（不带 --json）：只印前 8 位，不往终端抄指纹。
	rc, out, _ = ccLifeRun(t, cmdCocoonInspect, []string{"cocoon", "inspect"}, []string{id}, nil, nil)
	if rc != exitOK || !strings.Contains(out, "漂移") {
		t.Fatalf("人面没报漂移（rc=%d）：\n%s", rc, out)
	}
	if strings.Contains(out, locked) {
		t.Fatalf("人面印了完整锁定哈希（只许前 8 位）：\n%s", out)
	}
	if !strings.Contains(out, cocoon.SpecShort(locked)) || !strings.Contains(out, cocoon.SpecShort(nowSHA)) {
		t.Fatalf("人面没印两枚前 8 位：\n%s", out)
	}

	// 负控①：改回去 ⇒ ok（drift 会跟着内容走，不是一次性的）。
	if err := os.WriteFile(specPath, []byte(ccLifeSpec), 0o644); err != nil {
		t.Fatal(err)
	}
	_, out, _ = ccLifeRun(t, cmdCocoonInspect, []string{"cocoon", "inspect"}, []string{id},
		[]string{"spec_lock"}, nil)
	if got := ccLifeCell(ccLifeRows(t, out)[0], "spec_lock"); got != "ok" {
		t.Fatalf("契约改回后 spec_lock 应回 ok，得 %q", got)
	}

	// 负控②：没有 spec_sha 的老茧（脚本写入 / 老版本）⇒ unlocked，✗ 不许冒充一致。
	legacy := "legacy-1"
	lm := cocoon.New(legacy, "", "t")
	if err := lm.SetPhase(cocoon.PhaseRunning); err != nil {
		t.Fatal(err)
	}
	if err := cocoon.Save(cocoon.MetaPath(filepath.Join(root, legacy)), lm); err != nil {
		t.Fatal(err)
	}
	_, out, _ = ccLifeRun(t, cmdCocoonInspect, []string{"cocoon", "inspect"}, []string{legacy},
		[]string{"spec_lock", "spec_sha"}, nil)
	lrow := ccLifeRows(t, out)[0]
	if got := ccLifeCell(lrow, "spec_lock"); got != "unlocked" {
		t.Fatalf("没有 spec_sha 的老茧 spec_lock 应为 unlocked（✗ 不当成一致），得 %q", got)
	}
	if got := ccLifeCell(lrow, "spec_sha"); got != "—" {
		t.Fatalf("老茧 spec_sha 应印 —（三值纪律），得 %q", got)
	}
}

// ── ④ 只读面（inspect 不写盘 · 令牌只出脱敏 · ls 不列孤儿 · dry-run 零副作用）──

func TestCocoonInspectReadOnly(t *testing.T) {
	_, root := ccLifeSetup(t)
	id := "manual-1"
	dir := filepath.Join(root, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	m := cocoon.New(id, "", "t")
	if err := m.SetPhase(cocoon.PhaseRunning); err != nil {
		t.Fatal(err)
	}
	m.PID = 4242
	m.Ports = map[int]int{8000: 20000}
	if err := cocoon.Save(cocoon.MetaPath(dir), m); err != nil {
		t.Fatal(err)
	}
	// 删掉锁件，验「inspect 自己不许把它建回来」（`cocoon.Load` 会 O_CREATE）。
	_ = os.Remove(cocoon.MetaPath(dir) + ".lock")

	before := ccLifeSnap(t, root)
	rc, out, errs := ccLifeRun(t, cmdCocoonInspect, []string{"cocoon", "inspect"}, []string{id},
		[]string{"id", "phase", "pid", "ports", "token"}, nil)
	if rc != exitOK {
		t.Fatalf("inspect rc=%d · %s", rc, errs)
	}
	ccLifeDiffSnap(t, before, ccLifeSnap(t, root)) // 一个文件都不许多 / 少
	if _, err := os.Stat(cocoon.MetaPath(dir) + ".lock"); !os.IsNotExist(err) {
		t.Fatal("inspect 把锁件建出来了（只读面写盘）")
	}
	if got := ccLifeCell(ccLifeRows(t, out)[0], "pid"); got != "4242" {
		t.Errorf("pid=%q 期望 4242", got)
	}

	// 令牌面：给一枚真值 ⇒ 只许出脱敏形。
	raw := strings.Repeat("Ab3", 14) + "Zz" // 44 字符
	if len(raw) < 20 {
		t.Fatal("夹具令牌太短")
	}
	t.Setenv(cocoonTokenEnv, raw)
	rc, out, errs = ccLifeRun(t, cmdCocoonInspect, []string{"cocoon", "inspect"}, []string{id},
		[]string{"token", "token_source"}, nil)
	if rc != exitOK {
		t.Fatalf("inspect(token) rc=%d · %s", rc, errs)
	}
	if strings.Contains(out, raw) {
		t.Fatalf("**令牌真值进了 stdout**（只许脱敏形）：%s", out)
	}
	wantRedacted := cocoon.RedactToken(raw)
	if !strings.Contains(out, wantRedacted) {
		t.Fatalf("脱敏形 %q 不在输出里：%s", wantRedacted, out)
	}
	if got := ccLifeCell(ccLifeRows(t, out)[0], "token_source"); !strings.HasPrefix(got, "env:") {
		t.Errorf("token_source=%q 期望 env:…", got)
	}
}

func TestCocoonLsDoesNotListOrphans(t *testing.T) {
	_, root := ccLifeSetup(t)
	// 孤儿：有目录、无 meta（reconcile 的活，ls 不许把它当成茧）。
	orphan := filepath.Join(root, "orphan-1")
	if err := os.MkdirAll(orphan, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(orphan, "junk.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 坏账：meta 是半截 JSON。
	broken := filepath.Join(root, "broken-1")
	if err := os.MkdirAll(broken, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cocoon.MetaPath(broken), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 真茧：一册在盘的 meta。
	live := filepath.Join(root, "live-1")
	if err := os.MkdirAll(live, 0o755); err != nil {
		t.Fatal(err)
	}
	m := cocoon.New("live-1", "example-35b-v2", "t")
	if err := m.SetPhase(cocoon.PhaseRunning); err != nil {
		t.Fatal(err)
	}
	if err := cocoon.Save(cocoon.MetaPath(live), m); err != nil {
		t.Fatal(err)
	}

	rc, out, errs := ccLifeRun(t, cmdCocoonLs, []string{"cocoon", "ls"}, nil,
		[]string{"id", "phase", "egg"}, nil)
	if rc != exitOK {
		t.Fatalf("ls rc=%d · %s", rc, errs)
	}
	rows := ccLifeRows(t, out)
	if len(rows) != 1 || ccLifeCell(rows[0], "id") != "live-1" {
		t.Fatalf("ls 清单应只有 live-1，得 %s", out)
	}
	for _, bad := range []string{"orphan-1", "broken-1"} {
		if strings.Contains(out, bad) {
			t.Fatalf("ls 把 %s 当成了茧（孤儿/坏账只归 reconcile）：%s", bad, out)
		}
	}
	if !strings.Contains(errs, "跳过") {
		t.Errorf("孤儿/坏账被静默吞了（应在 stderr 报一个计数）：%q", errs)
	}

	// `open --dry-run` 零副作用：状态根一个条目都不许多。
	proj, _ := ccLifeSetup(t)
	freshRoot := filepath.Join(t.TempDir(), "fresh")
	t.Setenv(cocoonRootEnv, freshRoot)
	proj2 := filepath.Join(filepath.Dir(freshRoot), "proj2")
	if err := os.MkdirAll(proj2, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj2, cocoon.SpecFileName), []byte(ccLifeSpec), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(cocoonAllowRootsEnv, filepath.Dir(freshRoot))
	rc, out, _ = ccLifeRun(t, cmdCocoonOpen, []string{"cocoon", "open"}, []string{proj2}, nil,
		map[string]string{"--dry-run": "true"})
	if rc != exitOK {
		t.Fatalf("open --dry-run rc=%d 期望 0", rc)
	}
	if !strings.Contains(out, "计划件") {
		t.Fatalf("--dry-run 没出计划件：%s", out)
	}
	if _, err := os.Stat(freshRoot); !os.IsNotExist(err) {
		t.Fatalf("--dry-run 建了状态根（零副作用被破坏）：%v", err)
	}
	_ = proj
}

// ── ⑥ AI 注入面（T4）：三个 env ＋ 占位符件 ＋ 「真令牌 0 命中」─────────────────
//
// 判据四条（每条都带负控）：
//
//	① 契约 `[茧.ai] enabled = true` ⇒ 服务的 Exec 拿到 ZERG_AI_BASE / ZERG_AI_MODEL /
//	   ZERG_AI_TOKEN_FILE 三项，且 base 走宿主真源（不是契约里那句同名的 [环境] 键）；
//	② 令牌件落在茧目录里、内容**只有**占位符 `zerg-broker`（权限 0444）；
//	③ ★ 反向：把一枚"真令牌"放进进程环境（ZERG_COCOON_TOKEN），整座茧目录 ＋ open 的
//	   stdout/stderr 里**一处都不许出现它** —— 这是"真值不进茧"唯一能机检的形态；
//	④ 契约没开这一段 ⇒ 一个 AI env 都不注入、茧目录里也没有 ai.token（安全侧）。
//
// ★★ 与宿主机彻底解耦（本件治的就是这个病）：`open` 的 AI 上游缺省指宿主 broker 的
// `127.0.0.1:8092`，而模型未配置时 `cocoon.ResolveAI` 会**现读** `<上游>/v1/models`
// ⇒ 那台机上 8092 有没有服务、开了几个模型、有没有 export `ZERG_AI_MODEL`，都能把这族
// 判据翻红或翻绿（实测：1 个模型 ⇒ 注入面变红；≥2 个 ⇒ `open rc=1`「上游报了多个模型」；
// export 了 ⇒ 红；8092 空着 ⇒ 绿）。⇒ 本件一律：env 先清（见 `ccLifeAISandbox`）＋
// 上游换成**用例自建的桩**（随机端口 · 逐格给定响应 · 命中计数进断言）＋ 缺省地址那一格
// 靠「模型由 env 钉住 ⇒ 探针之前就返回」做到零拨号。
func TestCocoonOpenInjectsAIPlaceholder(t *testing.T) {
	const sentinel = "sk-REA...3a2b"
	t.Setenv(cocoonStubSrcEnv, "") // 本格数挂载表条数 ⇒ 替身档必须钉空（见 ccLifeSetup 同注）

	// 把 [茧.ai] 插进最小契约（放在 [茧] 与 [[服务]] 之间）。
	withAI := func(spec, ai string) string {
		return strings.Replace(spec, "\n[[服务]]", "\n"+ai+"\n\n[[服务]]", 1)
	}
	// 假后端（本包内是**同一个**实例）——`Calls()` 是累加的，比对前先取长度快照。
	fakeBackend := func(t *testing.T) *cocoon.FakeBackend {
		t.Helper()
		beI, err := cocoonBackendByName(cocoonBackendFake)
		if err != nil {
			t.Fatalf("取假后端: %v", err)
		}
		be, ok := beI.(*cocoon.FakeBackend)
		if !ok {
			t.Fatalf("假后端类型不符：%T", beI)
		}
		return be
	}

	t.Run("开了 AI：三个 env ＋ 占位符件 ＋ 真令牌 0 命中", func(t *testing.T) {
		proj, root := ccLifeSetup(t)
		ccLifeAISandbox(t)
		// ★ 上游桩：恰好 1 个模型，名字**就是内置缺省** ⇒ open 的现读档与 inspect 的
		//   跳过探测档落到同一个 id 上（两侧形状必须逐字相同）；桩的命中计数证明 open
		//   真拨了它、而干跑与 inspect 一次都没拨。
		stub := ccAIStubStart(t, http.StatusOK,
			`{"object":"list","data":[{"id":"`+cocoon.DefaultCocoonAIModel+`"}]}`)
		knob := strings.TrimPrefix(stub.URL, "http://")
		t.Setenv(cocoon.EnvBrokerAddr, knob)
		stubBase := "http://" + knob

		aiSpec := withAI(ccLifeSpec, "[茧.ai]\nenabled = true")
		// 契约 [环境] 里塞一个同名的 base：注入面必须盖掉它（否则契约能把茧指向任意 URL）。
		aiSpec = strings.Replace(aiSpec, "[资源]", "[环境]\nZERG_AI_BASE = \"http://<cluster-ip>:9999\"\n\n[资源]", 1)
		if err := os.WriteFile(filepath.Join(proj, cocoon.SpecFileName), []byte(aiSpec), 0o644); err != nil {
			t.Fatalf("写契约: %v", err)
		}
		// ★ 真令牌只存在于**宿主进程环境**里（模拟主控/子端那份令牌）—— 它哪儿都不许落。
		t.Setenv(cocoonTokenEnv, sentinel)

		// ★ 先干跑：开了 [茧.ai] 的契约，干跑也必须**零写盘**（✗ 不许"顺手"把占位符件落了）。
		//   人面还要说清「占位符 · 真值不在茧内 · 需 broker」（否则用户会以为 base 能直接调）。
		rc0, out0, errs0 := ccLifeRun(t, cmdCocoonOpen, []string{"cocoon", "open"}, []string{proj},
			nil, map[string]string{"--dry-run": "1"})
		if rc0 != exitOK {
			t.Fatalf("dry-run rc=%d（stderr=%s）", rc0, errs0)
		}
		if !strings.Contains(out0, cocoon.AITokenPlaceholder) || !strings.Contains(out0, "干跑不落件") {
			t.Fatalf("干跑计划件该说清占位符与「不落件」：%s", out0)
		}
		if !strings.Contains(out0, "broker") {
			t.Fatalf("干跑计划件该写明「需宿主 broker 换值」：%s", out0)
		}
		if _, serr := os.Stat(root); !os.IsNotExist(serr) {
			t.Fatalf("干跑必须零副作用（状态根 %s 都不该建），却存在（err=%v）", root, serr)
		}
		// ★ 干跑也不许拨上游（零副作用含网络面）：桩必须一次都没被拨。
		if got := stub.HitCount(); got != 0 {
			t.Fatalf("干跑拨了上游桩 %d 次（%s/v1/models）—— 干跑必须零副作用", got, stub.URL)
		}

		rc, out, errs := ccLifeRun(t, cmdCocoonOpen, []string{"cocoon", "open"}, []string{proj},
			[]string{"id", "phase", "backend"}, nil)
		if rc != exitOK {
			t.Fatalf("open rc=%d（stdout=%q stderr=%s）", rc, out, errs)
		}
		// ★ 分支证据：open 的现读档**拨的就是本格的桩**（恰好一次），不是宿主机 8092。
		if got := stub.HitCount(); got != 1 {
			t.Fatalf("open 拨上游桩 %d 次，want 1（地址 %s）—— 现读档必须只拨本格的桩", got, knob)
		}
		rows := ccLifeRows(t, out)
		if len(rows) != 1 {
			t.Fatalf("open --json 该回恰一行：%s", out)
		}
		id := ccLifeCell(rows[0], "id")
		cdir := filepath.Join(root, id)

		// ① 三个 env，值来自宿主真源（不是契约里那句 <cluster-ip>）
		be := fakeBackend(t)
		m, err := cocoon.Load(cocoon.MetaPath(cdir))
		if err != nil {
			t.Fatalf("读 meta: %v", err)
		}
		last, ok := be.LastExec(cocoon.Instance{ID: m.BackendInstance, Backend: cocoonBackendFake})
		if !ok {
			t.Fatal("假后端没记下这次 Exec（判据无从落地）")
		}
		if got := last.Opts.Env["ZERG_AI_BASE"]; got != stubBase {
			t.Fatalf("ZERG_AI_BASE = %q，want %q（宿主 broker 地址旋钮的真源；"+
				"契约 [环境] 那句 <cluster-ip> 必须被盖掉）", got, stubBase)
		}
		if strings.Contains(last.Opts.Env["ZERG_AI_BASE"], "<cluster-ip>") {
			t.Fatalf("契约 [环境] 的 base 盖过了注入面：%q", last.Opts.Env["ZERG_AI_BASE"])
		}
		// ★ 模型一格：桩报的就是内置缺省名 ⇒ 与 inspect 的跳过探测档逐字相同。
		if got := last.Opts.Env["ZERG_AI_MODEL"]; got != cocoon.DefaultCocoonAIModel {
			t.Fatalf("ZERG_AI_MODEL = %q，want %q", got, cocoon.DefaultCocoonAIModel)
		}
		tokenPath := last.Opts.Env["ZERG_AI_TOKEN_FILE"]
		if tokenPath == "" {
			t.Fatal("ZERG_AI_TOKEN_FILE 没注入")
		}
		// 没换根 ⇒ 茧内看到的就是宿主路径（本格用假后端，没有 chroot）。
		if want := filepath.Join(cdir, cocoon.AITokenHostFileName); tokenPath != want {
			t.Fatalf("令牌件路径 = %q，want %q", tokenPath, want)
		}

		// ② 件内容只有占位符
		raw, rerr := os.ReadFile(tokenPath)
		if rerr != nil {
			t.Fatalf("读令牌件: %v", rerr)
		}
		// ★ 按**字面量**判（协议串），✗ 不拿常量与它自己比。
		if string(raw) != "zerg-broker\n" {
			t.Fatalf("令牌件内容 = %q，want %q", string(raw), "zerg-broker\n")
		}

		// ③ 反向：真令牌在整座茧目录（含 meta / 日志 / 令牌件）与命令输出里 0 命中
		leaks := ccLifeGrepTree(t, cdir, sentinel)
		if len(leaks) > 0 {
			t.Fatalf("真令牌字符串出现在茧目录里（%v）—— 「真值不进茧」被破", leaks)
		}
		if strings.Contains(out, sentinel) || strings.Contains(errs, sentinel) {
			t.Fatalf("真令牌出现在命令输出里：stdout=%q stderr=%q", out, errs)
		}

		// inspect 的注入面按契约报（同一份形状，✗ 不许与 open 各说一套）
		rc3, out3, errs3 := ccLifeRun(t, cmdCocoonInspect, []string{"cocoon", "inspect"}, []string{id},
			[]string{"ai_base", "ai_model", "ai_env"}, nil)
		if rc3 != exitOK {
			t.Fatalf("inspect rc=%d（stderr=%s）", rc3, errs3)
		}
		irows := ccLifeRows(t, out3)
		if len(irows) != 1 {
			t.Fatalf("inspect 该回一行：%s", out3)
		}
		if got := ccLifeCell(irows[0], "ai_base"); got != stubBase {
			t.Fatalf("inspect ai_base = %q，want %q（与 open 同一份形状）", got, stubBase)
		}
		if got := ccLifeCell(irows[0], "ai_model"); got != cocoon.DefaultCocoonAIModel {
			t.Fatalf("inspect ai_model = %q", got)
		}
		if env := ccLifeCell(irows[0], "ai_env"); !strings.Contains(env, "ZERG_AI_TOKEN_FILE=") {
			t.Fatalf("inspect ai_env 少了令牌件那一项：%q", env)
		}
		// ★ inspect 是观察面：不探上游（桩的命中次数不许因为一次 inspect 又加一）。
		if got := stub.HitCount(); got != 1 {
			t.Fatalf("inspect 拨了上游桩（累计 %d 次，want 1）—— 观察面不该打上游", got)
		}
	})

	// ★ 上游四格：open 的「现读 / 拒 / 回落」三支 ＋ inspect 的「永不拨上游」一支。
	//   每一格的上游都由**本进程的桩**给定（或明文给一个没人听的端口），宿主机 8092 上
	//   开着什么与本族判据无关。
	t.Run("上游四格：一个模型 / 多个 / 500 / 拒连 ＋ 缺省地址档", func(t *testing.T) {
		const liveModel = "cc-life-live-model"
		// 缺省地址档钉的模型名：与内置缺省**不同**，这样「注入的是 env 那个名字」可分辨。
		const pinnedModel = "cc-life-pinned-model"

		type upCase struct {
			name string
			// prepare — 交出（写进 broker 地址旋钮的值、本格的桩；旋钮空串 ⇒ 走缺省 8092）。
			prepare func(t *testing.T) (knob string, stub *ccAIStub)
			// envModel — 写进 ZERG_AI_MODEL（空 = 不配置 ⇒ 走现读/回落那几支）。
			envModel string
			// wantRC — open 的退码。
			wantRC int
			// wantModel — 打开成功后注入的 ZERG_AI_MODEL（失败档不用）。
			wantModel string
			// wantInspectModel — inspect 的 ai_model（空 ⇒ 同 wantModel）。inspect 跳过探测
			// ⇒ 模型未配置时它一律报内置缺省，这正是「两面对同一份契约各说各的真话」。
			wantInspectModel string
			// wantErrs — stderr 必含的子串（每条都是「这一支走对了」的证据）。
			wantErrs []string
			// wantHits — open＋inspect 跑完后桩被拨的次数（-1 ⇒ 本格没有桩）。
			wantHits int
		}
		cases := []upCase{
			{
				// 负控 A（现读档的正控）：上游恰好一个模型 ⇒ 注入的就是**上游报回来的 id**。
				// ★ 这一格是「注入面跟着现读走」的唯一证据：名字与内置缺省不同，读错就一定红。
				name: "上游桩：正好 1 个模型 ⇒ 现读它（注入上游报的 id）",
				prepare: func(t *testing.T) (string, *ccAIStub) {
					s := ccAIStubStart(t, http.StatusOK,
						`{"object":"list","data":[{"id":"`+liveModel+`"}]}`)
					return strings.TrimPrefix(s.URL, "http://"), s
				},
				wantRC:           exitOK,
				wantModel:        liveModel,
				wantInspectModel: cocoon.DefaultCocoonAIModel,
				wantHits:         1,
			},
			{
				// 负控 B（多模型）：上游报 ≥2 个 ⇒ `ResolveAI` 拒（不猜），open 退 1 并点名候选。
				// ★ 宿主机 8092 上开两个模型时现网就是这个形态 —— 本格把它钉成**可控的**判据。
				name: "上游桩：≥2 个模型 ⇒ open 拒（点名候选 · 失败点在起服务之前）",
				prepare: func(t *testing.T) (string, *ccAIStub) {
					s := ccAIStubStart(t, http.StatusOK,
						`{"object":"list","data":[{"id":"cc-life-a"},{"id":"cc-life-b"}]}`)
					return strings.TrimPrefix(s.URL, "http://"), s
				},
				wantRC: exitFail,
				wantErrs: []string{
					// ★ 现读事实：上游回多个模型时 `ResolveAI` 走**错误**路径，降级明告
					//   （含「请设 ZERG_AI_MODEL 指定其一」）留在 Advisories 里、没进 stderr —
					//   错误串只说到「未配置指定」。这里按**实际形态**判，✗ 不替产品编话。
					"多个模型", "cc-life-a", "cc-life-b", "未配置指定",
					"未起服务", // 失败点必须在起服务之前（✗ 半成品落盘）
				},
				wantInspectModel: cocoon.DefaultCocoonAIModel,
				wantHits:         1, // inspect 不许再加一次
			},
			{
				// 负控 C（500）：非 2xx ⇒ 当「读不到」⇒ 回落内置并**明告**（静默回落是本件要消灭的格）。
				name: "上游桩：500 ⇒ 当读不到，回落内置并明告",
				prepare: func(t *testing.T) (string, *ccAIStub) {
					s := ccAIStubStart(t, http.StatusInternalServerError, `{"error":"boom"}`)
					return strings.TrimPrefix(s.URL, "http://"), s
				},
				wantRC:           exitOK,
				wantModel:        cocoon.DefaultCocoonAIModel,
				wantInspectModel: cocoon.DefaultCocoonAIModel,
				wantErrs:         []string{"读不到", "500", cocoon.DefaultCocoonAIModel},
				wantHits:         1,
			},
			{
				// 负控 D（拒连）：连不上同样当「读不到」⇒ 回落内置并明告（明告里要点名拨的那个地址）。
				name: "上游：连不上 ⇒ 当读不到，回落内置并明告",
				prepare: func(t *testing.T) (string, *ccAIStub) {
					return strings.TrimPrefix(ccAIDeadUpstream(t), "http://"), nil
				},
				wantRC:           exitOK,
				wantModel:        cocoon.DefaultCocoonAIModel,
				wantInspectModel: cocoon.DefaultCocoonAIModel,
				wantHits:         -1,
			},
			{
				// ★ 缺省地址档：旋钮清空 ⇒ base 必须是 broker 的缺省地址（同一个真源）；
				//   模型由 env 钉住 ⇒ `ResolveAI` 在探针之前就返回 ⇒ **一个请求都不拨**。
				//   这一格是「宿主 8092 上有没有服务都改变不了本判据」的结构性保证。
				name:             "缺省地址档：旋钮清空 + 模型由 env 钉住 ⇒ base 回 8092，零拨号",
				prepare:          func(t *testing.T) (string, *ccAIStub) { return "", nil },
				envModel:         pinnedModel,
				wantRC:           exitOK,
				wantModel:        pinnedModel,
				wantInspectModel: pinnedModel,
				wantHits:         -1,
			},
		}

		for _, c := range cases {
			c := c
			t.Run(c.name, func(t *testing.T) {
				proj, root := ccLifeSetup(t)
				ccLifeAISandbox(t)
				knob, stub := c.prepare(t)
				if knob != "" {
					t.Setenv(cocoon.EnvBrokerAddr, knob)
				}
				if c.envModel != "" {
					t.Setenv(cocoon.EnvAIModel, c.envModel)
				}
				wantBase := "http://" + cocoon.DefaultBrokerHTTPAddr
				if knob != "" {
					wantBase = "http://" + knob
				}
				aiSpec := withAI(ccLifeSpec, "[茧.ai]\nenabled = true")
				if err := os.WriteFile(filepath.Join(proj, cocoon.SpecFileName), []byte(aiSpec), 0o644); err != nil {
					t.Fatalf("写契约: %v", err)
				}
				t.Setenv(cocoonTokenEnv, sentinel)

				be := fakeBackend(t)
				before := len(be.Calls())

				rc, out, errs := ccLifeRun(t, cmdCocoonOpen, []string{"cocoon", "open"}, []string{proj},
					[]string{"id"}, nil)
				if rc != c.wantRC {
					t.Fatalf("open rc = %d，want %d\nstdout=%s\nstderr=%s", rc, c.wantRC, out, errs)
				}
				for _, sub := range c.wantErrs {
					if !strings.Contains(errs, sub) {
						t.Fatalf("stderr 少了这一支的证据 %q：%s", sub, errs)
					}
				}

				var cdir string
				var last cocoon.FakeExec
				haveExec := false
				if rc == exitOK {
					if got := stub; got != nil && got.HitCount() != c.wantHits {
						t.Fatalf("open 拨上游桩 %d 次，want %d", got.HitCount(), c.wantHits)
					}
					rows := ccLifeRows(t, out)
					if len(rows) != 1 {
						t.Fatalf("open --json 该回恰一行：%s", out)
					}
					cdir = filepath.Join(root, ccLifeCell(rows[0], "id"))
					m, err := cocoon.Load(cocoon.MetaPath(cdir))
					if err != nil {
						t.Fatalf("读 meta: %v", err)
					}
					last, haveExec = be.LastExec(cocoon.Instance{ID: m.BackendInstance, Backend: cocoonBackendFake})
					if !haveExec {
						t.Fatal("假后端没记下这次 Exec（判据无从落地）")
					}
					// ① base 只认宿主真源；② 模型按本格的上游形态落地（逐字相同）。
					if got := last.Opts.Env["ZERG_AI_BASE"]; got != wantBase {
						t.Fatalf("ZERG_AI_BASE = %q，want %q", got, wantBase)
					}
					if got := last.Opts.Env["ZERG_AI_MODEL"]; got != c.wantModel {
						t.Fatalf("ZERG_AI_MODEL = %q，want %q（上游形态：%s）", got, c.wantModel, c.name)
					}
				} else {
					// ★ 失败档的三条：meta 落 failed（✗ 留在 starting）· 后端一步没动（未 Provision/
					//   未起服务）· 占位符件已落但内容仍只有占位符（真令牌 0 命中）。
					ents, derr := os.ReadDir(root)
					if derr != nil || len(ents) != 1 {
						t.Fatalf("失败档该恰好留一座茧目录（占位符件在算形状之前就落了）：ents=%v err=%v",
							ents, derr)
					}
					cdir = filepath.Join(root, ents[0].Name())
					m, lerr := cocoon.Load(cocoon.MetaPath(cdir))
					if lerr != nil {
						t.Fatalf("读 meta: %v", lerr)
					}
					if m.Phase != cocoon.PhaseFailed {
						t.Fatalf("AI 形状算不出来时 meta.phase = %q，want %q", m.Phase, cocoon.PhaseFailed)
					}
					for _, call := range be.Calls()[before:] {
						if strings.HasPrefix(call, "provision") || strings.HasPrefix(call, "exec ") {
							t.Fatalf("AI 形状算不出来却动了后端：%s", call)
						}
					}
				}

				// 占位符件：内容恒为 `zerg-broker\n`（失败档也一样 —— 它先落、后算形状）。
				tokFile := filepath.Join(cdir, cocoon.AITokenHostFileName)
				if raw, rerr := os.ReadFile(tokFile); rerr != nil {
					t.Fatalf("读令牌件: %v", rerr)
				} else if string(raw) != "zerg-broker\n" {
					t.Fatalf("令牌件内容 = %q，want %q", string(raw), "zerg-broker\n")
				}
				// 真令牌：整座茧目录与 open 的输出里 0 命中（每一格都带着 sentinel 跑）。
				if leaks := ccLifeGrepTree(t, cdir, sentinel); len(leaks) > 0 {
					t.Fatalf("真令牌出现在茧目录里：%v", leaks)
				}
				if strings.Contains(out, sentinel) || strings.Contains(errs, sentinel) {
					t.Fatalf("真令牌出现在 open 的输出里：stdout=%q stderr=%q", out, errs)
				}

				// inspect：与 open 同一份形状；且**不探上游**（桩的命中次数不许因它增加）。
				wantInspect := c.wantInspectModel
				if wantInspect == "" {
					wantInspect = c.wantModel
				}
				id := filepath.Base(cdir)
				rc2, out2, errs2 := ccLifeRun(t, cmdCocoonInspect, []string{"cocoon", "inspect"}, []string{id},
					[]string{"ai_base", "ai_model", "ai_env"}, nil)
				if rc2 != exitOK {
					t.Fatalf("inspect rc=%d（stderr=%s）", rc2, errs2)
				}
				irows := ccLifeRows(t, out2)
				if len(irows) != 1 {
					t.Fatalf("inspect 该回一行：%s", out2)
				}
				if got := ccLifeCell(irows[0], "ai_base"); got != wantBase {
					t.Fatalf("inspect ai_base = %q，want %q（与 open 同一份形状）", got, wantBase)
				}
				if got := ccLifeCell(irows[0], "ai_model"); got != wantInspect {
					t.Fatalf("inspect ai_model = %q，want %q（观察面跳过探测 ⇒ 未配置时恒内置）",
						got, wantInspect)
				}
				if env := ccLifeCell(irows[0], "ai_env"); !strings.Contains(env, "ZERG_AI_TOKEN_FILE=") {
					t.Fatalf("inspect ai_env 少了令牌件那一项：%q", env)
				}
				if stub != nil {
					if got := stub.HitCount(); got != c.wantHits {
						t.Fatalf("open＋inspect 共拨上游桩 %d 次，want %d（观察面不许拨上游）",
							got, c.wantHits)
					}
				}
			})
		}
	})

	t.Run("没开 AI：一个 env 都不注入、不留令牌件", func(t *testing.T) {
		proj, root := ccLifeSetup(t)
		ccLifeAISandbox(t)
		rc, out, errs := ccLifeRun(t, cmdCocoonOpen, []string{"cocoon", "open"}, []string{proj},
			[]string{"id"}, nil)
		if rc != exitOK {
			t.Fatalf("open rc=%d（stderr=%s）", rc, errs)
		}
		id := ccLifeCell(ccLifeRows(t, out)[0], "id")
		cdir := filepath.Join(root, id)

		if _, serr := os.Stat(filepath.Join(cdir, cocoon.AITokenHostFileName)); !os.IsNotExist(serr) {
			t.Fatalf("没开 [茧.ai] 却落了令牌件（err=%v）", serr)
		}
		be := fakeBackend(t)
		m, err := cocoon.Load(cocoon.MetaPath(cdir))
		if err != nil {
			t.Fatalf("读 meta: %v", err)
		}
		last, ok := be.LastExec(cocoon.Instance{ID: m.BackendInstance, Backend: cocoonBackendFake})
		if !ok {
			t.Fatal("假后端没记下这次 Exec")
		}
		for _, k := range []string{"ZERG_AI_BASE", "ZERG_AI_MODEL", "ZERG_AI_TOKEN_FILE"} {
			if v, has := last.Opts.Env[k]; has {
				t.Fatalf("没开 AI 却注入了 %s=%q（安全侧被破）", k, v)
			}
		}
	})

	t.Run("换了根：令牌件改走 ro 绑定 + 茧内固定落点", func(t *testing.T) {
		proj, root := ccLifeSetup(t)
		ccLifeAISandbox(t)
		// ★ 上游桩：本格只看状态根里的形状，注入面照样由桩给（否则它会去拨宿主机 8092）。
		stub := ccAIStubStart(t, http.StatusOK,
			`{"object":"list","data":[{"id":"`+cocoon.DefaultCocoonAIModel+`"}]}`)
		t.Setenv(cocoon.EnvBrokerAddr, strings.TrimPrefix(stub.URL, "http://"))
		// rootfs 指一个真存在的目录（假后端不对它做任何事，只用来看命令面算出来的形状）。
		img := filepath.Join(filepath.Dir(proj), "image-root")
		if err := os.MkdirAll(img, 0o755); err != nil {
			t.Fatalf("建镜像根: %v", err)
		}
		spec := ccLifeSpec
		spec = withAI(spec, "[茧.ai]\nenabled = true")
		spec = strings.Replace(spec, "image  = \"python:3.12-slim\"",
			"image  = \"python:3.12-slim\"\nrootfs = \""+img+"\"", 1)
		if err := os.WriteFile(filepath.Join(proj, cocoon.SpecFileName), []byte(spec), 0o644); err != nil {
			t.Fatalf("写契约: %v", err)
		}
		rc, out, errs := ccLifeRun(t, cmdCocoonOpen, []string{"cocoon", "open"}, []string{proj},
			[]string{"id"}, nil)
		if rc != exitOK {
			t.Fatalf("open rc=%d（stderr=%s）", rc, errs)
		}
		id := ccLifeCell(ccLifeRows(t, out)[0], "id")
		cdir := filepath.Join(root, id)

		be := fakeBackend(t)
		m, err := cocoon.Load(cocoon.MetaPath(cdir))
		if err != nil {
			t.Fatalf("读 meta: %v", err)
		}
		inst := cocoon.Instance{ID: m.BackendInstance, Backend: cocoonBackendFake}
		last, ok := be.LastExec(inst)
		if !ok {
			t.Fatal("假后端没记下这次 Exec")
		}
		if got := last.Opts.Env["ZERG_AI_TOKEN_FILE"]; got != cocoon.AITokenInJailPath {
			t.Fatalf("换根后茧内路径 = %q，want %q", got, cocoon.AITokenInJailPath)
		}
		// ★ P2 起换根档是**两条** ro 绑定：令牌占位符件 ＋ AI unix socket（断网档的首选传输）。
		// 判据从"恰好一条"改为"恰好这两条、且各就各位"——是**写严了**，不是放松：
		// 多一条没人认领的挂载、少一条 socket 挂载、或任一条不是 ro，本格都会红。
		mounts := be.Mounts(inst)
		if len(mounts) != 2 {
			t.Fatalf("换根后应当恰好两条挂载（令牌件 ＋ AI socket），得到 %+v", mounts)
		}
		tokenWant := filepath.Join(cdir, cocoon.AITokenHostFileName)
		sockWant, serr := cocoon.AISocketPath(statepath.Dir())
		if serr != nil {
			t.Fatalf("AI socket 路径算不出来（判据无从比对）：%v", serr)
		}
		byInner := map[string]cocoon.FakeMount{}
		for _, m := range mounts {
			byInner[m.Inner] = m
		}
		tok, ok := byInner[cocoon.AITokenInJailPath]
		if !ok || !tok.RO || tok.Host != tokenWant {
			t.Fatalf("令牌件挂载不符（要 ro 绑定 %q）：%+v", tokenWant, tok)
		}
		sock, ok := byInner[cocoon.AISocketInJailPath]
		if !ok || !sock.RO || sock.Host != sockWant {
			t.Fatalf("AI socket 挂载不符（要 ro 绑定 %q）：%+v", sockWant, sock)
		}
		if got := last.Opts.Env[cocoon.EnvAISocket]; got != cocoon.AISocketInJailPath {
			t.Fatalf("换根后茧内 socket=%q，want %q", got, cocoon.AISocketInJailPath)
		}
	})
}

// ccLifeAISandbox — 把 AI 注入面这一族用例与宿主机的 env 彻底解耦。
//
// ★ 为什么非钉不可（血的教训，见 `TestCocoonOpenInjectsAIPlaceholder` 的文件头）：
//
//	`open` 的 AI 上游缺省指宿主 `127.0.0.1:8092`，模型未配置时 `cocoon.ResolveAI` 会
//	**现读** `<上游>/v1/models`；而 `ZERG_AI_MODEL` 一旦在宿主上 export，它就在探针之前
//	直接返回那个名字。⇒ 绿/红取决于那台机上开没开服务，判据测的是宿主机而不是被测代码。
//
// 逐条：清掉 ① broker 的真上游（9400）② 茧内 base 的 env 级 ③ **模型 id（最关键）**
// ④⑤ broker 地址的两个名字（新名优先、旧名兼容）—— 缺一个就等于给宿主机留一条级联真源。
func ccLifeAISandbox(t *testing.T) {
	t.Helper()
	t.Setenv(cocoon.EnvAIUpstream, "")
	t.Setenv(cocoonAIBaseEnv, "")
	t.Setenv(cocoon.EnvAIModel, "")
	t.Setenv(cocoon.EnvBrokerAddr, "")
	t.Setenv(cocoon.EnvBrokerHTTPAddr, "")
}

// ccLifeGrepTree — 在一棵目录里逐件找 needle（二进制件也找）；返回命中件的相对路径。
//
// ★ 判「真值不进茧」必须**扫全树**（meta / 日志 / 令牌件 / 子目录），不许只看一个件：
// 泄漏面从来不是"你想到的那一处"。
func ccLifeGrepTree(t *testing.T, dir, needle string) []string {
	t.Helper()
	var hits []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			return nil // 读不了的件不算命中（也不该因此让判据假绿：路径集合由上一层的 walk 决定）
		}
		if strings.Contains(string(b), needle) {
			rel, _ := filepath.Rel(dir, p)
			hits = append(hits, rel)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("扫树 %s: %v", dir, err)
	}
	return hits
}

// ── ⑥b AI base 的三级真源（T4b：base 的 env 名与「真上游」分开）──────────────────
//
// 三条判据（第三条是负控，也是这次改名真正的理由）：
//
//	① 缺省 = `http://` ＋ `cocoon.DefaultBrokerHTTPAddr`：茧内 base 与 broker 的 HTTP 面
//	   同一个真源（T4 的 ECONNREFUSED 就来自这两处各写一份 8082）；
//	② `ZERG_AI_BASE` 能改它，契约 `[茧.ai].base` 盖过它；
//	③ ★ `ZERG_AI_UPSTREAM`（broker 的**真上游**）**不许**改到茧内 base —— 改到了就等于
//	   让茧绕过 broker 直连模型，占位符那一跳白做。
//
// ★ 这一格是纯函数（cocoonAIUpstream），不建茧、不写盘：判据在「三个真源谁盖谁」上。
func TestCocoonAIUpstreamThreeTier(t *testing.T) {
	t.Setenv(cocoonAIBaseEnv, "")
	t.Setenv("ZERG_AI_UPSTREAM", "http://127.0.0.1:9400")
	// ★ 两个 addr 旋钮都要显式清：新名（`ZERG_BROKER_ADDR`）优先，宿主机上留着一个就会盖住缺省那一格。
	t.Setenv(cocoon.EnvBrokerAddr, "")
	t.Setenv(cocoon.EnvBrokerHTTPAddr, "")

	// ① 缺省与 broker 缺省监听地址逐字对齐（同一个真源 `cocoon.BrokerAIBase`）。
	def, derr := cocoonAIUpstream(cocoon.AISpec{})
	if derr != nil {
		t.Fatalf("缺省 base 算不出来：%v", derr)
	}
	if want := "http://" + cocoon.DefaultBrokerHTTPAddr; def != want {
		t.Fatalf("缺省 base = %q，want %q（要与 broker 的 HTTP 面同一真源）", def, want)
	}
	// ③ 负控：只有真上游 env 时，茧内 base 不许被它带走。
	if strings.Contains(def, ":9400") {
		t.Fatalf("ZERG_AI_UPSTREAM 把茧内 base 带到了 %q —— 茧会绕过 broker 直连模型", def)
	}

	// ①b ★ 「一个旋钮同时改两处」：新名一设，缺省 base 的 host:port 必须跟着动。
	t.Setenv(cocoon.EnvBrokerAddr, "127.0.0.1:18092")
	knob, kerr := cocoonAIUpstream(cocoon.AISpec{})
	if kerr != nil {
		t.Fatalf("旋钮档 base 算不出来：%v", kerr)
	}
	if knob != "http://127.0.0.1:18092" {
		t.Fatalf("ZERG_BROKER_ADDR=127.0.0.1:18092 时缺省 base = %q，want http://127.0.0.1:18092（旋钮没同时改两处）", knob)
	}
	// 旧名当兼容输入，同样要改到这一处（✗ 只改监听不改 base）。
	t.Setenv(cocoon.EnvBrokerAddr, "")
	t.Setenv(cocoon.EnvBrokerHTTPAddr, "127.0.0.1:18093")
	legacy, lerr := cocoonAIUpstream(cocoon.AISpec{})
	if lerr != nil {
		t.Fatalf("旧名档 base 算不出来：%v", lerr)
	}
	if legacy != "http://127.0.0.1:18093" {
		t.Fatalf("旧名 ZERG_BROKER_HTTP_ADDR 下缺省 base = %q，want http://127.0.0.1:18093", legacy)
	}
	// ①c 负控：旋钮非法（不是回环）⇒ **拒**，✗ 不静默退回缺省（退回等于让茧指着虚空）。
	t.Setenv(cocoon.EnvBrokerHTTPAddr, "0.0.0.0:18093")
	if got, gerr := cocoonAIUpstream(cocoon.AISpec{}); gerr == nil {
		t.Fatalf("旋钮写 0.0.0.0 时该拒，却算出了 %q", got)
	}
	// 但契约显式给了 base ⇒ 与旋钮无关，照给（旋钮只管「缺省」那一级）。
	if got, gerr := cocoonAIUpstream(cocoon.AISpec{Base: "http://127.0.0.1:19000"}); gerr != nil || got != "http://127.0.0.1:19000" {
		t.Fatalf("契约 base 在旋钮非法时仍该照给，实得 %q (%v)", got, gerr)
	}
	t.Setenv(cocoon.EnvBrokerHTTPAddr, "")

	// ② env 覆盖缺省；契约再盖过 env。
	t.Setenv(cocoonAIBaseEnv, "http://127.0.0.1:18082")
	if got, err := cocoonAIUpstream(cocoon.AISpec{}); err != nil || got != "http://127.0.0.1:18082" {
		t.Fatalf("ZERG_AI_BASE 覆盖 = %q (%v)，want http://127.0.0.1:18082", got, err)
	}
	if got, err := cocoonAIUpstream(cocoon.AISpec{Base: "http://127.0.0.1:19000"}); err != nil || got != "http://127.0.0.1:19000" {
		t.Fatalf("契约 base 该盖过 env，实得 %q (%v)", got, err)
	}

	// 名字本身也钉一下：茧内看到的就是 ZERG_AI_BASE（与 inject.go 的 EnvAIBase 同一格）。
	if cocoonAIBaseEnv != cocoon.EnvAIBase {
		t.Fatalf("cocoonAIBaseEnv = %q，want %q（与茧内 env 名同一个字）", cocoonAIBaseEnv, cocoon.EnvAIBase)
	}
}

// ── 网络档（T5）：缺省断网 · net=host 要在 stderr 上说出来 · 端口面互斥 ──────

// ccLifeSpecNoNet — 从 ccLifeSpec 里摘掉 `net` 与整段 `[[端口]]`（= 缺省断网档的契约）。
func ccLifeSpecNoNet(t *testing.T) string {
	t.Helper()
	s := strings.Replace(ccLifeSpec, "net    = \"host\"   # 有 [[端口]] ⇒ 必须显式要 host（T5：缺省 none = 断网档）\n", "", 1)
	i := strings.Index(s, "[[端口]]")
	j := strings.Index(s, "[资源]")
	if i < 0 || j < 0 || j < i {
		t.Fatalf("夹具形状变了（找不到 [[端口]] / [资源]）：\n%s", ccLifeSpec)
	}
	return s[:i] + s[j:]
}

func TestCocoonOpenNetDefaultsToNone(t *testing.T) {
	proj, _ := ccLifeSetup(t)
	spec := ccLifeSpecNoNet(t)
	if strings.Contains(spec, "net") && strings.Contains(spec, "host") {
		t.Fatalf("夹具没摘干净（还留着 net=host）：\n%s", spec)
	}
	if err := os.WriteFile(filepath.Join(proj, cocoon.SpecFileName), []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}

	rc, out, errs := ccLifeRun(t, cmdCocoonOpen, []string{"cocoon", "open"}, []string{proj}, nil, nil)
	if rc != exitOK {
		t.Fatalf("缺省档 open rc=%d · stderr=%s", rc, errs)
	}
	// 人面必须**明说**这条茧是断网的（不让「没写就是断网」只活在文档里）。
	if !strings.Contains(out, "网络       : none") {
		t.Fatalf("open 的 human 面没印出网络档 none：\n%s", out)
	}
	// 缺省档不许有开网警告（警告只能因「显式要 host」而出现）。
	if strings.Contains(errs, "net=host") {
		t.Fatalf("缺省档不该有开网警告：%s", errs)
	}
}

func TestCocoonOpenNetHostWarns(t *testing.T) {
	proj, _ := ccLifeSetup(t) // ccLifeSpec 显式写了 net = "host"

	rc, out, errs := ccLifeRun(t, cmdCocoonOpen, []string{"cocoon", "open"}, []string{proj}, nil, nil)
	if rc != exitOK {
		t.Fatalf("net=host open rc=%d · stderr=%s", rc, errs)
	}
	// ★ 判据：stderr 上**必须**有一行说清代价（茧可出网 ∧ 端口与宿主共用）。
	if !strings.Contains(errs, "警告：net=host ⇒ 茧可出网且端口与宿主共用") {
		t.Fatalf("net=host 没在 stderr 上留警告行：%q", errs)
	}
	// ★ #99：同一行还必须回答「为何默认不用 host」（不然只有一个"警告"，没有那个"为什么"）。
	if !strings.Contains(errs, "为何默认不用 host") {
		t.Fatalf("net=host 的警告没回答「为何默认不用 host」：%q", errs)
	}
	if !strings.Contains(out, "网络       : host") {
		t.Fatalf("open 的 human 面没印出网络档 host：\n%s", out)
	}
}

func TestCocoonOpenRejectsPortsWithoutHostNet(t *testing.T) {
	proj, root := ccLifeSetup(t)
	// 负控：把 net 那行摘掉，但**留着** [[端口]] ⇒ 解析期就该拒。
	spec := strings.Replace(ccLifeSpec, "net    = \"host\"   # 有 [[端口]] ⇒ 必须显式要 host（T5：缺省 none = 断网档）\n", "", 1)
	if !strings.Contains(spec, "[[端口]]") {
		t.Fatalf("夹具没留住 [[端口]]：\n%s", spec)
	}
	if err := os.WriteFile(filepath.Join(proj, cocoon.SpecFileName), []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}

	rc, _, errs := ccLifeRun(t, cmdCocoonOpen, []string{"cocoon", "open"}, []string{proj}, nil, nil)
	if rc == exitOK {
		t.Fatal("[[端口]] + 缺省 net=none 应当拒执，却 rc=0")
	}
	if rc != exitUsage {
		t.Fatalf("契约错应退 %d（usage），得到 %d · stderr=%s", exitUsage, rc, errs)
	}
	if !strings.Contains(errs, "net=host") {
		t.Fatalf("拒执文案必须点名 net=host：%q", errs)
	}
	// ★ 拒在写盘之前：状态根下不许有半个茧（「解析期就拒」不是「拒得早一点」的意思）。
	if ents, err := os.ReadDir(root); err == nil && len(ents) != 0 {
		t.Fatalf("解析期拒执却留下了 %d 项状态：%v", len(ents), ents)
	}
}
