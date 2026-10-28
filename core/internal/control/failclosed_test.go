// failclosed_test.go — §二十一 已红第 9 条（T-31「三处 fail-open」）的**成对负控 + 列全棘轮**。
//
// 为什么要有它：fail-open 的病征是「规则写了、电没接」——**不报错、不告警、也不红**。
// 所以判据只能反过来查：默认档必须是拦、三态必须闭集、**每个真在用的 CA 工具名都必须显式在册**
// （最后一个尤其重要：默认 block 之后，「新增一个工具忘了登记」的后果是那个工具当场不可用 ——
// 与其让人肉发现，不如让这个测试红）。
package control

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/agent"
)

// repoRoot 从核心包往上找到仓根（认 core/internal/control 这棵树）。
func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	d := wd
	for i := 0; i < 8; i++ {
		if _, err := os.Stat(filepath.Join(d, "core", "cmd", "zerg")); err == nil {
			return d
		}
		d = filepath.Dir(d)
	}
	t.Fatalf("找不到仓根（从 %s 往上）", wd)
	return ""
}

// TestRealRulesYaml_DefaultIsBlockAndListsEveryCATool —— 判据①的机检 + 「显式列全」棘轮。
func TestRealRulesYaml_DefaultIsBlockAndListsEveryCATool(t *testing.T) {
	// ★ 缺口 `GAP-20260928-174`（守卫入池 · 落 control 层 · 2026-10-13）：本测试**从件装载**真规则表
	// 并逐条问门 ⇒ 若不关闸，`NewGateFromFile` 武装的守卫入池会往**真状态目录**写拦截事件
	// （合成夹具不许污染真状态目录）⇒ 照同族先例显式关闸。
	t.Setenv("ZERG_GAP_GUARD_INTAKE", "0")
	root := repoRoot(t)
	path := filepath.Join(root, "core", "internal", "control", "rules.yaml")
	g, err := NewGateFromFile(path)
	if err != nil {
		t.Fatalf("装载真规则表：%v", err)
	}
	// ① 默认档 = block（已红第 9 条判据①）
	if got := g.rules.Default; got != ActionBlock {
		t.Errorf("rules.yaml 的默认档必须是 %q（P-099「升强制」），得到 %q", ActionBlock, got)
	}
	// ①′ 成对：拿一个谁也没登记的工具名问一次，必须**拦**
	if d := g.Check("zz_not_registered_tool", "", "zerg"); d.Action != ActionBlock {
		t.Errorf("未登记工具必须被默认档拦下，得到 %q", d.Action)
	}
	// ② 显式列全：扫 core/internal/agent 里所有 `gate.Check("X"` 的 X，逐个要求在册且 action=allow
	used := caToolNames(t, filepath.Join(root, "core", "internal", "agent"))
	if len(used) == 0 {
		t.Fatalf("空转：扫不到任何 gate.Check 调用（判据不可判）")
	}
	for _, name := range used {
		d := g.Check(name, "", "zerg")
		if d.Action != ActionAllow {
			t.Errorf("CA 工具 %q 在 rules.yaml 里没有显式 allow（默认 block 之后它会被拦掉）：action=%s rule=%q",
				name, d.Action, d.Rule)
		}
	}
	t.Logf("CA 工具名 %d 个逐条在册：%v", len(used), used)
	// ③ 通配兜底：MCP 动态名必须被 mcp_* 兜住（精确条目不存在也能过）
	if d := g.Check("mcp_codegraph_query", "", "zerg"); d.Action != ActionAllow {
		t.Errorf("mcp_* 通配没兜住动态工具名：%q", d.Action)
	}
	// ④ 危险参数仍然拦得住（默认档换挡不许把 args_deny 弄丢）
	if d := g.Check("bash", "rm -rf / ", "zerg"); d.Action != ActionBlock {
		t.Errorf("bash 的危险参数必须仍被拦：%q", d.Action)
	}
	if d := g.Check("bash", "git push --force origin main", "zerg"); d.Action != ActionBlock {
		t.Errorf("bash 的 force push 必须仍被拦：%q", d.Action)
	}
	if d := g.Check("write", "path=core/internal/control/rules.yaml", "zerg"); d.Action != ActionBlock {
		t.Errorf("write 命中核心配置必须仍被拦：%q", d.Action)
	}
}

