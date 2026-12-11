// chat_tool_zergcmd_test.go — GAP-20261017-09 的验收判据（对话工具面只剩虫族命令）。
//
// 用户口径（Mr2109）：「虫族对话 基于虫族 CLI 干活，只能使用虫族命令」。
// 实测铁证：会话 chat_20261017_144221_647a5a —— 模型明知 `fs run` 拒 ls，仍转手用 bash 工具
// （原话「The fs run whitelist doesn't allow ls. … But I have bash tool directly.」）⇒ 必须从工具面撤掉。
//
// 本件五面（与任务书的五条验收一一对应）：
//
//	① 工具清单（chat 参数 ＋ Hermes <tools> 段 ＋ L0 集合）里没有 bash/read/write/edit/glob/grep/ls/tool_search/kb_search
//	② zerg 工具能真跑：`zerg version` ⇒ rc=0 且 stdout 含版本行
//	③ 带管道/串联/命令替换的串 ⇒ rc=2 拒执
//	④ 首词非 zerg ⇒ rc=2 拒执
//	⑤ 撤下工具兑旧名字直接调 ⇒ 执行面 fail-closed（同一句拒执文案）
package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/agent"
)

// TestChatToolSurfaceOnlyZerg — ① 工具清单只留虫族命令。
func TestChatToolSurfaceOnlyZerg(t *testing.T) {
	// 与真跑同构：core 启动时 main.go 会先 RegisterChatExtraTools()（zerg_overview 等 chat 工具由此进 AllTools）
	// ⇒ 这里先调一次，工具清单读数才与运行态一致（✗ 拿「少注册一次」的清单当验收读数）。
	RegisterChatExtraTools()
	forbidden := []string{"bash", "read", "write", "edit", "glob", "grep", "ls", "tool_search", "kb_search",
		"web_search", "web_fetch", "skill_load", "zerg_overview"}
	// ①-c 的 L0 断言只覆盖「本单之前已撤」的那批：二次收窄的四条仍留在注册表 L0 表里
	// （注册表＝L0ToolNames 真源，本单不动），靠 chatForbiddenTools 在渲染面与执行面撤下。
	notL0 := []string{"bash", "read", "write", "edit", "glob", "grep", "ls", "tool_search", "kb_search"}

	// ①-a chat 格式 tools 参数（非流式 / send-tool 路径）
	names := toolNameListOf(BuildToolsParam())
	if len(names) == 0 {
		t.Fatal("BuildToolsParam 工具名为空（抽取口径失效）")
	}
	if !hasName(names, ZergCmdToolName) {
		t.Errorf("tools 参数里没有 zerg 工具：%v", names)
	}
	for _, f := range forbidden {
		if hasName(names, f) {
			t.Errorf("tools 参数里仍有已撤下工具 %q：%v", f, names)
		}
	}

	// ①-b Hermes <tools> 段（真发给模型的那一段）
	prompt := BuildHermesToolPrompt(nil)
	// ★ 2026-11-04：示例格式已从 JSON-in-tag 改为 XML（本模型训练格式），
	// 断言跟着改成 XML 形态 —— 判据的意图不变：这一段里必须真给出 zerg 工具。
	if !strings.Contains(prompt, "<function="+ZergCmdToolName+">") &&
		!strings.Contains(prompt, `"name": "`+ZergCmdToolName+`"`) {
		t.Errorf("<tools> 段没有 zerg 工具（XML/JSON 两种示例形态都未见 %q）", ZergCmdToolName)
	}
	for _, f := range forbidden {
		if strings.Contains(prompt, `"name": "`+f+`"`) {
			t.Errorf("<tools> 段仍声明已撤下工具 %q", f)
		}
	}

	// ①-c L0 集合（BuildToolsParam 的过滤真源）
	for _, f := range notL0 {
		if L0ToolNames[f] {
			t.Errorf("L0ToolNames 仍含已撤下工具 %q", f)
		}
	}
	if !L0ToolNames[ZergCmdToolName] {
		t.Errorf("L0ToolNames 缺 zerg（主提示不会出它）")
	}

	// ①-d 撤下面分两档：七个 fs/shell 工具 ＋ 2026-10-17 二次收窄的四条（web_search / web_fetch /
	//      skill_load / zerg_overview）= **硬禁**（执行面 fail-closed）；
	//      tool_search / kb_search = 仅「主提示不出」（拦执行没有安全收益）。
	for _, f := range []string{"bash", "read", "write", "edit", "glob", "grep", "ls",
		"web_search", "web_fetch", "skill_load", "zerg_overview"} {
		if !ChatToolForbidden(f) {
			t.Errorf("ChatToolForbidden(%q)=false（执行面不会拦它）", f)
		}
	}
	for _, f := range forbidden {
		if !chatPromptHidden(f) {
			t.Errorf("chatPromptHidden(%q)=false（主提示还会出它）", f)
		}
	}

	t.Logf("工具清单（改后）%d 条：%v", len(names), names)
}

// TestChatZergToolRunsVersion — ② `zerg version` 真跑：rc=0 ＋ stdout 含版本行。
func TestChatZergToolRunsVersion(t *testing.T) {
	bin, err := zergBinaryPath()
	if err != nil {
		t.Skipf("跳过（本机没有 zerg 可执行件）：%v", err)
	}
	res := ExecuteChatTool(ZergCmdToolName, map[string]any{"command": "zerg version"}, ChatToolsWorkDir)
	if res.Error != "" {
		t.Fatalf("zerg version 执行失败（%s）：%s", bin, res.Error)
	}
	if !strings.HasPrefix(res.Content, "rc=0\n") {
		t.Errorf("期望输出以 rc=0 开头，得到：%.200s", res.Content)
	}
	if !strings.Contains(res.Content, "zerg 2.") && !strings.Contains(res.Content, "zerg ") {
		t.Errorf("stdout 里看不到版本行：%s", res.Content)
	}
	t.Logf("zerg version 读数：%.400q", res.Content)
}

// TestChatZergToolRefusesShellSyntax — ③ 管道/串联/命令替换/多行 ⇒ rc=2 拒执。
func TestChatZergToolRefusesShellSyntax(t *testing.T) {
	cases := []string{
		"zerg version | cat",
		"zerg version; rm -rf /tmp/x",
		"zerg version && zerg help",
		"zerg version > /tmp/out.txt",
		"zerg code show $(cat x)",
		"zerg version `whoami`",
		"zerg version\nzerg help",
	}
	for _, cmd := range cases {
		res := ExecuteChatTool(ZergCmdToolName, map[string]any{"command": cmd}, ChatToolsWorkDir)
		if res.Error == "" {
			t.Errorf("%q 应被拒执（rc=2），实得 content=%.120s", cmd, res.Content)
			continue
		}
		if !strings.Contains(res.Error, "rc=2") || !strings.Contains(res.Error, "对话只能用虫族命令") {
			t.Errorf("%q 的拒执文案不符：%q", cmd, res.Error)
		}
	}
	// 对照：同族但无元字符的写法必须放行（防「一刀切全拒」把工具废掉）
	for _, cmd := range []string{"zerg version", "zerg help", "zerg gap ls --state 仍缺"} {
		if why := zergCmdVerdict(cmd); why != "" {
			t.Errorf("%q 不该被硬闸拒：%s", cmd, why)
		}
	}
}

