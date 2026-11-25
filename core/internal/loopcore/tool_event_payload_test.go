package loopcore

import (
	"errors"
	"testing"
)

// TestToolEventPayloadHasErrorFields —— `tool` 事件必须带 rc / error / exit_code（B1 治本判据）。
//
// 病态：事件里只有 name/args/result ⇒ 工具"失败"与"成功"长得一模一样，
// S1「连续出错」只能靠同名同参数猜 = 编证据（违反"无证据不落库"）。
// 实测样本：某会话同一条命令连续 7 次 rc=1（件不存在），事件面完全看不出来。
func TestToolEventPayloadHasErrorFields(t *testing.T) {
	// 成功
	ok := toolEventPayload("zerg", `{"action":"show"}`, "文件内容", nil)
	if ok["rc"] != 0 {
		t.Fatalf("成功应 rc=0，实际 %v", ok["rc"])
	}
	if ok["exit_code"] != 0 {
		t.Fatalf("成功应 exit_code=0，实际 %v", ok["exit_code"])
	}
	if e, _ := ok["error"].(string); e != "" {
		t.Fatalf("成功不该带 error，实际 %q", e)
	}

	// 失败
	fail := toolEventPayload("zerg", `{"action":"show"}`, "件不在", errors.New("exit status 1"))
	if fail["rc"] != 1 {
		t.Fatalf("失败应 rc=1，实际 %v", fail["rc"])
	}
	if fail["exit_code"] != -1 {
		t.Fatalf("未知退码应为 -1（不得与成功 0 混），实际 %v", fail["exit_code"])
	}
	if e, _ := fail["error"].(string); e == "" {
		t.Fatal("失败必须带 error 文本 —— 没有它，detector 判不出「同错误同参数」的卡死")
	}

	// 结果截断仍在（不能因为补字段把 result 放开）
	long := toolEventPayload("zerg", "", string(make([]rune, 2000)), nil)
	if s, _ := long["result"].(string); len([]rune(s)) > 320 {
		t.Fatalf("result 仍应截断到 ~300 字，实际 %d 字", len([]rune(s)))
	}
}