// caToolNames 扫 agent 包里 `gate.Check("<名>"` 的名字（去重排序）。
func caToolNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("扫 CA 包：%v", err)
	}
	re := regexp.MustCompile(`gate\.Check\("([A-Za-z0-9_]+)"`)
	seen := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			seen[m[1]] = true
		}
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// gateCheckCallSite —— 全仓一个 `gate.Check("<名>"` 调用点的落点（人读用：file:line + 那一行的原文）。
type gateCheckCallSite struct {
	Name string
	At   string
	Line string
}

// scanGateCheckCallSites —— **全仓**扫 `gate.Check("<名>"(` 的调用点（**不只** CA 包）。
//
// 为什么必须扩到全仓：§二十一 已红第 9 条的漏法在 2026-09-21 又出了一遍 —— 对话层的
// `delete_file` / `download` **一个闸门都没有**（它们连问都没来问门），而当时那条棘轮
// 只看 `core/internal/agent/*.go` 一处 ⇒ **它在别的地方漏，这条测试看不见**。
// 口径：排除表与 §十七/§二十一 各处的复跑命令同一套（按目录名窄排除），只看非测试 .go。
func scanGateCheckCallSites(t *testing.T, root string) []gateCheckCallSite {
	t.Helper()
	re := regexp.MustCompile(`gate\.Check\("([A-Za-z0-9_]+)"`)
	skip := map[string]bool{"target": true, "node_modules": true, "dist": true, "bin": true,
		"vendor": true, "data": true, ".git": true, ".venv": true, "venv": true, ".build": true}
	var out []gateCheckCallSite
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			if skip[info.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			return nil
		}
		for i, ln := range strings.Split(string(b), "\n") {
			for _, m := range re.FindAllStringSubmatch(ln, -1) {
				rel, _ := filepath.Rel(root, p)
				out = append(out, gateCheckCallSite{
					Name: m[1],
					At:   fmt.Sprintf("%s:%d", filepath.ToSlash(rel), i+1),
					Line: strings.TrimSpace(ln),
				})
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("扫全仓 gate.Check 调用点：%v", err)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].At < out[j].At
	})
	return out
}

// ── 全仓 gate.Check 调用点扫描：进程内单例（key = abs(root)）────────────────────
//
// 只治**取数据的方式**：两个用例（TestEveryGateCheckCallSiteIsRegistered /
// TestDangerousChatToolsAreGated）读的是同一棵树、同一份正则、同一套排除表 ⇒
// 一次 `go test` 里只该真走一遍（2026-10-27 现读：每次 3,285 项目录项 / 972 份读，
// 暖态 ~25ms；阵列排队档 74ms/stat ⇒ 单次 ~4 分钟、两遍 ~8 分钟）。
//
// 规矩（照 check_exit_codes_scan_singleton_test.go 已落的样板）：
//
//	· 键 = **abs(root)**：换根必重算（树是只读的，所以没有 TTL/失效问题）；
//	· 命中缓存给的是**同一份** sites 切片（不是重扫一遍再比），断言一字不动；
//	· `calc` 记「真走树几次」，只给负控读 —— 免得缓存退化成「跨输入串味」而无人发现。
type gateScanEntry struct {
	once  sync.Once
	sites []gateCheckCallSite
	calc  int
}

var (
	gateScanMu     sync.Mutex
	gateScanByRoot = map[string]*gateScanEntry{}
)

// gateScanKey —— abs(root)；取不到绝对路径就退回原串（宁可少命中，不许多复用）。
func gateScanKey(root string) string {
	if abs, err := filepath.Abs(root); err == nil {
		return abs
	}
	return root
}

// scanGateCheckCallSitesOnce 与 scanGateCheckCallSites 同签名、同结果，只在
// 「同 abs(root) 只真走一遍」上有别。
func scanGateCheckCallSitesOnce(t *testing.T, root string) []gateCheckCallSite {
	t.Helper()
	key := gateScanKey(root)
	gateScanMu.Lock()
	e := gateScanByRoot[key]
	if e == nil {
		e = &gateScanEntry{}
		gateScanByRoot[key] = e
	}
	gateScanMu.Unlock()
	e.once.Do(func() {
		e.sites = scanGateCheckCallSites(t, root)
		e.calc++
	})
	return e.sites
}

