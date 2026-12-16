// chat_tool_zergcmd_argv_test.go — GAP-20261101-08 的验收判据：会话面「文本与命令分离」。
//
// 缺口原文（手搓两条均 rc=2）：
//
//	`cat /tmp/x.go | zerg fs write …`（管道）· `cd core && go build …`（&& · 首词非 zerg）
//
// ⇒ 盘上文件喂不进 stdin、工作目录换不了，改件只剩 `--replace` 一条路。
//
// 本件判据五面：
//
//	① argv 数组直传：含空格/引号/分号/&&/`$( )` 的**一格**原样进程序，零 shell 解释（物证：标记件不被创建）
//	② stdin_file：盘上文件按字节接给子进程 stdin（内容里的 `;` `$( )` 反引号只是数据）
//	③ cwd：结构化工作目录真的生效（路径本身含空格/分号也照用）
//	④ 负控：字符串形态的老写法（cat 管道 / cd &&）仍旧 rc=2 拒执（一个字不放宽）
//	⑤ 负控：结构化 argv **不是后门** —— 首格非 zerg / 两样都塞 / 非字符串格 一律拒；
//	   且 ChatGate 对 argv 走**同一个**硬闸（rm -rf / · cat .env 照拦）
package chat

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeZergRecorder — 合成一枚假 `zerg`：逐格打印收到的 argv、工作目录与 stdin。
//
// 为什么用 shell 脚本仍安全：脚本里 `"$@"` 是**带引号**的展开（每格一个参数），
// 它记录的是 execve 真收到的分格，不引入任何解释语义。
func fakeZergRecorder(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "zerg")
	script := "#!/bin/sh\n" +
		"i=0\n" +
		"for a in \"$@\"; do i=$((i+1)); printf 'ARG%d|%s\\n' \"$i\" \"$a\"; done\n" +
		"printf 'CWD|%s\\n' \"$(pwd)\"\n" +
		"printf 'STDIN|'\n" +
		"cat\n" +
		"printf '\\nSTDIN-END\\n'\n"
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatalf("夹具写不了假 zerg：%v", err)
	}
	return p
}

// TestChatZergArgvIsLiteralNotShell — ① argv 每格原样进程序，元字符不被解释。
func TestChatZergArgvIsLiteralNotShell(t *testing.T) {
	t.Setenv("ZERG_BIN", fakeZergRecorder(t))
	wd := t.TempDir()
	marker := filepath.Join(wd, "pwned-by-argv")
	// 一格之内塞满「若被 shell 解释就会执行/改写」的形态
	evil := `a; touch ` + marker + ` && echo "$(touch ` + marker + `2)" 'q' | cat > ` + marker + `3`

	res := ExecuteChatTool(ZergCmdToolName,
		map[string]any{"argv": []any{"zerg", "web", "search", evil}}, wd)
	if res.Error != "" {
		t.Fatalf("结构化 argv 不该被拒执：%s", res.Error)
	}
	// 逐字命中：整串就是**一格**
	if !strings.Contains(res.Content, "ARG3|"+evil+"\n") {
		t.Fatalf("argv 第 3 格没有被原样传给程序（实得：%.400q）", res.Content)
	}
	if strings.Contains(res.Content, "ARG4|") {
		t.Errorf("元字符被切成了多格（argv 又被当命令串解释了）：%.400q", res.Content)
	}
	// 物证：若发生过 shell 解释，这三个件必被创建
	for _, m := range []string{marker, marker + "2", marker + "3"} {
		if _, err := os.Stat(m); err == nil {
			t.Fatalf("负控失败：%s 被创建 —— 输入被当命令执行了", m)
		}
	}
}