// TestChatZergToolRefusesNonZerg — ④ 首词非 zerg ⇒ rc=2 拒执。
func TestChatZergToolRefusesNonZerg(t *testing.T) {
	cases := []string{"curl -s http://127.0.0.1:8580/", "ls -la", "zerg.exe version", "./zerg version", "ZERG version"}
	for _, cmd := range cases {
		res := ExecuteChatTool(ZergCmdToolName, map[string]any{"command": cmd}, ChatToolsWorkDir)
		if res.Error == "" {
			t.Errorf("%q（首词非 zerg）应被拒执，实得 content=%.120s", cmd, res.Content)
			continue
		}
		if !strings.Contains(res.Error, "rc=2") || !strings.Contains(res.Error, "对话只能用虫族命令") {
			t.Errorf("%q 的拒执文案不符：%q", cmd, res.Error)
		}
	}
	// 空参数
	if res := ExecuteChatTool(ZergCmdToolName, map[string]any{}, ChatToolsWorkDir); res.Error == "" {
		t.Errorf("空 command 应被拒执")
	}
}

// TestChatForbiddenToolsRefusedOnExecution — ⑤ 撤下工具兑旧名字直接调 ⇒ 执行面 fail-closed。
func TestChatForbiddenToolsRefusedOnExecution(t *testing.T) {
	for _, name := range []string{"bash", "read", "write", "edit", "glob", "grep", "ls"} {
		res := ExecuteChatTool(name, map[string]any{"command": "ls -la", "path": "."}, ChatToolsWorkDir)
		if res.Error == "" {
			t.Errorf("撤下工具 %q 在对话执行面仍能跑（content=%.120s）", name, res.Content)
			continue
		}
		if !strings.Contains(res.Error, "对话只能用虫族命令") {
			t.Errorf("撤下工具 %q 的拒执文案不符：%q", name, res.Error)
		}
	}
}

// TestSplitZergArgv — 带引号的参数要能切对（否则 zerg 命令一带空格就断，模型只好绕回 bash）。
func TestSplitZergArgv(t *testing.T) {
	got, err := splitZergArgv(`zerg gap note abc --text "含 空格" 'q x'`)
	if err != nil {
		t.Fatalf("切分失败：%v", err)
	}
	want := []string{"zerg", "gap", "note", "abc", "--text", "含 空格", "q x"}
	if len(got) != len(want) {
		t.Fatalf("切分条数 %d ≠ %d：%v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("第 %d 段 %q ≠ %q", i, got[i], want[i])
		}
	}
	if _, err := splitZergArgv(`zerg gap note "未闭合`); err == nil {
		t.Errorf("引号未闭合应报错（✗ 猜一个切法硬跑）")
	}
}

// hasName — 工具名列表里有没有它
func hasName(names []string, want string) bool {
	for _, n := range names {
		if n == want {
			return true
		}
	}
	return false
}

// TestChatToolCallPathEndToEnd — 真链路面（不是一个函数一个函数地测）：
// 对话主路径 = agent.ExecContext.ExecuteTool(name, args, ChatGate) ⇒ 工具名解析（AllTools）
// ⇒ ChatGate 判定 ⇒ 路由（agent 扩展注册表 / chat 执行器）。
//
// 两态：`zerg` 跑得通（rc=0）；`bash`/`read`/`ls` 被门 fail-closed（模型兑旧名字也跑不动）。
func TestChatToolCallPathEndToEnd(t *testing.T) {
	RegisterChatExtraTools() // 与 core 启动同构
	ec := agent.NewExecContext(ChatToolsWorkDir)
	ec.AgentName = "chat"
	gate := &ChatGate{}
	ctx := context.Background()

	// ① 旧名字：必须被拦，且拒执文案逐字含「对话只能用虫族命令」
	// ★ 每个工具都要给**能过参数校验**的实参 —— 否则先在参数面报「xxx 参数为空」，
	//   门那条路根本没走到（那只是「照样跑不动」，证不到本单要的执行面硬闸）。
	writeTarget := filepath.Join(t.TempDir(), "should-not-exist.txt")
	legacy := []struct {
		name string
		args map[string]any
	}{
		{"bash", map[string]any{"command": "ls -la"}},
		{"read", map[string]any{"path": "."}},
		{"ls", map[string]any{"path": "."}},
		{"grep", map[string]any{"pattern": "zerg", "path": "."}},
		{"glob", map[string]any{"pattern": "*"}},
		{"write", map[string]any{"path": writeTarget, "content": "x"}},
		{"edit", map[string]any{"path": writeTarget, "search": "a", "replace": "b"}},
	}
	for _, c := range legacy {
		res := ec.ExecuteTool(ctx, c.name, c.args, gate)
		if res.Error == "" {
			t.Errorf("ExecuteTool(%q) 仍执行（content=%.120s）——对话工具面没收窄", c.name, res.Content)
			continue
		}
		if !strings.Contains(res.Error, "对话只能用虫族命令") {
			t.Errorf("ExecuteTool(%q) 拒执文案不符：%q", c.name, res.Error)
		}
	}
	// fail-closed 的物证：write 目标件不得被创建
	if _, err := os.Stat(writeTarget); err == nil {
		t.Errorf("write 目标件被创建（%s）——执行面没有真正拦下", writeTarget)
	}

	// ② zerg：真跑一条命令（本机无 CLI 则跳过——如实说，✗ 编读数）
	if _, err := zergBinaryPath(); err != nil {
		t.Skipf("跳过 zerg 段（本机没有 zerg 可执行件）：%v", err)
	}
	res := ec.ExecuteTool(ctx, "zerg", map[string]any{"command": "zerg version"}, gate)
	if res.Error != "" {
		t.Fatalf("ExecuteTool(zerg) 失败：%s", res.Error)
	}
	if !strings.HasPrefix(res.Content, "rc=0\n") || !strings.Contains(res.Content, "zerg 2.") {
		t.Errorf("ExecuteTool(zerg) 读数不符：%.300q", res.Content)
	}
	t.Logf("ExecuteTool(zerg) 读数：%.300q", res.Content)
}

// TestChatToolsParamHasZergAndDocSearch — 对话工具面契约锁（2026-11-04 收敛 · 2026-11-08 增写门）。
//
// 硬指标：BuildToolsParam() 必须**恰好这四条**，顺序与 <tools> 段一致：
//
//	[zerg, doc_search, write_file, patch_file]
//
// ✗ 不许出现第五项（真源多出任何工具都会在这里红 ⇒ 逼人显式拍板，而不是悄悄改契约）。
// 为什么写门能进：写意图塞进命令串/argv 就必然回到引号/分号/反引号/换行那六条坑；
// write_file / patch_file 是**受控例外**——参数即结构、后端直连 internal/write，
// 闸（允许根/系统目录/身份）与 `zerg fs write` 同一套，见 chat_tool_fswrite.go。
// web_search / web_fetch / skill_load / zerg_overview 仍撤下（2026-10-17 二次收窄不变）。
func TestChatToolsParamHasZergAndDocSearch(t *testing.T) {
	RegisterChatExtraTools() // 与 core 启动同构（否则读数会漏掉 chat 侧注册的件）
	names := toolNameListOf(BuildToolsParam())
	want := []string{ZergCmdToolName, "doc_search", WriteFileToolName, PatchFileToolName,
		FsWriteToolName, FsPatchToolName, FsReadToolName,
		RecallToolName,
		DispatchToolName} // T7 扩到 7 件；2026-11-24 脑派发落地 ⇒ 第 8 件 chat_dispatch
	// ★ 2026-12-09：第 9 件 recall（Mr2109 拍板 P3 · 召回常驻）
	if len(names) != len(want) {
		t.Fatalf("对话工具面应恰 %d 条 %v，实得 %d 条：%v（✗ 不许出现清单外的工具）", len(want), want, len(names), names)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("对话工具面应为 %v，实得 %v（顺序也要稳——<tools> 段按此序印）", want, names)
		}
	}
	prompt := BuildHermesToolPrompt(nil)
	for _, bad := range []string{"web_search", "web_fetch", "skill_load", "zerg_overview"} {
		if strings.Contains(prompt, `"name": "`+bad+`"`) {
			t.Errorf("<tools> 段仍声明已撤下工具 %q", bad)
		}
	}
	// skill_load 的替代必须是虫族命令（撤了不给正门 ⇒ 模型只能瞎猜）
	if !strings.Contains(prompt, "zerg skill ls") || !strings.Contains(prompt, "zerg skill show") {
		t.Errorf("提示面没给技能的替代正门（zerg skill ls / zerg skill show）")
	}
	// 搜网能力要如实写在提示面：**有**能力、正门是虫族命令（GAP-20261101-01 之前的写法是「没有这个能力」，
	// 与 `zerg web search` 实测 rc=0 相反 ⇒ 模型被告知「做不到」，用户拿到假拒绝）。
	if !strings.Contains(prompt, "zerg web search") || !strings.Contains(prompt, "zerg web fetch") {
		t.Errorf("提示面没给搜网正门（zerg web search / zerg web fetch）")
	}
	if strings.Contains(prompt, "没有搜网能力") || strings.Contains(prompt, "没有搜网命令") {
		t.Errorf("提示面仍写「没有搜网能力/没有搜网命令」——与实测 zerg web search rc=0 相反")
	}
	t.Logf("工具清单（二次收窄后）%d 条：%v", len(names), names)
}