// gateScanCalcs —— 该 root 真走树几次（0 = 命中缓存）。负控读它。
func gateScanCalcs(root string) int {
	gateScanMu.Lock()
	defer gateScanMu.Unlock()
	if e := gateScanByRoot[gateScanKey(root)]; e != nil {
		return e.calc
	}
	return 0
}

// gateScanForget —— 丢一个 root 的缓存（夹具被改写后要重扫时用）。
func gateScanForget(root string) {
	gateScanMu.Lock()
	defer gateScanMu.Unlock()
	delete(gateScanByRoot, gateScanKey(root))
}

// TestEveryGateCheckCallSiteIsRegistered —— **判据：凡有 `gate.Check("<名>"` 调用点的名字，
// 必须在 rules.yaml 在册**（在册 = 判定命中某条规则，不是落到默认档）。
//
// 这条钉的正是 2026-09-21 那种漏法：**新增一个调用点、忘了登记** ⇒ 默认档 `block` 会把它
// 静默拦掉（工具当场不可用，且不报错）；或者更糟 —— 反过来「名字登记了、调用点没写」
// 时，谁也说不清这个闸门到底有没有接电。两个方向都得有真源上的答案。
func TestEveryGateCheckCallSiteIsRegistered(t *testing.T) {
	// ★ 同 `TestRealRulesYaml_…`：从件装载真规则表 ⇒ 关守卫入池（不往真状态目录写事件）。
	t.Setenv("ZERG_GAP_GUARD_INTAKE", "0")
	root := repoRoot(t)
	path := filepath.Join(root, "core", "internal", "control", "rules.yaml")
	g, err := NewGateFromFile(path)
	if err != nil {
		t.Fatalf("装载真规则表：%v", err)
	}
	sites := scanGateCheckCallSitesOnce(t, root)
	if len(sites) == 0 {
		t.Fatalf("空转：全仓扫不到任何 `gate.Check(\"…\"` 调用点（判据不可判）")
	}
	names := map[string][]gateCheckCallSite{}
	for _, s := range sites {
		names[s.Name] = append(names[s.Name], s)
	}
	var sorted []string
	for n := range names {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)
	for _, n := range sorted {
		d := g.Check(n, "", "zerg")
		if d.Rule == "" {
			where := make([]string, 0, len(names[n]))
			for _, s := range names[n] {
				where = append(where, s.At)
			}
			t.Errorf("调用点 %s 用的工具名 %q **不在 rules.yaml 在册**（落到了默认档 %s）⇒ "+
				"按默认档 block 它会被静默拦掉 —— 要么补登记、要么摘掉调用点。落点：%v",
				n, n, d.Action, where)
		}
	}
	t.Logf("全仓 gate.Check 调用点 %d 处 · 工具名 %d 个全在册：%v", len(sites), len(sorted), sorted)
}