// TestChatZergStdinFileIsVerbatimData — ② 盘上文件按字节进 stdin（替代 `cat x |`）。
func TestChatZergStdinFileIsVerbatimData(t *testing.T) {
	t.Setenv("ZERG_BIN", fakeZergRecorder(t))
	wd := t.TempDir()
	marker := filepath.Join(wd, "pwned-by-stdin")
	payload := "line1; touch " + marker + "\n" +
		"$(touch " + marker + "2)\n" +
		"`touch " + marker + "3`\n" +
		"quoted \"double\" and 'single'\n" +
		"patch [{\"old\":\"a; b\",\"new\":\"x && y\"}]\n"
	src := filepath.Join(wd, "payload.go")
	if err := os.WriteFile(src, []byte(payload), 0o644); err != nil {
		t.Fatal(err)
	}
	res := ExecuteChatTool(ZergCmdToolName,
		map[string]any{"argv": []any{"zerg", "fs", "write", "x", "-"}, "stdin_file": src}, wd)
	if res.Error != "" {
		t.Fatalf("stdin_file 不该被拒执：%s", res.Error)
	}
	for _, want := range []string{
		"ARG1|fs", "ARG2|write", "ARG3|x", "ARG4|-",
		"STDIN|line1; touch " + marker,
		"$(touch " + marker + "2)",
		"`touch " + marker + "3`",
		"\"double\" and 'single'",
		`[{"old":"a; b","new":"x && y"}]`,
		"STDIN-END",
	} {
		if !strings.Contains(res.Content, want) {
			t.Errorf("stdin 内容没有原样到达（缺 %q）：%.500q", want, res.Content)
		}
	}
	for _, m := range []string{marker, marker + "2", marker + "3"} {
		if _, err := os.Stat(m); err == nil {
			t.Fatalf("负控失败：%s 被创建 —— stdin 文本被当命令解释了", m)
		}
	}
}

// TestChatZergCwdIsStructured — ③ 结构化工作目录生效（路径带空格/分号也照用）。
func TestChatZergCwdIsStructured(t *testing.T) {
	t.Setenv("ZERG_BIN", fakeZergRecorder(t))
	wd := t.TempDir()
	sub := filepath.Join(wd, "core; touch nope 'x'")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	res := ExecuteChatTool(ZergCmdToolName,
		map[string]any{"argv": []any{"zerg", "version"}, "cwd": sub}, wd)
	if res.Error != "" {
		t.Fatalf("cwd 不该被拒执：%s", res.Error)
	}
	want, _ := filepath.EvalSymlinks(sub)
	got := ""
	for _, line := range strings.Split(res.Content, "\n") {
		if strings.HasPrefix(line, "CWD|") {
			got = strings.TrimPrefix(line, "CWD|")
		}
	}
	gotReal, _ := filepath.EvalSymlinks(got)
	if gotReal != want {
		t.Fatalf("子进程工作目录没换过去：实得 %q（want %q）\n%.300q", got, want, res.Content)
	}
}

// TestChatZergStringFormStillRefusesShell — ④ 负控：老写法（管道 / cd &&）仍旧 rc=2，一个字不放宽。
func TestChatZergStringFormStillRefusesShell(t *testing.T) {
	t.Setenv("ZERG_BIN", fakeZergRecorder(t))
	for _, cmd := range []string{
		"cat /tmp/x.go | zerg fs write core/x.go --yes",
		"cd core && zerg build",
		"zerg version; zerg help",
		"zerg version && zerg help",
	} {
		res := ExecuteChatTool(ZergCmdToolName, map[string]any{"command": cmd}, t.TempDir())
		if res.Error == "" {
			t.Errorf("%q 应被拒执（rc=2），实得 content=%.160q", cmd, res.Content)
			continue
		}
		if !strings.Contains(res.Error, "rc=2") || !strings.Contains(res.Error, "对话只能用虫族命令") {
			t.Errorf("%q 的拒执文案不符：%q", cmd, res.Error)
		}
	}
}

