package gateway

// D02（2026-11-06）正控+负控：`chat show … --full/--json/--out` 的工具回执**进模型上下文时**
// 仍会被 observation masking（compactor.go maskToolOutput，首尾 2400+1600）遮成
// 「中间省略 N 字符（原 M 字节）」—— CLI 直跑 33154 字节、蛋经工具只看到 4000 字节装的残片。
//
// 口径：遮罩只能听见 role=tool 的正文，意图在**它自己发出的命令行**里（assistant.tool_calls）
// ⇒ 按 tool_call_id 逐条配对豁免；普通大输出（`gap ls --all`）必须照旧被遮。
// 端到端那条走 handleRequest（真实入站处理函数 + 假子端），量的是**子端真收到的字节数**。

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// 造一条与 loopcore 实际形态同形的回执：assistant(tool_calls) + tool(tool_call_id)。
func maskBody(t *testing.T, callID, argsJSON, toolContent string) []byte {
	t.Helper()
	msgs := []map[string]interface{}{
		{"role": "user", "content": "读一下那个会话"},
		{"role": "assistant", "content": "", "tool_calls": []interface{}{
			map[string]interface{}{
				"id": callID, "type": "function",
				"function": map[string]interface{}{"name": "zerg", "arguments": argsJSON},
			},
		}},
		{"role": "tool", "tool_call_id": callID, "content": toolContent},
	}
	body, err := json.Marshal(map[string]interface{}{"messages": msgs})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func toolContentOf(t *testing.T, body []byte) string {
	t.Helper()
	var obj map[string]interface{}
	if err := json.Unmarshal(body, &obj); err != nil {
		t.Fatal(err)
	}
	msgs, _ := obj["messages"].([]interface{})
	if len(msgs) == 0 {
		t.Fatalf("请求体里没有 messages：%.200q", body)
	}
	last, _ := msgs[len(msgs)-1].(map[string]interface{})
	s, _ := last["content"].(string)
	return s
}

// 33154 字节 = 实测 `chat show <sid> --limit 20 --full` 的 CLI 直跑字节数（单行 JSON 形态，
// 走的正是 maskToolOutput 的字符窗分支——edge-node 那个「省略 9607 字符（原 13607 字节）」同源）。
func bigChatTranscript() string {
	const want = 33154
	head := "rc=0\n--- stdout ---\n[成功·33000字] <tool_response>\n"
	n := (want - len(head)) / len("逐字正文")
	s := head + strings.Repeat("逐字正文", n)
	return s + strings.Repeat("x", want-len(s))
}

func TestToolOutputVerbatimChatShowFullNotMasked(t *testing.T) {
	in := bigChatTranscript()
	if len(in) <= 4000 {
		t.Fatalf("样本太小（%d 字节），测不出遮罩", len(in))
	}
	if len(in) != 33154 {
		t.Fatalf("样本应恰为实测的 33154 字节，实得 %d", len(in))
	}
	body := maskBody(t, "call_full", `{"command":"zerg chat show chat_x --limit 20 --full"}`, in)
	trimRequestMessages(&body)
	if got := toolContentOf(t, body); got != in {
		t.Fatalf("`--full` 的回执被改了：%d 字节 ⇒ %d 字节（含省略记号=%v）",
			len(in), len(got), strings.Contains(got, "省略"))
	}
}

// argv 形态（`{"argv":[…]}`）必须同判——两种参数形态是同一个工具的两种写法。
func TestToolOutputVerbatimChatShowArgvFormNotMasked(t *testing.T) {
	in := bigChatTranscript()
	body := maskBody(t, "call_argv", `{"argv":["zerg","chat","show","chat_x","--json","content"]}`, in)
	trimRequestMessages(&body)
	if got := toolContentOf(t, body); got != in {
		t.Fatalf("argv 形态的 `--json` 回执被遮：%d ⇒ %d 字节", len(in), len(got))
	}
}

// --out 落盘档同属「看全」（只回路径＋字节数）——不许再被遮。
func TestToolOutputVerbatimChatShowOutNotMasked(t *testing.T) {
	in := bigChatTranscript()
	body := maskBody(t, "call_out", `{"command":"zerg chat show chat_x --out /tmp/s.txt"}`, in)
	trimRequestMessages(&body)
	if got := toolContentOf(t, body); got != in {
		t.Fatalf("`--out` 的回执被遮：%d ⇒ %d 字节", len(in), len(got))
	}
}

// ★ 负控：普通大输出照旧遮（豁免只给 chat show 的三枚旗标，不许一并放开）。
func TestToolOutputOrdinaryCommandStillMasked(t *testing.T) {
	in := bigChatTranscript()
	for _, args := range []string{
		`{"command":"zerg gap ls --all"}`,
		`{"command":"zerg chat show chat_x --limit 20"}`, // 裸 show：没点名要全文 ⇒ 仍遮
		`{"command":"zerg chat send chat_x --full"}`,     // 不是 show ⇒ 不开
	} {
		body := maskBody(t, "call_neg", args, in)
		trimRequestMessages(&body)
		got := toolContentOf(t, body)
		if len(got) >= len(in) || !strings.Contains(got, "省略") {
			t.Errorf("负控失守（%s）：%d ⇒ %d 字节，含省略记号=%v", args, len(in), len(got), strings.Contains(got, "省略"))
		}
	}
}

// 遮罩记号必须自带给得出手的看全/落盘指引（走不到豁免时的兜底面）。
func TestMaskMarkerCarriesOutGuidance(t *testing.T) {
	got := maskToolOutput(strings.Repeat("x", 20000))
	for _, want := range []string{"--full", "--out <件>"} {
		if !strings.Contains(got, want) {
			t.Errorf("遮罩记号缺指引 %q：%.160q", want, got)
		}
	}
}

// ★ 端到端（真实 handleRequest → 假子端）：量的是**子端实际收到的字节数**。
// 正控：`--full` 那一发逐字到子端（= CLI 直跑的 33154）；负控：`gap ls --all` 到子端仍是被遮的。
func TestGatewayForward_VerbatimChatShowKeepsAllBytes(t *testing.T) {
	t.Setenv("ZERG_EGG_PROFILE_DIR", t.TempDir())
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	up := newAuditUpstream(t)
	g := auditGateway(t, up, 524288, 262144)

	send := func(argsJSON string) string {
		t.Helper()
		body := maskBody(t, "call_e2e", argsJSON, bigChatTranscript())
		var obj map[string]interface{}
		if err := json.Unmarshal(body, &obj); err != nil {
			t.Fatal(err)
		}
		obj["model"] = auditTestModel
		obj["session_id"] = "d02-verbatim"
		b, err := json.Marshal(obj)
		if err != nil {
			t.Fatal(err)
		}
		before := up.calls()
		rec, logs := postAudit(t, g, "d02-verbatim", b)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s：应 200，实得 %d（body=%s）\n日志:\n%s", argsJSON, rec.Code, rec.Body.String(), logs)
		}
		if up.calls() != before+1 {
			t.Fatalf("%s：应转发到子端 1 次，实得 %d", argsJSON, up.calls()-before)
		}
		return toolContentOf(t, up.bodies[up.calls()-1])
	}

	in := bigChatTranscript()
	sentFull := send(`{"command":"zerg chat show chat_x --limit 20 --full"}`)
	if sentFull != in {
		t.Fatalf("`--full` 的工具回执在工具路径上被改：CLI 直跑 %d 字节 ⇒ 子端只收到 %d 字节（含省略记号=%v）",
			len(in), len(sentFull), strings.Contains(sentFull, "省略"))
	}
	sentOrd := send(`{"command":"zerg gap ls --all"}`)
	if len(sentOrd) >= len(in) || !strings.Contains(sentOrd, "省略") {
		t.Fatalf("负控失守：普通大输出没被遮（%d ⇒ %d 字节）", len(in), len(sentOrd))
	}
}