// TestChatExecGuardBlocksWithdrawnTools — 执行入口兜底闸（agent 不查门的那几条必须在这里被挡）。
//
// 背景（2026-10-17 实测）：对话路径兑旧名直调 web_search 曾**真联网**返回网页内容 ——
// agent 的 web_search / web_fetch 分支不调 gate.Check ⇒ 只在 ChatGate 里挡是挡不住的。
func TestChatExecGuardBlocksWithdrawnTools(t *testing.T) {
	for _, name := range []string{"web_search", "web_fetch", "skill_load", "zerg_overview", "bash", "read"} {
		if err := ChatExecGuard("sess-guard", name, map[string]any{"query": "x", "url": "http://x", "name": "ca-troubleshooting", "path": "."}); err == nil {
			t.Errorf("ChatExecGuard(%q) 放行了已撤下工具（执行面没兜住）", name)
		} else if !strings.Contains(err.Error(), "对话只能用虫族命令") {
			t.Errorf("ChatExecGuard(%q) 拒执文案不符：%v", name, err)
		}
	}
	// 对照：zerg 必须放行（✗ 一刀切把唯一工具也废掉）
	if err := ChatExecGuard("sess-guard", ZergCmdToolName, map[string]any{"command": "zerg version"}); err != nil {
		t.Errorf("ChatExecGuard(zerg) 不该拒：%v", err)
	}
}

// ── GAP-20261017-11（命令树导航）的验收判据 ─────────────────────────────────
//
// 实测铁证（会话 chat_20261017_151842_e25e6e）：模型能正确发 {name:zerg, command:"zerg gap ls"}，
// 但只猜了这一种子命令，且拿到截断输出后放弃（推理原文「The output was truncated and didn't show
// the specific gap I'm looking for.」）⇒ 三面各一条牙：族表对拍 · 描述可见 · 截断点名。