// TestChatZergStructuredArgvIsNotBackdoor — ⑤ 负控：结构化 argv 的形态校验，一格都不放过。
func TestChatZergStructuredArgvIsNotBackdoor(t *testing.T) {
	t.Setenv("ZERG_BIN", fakeZergRecorder(t))
	wd := t.TempDir()
	bad := []struct {
		name string
		args map[string]any
	}{
		{"首格非 zerg", map[string]any{"argv": []any{"bash", "-c", "ls"}}},
		{"首格是路径", map[string]any{"argv": []any{"./zerg", "version"}}},
		{"argv 不是数组", map[string]any{"argv": "zerg version"}},
		{"argv 空格内非字符串", map[string]any{"argv": []any{"zerg", 42}}},
		{"argv 空数组", map[string]any{"argv": []any{}}},
		{"argv 与 command 同给", map[string]any{"argv": []any{"zerg", "version"}, "command": "zerg help"}},
		{"两者都空", map[string]any{}},
	}
	for _, c := range bad {
		res := ExecuteChatTool(ZergCmdToolName, c.args, wd)
		if res.Error == "" {
			t.Errorf("%s：应拒执，实得 content=%.160q", c.name, res.Content)
			continue
		}
		if !strings.Contains(res.Error, "rc=2") {
			t.Errorf("%s：拒执文案缺 rc=2：%q", c.name, res.Error)
		}
	}
}

