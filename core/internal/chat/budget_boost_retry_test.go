package chat

// budget_boost_retry_test.go —— 思考吃光额度 ⇒ **加额重试一次**（2026-12-09 Mr2109 拍）。
//
// 病：上游 `finish_reason=length` 且正文为空（思考把 max_tokens 全吃了）⇒ 这一轮白跑，
// lane 只会看到「推理溢出」。修：用 boost ctx 再发一发（总额度加倍、受 ctx/上限钳制），
// 成功才采纳并标 `budget_boosted`；仍空 ⇒ 照原样如实返回（不无限重试）。
//
// 三格判据：① 重试后拿到正文 ② 结果标 budget_boosted ③ 只发两次（不许死循环）。

import (
	"context"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/testutil"
)

func TestInferStream_BudgetBoostRetryOnce(t *testing.T) {
	fb := testutil.NewFakeBackend(t,
		// 第 1 发：只有收尾块、finish_reason=length、零正文（思考吃光）
		testutil.ReplySSEFrames(
			`{"choices":[{"delta":{},"finish_reason":"length"}]}`,
			"[DONE]",
		),
		// 第 2 发：正文 + stop
		testutil.ReplySSE("结论：完成。"),
	)
	inf := fbEngineInfer(t, fb)

	res, err := inf.InferStream(context.Background(), "qwen4-35b", "sys", fbMsgs(), nil)
	if err != nil {
		t.Fatalf("不该报错（重试应接住）：%v", err)
	}
	if strings.TrimSpace(res.Content) == "" {
		t.Fatalf("重试后必须有正文；实得 Finish=%q Content=%q", res.Finish, res.Content)
	}
	if !res.BudgetBoosted {
		t.Fatal("重试过的结果必须标 budget_boosted（否则事后查不出慢/贵的原因）")
	}
	if n := fb.RequestCount(); n != 2 {
		t.Fatalf("只允许重试一次（共 2 发），实得 %d 发", n)
	}
}

// 负控：两发都 length+空 ⇒ 不得无限重试，也不得假装有正文。
func TestInferStream_BudgetBoostGivesUpAfterOneRetry(t *testing.T) {
	emptyLen := testutil.ReplySSEFrames(
		`{"choices":[{"delta":{},"finish_reason":"length"}]}`,
		"[DONE]",
	)
	fb := testutil.NewFakeBackend(t, emptyLen, emptyLen, emptyLen)
	inf := fbEngineInfer(t, fb)

	res, err := inf.InferStream(context.Background(), "qwen4-35b", "sys", fbMsgs(), nil)
	if err != nil {
		t.Fatalf("收口不该报错：%v", err)
	}
	if res.BudgetBoosted {
		t.Fatal("两发都失败时不该标 budget_boosted（那是「重试成功」的标记）")
	}
	if n := fb.RequestCount(); n != 2 {
		t.Fatalf("必须恰好 2 发（一次原始 + 一次重试），实得 %d", n)
	}
}