// TestZergCmdFamilyTableMatchesLiveTree — 静态导览表 ↔ 现读命令树（`zerg help --json family,actions`）对拍。
//
// 不同进程（命令树真身在 cmd/zerg，chat 包 import 不了）⇒ 只能起子进程问 CLI。
// 起不来（本机没有 zerg 可执行件 / 该档不支持 --json）⇒ Skip 并注明「跳过了对拍」，
// ✗ 不静默当绿（跳过会打印原因）。
func TestZergCmdFamilyTableMatchesLiveTree(t *testing.T) {
	// 下界先立：表被写坏/截断时先在这一句红，而不是在后面的 map 差集里给出迷惑读数。
	if len(zergCmdFamilies) < 20 {
		t.Fatalf("静态族表只有 %d 条 —— 低于下限 20（表被截断或写坏）", len(zergCmdFamilies))
	}
	t.Logf("静态族表：%d 族", len(zergCmdFamilies))

	bin, err := zergBinaryPath()
	if err != nil {
		t.Skipf("跳过对拍（本机没有 zerg 可执行件）：%v", err)
	}
	out, err := exec.Command(bin, "help", "--json", "family,actions").Output()
	if err != nil {
		t.Skipf("跳过对拍（%s 的 help --json 面跑不动，拿不到现读真源）：%v", bin, err)
	}
	var env struct {
		Items []struct {
			Family  string `json:"family"`
			Actions string `json:"actions"`
		} `json:"items"`
	}
	if err := json.Unmarshal(out, &env); err != nil {
		t.Fatalf("现读命令树输出解析不了（%s）：%v", bin, err)
	}
	if len(env.Items) == 0 {
		t.Fatalf("现读命令树给出 0 个族（读不到真源 ⇒ 不给结论，✗ 当绿）")
	}
	live := map[string]int{}
	for _, it := range env.Items {
		n, aerr := strconv.Atoi(it.Actions)
		if aerr != nil {
			t.Fatalf("族 %s 的动作数 %q 不是整数：%v", it.Family, it.Actions, aerr)
		}
		live[it.Family] = n
	}
	static := map[string]int{}
	for _, f := range zergCmdFamilies {
		if _, dup := static[f.name]; dup {
			t.Errorf("静态族表里 %q 重复出现", f.name)
		}
		static[f.name] = f.actions
	}
	var missing, extra []string
	for name, n := range live {
		sn, ok := static[name]
		if !ok {
			missing = append(missing, fmt.Sprintf("%s(%d)", name, n))
			continue
		}
		if sn != n {
			t.Errorf("族 %s 的动作数：静态表 %d ≠ 现读 %d", name, sn, n)
		}
	}
	for name := range static {
		if _, ok := live[name]; !ok {
			extra = append(extra, name)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	if len(missing) > 0 || len(extra) > 0 {
		t.Errorf("静态族表与现读命令树对不上：静态表缺 %v；静态表多 %v"+
			"（命令树变了就同步 zergCmdFamilies；也可能 bin/ 未重编 ⇒ 现读还是旧树）", missing, extra)
	}
	t.Logf("对拍读数：静态 %d 族 / 现读 %d 族", len(static), len(live))
}

// TestZergCmdFamilyAllCellsMatchLive —— 全族逐格对拍（✗ 抽样）：每族一行，静态 == 现读才算绿。
//
// 为什么还要再补一枚（旧门已比族集合与每族条数）：
//
//	① 旧门把失败读数散在多行 Errorf 里 —— 缺一族 / 少数一个落在不同行，读者要自己拼表；
//	   本测把「族 × 静态 × 现读」一次摊成一张表（-v 打全表，失败首行点名首个差格 + 合计）。
//	② 旧门只看族表，**不看描述面**：zergCmdFamilySummaryWith 是照族表遍历的 ⇒ 族表漏一族，
//	   生成档摘要里整族不列（模型看不到「有这个能力」），且这一步**不报错**（静默）。
//	   本测对每个族断言摘要里有 `族(动作1,动作2,…)` 一格，动作名逐字来自现读。
func TestZergCmdFamilyAllCellsMatchLive(t *testing.T) {
	bin, err := zergBinaryPath()
	if err != nil {
		t.Skipf("跳过全族对拍（本机没有 zerg 可执行件）：%v", err)
	}
	runJSON := func(fields string) []byte {
		out, rerr := exec.Command(bin, "help", "--all", "--json", fields).Output()
		if rerr != nil {
			t.Fatalf("跑 %s help --all --json %s 失败：%v", bin, fields, rerr)
		}
		return out
	}
	var pairs struct {
		Items []struct {
			Family  string `json:"family"`
			Actions string `json:"actions"`
		} `json:"items"`
	}
	if uerr := json.Unmarshal(runJSON("family,actions"), &pairs); uerr != nil {
		t.Fatalf("现读族表解析不了：%v", uerr)
	}
	live := map[string]int{}
	for _, it := range pairs.Items {
		n, aerr := strconv.Atoi(it.Actions)
		if aerr != nil {
			t.Fatalf("族 %s 的动作数 %q 不是整数：%v", it.Family, it.Actions, aerr)
		}
		live[it.Family] = n
	}
	if len(live) == 0 {
		t.Fatalf("现读给出 0 族（读不到真源 ⇒ 不给结论，✗ 当绿）")
	}
	static := map[string]int{}
	for _, f := range zergCmdFamilies {
		if _, dup := static[f.name]; dup {
			t.Fatalf("静态族表里 %q 重复出现（逐格对拍会给出错位读数）", f.name)
		}
		static[f.name] = f.actions
	}
	names := make([]string, 0, len(live)+len(static))
	for name := range live {
		names = append(names, name)
	}
	for name := range static {
		if _, ok := live[name]; !ok {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	var bad []string
	var totalStatic, totalLive int
	for _, name := range names {
		sn, sok := static[name]
		ln, lok := live[name]
		totalStatic += sn
		totalLive += ln
		verdict := "="
		switch {
		case !sok:
			verdict = "静态表缺此族"
		case !lok:
			verdict = "静态表多出此族（命令树里没有）"
		case sn != ln:
			verdict = fmt.Sprintf("静态 %d ≠ 现读 %d（差 %+d）", sn, ln, ln-sn)
		}
		if verdict != "=" {
			bad = append(bad, fmt.Sprintf("%s：%s", name, verdict))
		}
		t.Logf("族 %-12s 静态 %3d · 现读 %3d · %s", name, sn, ln, verdict)
	}
	t.Logf("合计：静态 %d 族 / %d 动作 · 现读 %d 族 / %d 动作", len(static), totalStatic, len(live), totalLive)
	if len(bad) > 0 {
		t.Fatalf("全族逐格对拍 %d 格不符（首格：%s）—— 命令树变了就同步 zergCmdFamilies", len(bad), bad[0])
	}
	if totalStatic != totalLive {
		t.Fatalf("动作总数：静态 %d ≠ 现读 %d（族数对得上但逐族条数被互相抵消 —— 逐格表必已红，此句只作诊断）", totalStatic, totalLive)
	}
	// 描述面：每族都得在生成档摘要里成一格，动作名逐字等于现读清单（族表漏一族 ⇒ 这里点名整族）。
	var cats struct {
		Items []struct {
			Family  string `json:"family"`
			Command string `json:"command"`
		} `json:"items"`
	}
	if uerr := json.Unmarshal(runJSON("family,command"), &cats); uerr != nil {
		t.Fatalf("现读动作目录解析不了：%v", uerr)
	}
	acts := map[string][]string{}
	for _, it := range cats.Items {
		f, c := strings.TrimSpace(it.Family), strings.TrimSpace(it.Command)
		if f == "" || c == "" {
			continue
		}
		if a := strings.TrimSpace(strings.TrimPrefix(c, "zerg "+f)); a != "" {
			acts[f] = append(acts[f], a)
		}
	}
	summary := zergCmdFamilySummaryWith(acts)
	if summary == "" {
		t.Fatalf("生成档摘要为空（%d 族动作目录拼不出描述 ⇒ 模型在描述面上看不到任何动作名）", len(acts))
	}
	cells := 0
	for _, f := range zergCmdFamilies {
		a := acts[f.name]
		if len(a) == 0 {
			// 裸命令族（如 `zerg apply` = 一条命令、没有子动作）⇒ 动作名无从切出，生成档摘要按设计不给这一格。
			// 但这类族现读至多 1 条；多于 1 ⇒ 有动作切不出来（描述面整族不可见），照样红。
			if live[f.name] > 1 {
				t.Fatalf("族 %s 现读 %d 条，却切不出任何动作名 —— 描述面整族不可见", f.name, live[f.name])
			}
			continue
		}
		want := fmt.Sprintf("%s(%s)", f.name, strings.Join(a, ","))
		if !strings.Contains(summary, want) {
			t.Fatalf("族 %s 在描述摘要里不是「%s」这一格（静态 %d 条 / 现读 %d 条）—— 族表漏登 ⇒ 该族对模型整族不可见",
				f.name, want, f.actions, len(a))
		}
		cells++
	}
	t.Logf("描述摘要：%d 族（%d 格带动作名）· %d 字符", len(zergCmdFamilies), cells, len(summary))
}

// TestZergCmdToolDescGuidesCommandTree — 描述里必须**肉眼可见**：族清单（≥20 个族名）、
// 「先 zerg help <族>」纪律、三条起手式、以及「别拿 ls 刷屏 ⇒ 换精确读面」。
func TestZergCmdToolDescGuidesCommandTree(t *testing.T) {
	desc := zergCmdToolDesc
	if strings.TrimSpace(desc) == "" {
		t.Fatal("工具描述是空的（模型拿不到任何导航）")
	}
	// ① 真源声明（让读者知道这张表不是真源）
	if !strings.Contains(desc, "zerg help --json family,actions") {
		t.Errorf("描述没写明族清单的真源（zerg help --json family,actions）")
	}
	// ② 「先 help」纪律（本单的核心口径）
	for _, want := range []string{"zerg help <族", "zerg help gap"} {
		if !strings.Contains(desc, want) {
			t.Errorf("描述缺「先 help」字样 %q", want)
		}
	}
	// ③ 族名可见数（下界 20：表共几十族，低于 20 说明摘要没接进描述）
	visible := 0
	for _, f := range zergCmdFamilies {
		if strings.Contains(desc, f.name+"(") {
			visible++
		}
	}
	if visible < 20 {
		t.Fatalf("描述里可见族名 %d 个 —— 低于下限 20（摘要没接进描述）", visible)
	}
	t.Logf("描述里可见族名 %d / %d 个 · 描述 %d 字符", visible, len(zergCmdFamilies), len([]rune(desc)))
	// ④ 三条起手式（示例要能照着发：两条精确读面 ＋ 一条正则定位）
	for _, want := range []string{"zerg gap show GAP-", "zerg code find", "zerg code show"} {
		if !strings.Contains(desc, want) {
			t.Errorf("描述缺示例 %q", want)
		}
	}
	// ⑤ 「输出太大别拿 ls 刷屏」的口径
	if !strings.Contains(desc, "刷屏") {
		t.Errorf("描述没点明「别拿 ls 刷屏」（模型上次就是靠 ls 拿截断输出）")
	}
	// ⑥ 交答案纪律（GAP-20261017-12：实测模型方向全对、却以「让我看源码上下文」收尾 ⇒ 描述要把话说死）
	if !strings.Contains(desc, "直接交答案") || !strings.Contains(desc, "不算完成") {
		t.Errorf("描述没写明「任务完成就交答案 · 写『我打算…』不算完成」")
	}
}

// TestZergCmdToolDescStatesWritePath — C-7「写盘正门」的提示词面判据（2026-10-29 实测）。
//
// 实测缺陷：派「改一行代码」，模型答「本对话仅有 zerg 查询工具，没有文件编辑与 shell 执行工具，
// 无法直接修改 readonly.go」——假（宿主 write/edit 撤下 ≠ 不能写盘：真写正门是 `zerg dev edit`）。
// 本判据钉住三件事：① 描述里肉眼可见「能写 / 正门 / 三样前置 / 先问 help」；
// ② ✗ 写死具体提案 id（会过期 —— 只写形态 <提案 id> 与自检命令）；
// ③ 字数预算（模型提示每轮都要重发 ⇒ 必须有上界）。
//
//	★ 2026-10-30（Mr2109 拍板「放宽到 6000」）：导览面把「族 → 动作名」目录注进描述
//	（320 条动作 ≈ +2.5k 字符 ≈ 1.4k tokens/轮），换掉「碰新族先 help 一次」的往返
//	（实测常吃掉 3–5 轮）。⇒ 预算 2400 → 6000：**换的是往返次数，不是无上界**，
//	再往上加东西必须重新拍板。
func TestZergCmdToolDescStatesWritePath(t *testing.T) {
	desc := zergCmdToolDesc
	for _, want := range []string{
		"zerg dev edit",              // 能写：写盘正门点名
		"--proposal",                 // 前置①：提案 id
		"zerg approve show dev_edit", // 前置②：人签批准件（现值可查）
		"--confirm=<本机名>",            // 前置③：确认档
		"--yes",
		"--dry-run",            // 只验不写
		"zerg dev edit --help", // D3：用前先看现读用法
		"没有写工具",                // 反面话术被显式否掉（模型常这么答）
	} {
		if !strings.Contains(desc, want) {
			t.Errorf("工具描述缺写盘正门要素 %q（模型会照旧答「没有写工具」）", want)
		}
	}
	// ② ✗ 写死具体提案 id：DEV- 后跟编号一律不许出现（会过期 ⇒ 换成形态 <提案 id>）
	if strings.Contains(desc, "DEV-") {
		t.Errorf("工具描述里写死了具体提案 id（DEV-…）——会过期，只写形态 <提案 id> 与自检命令")
	}
	// ③ 字数预算：不得翻倍
	// ★ 2026-11-26（Mr2109 重拍「提上限」）：6000 → 8000。
	//   起因: 命令树已到 72 族 / 419 动作，补上 worktree 族后 6000 立即爆表；
	//   工具在变多，上限跟着走一段，但**仍是有界的**：>7600 打软告警提示精炼。
	if n := len([]rune(desc)); n > 7600 {
		t.Logf("⚠ 工具描述 %d 字符，接近上限 8000 —— 考虑合并同类族或精简措辞", n)
	}
	if n := len([]rune(desc)); n > 8000 {
		t.Errorf("工具描述 %d 字符 —— 超过上限 8000（2026-11-26 重拍：6000→8000，余量约 1.5 个版本）", n)
	} else {
		t.Logf("工具描述 %d 字符（改前 1638 · 增幅 %.0f%%）", n, float64(n-1638)/1638*100)
	}
	// ④ 参数 schema 也要点名正门（模型先读 schema 再读正文的两个面不许分家）
	props := zergCmdToolProps()
	cmdProp, _ := props["command"].(map[string]any)
	pd, _ := cmdProp["description"].(string)
	if !strings.Contains(pd, "zerg dev edit") {
		t.Errorf("参数 schema 的 command.description 没点明「改仓库内的件 = zerg dev edit」：%q", pd)
	}
}

// TestZergClipPointsToExactReadFace — 截断时尾部必须点名「换精确读面」＋原样字节数。
//
// 两态：① 未超限 ⇒ 输出逐字不改（✗ 别给正常输出也挂一句提示）；
//
//	② 超限 ⇒ 带「输出已截断，共 N 字节」＋ 精确读面名字。
func TestZergClipPointsToExactReadFace(t *testing.T) {
	small := "rc=0\n版本行\n"
	if got := zergClip(small); got != strings.TrimRight(small, "\n") {
		t.Fatalf("未超限的输出被改写了：%q", got)
	}
	intact := strings.Repeat("甲", zergCmdOutLimit)
	if got := zergClip(intact); got != intact {
		t.Fatalf("恰等于上限的输出不该被标截断（尾差 %d 字符）", len([]rune(got))-len(intact))
	}
	big := strings.Repeat("甲", zergCmdOutLimit+500)
	got := zergClip(big)
	// ★ GAP-20261019-10：提示必须**前置** —— 实测模型不读尾部，拿残片就下「有没有」的结论。
	if !strings.HasPrefix(got, "【⚠ 输出**不完整**") {
		t.Fatalf("截断提示没有前置（实得开头：%.80q）", got)
	}
	for _, want := range []string{"不能", "计数", "有没有"} {
		rs := []rune(got)
		n := 200
		if len(rs) < n {
			n = len(rs)
		}
		head := string(rs[:n])
		if !strings.Contains(head, want) {
			t.Errorf("前置提示缺 %q（实得开头：%.200q）", want, head)
		}
	}
	for _, want := range []string{"输出已截断", "共 " + strconv.Itoa(len(big)) + " 字节", "gap show", "zerg help <族>"} {
		if !strings.Contains(got, want) {
			t.Errorf("截断提示缺 %q（实得尾部：%.200q）", want, tailOf(got, 200))
		}
	}
	if n := len([]rune(got)); n <= zergCmdOutLimit {
		t.Errorf("截断后应仍带回提示（长度 %d ≤ 上限 %d）", n, zergCmdOutLimit)
	}
	t.Logf("截断提示尾部：%.200q", tailOf(got, 200))
}

// TestChatZergCommandTruncationHintsRealRun — 真跑一条必超限的虫族命令（`zerg help`，实测 81KB），
// 确认截断提示**真的走到模型眼前**（不是一个只被单测调用、产品路径没接上的函数）。
func TestChatZergCommandTruncationHintsRealRun(t *testing.T) {
	if _, err := zergBinaryPath(); err != nil {
		t.Skipf("跳过真跑（本机没有 zerg 可执行件）：%v", err)
	}
	res := ExecuteChatTool(ZergCmdToolName, map[string]any{"command": "zerg help"}, ChatToolsWorkDir)
	if res.Error != "" {
		t.Fatalf("zerg help 执行失败：%s", res.Error)
	}
	if !strings.Contains(res.Content, "输出已截断") {
		t.Fatalf("`zerg help`（81KB 量级）没有被标截断——提示没接到产品路径上：%.200q", tailOf(res.Content, 200))
	}
	if !strings.Contains(res.Content, "gap show") {
		t.Errorf("截断提示里没给精确读面（gap show）：%.200q", tailOf(res.Content, 200))
	}
	t.Logf("真跑截断读数：%.260q", tailOf(res.Content, 260))
}

// tailOf — 取尾部 n 个字符（日志用；✗ 按字节切会把中文切坏）
func tailOf(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[len(r)-n:])
}

// GAP-20261029-13：**载荷豁免**的牙。
//
// 执行面是 `exec.CommandContext(ctx, bin, argv…)`、**不经 shell** ⇒ 参数里的 `; | & < >` 只是普通字符。
// 但 `dev edit --replace-inline` 的 JSON 载荷里 Go 代码符号遍地都是（`a; b` / `x > 0` / `a && b`）
// ⇒ 一刀切会把「卵自己备补丁件」这条路彻底堵死。本用例钉的是**豁免面只开一格**：
//
//	① 合法补丁载荷（`[{old,new}]`）⇒ `; | & < >` 全免；
//	② 反引号 / `$(` / 字面换行 ⇒ **恒禁**（JSON 编码用不到，留着就是给出路）；
//	③ 载荷非法 / 元字符出现在非载荷参数里 ⇒ **照旧拒**（退回全扫，✗ 不许"非法就不管"）。
func TestChatZergToolPayloadExemption(t *testing.T) {
	okPayload := `--replace-inline '[{"old":"if a > b {","new":"if a >= b { ; _ = a }"}]'`
	eqPayload := `--replace-inline='[{"old":"x","new":"y > 0"}]'`

	// ① 正控：合法载荷 ⇒ 放行
	for _, cmd := range []string{
		"zerg dev edit --proposal DEV-1 --file a.go " + okPayload + " --dry-run",
		"zerg dev edit --proposal DEV-1 --file a.go " + eqPayload + " --dry-run",
	} {
		if why := zergCmdVerdict(cmd); why != "" {
			t.Errorf("合法载荷该放行，实拒：%q ⇒ %s", cmd, why)
		}
	}

	// ② 负控：载荷里恒禁的三样 ⇒ 仍拒
	for _, cmd := range []string{
		`zerg dev edit --replace-inline [{"old":"a` + "`" + `b","new":"c"}]`,
		"zerg dev edit --replace-inline [{\"old\":\"a\",\"new\":\"$(whoami)\"}]",
		"zerg dev edit --replace-inline [{\"old\":\"a\",\"new\":\"b\nc\"}]",
	} {
		if why := zergCmdVerdict(cmd); why == "" {
			t.Errorf("载荷里的恒禁字符该拒，实放行：%q", cmd)
		}
	}

	// ③ 负控：载荷非法 / 元字符在非载荷参数里 ⇒ 仍拒
	for _, cmd := range []string{
		"zerg dev edit --replace-inline not-json --file a.go ; rm -rf /tmp/x",
		"zerg dev edit --replace-inline 'not-json;x' --file a.go",
		"zerg chat ls --title x;y",
		"zerg chat ls | wc -l",
		"zerg version > /tmp/out.txt",
	} {
		if why := zergCmdVerdict(cmd); why == "" {
			t.Errorf("非载荷位的元字符该拒，实放行：%q", cmd)
		}
	}
}

// TestZergCmdFamilySummaryTwoModes —— 导览面两档（2026-10-30）：
//
//	① 有动作目录 ⇒ 摘要带**动作名**（不是条数）；
//	② 目录为空 / 超天花板 ⇒ 空串交回静态档（✗ 半截拼接、✗ 无上界膨胀）；
//	③ 静态档与改前同形 `族(条数)`。
func TestZergCmdFamilySummaryTwoModes(t *testing.T) {
	if len(zergCmdFamilies) == 0 {
		t.Fatal("静态族表为空 —— 前置判据失效")
	}
	f0 := zergCmdFamilies[0]
	// ①
	got := zergCmdFamilySummaryWith(map[string][]string{f0.name: {"alpha", "beta"}})
	if !strings.Contains(got, f0.name+"(alpha,beta)") {
		t.Fatalf("① 生成档应带动作名，实得 %q", got)
	}
	// ② 空目录
	if s := zergCmdFamilySummaryWith(map[string][]string{}); s != "" {
		t.Fatalf("② 空目录应返回空串交回静态档，实得 %q", s)
	}
	// ② 超天花板
	big := map[string][]string{f0.name: {strings.Repeat("x", 13000)}}
	if s := zergCmdFamilySummaryWith(big); s != "" {
		t.Fatalf("② 超天花板应返回空串，实得 %d 字节", len(s))
	}
	// ③ 静态档（只判前缀，✗ 不假设族名长度）
	want := f0.name + "(" + strconv.Itoa(f0.actions) + ")"
	if st := zergCmdFamilySummaryStatic(); !strings.HasPrefix(st, want) {
		t.Fatalf("③ 静态档形状变了：want 前缀 %q，实得 %.40s…", want, st)
	}
}

// TestZergCmdOutLimitNow —— 工具输出上限**双向可调**（Mr2109 2026-10-30：「上限可收窄 下限也能扩宽」）五格：
//
//	① 未设 ⇒ 缺省 8000
//	② 收窄（2000）⇒ 2000
//	③ 放宽（60000）⇒ 60000
//	④ 非法值 ⇒ 缺省（✗ 静默按 0 ⇒ 会把输出全砍掉）
//	⑤ 超硬天花板 ⇒ 天花板（✗ 无上界）
func TestZergCmdOutLimitNow(t *testing.T) {
	t.Setenv(zergCmdOutLimitEnv, "")
	if got := zergCmdOutLimitNow(); got != zergCmdOutLimit {
		t.Fatalf("① 未设应取缺省 %d，实得 %d", zergCmdOutLimit, got)
	}
	t.Setenv(zergCmdOutLimitEnv, "2000")
	if got := zergCmdOutLimitNow(); got != 2000 {
		t.Fatalf("② 收窄应生效，实得 %d", got)
	}
	t.Setenv(zergCmdOutLimitEnv, "60000")
	if got := zergCmdOutLimitNow(); got != 60000 {
		t.Fatalf("③ 放宽应生效，实得 %d", got)
	}
	t.Setenv(zergCmdOutLimitEnv, "abc")
	if got := zergCmdOutLimitNow(); got != zergCmdOutLimit {
		t.Fatalf("④ 非法值应退回缺省，实得 %d", got)
	}
	t.Setenv(zergCmdOutLimitEnv, "999999999")
	if got := zergCmdOutLimitNow(); got != zergCmdOutLimitCeiling {
		t.Fatalf("⑤ 超天花板应按天花板 %d，实得 %d", zergCmdOutLimitCeiling, got)
	}
}

// ───────────── 2026-11-04 · 行为①/③ 的回归牙 ─────────────

// TestPromptFormatFollowsMachineNotRuntime — 行为①：格式从 se.Machine **直算**，
// 不依赖渐进运行态是否存在（服务默认没设 ZERG_PROGRESSIVE ⇒ progRT 为 nil，正是出错的那种形态）。
//
// 实测错配：chat_20261104_230106_d2bd33（machine=edge-node）的 prompt_model 标着
// `example-35b-v2|json_in_tag`，冻结提示里却是「每次函数调用写成 **XML**」。
func TestPromptFormatFollowsMachineNotRuntime(t *testing.T) {
	s, err := openTestStore(t.TempDir())
	if err != nil {
		t.Fatalf("建测试库失败：%v", err)
	}
	defer s.Close()
	const jsonLine = "每次函数调用输出一个 JSON 对象"
	const xmlLine = "每次函数调用写成 **XML**"
	cases := []struct{ machine, want, notWant string }{
		// 2026-11-08：格式档位与机器无关（两台机模型/模板/权重实测全同）⇒ 一律 XML
		{"edge-node", xmlLine, jsonLine},
		{"Mr2109", xmlLine, jsonLine},
		{"", xmlLine, jsonLine},
	}
	for _, tc := range cases {
		se, err := s.CreateSessionPinned("example-35b-v2", "desktop", "", "fmt", tc.machine)
		if err != nil {
			t.Fatalf("建会话失败（machine=%q）：%v", tc.machine, err)
		}
		// rt = nil 就是旧码「一律 XML」的那条路 —— 修后格式必须仍由 machine 决定。
		got := s.SessionSystemPrompt(se.ID, "base", "example-35b-v2",
			PromptFormatRuntime(nil, se.Machine, se.ID))
		if !strings.Contains(got, tc.want) {
			t.Errorf("machine=%q：提示里没有 %q（格式没按机器算）", tc.machine, tc.want)
		}
		if strings.Contains(got, tc.notWant) {
			t.Errorf("machine=%q：提示里仍有 %q（两种格式互相拉扯）", tc.machine, tc.notWant)
		}
	}
}

// TestPromptFormatRuntimeMachineWinsAndWarns — rt 非 nil 但与 se.Machine 不一致
// ⇒ 以 machine 为准（并且照旧告警，便于盘出历史错配）；不改写调用方 rt（渐进状态零影响）。
func TestPromptFormatRuntimeMachineWinsAndWarns(t *testing.T) {
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)

	// 2026-11-08 纠正：格式档位不再按机器名分（edge-node 与 Mr2109 的模型/模板/权重实测全同），
	// 一律 xml_function ⇒ 此处「不一致」也推不出 json_in_tag。
	rt := &ToolRuntime{ToolFormat: "json_in_tag"} // 旧态/错态：与本模型训练格式相反
	got := PromptFormatRuntime(rt, "edge-node", "chat_test_fmt")
	if got == nil || got.ToolFormat != "xml_function" {
		t.Fatalf("格式档位应与机器无关（一律 xml_function），实得 %+v", got)
	}
	if !strings.Contains(buf.String(), "以机器为准") {
		t.Errorf("rt 与 machine 不一致时没有告警；日志 = %q", buf.String())
	}
	if rt.ToolFormat != "json_in_tag" {
		t.Errorf("PromptFormatRuntime 改写了调用方 rt（%q）——渐进状态不该被动", rt.ToolFormat)
	}
}

// TestChatExecGuardFaceWithdrawnSearchersFailClosed — 行为③：tool_search / kb_search 调用即
// rc=2 拒执，且拒执**先于**分发 ⇒ 执行器一次都不会被进入（fail-closed）。
//
// 与真 handler 的 execFn 同序：先过闸，闸过才进分发/执行器。
func TestChatExecGuardFaceWithdrawnSearchersFailClosed(t *testing.T) {
	executed := 0
	run := func(name string) error {
		if err := ChatExecGuardFace("chat_test_guard", name, map[string]any{"query": "x"}); err != nil {
			return err
		}
		executed++
		return nil
	}
	for _, name := range []string{"tool_search", "kb_search"} {
		err := run(name)
		if err == nil {
			t.Fatalf("%q 应被拒执（提示说调用即 rc=2），实际放行", name)
		}
		if msg := err.Error(); !strings.Contains(msg, "rc=2 拒执") || !strings.Contains(msg, strconv.Quote(name)) {
			t.Errorf("%q 的拒执文案不对（要点名工具且 rc=2）：%s", name, msg)
		}
		if !ChatToolExecForbidden(name) {
			t.Errorf("%q 不在执行面撤下集合里", name)
		}
	}
	if executed != 0 {
		t.Fatalf("撤面工具被执行了 %d 次（fail-closed 破了）", executed)
	}
	// 零回归：正常工具照旧放行（zerg 是唯一可执行面，doc_search 是一条只读检索）
	for _, name := range []string{ZergCmdToolName, "doc_search"} {
		if err := run(name); err != nil {
			t.Fatalf("%q 被误拒了：%v", name, err)
		}
	}
	if executed != 2 {
		t.Fatalf("正常工具放行计数 = %d，期望 2", executed)
	}
}

// ── GAP-20261029-09（族表排序判力）────────────────────────────────────────────
//
// 旧对拍门（TestZergCmdFamilyTableMatchesLiveTree）只比「族名集合 ＋ 每族动作数」，
// 顺序完全不参与比较 —— 任意置换都绿。下面两枚补上「序」这一维：
//
//	· TestZergCmdFamilyTableOrder —— 表必须严格按 zergCmdFamilyLess 排列；
//	· TestZergCmdFamilyLessFixture —— 钉住比较器本身的语义（规则与表分开验）。
//
// 两枚都**零 live 依赖**（不找 zerg 可执行件、不起子进程、不读 bin/），✗ 不许 Skip：
// 表在编译期就位，没有二进制、没有网络也必须给结论。

// zergCmdFamilyOrderBreach — 一处相邻逆序：t[index] 应排在 t[index+1] 之后。
type zergCmdFamilyOrderBreach struct {
	index int
	kind  string // COUNT（计数降序被破）| NAME（同数块内族名序被破）
}

// zergCmdFamilyOrderBreaches — 相邻逆序对（局部、一眼能改）：
// 最小的 i 使 key(t[i]) > key(t[i+1])，key = (-actions, name)。
// ✗ 不用「全对逆序」当判据：那可能跨越十几行、读者对不上位置；它只作诊断量。
func zergCmdFamilyOrderBreaches() []zergCmdFamilyOrderBreach {
	var out []zergCmdFamilyOrderBreach
	for i := 0; i+1 < len(zergCmdFamilies); i++ {
		a, b := zergCmdFamilies[i], zergCmdFamilies[i+1]
		if !zergCmdFamilyLess(b, a) {
			continue // a 排在 b 之前是对的
		}
		kind := "NAME"
		if a.actions != b.actions {
			kind = "COUNT"
		}
		out = append(out, zergCmdFamilyOrderBreach{index: i, kind: kind})
	}
	return out
}

// zergCmdFamilyOrderPairs — 诊断量：全对逆序（i<j 且 key(t[i]) > key(t[j])）。
// 只用于说明「不是小瑕疵」，**不作判据阈值**（对数量设阈值可被「换一处违例」绕过）。
func zergCmdFamilyOrderPairs() int {
	n := 0
	for i := 0; i < len(zergCmdFamilies); i++ {
		for j := i + 1; j < len(zergCmdFamilies); j++ {
			if zergCmdFamilyLess(zergCmdFamilies[j], zergCmdFamilies[i]) {
				n++
			}
		}
	}
	return n
}

// zergCmdFamilyLanding — t[i] 按 key 重算后应落的下标（判词里的「落位」）。
func zergCmdFamilyLanding(i int) int {
	want := append([]zergCmdFamily(nil), zergCmdFamilies...)
	sort.SliceStable(want, func(x, y int) bool { return zergCmdFamilyLess(want[x], want[y]) })
	for j := range want {
		if want[j] == zergCmdFamilies[i] {
			return j
		}
	}
	return i
}

// zergCmdFamilyOrderVerdict — 失败判词：首行同时给「规则」与「那一对」，
// 每处带 t[i] 名(数) ＋ t[i+1] 名(数) ＋ COUNT|NAME ＋ 落位。
func zergCmdFamilyOrderVerdict(breaches []zergCmdFamilyOrderBreach) string {
	var b strings.Builder
	b.WriteString("族表排序违例 [GAP-20261029-09]\n")
	b.WriteString("  规则：动作数降序 · 同数按族名逐字节序（zergCmdFamilyLess）\n")
	first := breaches[0]
	a, c := zergCmdFamilies[first.index], zergCmdFamilies[first.index+1]
	fmt.Fprintf(&b, "  第 1 处逆序对：t[%d] %s(%d) 应排在 t[%d] %s(%d) 之后  [%s]\n",
		first.index, a.name, a.actions, first.index+1, c.name, c.actions, first.kind)
	fmt.Fprintf(&b, "    ↳ 左项 %s(%d) 应落位 t[%d]（按 key 重算）\n", a.name, a.actions, zergCmdFamilyLanding(first.index))
	fmt.Fprintf(&b, "  本表 %d 族 · 相邻逆序 %d 处（诊断：全对逆序 %d 对）",
		len(zergCmdFamilies), len(breaches), zergCmdFamilyOrderPairs())
	if testing.Verbose() {
		b.WriteString("\n  -v 逐条：")
		for _, br := range breaches {
			x, y := zergCmdFamilies[br.index], zergCmdFamilies[br.index+1]
			fmt.Fprintf(&b, "\n    t[%d] %s(%d) > t[%d] %s(%d)  [%s]",
				br.index, x.name, x.actions, br.index+1, y.name, y.actions, br.kind)
		}
	}
	return b.String()
}

// TestZergCmdFamilyTableOrder — 静态族表必须严格按 zergCmdFamilyLess 的序排列。
//
// 独立成测（✗ 不塞进对拍门）：对拍门取不到 zerg 可执行件时 t.Skipf，塞进去等于
// 给自己留一条静默免检通道；本测零 live 依赖、禁 Skip —— 没有二进制也必须红或绿。
func TestZergCmdFamilyTableOrder(t *testing.T) {
	// ① 下界：表被截断 / 写坏时先在这一句红，而不是在后面的逐位比里给出迷惑读数。
	if len(zergCmdFamilies) < 20 {
		t.Fatalf("静态族表只有 %d 条 —— 低于下限 20（表被截断或写坏）", len(zergCmdFamilies))
	}
	// ② 族名唯一：重名会让「同数按名」的期望序不唯一 ⇒ 宁可红，不给「排序恰好对上」的假绿。
	seen := map[string]int{}
	for i, f := range zergCmdFamilies {
		if j, dup := seen[f.name]; dup {
			t.Fatalf("族表重名 %q：t[%d] 与 t[%d] —— 族名必须唯一（否则期望序不唯一，排序判据本身不成立）", f.name, j, i)
		}
		seen[f.name] = i
		// ③ 计数下界：0 / 负数会静默沉到表尾，那是表写坏了，不该由排序把它藏起来。
		if f.actions < 1 {
			t.Fatalf("族 %q 的动作数 %d < 1（表写坏：0/负数会静默沉到表尾）", f.name, f.actions)
		}
	}
	// ④ 逐位比：按唯一口径（zergCmdFamilyLess）重算期望序，逐位对齐。
	want := append([]zergCmdFamily(nil), zergCmdFamilies...)
	sort.SliceStable(want, func(i, j int) bool { return zergCmdFamilyLess(want[i], want[j]) })
	if len(want) != len(zergCmdFamilies) {
		t.Fatalf("期望序长度 %d ≠ 表长 %d", len(want), len(zergCmdFamilies))
	}
	for i := range zergCmdFamilies {
		if zergCmdFamilies[i] == want[i] {
			continue
		}
		if breaches := zergCmdFamilyOrderBreaches(); len(breaches) > 0 {
			t.Fatalf("%s", zergCmdFamilyOrderVerdict(breaches))
		}
		t.Fatalf("族表逐位比不符：t[%d] %s(%d) ≠ 期望 t[%d] %s(%d)（但无相邻逆序 —— 表有重名或比较器非严格弱序）",
			i, zergCmdFamilies[i].name, zergCmdFamilies[i].actions, i, want[i].name, want[i].actions)
	}
	// ⑤ 等价判据单列一条：不存在相邻逆序（防比较器被写成非传递）。
	if breaches := zergCmdFamilyOrderBreaches(); len(breaches) != 0 {
		t.Fatalf("%s", zergCmdFamilyOrderVerdict(breaches))
	}
	t.Logf("本表 %d 族 · 相邻逆序 0 处（全对逆序 %d 对）", len(zergCmdFamilies), zergCmdFamilyOrderPairs())
}

// TestZergCmdFamilyLessFixture — 规则夹具：只碰比较器、不碰表。
//
// 表判据的期望序是用同一枚比较器算的 ⇒ 它只能证明「表符合比较器」，
// 不能证明「比较器就是拍板的那条规则」。这一枚钉死语义：
// 改 `>` 为 `<`、把 tie-break 换成 strings.ToLower、换成自然序 —— 这里必红。
func TestZergCmdFamilyLessFixture(t *testing.T) {
	cases := []struct {
		name string
		a, b zergCmdFamily
		want bool
		why  string
	}{
		{"计数优先于名字", zergCmdFamily{"zeta", 5}, zergCmdFamily{"alpha", 3}, true, "5 > 3：动作数降序压过族名"},
		{"同数按名升序", zergCmdFamily{"alpha", 3}, zergCmdFamily{"beta", 3}, true, "同数 ⇒ 按族名升序"},
		{"同数名序反向为假", zergCmdFamily{"beta", 3}, zergCmdFamily{"alpha", 3}, false, "反着比必须为假（反对称）"},
		{"前缀短者先", zergCmdFamily{"a", 3}, zergCmdFamily{"aa", 3}, true, "前缀：短者先（a < aa）"},
		{"字节序大写在前", zergCmdFamily{"Z", 1}, zergCmdFamily{"a", 1}, true, "字节序 'Z'=0x5A < 'a'=0x61（✗ 不是大小写不敏感）"},
		{"连字符小于字母", zergCmdFamily{"a-b", 3}, zergCmdFamily{"ab", 3}, true, "'-'=0x2D < 'b'=0x62"},
		{"计数小者不得在前", zergCmdFamily{"alpha", 3}, zergCmdFamily{"zeta", 5}, false, "计数小的不能排前面"},
	}
	for _, c := range cases {
		if got := zergCmdFamilyLess(c.a, c.b); got != c.want {
			t.Errorf("%s：less(%s(%d), %s(%d)) = %v，期望 %v（%s）",
				c.name, c.a.name, c.a.actions, c.b.name, c.b.actions, got, c.want, c.why)
		}
		if zergCmdFamilyLess(c.a, c.b) && zergCmdFamilyLess(c.b, c.a) {
			t.Errorf("%s：less(a,b) 与 less(b,a) 同真 —— 比较器不满足反对称", c.name)
		}
	}
}

// TestZergCmdFamilySummaryStaticOrder — 声明序必须真的走到**输出面**（GAP-20261029-09 的落地面）。
//
// 表序对了、渲染时又排一遍（按名 / 按数），模型看到的仍是另一份序 ⇒ 规则只是注释。
// 本测钉静态档摘要：逐格 == `族(条数)`，且第 i 格就是 zergCmdFamilies[i]（序不许在渲染面被改写）。
func TestZergCmdFamilySummaryStaticOrder(t *testing.T) {
	summary := zergCmdFamilySummaryStatic()
	if strings.TrimSpace(summary) == "" {
		t.Fatal("静态族摘要为空（导览面拿不到族清单）")
	}
	fields := strings.Fields(summary)
	if len(fields) != len(zergCmdFamilies) {
		t.Fatalf("摘要格数 %d ≠ 族表条数 %d（每族应恰好一格 name(n)）", len(fields), len(zergCmdFamilies))
	}
	for i, f := range zergCmdFamilies {
		want := fmt.Sprintf("%s(%d)", f.name, f.actions)
		if fields[i] != want {
			t.Fatalf("摘要第 %d 格 = %q，期望 %q —— 渲染序与族表序不一致（✗ 渲染面再排序）", i, fields[i], want)
		}
	}
}
