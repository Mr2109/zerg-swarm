package chat

// fakebackend_forms_test.go — FakeBackend 的**五种必测形态**，一条一格。
//
// 守的是什么：对话客户端（ChatInfer）对上游的各种答复必须给出**可分辨**的结果 ——
// 正常轮要拿到正文、空正文要当场看出「零正文」（不是当失败、也不是当有内容）、
// 坏 JSON 要报解析失败（不静默当空）、流中途断要报「流读取失败」且已收正文不丢、
// 429 要原样报状态码且**下一次还能重新发**。
//
// 全部走本进程内的假引擎（`internal/testutil.FakeBackend`）：随机端口、不碰 8082、不连真网。
// 这是**回放**证据，不是「真引擎就是这么回」的证据 —— 后者归 ZERG_LIVE=1 的活体用例。

import (
	"context"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/testutil"
)

// fbEngineInfer — 造一个绑在假引擎上的 ChatInfer（卵档案隔离到临时目录，不读本机真实档案）。
// 注：本包已有 `fbInfer`（loopcore.Infer 函数桩，见 obs_behavior_test.go）—— 两者层次不同，
// 名字必须分开：这里是**真 HTTP** 走到假引擎，那里是进程内函数直接返回剧本。
func fbEngineInfer(t *testing.T, fb *testutil.FakeBackend) *ChatInfer {
	t.Helper()
	t.Setenv("ZERG_EGG_PROFILE_DIR", t.TempDir())
	return NewChatInfer(fb.URL(), "")
}

func fbMsgs() []map[string]any {
	return []map[string]any{{"role": "user", "content": "在吗"}}
}

// mustReq — 取最后一次请求并钉住「确实发到了假引擎的那个端点」。
func mustReq(t *testing.T, fb *testutil.FakeBackend) testutil.Request {
	t.Helper()
	req, ok := fb.LastRequest()
	if !ok {
		t.Fatalf("假引擎一次请求都没收到（用例本身失效）")
	}
	if req.Method != "POST" {
		t.Fatalf("方法应 POST，实际 %s", req.Method)
	}
	if req.Path != "/v1/chat/completions" {
		t.Fatalf("端点应 /v1/chat/completions，实际 %s", req.Path)
	}
	if req.JSON == nil {
		t.Fatalf("请求体不是合法 JSON：%q", string(req.Raw))
	}
	return req
}

// 形态①：正常 200 —— 非流式与流式两条口都要拿到正文与收尾原因，且请求体可查。
func TestFakeBackendForm1Normal200(t *testing.T) {
	t.Run("非流式", func(t *testing.T) {
		fb := testutil.NewFakeBackend(t, testutil.ReplyOK("好"))
		ci := fbEngineInfer(t, fb)
		res, err := ci.Infer(context.Background(), "Qwen3.8-27B", "系统提示", fbMsgs())
		if err != nil {
			t.Fatalf("正常 200 不该失败：%v", err)
		}
		if res.Content != "好" || res.Finish != "stop" {
			t.Fatalf("正文/收尾原因错：content=%q finish=%q", res.Content, res.Finish)
		}
		req := mustReq(t, fb)
		if req.JSON["model"] != "Qwen3.8-27B" {
			t.Fatalf("请求体 model 错：%v", req.JSON["model"])
		}
		if req.JSON["stream"] != false {
			t.Fatalf("非流式口不该带 stream=true：%v", req.JSON["stream"])
		}
		msgs, _ := req.JSON["messages"].([]any)
		if len(msgs) != 2 {
			t.Fatalf("messages 应是 system+user 两条，实际 %d：%v", len(msgs), req.JSON["messages"])
		}
		t.Logf("① 非流式：content=%q finish=%q 请求体=%d 字节 stream=%v", res.Content, res.Finish, len(req.Raw), req.JSON["stream"])
	})
	t.Run("流式", func(t *testing.T) {
		fb := testutil.NewFakeBackend(t, testutil.ReplySSE("好"))
		ci := fbEngineInfer(t, fb)
		res, err := ci.InferStream(context.Background(), "Qwen3.8-27B", "系统提示", fbMsgs(), nil)
		if err != nil {
			t.Fatalf("正常 SSE 不该失败：%v", err)
		}
		if res.Content != "好" || res.Finish != "stop" {
			t.Fatalf("流式正文/收尾原因错：content=%q finish=%q", res.Content, res.Finish)
		}
		req := mustReq(t, fb)
		if req.JSON["stream"] != true {
			t.Fatalf("流式口必须带 stream=true：%v", req.JSON["stream"])
		}
		t.Logf("① 流式：content=%q finish=%q 请求体=%d 字节", res.Content, res.Finish, len(req.Raw))
	})
}