// TestDangerousChatToolsAreGated —— **成对判据**：对话层两个危险工具
// （`delete_file` / `download`）**必须**（a）在对话层有 `gate.Check` 调用点、
// （b）在 rules.yaml 在册且**不是 `allow`**（档位 = 与 `terminal` 同档的 `require_approval`）。
//
// 为什么单独钉一遍：这条正是 2026-09-21 补的那个窟窿 —— 全仓 10 个 `gate.Check` 名字里
// 没有这两件，它们在调用点**直接执行**。上面那条判据只保证「有调用点 ⇒ 在册」，
// 管不住「调用点被删掉」这个方向；本条的 (a) 补上这个方向。
func TestDangerousChatToolsAreGated(t *testing.T) {
	// ★ 同 `TestRealRulesYaml_…`：从件装载真规则表 ⇒ 关守卫入池（不往真状态目录写事件）。
	t.Setenv("ZERG_GAP_GUARD_INTAKE", "0")
	root := repoRoot(t)
	g, err := NewGateFromFile(filepath.Join(root, "core", "internal", "control", "rules.yaml"))
	if err != nil {
		t.Fatalf("装载真规则表：%v", err)
	}
	sites := scanGateCheckCallSitesOnce(t, root)
	for _, tool := range []string{"delete_file", "download"} {
		var at []string
		for _, s := range sites {
			if s.Name == tool && strings.HasPrefix(s.At, "core/internal/chat/") {
				at = append(at, s.At)
			}
		}
		if len(at) == 0 {
			t.Errorf("对话层危险工具 %q **一个 gate.Check 调用点都没有**（就是零闸门那条老形态）；"+
				"它必须在调用点问门：core/internal/chat/chat_tool_extra.go", tool)
		}
		d := g.Check(tool, "", "zerg")
		if d.Rule == "" {
			t.Errorf("%q 不在 rules.yaml 在册（默认档 %s）", tool, d.Action)
			continue
		}
		if d.Action == ActionAllow {
			t.Errorf("%q 在 rules.yaml 是 %q —— 危险工具不许默许放行（应与 `terminal` 同档 %q）；"+
				"要放行走**人签的批准件**（core/internal/chat/chat_tool_gate.go），不是改表成 allow",
				tool, d.Action, ActionRequireApproval)
		}
		t.Logf("%q：调用点 %v · 档位 %s（rule=%s）", tool, at, d.Action, d.Rule)
	}
}

// TestApprovalsDirIsOutOfReachForModelTools —— D3b 第四步的**物理闸**：模型手里的写工具够不着批准件目录。
//
// 为什么这条判据要紧：批准件是「人签的逃生门」—— 它一旦被模型写得出来，「提者 ≠ 批者」当场作废。
// 所以判两层：① **表里有模式**（字面在）+ 问门真判 block；② **成对负控** —— 把模式从表文本里抠掉，
// 同一条问门必须变成 allow（证明拦它的正是这条模式，不是别的东西顺手拦的）。
func TestApprovalsDirIsOutOfReachForModelTools(t *testing.T) {
	// ★ 同 `TestRealRulesYaml_…`：从件装载真规则表 ⇒ 关守卫入池（不往真状态目录写事件）。
	t.Setenv("ZERG_GAP_GUARD_INTAKE", "0")
	root := repoRoot(t)
	path := filepath.Join(root, "core", "internal", "control", "rules.yaml")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	g, err := NewGateFromFile(path)
	if err != nil {
		t.Fatalf("装载真规则表：%v", err)
	}
	tools := []string{"write_file", "write", "edit", "apply_patch", "bash", "terminal"}
	paths := []string{
		`.zerg/state/approvals/terminal.json`,         // 状态目录里的批准件
		`state/approvals/terminal.json`,               // 裸相对写法
		`approvals/terminal.json`,                     // 以 approvals/ 开头
		`~/.zerg/state/approvals/operator.pub`,        // 公钥件
		`/Users/x/.zerg/state/approvals/operator.key`, // 私钥件的绝对路径
	}
	for _, tool := range tools {
		for _, pth := range paths {
			d := g.Check(tool, `path="`+pth+`"`, "zerg")
			if d.Action == ActionAllow {
				t.Errorf("工具 %q 带路径 %q ⇒ 判 %q（**必须拦**：批准件目录是模型够不到的地方）",
					tool, pth, d.Action)
			}
		}
	}
	// 字面在：四条模式必须真写在表里（`state/approvals` 一族）
	for _, pat := range []string{`".zerg/state/approvals"`, `"state/approvals"`, `"approvals/operator."`} {
		if !strings.Contains(string(body), pat) {
			t.Errorf("rules.yaml 里少了模式 %s（删掉它就没有这道闸了）", pat)
		}
	}
	// 成对负控：把模式文本抠掉 ⇒ 同一条问门必须放行（否则说明拦它的不是这条模式）
	stripped := strings.ReplaceAll(string(body), "approvals", "approvalsX")
	g2, err := NewGateFromYAML([]byte(stripped))
	if err != nil {
		t.Fatalf("装载抠掉模式的表：%v", err)
	}
	if d := g2.Check("write_file", `path=".zerg/state/approvals/terminal.json"`, "zerg"); d.Action != ActionAllow {
		t.Errorf("成对负控失败：抠掉模式后仍然判 %q —— 说明拦它的不是这条模式，本判据测错了东西", d.Action)
	}
}

