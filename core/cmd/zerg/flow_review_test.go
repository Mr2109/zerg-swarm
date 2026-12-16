// flow_review_test.go —— `flow review` 的解析判据（T6c）。
//
// 真机踩过的三坑，各一格：
//
//	① 思考流里写下了 JSON 头 ⇒ reasoning 尾 + content 头接起来才是完整 JSON（✗ 加分隔符）
//	② 证据引用写成 `§1 版本与身份`，喂料件标题是 `## 1 版本与身份` ⇒ 要认编号，✗ 要求逐字相同
//	③ 交白卷 / 不是 JSON ⇒ 一律 unparsed（✗ 猜）
//
// 外加一格负控：假证据（指向不存在的节）必须被打回 unparsed。
package main

import (
	"strings"
	"testing"
)

const feedForReview = "# 喂料件\n\n## 1 版本与身份\n- 计划件：x\n\n## 3 过程账\n- 无回执\n\n## 4 机检判词（0 条）\n- 均未报红\n"

// ① 正常 JSON。
func TestFlowReviewParse_OK(t *testing.T) {
	r, note := flowReviewParse(`{"verdict":"need_more","reasons":["缺回执"],"evidence_refs":["§3 过程账"]}`, feedForReview)
	if note != "" {
		t.Fatalf("合法 JSON 被判：%s", note)
	}
	if r.Verdict != planReviewNeedMore {
		t.Fatalf("verdict=%s", r.Verdict)
	}
}

// ② 思考流 + 正文拼接（零分隔）—— 头在 reasoning 尾、尾巴在 content 头。
func TestFlowReviewParse_SplitAcrossReasoning(t *testing.T) {
	full := `{"verdict":"reject","reasons":["自相矛盾"],"evidence_refs":["§4"]}`
	cut := strings.Index(full, `["自相矛盾`) + 2
	reply := full[:cut] + full[cut:] // 拼接后必须逐字还原
	r, note := flowReviewParse(reply, feedForReview)
	if note != "" {
		t.Fatalf("拼接后的 JSON 被判：%s", note)
	}
	if r.Verdict != planReviewReject {
		t.Fatalf("verdict=%s", r.Verdict)
	}
}

// ③ 交白卷 / 非 JSON ⇒ unparsed，且必须给出人面原因。
func TestFlowReviewParse_BlankAndGarbage(t *testing.T) {
	for _, in := range []string{"", "   ", "我觉得这份计划还行。", "```json\n{\"verdict\":\"approve\"}\n```x"} {
		r, note := flowReviewParse(in, feedForReview)
		if note == "" {
			t.Fatalf("输入 %q 没被拒", in)
		}
		if r.Verdict != planReviewUnparsed {
			t.Fatalf("输入 %q 落成了 %s", in, r.Verdict)
		}
	}
}

// ④ 负控：证据指向喂料件里不存在的节 ⇒ 整份作废（比空输出更危险的一态）。
func TestFlowReviewParse_FakeRefVoids(t *testing.T) {
	r, note := flowReviewParse(`{"verdict":"approve","reasons":["看起来没问题"],"evidence_refs":["§9 不存在的一节"]}`, feedForReview)
	if note == "" || r.Verdict != planReviewUnparsed {
		t.Fatalf("假证据竟然通过：verdict=%s note=%q", r.Verdict, note)
	}
}

// ⑤ 逐字写法与编号写法都要认（放宽不能放宽成"什么都算"）。
func TestFlowRefFound(t *testing.T) {
	cases := map[string]bool{
		"§1 版本与身份": true,
		"1 版本与身份":  true,
		"§3":       true,
		"步 1":      false, // 喂料件里没有「步 1」这一节（本例无步）
		"§9 不存在":   false,
	}
	for ref, want := range cases {
		if got := flowRefFound(ref, feedForReview); got != want {
			t.Fatalf("flowRefFound(%q)=%v，期望 %v", ref, got, want)
		}
	}
}
