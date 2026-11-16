// t1b_session_flag_test.go —— T1b：`task submit --session <会话id>` 的下发体逐格自检。
//
// 判据：给了 ⇒ 体里有 "session_id"；没给 ⇒ 一个字节都不出现（「缺失」与「空值」是两件事）。
package main

import (
	"strings"
	"testing"
)

// TestTaskSubmitBodyCarriesSession —— 下发体逐格：带它 / 不带它。
func TestTaskSubmitBodyCarriesSession(t *testing.T) {
	const sid = "chat_20261101_000000_abcdef"

	// 正控：给了 --session ⇒ 体里带该会话 id
	with := &invocation{desc: "x", session: sid}
	body, err := taskSubmitBody(with)
	if err != nil {
		t.Fatalf("taskSubmitBody(带 --session) 不该报错：%v", err)
	}
	if !strings.Contains(body, `"session_id":"`+sid+`"`) {
		t.Fatalf("下发体没带 session_id：%s", body)
	}

	// 负控：不给 ⇒ 体里没有该键
	without := &invocation{desc: "x"}
	body2, err := taskSubmitBody(without)
	if err != nil {
		t.Fatalf("taskSubmitBody(不给) 不该报错：%v", err)
	}
	if strings.Contains(body2, "session_id") {
		t.Fatalf("没给 --session 不该出现 session_id：%s", body2)
	}
}