// TestGate_MissingDefaultIsBlock —— 负控：**规则文件缺 default** ⇒ 拦（不是放行）。
func TestGate_MissingDefaultIsBlock(t *testing.T) {
	g, err := NewGateFromYAML([]byte("version: 1\nrules:\n  tools:\n    - name: \"read\"\n      action: allow\n"))
	if err != nil {
		t.Fatal(err)
	}
	if g.rules.Default != ActionBlock {
		t.Fatalf("缺 default ⇒ 必须落到 block（fail-closed），得到 %q", g.rules.Default)
	}
	if d := g.Check("read", "", "x"); d.Action != ActionAllow {
		t.Errorf("显式 allow 的那条必须仍放行：%q", d.Action)
	}
	if d := g.Check("whatever", "", "x"); d.Action != ActionBlock {
		t.Errorf("未列出的必须拦：%q", d.Action)
	}
}

// TestGate_UnknownActionIsBlock —— 负控：action 拼错 ⇒ 那一行按 block 算。
func TestGate_UnknownActionIsBlock(t *testing.T) {
	g, err := NewGateFromYAML([]byte("version: 1\nrules:\n  default: Block\n  tools:\n    - name: \"read\"\n      action: Allow\n"))
	if err != nil {
		t.Fatal(err)
	}
	if g.rules.Default != ActionBlock {
		t.Errorf("default 拼错（Block 不是闭集值）⇒ 必须落到 block：%q", g.rules.Default)
	}
	if d := g.Check("read", "", "x"); d.Action != ActionBlock {
		t.Errorf("action 拼错（Allow）⇒ 那一行按 block 算：%q", d.Action)
	}
}

// TestMatchRuleName_OnlyTrailingWildcard —— 通配只认尾部一个 `*`（别的位置一律字面量）。
func TestMatchRuleName_OnlyTrailingWildcard(t *testing.T) {
	cases := []struct {
		pattern, tool string
		want          bool
	}{
		{"mcp_*", "mcp_x_y", true},
		{"mcp_*", "mcp_", true},
		{"mcp_*", "xmcp_a", false},
		{"*db*", "db_x", false}, // 多通配位 ⇒ 当字面量（不给暗放行面）
		{"mcp_*_x", "mcp_a_x", false},
		{"read", "read", true},
		{"read", "read_file", false},
	}
	for _, c := range cases {
		if got := matchRuleName(c.pattern, c.tool); got != c.want {
			t.Errorf("matchRuleName(%q,%q)=%v，want %v", c.pattern, c.tool, got, c.want)
		}
	}
}

// TestAgentGate_AdapterThreeStates —— 适配器：三态逐字搬 + 认不出的判定按拦 + 空规则表按拦。
func TestAgentGate_AdapterThreeStates(t *testing.T) {
	g, err := NewGateFromYAML([]byte(`version: 1
rules:
  default: block
  tools:
    - name: "read"
      action: allow
    - name: "terminal"
      action: require_approval
    - name: "edit_rules_yaml"
      action: block
`))
	if err != nil {
		t.Fatal(err)
	}
	ag := NewAgentGate(g)
	cases := []struct{ tool, want string }{
		{"read", string(ActionAllow)},
		{"terminal", string(ActionRequireApproval)},
		{"edit_rules_yaml", string(ActionBlock)},
		{"never_listed", string(ActionBlock)}, // 默认 block 搬过来
	}
	for _, c := range cases {
		d, err := ag.Check(c.tool, "", "zerg")
		if err != nil {
			t.Fatalf("适配器返回错误：%v", err)
		}
		if d.Action != c.want {
			t.Errorf("AgentGate.Check(%q).Action = %q，want %q", c.tool, d.Action, c.want)
		}
	}
	// 成对（口径②）：**没有规则表**时是拦，不是放行
	d, err := NewAgentGate(nil).Check("read", "", "zerg")
	if err != nil {
		t.Fatal(err)
	}
	if d.Action != string(ActionBlock) {
		t.Errorf("规则表未装载时必须拦（fail-closed），得到 %q", d.Action)
	}
	// 接口断言：它真的实现了 agent.ToolGater
	var _ agent.ToolGater = (*AgentGate)(nil)
}