// 形态②：空 content —— 200 + 合法 JSON，但正文是空串：必须**成功返回**且正文确实为零。
func TestFakeBackendForm2EmptyContent(t *testing.T) {
	fb := testutil.NewFakeBackend(t, testutil.ReplyEmptyContent())
	ci := fbEngineInfer(t, fb)
	res, err := ci.Infer(context.Background(), "Qwen3.8-27B", "系统提示", fbMsgs())
	if err != nil {
		t.Fatalf("空正文是**合法**应答，不该报错：%v", err)
	}
	if res == nil {
		t.Fatalf("空正文也该有结果对象")
	}
	if res.Content != "" || res.Reasoning != "" {
		t.Fatalf("正文/思考应为空，实际 content=%q reasoning=%q", res.Content, res.Reasoning)
	}
	if len(res.ToolCalls) != 0 {
		t.Fatalf("空正文不得被猜成工具调用，实际 %d 条", len(res.ToolCalls))
	}
	req := mustReq(t, fb)
	if req.JSON["messages"] == nil {
		t.Fatalf("请求体缺 messages：%v", req.JSON)
	}
	t.Logf("② 空 content：err=nil content=%q reasoning=%q toolcalls=%d", res.Content, res.Reasoning, len(res.ToolCalls))
}

// 形态③：坏 JSON —— 200 但响应体截断在 choices 中间：必须报「解析响应失败」，不许静默当空正文。
func TestFakeBackendForm3BadJSON(t *testing.T) {
	fb := testutil.NewFakeBackend(t, testutil.ReplyBadJSON())
	ci := fbEngineInfer(t, fb)
	res, err := ci.Infer(context.Background(), "Qwen3.8-27B", "系统提示", fbMsgs())
	if err == nil {
		t.Fatalf("坏 JSON 必须报错（否则「上游坏了」会被当成「模型没说话」），实际 res=%+v", res)
	}
	if !strings.Contains(err.Error(), "解析响应失败") {
		t.Fatalf("错误类型应指向解析失败，实际：%v", err)
	}
	_ = mustReq(t, fb) // 请求确实发出了（失败在响应侧，不在发送侧）
	t.Logf("③ 坏 JSON：err=%q", err.Error())
}

// 形态④：SSE 中途断开 —— 已吐出的正文保留，但**必须**报「流读取失败」（不是「流正常结束」）。
func TestFakeBackendForm4SSETruncated(t *testing.T) {
	const partial = "半截正文"
	fb := testutil.NewFakeBackend(t, testutil.ReplySSETruncated(partial))
	ci := fbEngineInfer(t, fb)
	res, err := ci.InferStream(context.Background(), "Qwen3.8-27B", "系统提示", fbMsgs(), nil)
	if err == nil {
		t.Fatalf("流被截断却报了成功（= 用户会看到半截话却以为说完了）：res=%+v", res)
	}
	if !strings.Contains(err.Error(), "流读取失败") {
		t.Fatalf("错误类型应指向流读取失败，实际：%v", err)
	}
	if res == nil || res.Content != partial {
		t.Fatalf("已收到的正文必须保留（不许丢），实际 %+v", res)
	}
	_ = mustReq(t, fb)
	t.Logf("④ SSE 截断：err=%q 已收正文=%q", err.Error(), res.Content)
}

