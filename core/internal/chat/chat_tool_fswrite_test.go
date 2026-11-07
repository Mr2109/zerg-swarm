// chat_tool_fswrite_test.go — 结构化写工具（write_file / patch_file）的牙。
//
// 钉的是六条缺陷的**根**：写意图以前必须序列化进命令串/argv（引号/分号/反引号/换行全靠转义），
// 现在还走同一条路就是没修好。⇒ 每个用例都从「参数是结构」出发：
//
//	① 载荷里有反引号 / 分号 / 缩进 / 换行，落盘必须**逐字节相等**（不是「差不多」）；
//	② 回执的 sha / 字节数 / 审计落点与盘上事实对得上（模型能拿 sha 做乐观锁）；
//	③ 失败给得出下一步（0 次 / 多处 / at 越界），✗ 别让模型靠猜；
//	④ 越根 / 系统目录由 internal/write.Gate 拒 —— 与 `zerg fs write` **同一个函数**；
//	⑤ XML 通道（本模型主格式）的载荷不 TrimSpace：缩进吃掉，patch 就永远不命中。
package chat

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/agent"
	zwrite "github.com/Mr2109/zerg-swarm/core/internal/write"
)

// newFsWriteSandbox —— 把审计与状态目录都关进临时目录（✗ 碰真 ~/.zerg/state），返回仓根。
func newFsWriteSandbox(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", filepath.Join(dir, "state"))
	t.Setenv("ZERG_EDIT_AUDIT", filepath.Join(dir, "audit.jsonl"))
	t.Setenv("ZERG_CHAT_SESSION", "sess-fswrite-test")
	// 会话的仓根由调用方显式传（生产走 loopcore.RepoRoot ⇒ 同一个值）。
	return dir
}

func shaHex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// ───────────────────────── ① write_file：整件写 + sha 回执 ─────────────────────────

func TestWriteFileWholeWriteWithSHAReceipt(t *testing.T) {
	root := newFsWriteSandbox(t)
	// 载荷故意塞满「以前必须转义」的东西：反引号、分号、制表符、空行、尾部换行。
	content := "package p\n\nconst sep = `a;b`\n\nfunc F(s string) string {\n\treturn s + \";\" + `x`\n}\n"

	res := ChatFsWriteTool(WriteFileToolName, map[string]any{
		"path":    "gen/x.go",
		"content": content,
	}, root)
	if res.Error != "" {
		t.Fatalf("整件写被拒：%s", res.Error)
	}

	abs := filepath.Join(root, "gen", "x.go")
	b, err := os.ReadFile(abs)
	if err != nil {
		t.Fatalf("盘上读不到刚写的件：%v", err)
	}
	if string(b) != content {
		t.Fatalf("落盘字节与载荷不等（转义/裁剪吃掉了内容）\n盘上: %q\n载荷: %q", string(b), content)
	}

	want := shaHex(content)
	t.Logf("整件写回执原文：\n%s", res.Content)
	if !strings.Contains(res.Content, "写后 sha256 "+want) {
		t.Fatalf("回执的写后 sha 与盘上字节不符\n回执: %s\n期望 sha: %s", res.Content, want)
	}
	// 新建件的写前 sha 必须标成「空」——✗ 印 64 个零冒充摘要（模型会把它当乐观锁再带回来）。
	if !strings.Contains(res.Content, "写前 sha256 (空") {
		t.Fatalf("新建件的写前 sha 没标成「空」：%s", res.Content)
	}
	if !strings.Contains(res.Content, "· "+itoa(len(content))+" 字节 ·") {
		t.Fatalf("回执字节数不是载荷长度（期望 %d）：%s", len(content), res.Content)
	}
	auditPath := filepath.Join(root, "audit.jsonl")
	if !strings.Contains(res.Content, "审计落点 "+auditPath) {
		t.Fatalf("回执没给审计落点 %s：%s", auditPath, res.Content)
	}

	// 审计行必须真的落了，且来源点名是这门工具（不是 fs write）。
	ab, err := os.ReadFile(auditPath)
	if err != nil {
		t.Fatalf("审计件没落：%v", err)
	}
	for _, want := range []string{`"event":"fs_file_written"`, `"fs_source":"chat.write_file"`, `"fs_path":"gen/x.go"`} {
		if !strings.Contains(string(ab), want) {
			t.Fatalf("审计行缺 %s：%s", want, string(ab))
		}
	}
}