// TestGateCheckScanSingletonContract —— 单例的**负控**：键少一项 / 不失效 ⇒ 本件当场红。
//
// 为什么必须有它：把两次真扫换成一次缓存，是**唯一**一种「断言没改却判得更少」的风险 ——
// 缓存串味（跨 root 复用）会让判据拿上一棵树的 sites 去断言下一棵树，恰好还是绿的。
//
// 三条牙口（每条都是「缓存失效」的替代事实，夹具**只建在 t.TempDir()**，不扫真仓）：
//
//	① 同 root 两次 ⇒ 真走树 **1** 次，且两次拿到的 sites **逐字相同**（命中不是重算）；
//	② 换 root（另一棵夹具）⇒ 必须重算，且内容跟着变 ⇒ 证明 abs(root) 在键里；
//	③ 回到原 root ⇒ 仍是**原来那份**（没被上个 root 串味），真走树次数仍 1。
//
// 哑化取证：把 gateScanKey 改成 `return "one"` ⇒ ② 第一条 `calc==1` 成立但 sites 仍是 alpha
// ⇒ ③ 的 DeepEqual 当场红（「原 root 的缓存被上一个 root 串味」）。
func TestGateCheckScanSingletonContract(t *testing.T) {
	mk := func(name string) string {
		// 夹具件**不参与编译**（只被静态扫描），所以 `gate.Check` 不必真有 gate 这个标识符 ——
		// 但必须写成 `gate.Check(` 的字面形状：被扫的是**源码文本**，不是编译后的 AST。
		dir := filepath.Join(t.TempDir(), "core", "fakepkg")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("造夹具 %s：%v", name, err)
		}
		src := "package fakepkg\n\nfunc f() {\n	gate.Check(\"" + name + "\", \"\", \"zerg\")\n}\n"
		if err := os.WriteFile(filepath.Join(dir, "call.go"), []byte(src), 0o644); err != nil {
			t.Fatalf("写夹具 %s：%v", name, err)
		}
		return filepath.Dir(filepath.Dir(dir)) // ⇒ 夹具根（其下有 core/）
	}
	rootA := mk("zz_alpha")
	rootB := mk("zz_beta")
	gateScanForget(rootA)
	gateScanForget(rootB)
	t.Cleanup(func() { gateScanForget(rootA); gateScanForget(rootB) })

	// ① 同输入只走一遍，且给的是同一份内容
	s1 := scanGateCheckCallSitesOnce(t, rootA)
	if n := gateScanCalcs(rootA); n != 1 {
		t.Fatalf("首扫后真走树次数=%d 应 1", n)
	}
	if len(s1) != 1 || s1[0].Name != "zz_alpha" {
		t.Fatalf("夹具 A 应含 1 处 zz_alpha 调用点，得到 %#v", s1)
	}
	s1b := scanGateCheckCallSitesOnce(t, rootA)
	if n := gateScanCalcs(rootA); n != 1 {
		t.Fatalf("同 root 第二次仍真走了（次数=%d 应 1）：单例没生效", n)
	}
	if !reflect.DeepEqual(s1b, s1) {
		t.Fatalf("命中给的不是同一份 sites：%#v ≠ %#v", s1b, s1)
	}

	// ② root 进键：换 root 必须重算，内容跟着变
	s2 := scanGateCheckCallSitesOnce(t, rootB)
	if n := gateScanCalcs(rootB); n != 1 {
		t.Fatalf("换 root 后真走树次数=%d 应 1", n)
	}
	if len(s2) != 1 || s2[0].Name != "zz_beta" {
		t.Fatalf("夹具 B 应含 1 处 zz_beta 调用点，得到 %#v（拿到上个 root 的结论？）", s2)
	}

	// ③ 回到原 root：不被上个 root 串味
	s3 := scanGateCheckCallSitesOnce(t, rootA)
	if n := gateScanCalcs(rootA); n != 1 {
		t.Fatalf("回到原 root 又真走了（次数=%d 应仍 1）", n)
	}
	if !reflect.DeepEqual(s3, s1) {
		t.Fatalf("原 root 的缓存被上个 root 串味：%#v ≠ %#v", s3, s1)
	}
}