// 形态⑤：429 限流 —— 原样报状态码与上游正文；**下一次请求还能重新发**（序列驱动）。
func TestFakeBackendForm5RateLimited429(t *testing.T) {
	fb := testutil.NewFakeBackend(t, testutil.ReplyRateLimited(), testutil.ReplyOK("第二次成功"))
	ci := fbEngineInfer(t, fb)

	_, firstErr := ci.Infer(context.Background(), "Qwen3.8-27B", "系统提示", fbMsgs())
	if firstErr == nil {
		t.Fatalf("429 必须报错")
	}
	if !strings.Contains(firstErr.Error(), "429") {
		t.Fatalf("错误里必须带状态码 429（限流要可分辨于「模型答坏了」），实际：%v", firstErr)
	}

	res, err := ci.Infer(context.Background(), "Qwen3.8-27B", "系统提示", fbMsgs())
	if err != nil {
		t.Fatalf("第二格是正常 200，不该再失败：%v", err)
	}
	if res.Content != "第二次成功" {
		t.Fatalf("第二格正文错：%q", res.Content)
	}
	if n := fb.RequestCount(); n != 2 {
		t.Fatalf("应恰好 2 次请求（序列两格各取一次），实际 %d", n)
	}
	if fb.Remaining() != 0 {
		t.Fatalf("两格都取完了，Remaining 应为 0，实际 %d", fb.Remaining())
	}
	t.Logf("⑤ 429：第 1 次 err=%q；第 2 次 content=%q；请求=%d 次", firstErr.Error(), res.Content, fb.RequestCount())
}

// 脚本驱动本身：序列按请求顺序取格、用完重复最后一格；请求体逐次留证；错端点 404。
func TestFakeBackendScriptDrivesSequence(t *testing.T) {
	fb := testutil.NewFakeBackend(t,
		testutil.ReplyOK("第一格"),
		testutil.ReplyRateLimited(),
	)
	ci := fbEngineInfer(t, fb)

	r1, err := ci.Infer(context.Background(), "Qwen3.8-27B", "sys-1", fbMsgs())
	if err != nil || r1.Content != "第一格" {
		t.Fatalf("第 1 格应为正常正文：res=%+v err=%v", r1, err)
	}
	if _, err := ci.Infer(context.Background(), "Qwen3.8-27B", "sys-2", fbMsgs()); err == nil {
		t.Fatalf("第 2 格是 429，必须失败")
	}
	// 第 3 次请求：序列用完 ⇒ 重复最后一格（429），且请求体仍被记下
	if _, err := ci.Infer(context.Background(), "Qwen3.8-27B", "sys-3", fbMsgs()); err == nil {
		t.Fatalf("序列用完应重复最后一格（429），却成功了")
	}

	reqs := fb.Requests()
	if len(reqs) != 3 {
		t.Fatalf("应记下 3 次请求，实际 %d", len(reqs))
	}
	for i, want := range []string{"sys-1", "sys-2", "sys-3"} {
		msgs, _ := reqs[i].JSON["messages"].([]any)
		if len(msgs) == 0 {
			t.Fatalf("第 %d 次请求缺 messages", i+1)
		}
		first, _ := msgs[0].(map[string]any)
		if first["content"] != want {
			t.Fatalf("第 %d 次请求的 system 提示应为 %q，实际 %v", i+1, want, first["content"])
		}
	}

	// 错端点 ⇒ 404（假引擎不假装什么都能答）
	fb.Path = "/v1/other"
	if _, err := ci.Infer(context.Background(), "Qwen3.8-27B", "sys-4", fbMsgs()); err == nil ||
		!strings.Contains(err.Error(), "404") {
		t.Fatalf("错端点应 404，实际：%v", err)
	}
}