func TestWriteFileExpectSHAMismatchWritesNothing(t *testing.T) {
	root := newFsWriteSandbox(t)
	abs := filepath.Join(root, "keep.go")
	if err := os.WriteFile(abs, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res := ChatFsWriteTool(WriteFileToolName, map[string]any{
		"path":          "keep.go",
		"content":       "new\n",
		"expect_sha256": strings.Repeat("0", 64),
	}, root)
	if res.Error == "" {
		t.Fatal("expect_sha256 与盘上不符却写成功了（乐观锁失效）")
	}
	if b, _ := os.ReadFile(abs); string(b) != "old\n" {
		t.Fatalf("拒写却动了盘：%q", string(b))
	}
}

// ───────────────────────── ② patch_file：含反引号与分号的 Go 行 ─────────────────────────

// TestWriteFilePathTildeExpands —— `~/…` 必须真展开（不经 shell ⇒ 没有人替它展开）。
// 不展开的病灶：件落到 `<仓根>/~/…`，回执还写着 `~/.…`（看着成功、盘上找不到）。
func TestWriteFilePathTildeExpands(t *testing.T) {
	root := newFsWriteSandbox(t)
	t.Setenv("HOME", root) // 家目录 = 沙箱；`~/state/x` 正好落在 ZERG_STATE_DIR（允许根）
	res := ChatFsWriteTool(WriteFileToolName, map[string]any{
		"path":    "~/state/t.go",
		"content": "package t\n",
	}, root)
	if res.Error != "" {
		t.Fatalf("`~/…` 被拒：%s", res.Error)
	}
	if _, err := os.Stat(filepath.Join(root, "state", "t.go")); err != nil {
		t.Fatalf("`~` 没展开（件没落在 state 根里）：%v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "~")); err == nil {
		t.Fatal("件落进了字面 `~` 目录（<仓根>/~/…）")
	}
}

func TestPatchFileBacktickSemicolonLine(t *testing.T) {
	root := newFsWriteSandbox(t)
	src := "package p\n\nfunc f() {\n	fmt.Println(`a;b`)\n}\n"
	if err := os.WriteFile(filepath.Join(root, "p.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	res := ChatFsWriteTool(PatchFileToolName, map[string]any{
		"path": "p.go",
		"old":  "\tfmt.Println(`a;b`)",
		"new":  "\tfmt.Println(`a;c`); _ = 1",
	}, root)
	if res.Error != "" {
		t.Fatalf("改一行被拒：%s", res.Error)
	}
	want := "package p\n\nfunc f() {\n\tfmt.Println(`a;c`); _ = 1\n}\n"
	if b, _ := os.ReadFile(filepath.Join(root, "p.go")); string(b) != want {
		t.Fatalf("定点替换结果不对\n实得: %q\n期望: %q", string(b), want)
	}
	if !strings.Contains(res.Content, "定点替换") {
		t.Fatalf("回执没标「定点替换」：%s", res.Content)
	}
	if !strings.Contains(res.Content, "写后 sha256 "+shaHex(want)) {
		t.Fatalf("patch 回执 sha 与盘上不符：%s", res.Content)
	}
}

func TestPatchFileMultiMatchGivesAtNextStep(t *testing.T) {
	root := newFsWriteSandbox(t)
	src := "package p\n\nfunc f() {\n\tfmt.Println(`x;y`)\n\tfmt.Println(`x;y`)\n}\n"
	p := filepath.Join(root, "dup.go")
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	res := ChatFsWriteTool(PatchFileToolName, map[string]any{
		"path": "dup.go",
		"old":  "fmt.Println(`x;y`)",
		"new":  "fmt.Println(`p;q`)",
	}, root)
	if res.Error == "" {
		t.Fatal("两处逐字相同却改成功了（应拒：不知道改哪一处）")
	}
	if !strings.Contains(res.Error, "rc=2") || !strings.Contains(res.Error, "patch_multi_match") {
		t.Fatalf("判词没点名 rc/码：%s", res.Error)
	}
	if !strings.Contains(res.Error, "at=<行号>") {
		t.Fatalf("判词没给可照抄的 at 定点示例：%s", res.Error)
	}
	t.Logf("多处命中的判词原文：\n%s", res.Error)
	if b, _ := os.ReadFile(p); string(b) != src {
		t.Fatalf("拒写却动了盘：%q", string(b))
	}
}

func TestPatchFileAtPointsOneOfTwoIdenticalLines(t *testing.T) {
	root := newFsWriteSandbox(t)
	src := "package p\n\nfunc f() {\n\tfmt.Println(`x;y`)\n\tfmt.Println(`x;y`)\n}\n"
	p := filepath.Join(root, "dup.go")
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	res := ChatFsWriteTool(PatchFileToolName, map[string]any{
		"path": "dup.go",
		"old":  "fmt.Println(`x;y`)",
		"new":  "fmt.Println(`p;q`)",
		"at":   float64(5), // JSON 数字形态（模型最常见的形态）
	}, root)
	if res.Error != "" {
		t.Fatalf("at 定点失败：%s", res.Error)
	}
	want := "package p\n\nfunc f() {\n\tfmt.Println(`x;y`)\n\tfmt.Println(`p;q`)\n}\n"
	if b, _ := os.ReadFile(p); string(b) != want {
		t.Fatalf("at=5 没把改动锁在第 5 行\n实得: %q\n期望: %q", string(b), want)
	}
	if !strings.Contains(res.Content, "at=5") {
		t.Fatalf("回执没写 at：%s", res.Content)
	}

	// at 指到不含 old 的行 ⇒ 拒，且判词摆出该行现文（下一版 old 才有依据）。
	res2 := ChatFsWriteTool(PatchFileToolName, map[string]any{
		"path": "dup.go", "old": "fmt.Println(`x;y`)", "new": "zzz", "at": "3",
	}, root)
	if res2.Error == "" || !strings.Contains(res2.Error, "patch_at_line_mismatch") {
		t.Fatalf("at 指错行应拒并点名码，实得：%s", res2.Error)
	}
}

func TestPatchFileNoMatchAndAtOutOfRange(t *testing.T) {
	root := newFsWriteSandbox(t)
	src := "package p\n"
	p := filepath.Join(root, "p.go")
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	res := ChatFsWriteTool(PatchFileToolName, map[string]any{
		"path": "p.go", "old": "不存在的原文", "new": "x",
	}, root)
	if res.Error == "" || !strings.Contains(res.Error, "patch_no_match") {
		t.Fatalf("0 命中应拒并点名 patch_no_match，实得：%s", res.Error)
	}
	if !strings.Contains(res.Error, "下一步") {
		t.Fatalf("0 命中没给下一步：%s", res.Error)
	}

	res2 := ChatFsWriteTool(PatchFileToolName, map[string]any{
		"path": "p.go", "old": "package p", "new": "package q", "at": float64(99),
	}, root)
	if res2.Error == "" || !strings.Contains(res2.Error, "patch_at_out_of_range") {
		t.Fatalf("at 越界应拒并点名码，实得：%s", res2.Error)
	}
	if !strings.Contains(res2.Error, "行数") {
		t.Fatalf("at 越界没给「行数」这一格：%s", res2.Error)
	}
	if b, _ := os.ReadFile(p); string(b) != src {
		t.Fatalf("拒写却动了盘：%q", string(b))
	}
}

// ───────────────────────── ③ 双档唯一性：与 fs write 共用同一个 Gate ─────────────────────────

func TestChatFsWriteGateIsTheSameKernelGate(t *testing.T) {
	root := newFsWriteSandbox(t)

	// 系统目录：两档（结构化工具 / 直接内核调用）必须同一码、同一判据。
	sys := "/etc/zerg-fswrite-probe-20261108.conf"
	plan, err := zwrite.BuildPlan(zwrite.Op{Kind: zwrite.OpWrite, Path: sys, Content: []byte("x")}, root)
	if err != nil {
		t.Fatalf("BuildPlan 失败：%v", err)
	}
	kernErr := zwrite.Gate(plan, chatFsWriteMeta(WriteFileToolName))
	if kernErr == nil {
		t.Fatal("内核 Gate 放过了 /etc（系统目录闭集失效）")
	}
	if !strings.Contains(kernErr.Error(), "gate_system_dir") {
		t.Fatalf("内核 Gate 判词没点名 gate_system_dir：%v", kernErr)
	}

	toolRes := ChatFsWriteTool(WriteFileToolName, map[string]any{"path": sys, "content": "x"}, root)
	if toolRes.Error == "" || !strings.Contains(toolRes.Error, "gate_system_dir") {
		t.Fatalf("工具档没被同一道 Gate 拦住（或判词分家）：%s", toolRes.Error)
	}
	if _, statErr := os.Stat(sys); statErr == nil {
		t.Fatalf("被拒了却真写进了系统目录：%s", sys)
	}

	// 越根：`../escape.go` 落在仓根外 ⇒ gate_outside_root，且盘上不出现这个件。
	escape := "../zerg-fswrite-escape-20261108.go"
	res := ChatFsWriteTool(WriteFileToolName, map[string]any{"path": escape, "content": "x"}, root)
	if res.Error == "" || !strings.Contains(res.Error, "gate_outside_root") {
		t.Fatalf("越根没被 Gate 具名拦住：%s", res.Error)
	}
	if _, statErr := os.Stat(filepath.Join(root, "..", "zerg-fswrite-escape-20261108.go")); statErr == nil {
		t.Fatal("越根被拒了却真写到了根外")
	}
}

// ───────────────────────── ④ 提示面 / 注册表 / 执行面三处齐 ─────────────────────────

func TestStructuredWriteToolsInFaceRegistryAndExec(t *testing.T) {
	defs := map[string]ChatToolDef{}
	for _, d := range ChatFaceToolDefs() {
		defs[d.Name] = d
	}
	for _, name := range []string{WriteFileToolName, PatchFileToolName} {
		d, ok := defs[name]
		if !ok {
			t.Fatalf("工具面（<tools>/tools 参数）里没有 %s —— 模型看不见就只能回去拼命令串", name)
		}
		if _, ok := d.Props["path"]; !ok {
			t.Fatalf("%s 的 schema 缺 path", name)
		}
		if ok := L0ToolNames[name]; !ok {
			t.Fatalf("%s 不在 L0ToolNames（写文件是核心能力，别 defer）", name)
		}
	}
	if _, ok := defs[WriteFileToolName].Props["content"]; !ok {
		t.Fatal("write_file 的 schema 缺 content")
	}
	for _, k := range []string{"old", "new", "at"} {
		if _, ok := defs[PatchFileToolName].Props[k]; !ok {
			t.Fatalf("patch_file 的 schema 缺 %s", k)
		}
	}

	// tools 参数（真正发给模型的那一面）也必须有 —— 光在定义表里不算数。
	inParam := map[string]bool{}
	for _, p := range BuildToolsParam() {
		if fn, ok := p["function"].(map[string]any); ok {
			inParam[fn["name"].(string)] = true
		}
	}
	for _, name := range ChatFsWriteToolNames {
		if !inParam[name] {
			t.Fatalf("BuildToolsParam() 没发 %s", name)
		}
	}

	// 执行面：注册后 agent 的通用执行器认得这两个名字（✗ 只在 ExecuteChatTool 里可调）。
	RegisterChatExtraTools()
	for _, name := range ChatFsWriteToolNames {
		if _, ok := agent.LookupExtraTool(name); !ok {
			t.Fatalf("%s 没注册进 agent 执行面（模型调了会被判未知工具）", name)
		}
	}
	// 权威段（提示正文）必须点名这两门，且把「别拼命令串」说清。
	sec := zergOnlyPromptSection()
	for _, name := range ChatFsWriteToolNames {
		if !strings.Contains(sec, name) {
			t.Fatalf("权威段没提 %s：\n%s", name, sec)
		}
	}
	if !strings.Contains(sec, "zerg fs write --content") {
		t.Fatalf("权威段没点明「别把内容塞进 fs write --content」这条禁令：\n%s", sec)
	}
}

// ───────────────────────── ⑤ XML 通道：载荷不被 TrimSpace 削 ─────────────────────────

func TestXMLWriteFilePayloadKeepsIndentAndTailNewline(t *testing.T) {
	root := newFsWriteSandbox(t)
	content := "package p\n\nfunc F() {\n\treturn `a;b`\n}\n"
	call := "<tool_call>\n<function=write_file>\n<parameter=path>xml/x.go</parameter>\n" +
		"<parameter=content>\n" + content + "</parameter>\n</function>\n</tool_call>"

	calls := parseXMLToolCalls(call)
	if len(calls) != 1 || calls[0].Name != WriteFileToolName {
		t.Fatalf("XML 调用没解成一条 %s：%+v", WriteFileToolName, calls)
	}
	got, _ := calls[0].Args["content"].(string)
	if got != content {
		t.Fatalf("XML 载荷被改写了（缩进/尾换行必须逐字保住）\n实得: %q\n期望: %q", got, content)
	}

	res := ChatFsWriteTool(WriteFileToolName, calls[0].Args, root)
	if res.Error != "" {
		t.Fatalf("XML 形态的整件写被拒：%s", res.Error)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "xml", "x.go")); string(b) != content {
		t.Fatalf("XML 通道落盘字节不等：%q", string(b))
	}
}

func TestXMLPatchPayloadKeepsLeadingIndent(t *testing.T) {
	// old 的缩进被 TrimSpace 吃掉 ⇒ 永远 patch_no_match（这是「参数即结构」最隐蔽的一条）。
	old := "\tfmt.Println(`a;b`)"
	raw := xmlToolParamValue("old", "\n"+old+"\n")
	if raw != old {
		t.Fatalf("old 的缩进/尾换行处理不对：%q", raw)
	}
	// 其它参数维持旧口径（command 两侧空白照旧裁掉）。
	if got := xmlToolParamValue("command", "  zerg gap ls  "); got != "zerg gap ls" {
		t.Fatalf("command 的旧裁剪被改动了：%q", got)
	}
}

// itoa 用包内既有的（chat_tool_docsearch.go）—— ✗ 在测试里再复制一份。

// ───────────────────────── ⑥ 真路由：agent.ExecuteTool 端到端（含 ChatGate）─────────────────────────

// TestWriteToolRoutableViaAgentExecuteTool —— 模型发 {name:"write_file", path, content} ⇒
// agent 名字解析 → ChatGate → chat 执行器 → internal/write，全链路通。
//
// 为什么要这一条：注册表里有名字 ≠ 执行面认这个名（此前只有 ExecuteChatTool 分支，
// agent 侧 ExtraTool 没注册时模型调了就是「未知工具」）。这里从模型那一层入口起，不自造上下文。
func TestWriteToolRoutableViaAgentExecuteTool(t *testing.T) {
	root := newFsWriteSandbox(t)
	RegisterChatExtraTools()

	ec := agent.NewExecContext(root)
	ec.AgentName = "chat"
	res := ec.ExecuteTool(context.Background(), WriteFileToolName, map[string]any{
		"path":    "e2e/x.go",
		"content": "package p\n\nconst x = `a;b`\n",
	}, &ChatGate{})
	if res.Error != "" {
		t.Fatalf("agent.ExecuteTool(write_file) 被拒：%s", res.Error)
	}
	b, err := os.ReadFile(filepath.Join(root, "e2e", "x.go"))
	if err != nil || string(b) != "package p\n\nconst x = `a;b`\n" {
		t.Fatalf("端到端落盘不符：%q err=%v", string(b), err)
	}

	// patch 同一条链再走一次（改回一个字符，证明两门都在路由表上）。
	res2 := ec.ExecuteTool(context.Background(), PatchFileToolName, map[string]any{
		"path": "e2e/x.go", "old": "`a;b`", "new": "`a;c`",
	}, &ChatGate{})
	if res2.Error != "" {
		t.Fatalf("agent.ExecuteTool(patch_file) 被拒：%s", res2.Error)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "e2e", "x.go")); !strings.Contains(string(b), "`a;c`") {
		t.Fatalf("端到端 patch 没生效：%q", string(b))
	}
}