// TestChatGateCoversStructuredArgv — ⑤-b 结构化 argv 走 ChatGate 的**同一道**门（不是后门）。
func TestChatGateCoversStructuredArgv(t *testing.T) {
	g := &ChatGate{}
	mk := func(args map[string]any) string {
		b, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	blocked := []struct {
		name string
		args map[string]any
	}{
		{"危险命令 rm -rf /", map[string]any{"argv": []any{"zerg", "rm", "-rf", "/"}}},
		{"凭据件 .env", map[string]any{"argv": []any{"zerg", "cat", ".env"}}},
		{"首格非 zerg", map[string]any{"argv": []any{"bash", "-c", "ls"}}},
	}
	for _, c := range blocked {
		d, err := g.Check(ZergCmdToolName, mk(c.args), "chat")
		if err != nil {
			t.Fatalf("%s：Check 报错 %v", c.name, err)
		}
		if d.Action != "block" {
			t.Errorf("%s：结构化 argv 绕过了 ChatGate（action=%s）", c.name, d.Action)
		}
	}
	// 对照：分号在**一格**里只是数据 ⇒ 放行（若这里被拦，等于把「文本与命令分离」又揉回去了）
	d, err := g.Check(ZergCmdToolName, mk(map[string]any{"argv": []any{"zerg", "web", "search", "a; b"}}), "chat")
	if err != nil {
		t.Fatal(err)
	}
	if d.Action != "allow" {
		t.Errorf("一格里带分号的搜索词被当成注入拦了（action=%s）：%s", d.Action, d.Message)
	}
}

// TestZergCmdPropsDeclareStructured — schema 面必须把三枚结构化参数露给模型（不给就没人用）。
func TestZergCmdPropsDeclareStructured(t *testing.T) {
	props := zergCmdToolProps()
	for _, k := range []string{"command", "argv", "stdin_file", "cwd"} {
		if _, ok := props[k]; !ok {
			t.Errorf("参数 schema 缺 %q", k)
		}
	}
	argvProp, _ := props["argv"].(map[string]any)
	if argvProp["type"] != "array" {
		t.Errorf("argv 应是 array，实得 %v", argvProp["type"])
	}
	param := ChatZergToolParam()
	fn, _ := param["function"].(map[string]any)
	params, _ := fn["parameters"].(map[string]any)
	if req, _ := params["required"].([]string); len(req) != 0 {
		t.Errorf("required 应为空（command ｜ argv 二选一），实得 %v", req)
	}
	desc := zergCmdToolDesc
	for _, want := range []string{"stdin_file", "cwd", "argv"} {
		if !strings.Contains(desc, want) {
			t.Errorf("工具描述没点名 %q（模型不会知道这条路）", want)
		}
	}
}

// TestZergArgvParsesFromLooseText — 解析面也要认 argv（模型按新 schema 发数组，解析器不能只认字符串值）。
//
// 三态：① <tool_call> 标签里的 argv 数组 ⇒ 1 调用；
//
//	② 裸参数对象（无标签）里的 argv ⇒ 1 调用；
//	③ 负控：键不在面内（{"query":…}）⇒ 0 调用（不抢 doc_search 的活）。
func TestZergArgvParsesFromLooseText(t *testing.T) {
	face := soleToolFace([]map[string]any{ChatZergToolParam()})
	if face == nil {
		t.Fatal("唯一工具面取不到")
	}
	calls, _, _ := parseTextToolCalls(`先跑这个：
<tool_call>
{"argv":["zerg","web","search","a; b"]}
</tool_call>`, face)
	if len(calls) != 1 {
		t.Fatalf("标签里的 argv 数组没解出调用：%d", len(calls))
	}
	if argv, _ := calls[0].Args["argv"].([]any); len(argv) != 4 || argv[3] != "a; b" {
		t.Fatalf("argv 解出来不对：%#v", calls[0].Args)
	}

	calls, rest, broken := parseTextToolCalls(`跑：{"argv":["zerg","gap","ls"]}`, face)
	if len(calls) != 1 || broken {
		t.Fatalf("裸 argv 对象没解出调用（calls=%d broken=%v rest=%.80q）", len(calls), broken, rest)
	}

	calls, _, _ = parseTextToolCalls(`查：{"query":"别的工具的键"}`, face)
	if len(calls) != 0 {
		t.Fatalf("面外的键不该被认成 zerg 调用：%#v", calls[0].Args)
	}
}

// TestZergCwdStdinRefusals — 负控：结构化路径参数不许把「读不到 / 不在工作区 / 凭据件」放过去。
func TestZergCwdStdinRefusals(t *testing.T) {
	t.Setenv("ZERG_BIN", fakeZergRecorder(t))
	wd := t.TempDir()
	// 凭据件：即使盘上真有，也不许当 stdin 喂进去
	if err := os.WriteFile(filepath.Join(wd, ".env"), []byte("TOKEN=x"), 0o600); err != nil {
		t.Fatal(err)
	}
	bad := []struct {
		name string
		args map[string]any
	}{
		{"stdin_file 是凭据件", map[string]any{"argv": []any{"zerg", "fs", "write", "x", "-"}, "stdin_file": ".env"}},
		{"stdin_file 不存在", map[string]any{"argv": []any{"zerg", "version"}, "stdin_file": "no-such-file"}},
		{"cwd 不存在", map[string]any{"argv": []any{"zerg", "version"}, "cwd": "no-such-dir"}},
		{"cwd 出工作区", map[string]any{"argv": []any{"zerg", "version"}, "cwd": "/etc"}},
	}
	for _, c := range bad {
		res := ExecuteChatTool(ZergCmdToolName, c.args, wd)
		if res.Error == "" {
			t.Errorf("%s：应拒执，实得 content=%.160q", c.name, res.Content)
		}
	}
}

// TestChatZergArgvRealBinary — 结构化 argv 对**真** zerg 也走得通（不是只在假件上跑得通）。
func TestChatZergArgvRealBinary(t *testing.T) {
	if _, err := zergBinaryPath(); err != nil {
		t.Skipf("跳过（本机没有 zerg 可执行件）：%v", err)
	}
	res := ExecuteChatTool(ZergCmdToolName, map[string]any{"argv": []any{"zerg", "version"}}, ChatToolsWorkDir)
	if res.Error != "" {
		t.Fatalf("argv 形态真跑失败：%s", res.Error)
	}
	if !strings.HasPrefix(res.Content, "rc=0\n") || !strings.Contains(res.Content, "zerg 2.") {
		t.Errorf("argv 形态真跑读数不符：%.200q", res.Content)
	}
}
