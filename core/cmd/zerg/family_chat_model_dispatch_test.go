// family_chat_model_dispatch_test.go —— `GAP-20261028-01` 的**派发层**牙（补 `family_chat_model_test.go` 够不着的那条缝）。
//
// 缺口原文（账上那一条）：「chat 族缺 model 子命令 …… `zerg chat model` 现读 rc=2 未知子命令」。
// 判据就是裸敲 `zerg chat model`。⇒ 本条钉的就是「在册 + 派得到」这两件事：
//
//	① 命令树解析 `chat model` ⇒ 命中 `ChatModel` 条、`run` 就是 `cmdChatModel`、位置参数上限 1；
//	② 真敲 `zerg chat model`（走与 `main()` 同一个 `run`）⇒ rc=2 且 `detail=missing_session`
//	   （= 已进 `cmdChatModel` 的会话选择闸），**不是** `not_a_chat_action`；
//	③ 负控：`zerg chat zzznotacommand` 仍 rc=2 + `not_a_chat_action` —— 证明 ② 那条判据真能分家。
//
// 为什么非要有这一格：`family_chat_model_test.go` 直调 `cmdChatModel`（绕开登记表与派发）⇒
// 把 `cmdtable_chat.go` 里 `chat model` 那一条删掉，它照样全绿；而用户敲 `zerg chat model`
// 会**回到缺口原文那一态**（族根吃参数 ⇒ `not_a_chat_action`）。本件补的正是这条缝。
//
// 落点：`package main`（够得着包级桥 `RunForTest = run`、`resolve`、`posArityCap`）。
// 零网络 / 零真账：状态目录指临时树，`chat model` 在会话选择闸就退（一个请求都不发）。
package main

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

// TestChatModelRegisteredInCommandTree —— ① 在册：解析得到 ChatModel，run 指到 cmdChatModel。
func TestChatModelRegisteredInCommandTree(t *testing.T) {
	c, rest := resolve([]string{"chat", "model"})
	if c == nil {
		t.Fatal("命令树解析不到 `chat model` ⇒ 派发会落到 chat 族根（`not_a_chat_action` = 缺口原文那一态）")
	}
	if len(rest) != 0 {
		t.Fatalf("`chat model` 应整条被命令树吃掉，实余位置参数 %v", rest)
	}
	if c.kind != "ChatModel" {
		t.Fatalf("kind 应为 ChatModel（包封/门面同源），实得 %q", c.kind)
	}
	if c.run == nil {
		t.Fatal("chat model 在册但 run 为空（有登记无实现）")
	}
	if reflect.ValueOf(c.run).Pointer() != reflect.ValueOf(cmdChatModel).Pointer() {
		t.Fatal("chat model 的 run 不是 cmdChatModel（登记表与实现脱钩）")
	}
	// 位置上限：`chat model <会话 id>` 至多一枚（多给 ⇒ posarity 闸 rc=2，不许静默吞）。
	n, variadic, ok := posArityCap(c)
	if !ok {
		t.Fatal("posarity 读不到 `chat model` 的上限（dispatch 会退 8）")
	}
	if variadic || n != 1 {
		t.Fatalf("`chat model` 位置上限应为 1（非变长），实得 cap=%d variadic=%v", n, variadic)
	}
	// 读面四格 + 写面两格：缺口要的「模型 / 机器 / 时间 / 能不能路由」得从 `--json` 取得到。
	for _, f := range []string{"session_id", "model", "machine", "updated_at", "routable", "changed"} {
		found := false
		for _, got := range c.fields {
			if got == f {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("`--json` 字段表缺 %q（现表：%v）", f, c.fields)
		}
	}
}

// TestChatModelBareRunsActionNotUnknown —— ② 裸敲：rc=2 **但** detail=missing_session（已进动作）。
func TestChatModelBareRunsActionNotUnknown(t *testing.T) {
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	var out, errb bytes.Buffer
	rc := RunForTest([]string{"chat", "model"}, &out, &errb)
	if rc != 2 {
		t.Fatalf("裸 `zerg chat model`（缺会话）应 rc=2，实得 %d\nstdout=%s\nstderr=%s", rc, out.String(), errb.String())
	}
	err := errb.String()
	if !strings.Contains(err, "missing_session") {
		t.Fatalf("应停在「缺会话」（detail=missing_session），实得 stderr=%q", err)
	}
	if strings.Contains(err, "not_a_chat_action") {
		t.Fatalf("仍报 not_a_chat_action ⇒ 动作没派发到（缺口原文那一态）\nstderr=%q", err)
	}
}

// TestChatBogusActionStillNotAChatAction —— ③ 负控：②的判据不是恒真。
func TestChatBogusActionStillNotAChatAction(t *testing.T) {
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	var out, errb bytes.Buffer
	rc := RunForTest([]string{"chat", "zzznotacommand"}, &out, &errb)
	if rc != 2 {
		t.Fatalf("未知名应 rc=2，实得 %d", rc)
	}
	if !strings.Contains(errb.String(), "not_a_chat_action") {
		t.Fatalf("负控失效：未知名没报 not_a_chat_action，stderr=%q", errb.String())
	}
}
