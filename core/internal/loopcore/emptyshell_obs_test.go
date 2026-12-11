package loopcore

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// 判据（空壳 tool_calls 教学任务的 ③ 观测面）：
//
// 病：模型发一整轮 name/参数全空的 tool_calls ⇒ 既不执行也不告警，模型到死不知道自己发了空调用。
// ①② 早就做了（注入教学 + 只注入一次，run.go 空壳分支）。③ 观测此前缺失：
// 全仓 `empty_toolcalls` 零命中 ⇒ 退化频率无从统计。
//
// 这一格只钉观测本身：**空壳轮必须写出一条 kind=empty_toolcalls**，且 payload 带 round 与 nudged。

func TestEmptyShellEmitsObsEvent(t *testing.T) {
	var events []string
	shells := 0

	d := Deps{
		Events: func(name, payload string) {
			if name == "empty_toolcalls" {
				shells++
				events = append(events, payload)
			}
		},
		Infer: func(ctx context.Context, model, sysPrompt string, msgs []map[string]any,
			onDelta func(deltaType, text string), tools []map[string]any) (*Response, error) {
			// 造一个「空壳」轮：EmptyShells=true、ToolCalls 为空、正文给一段话
			return &Response{Content: "我这就去执行。", Finish: "stop", EmptyShells: true}, nil
		},
	}

	_ = Run(context.Background(), Config{}, "m", "你是助手", []map[string]any{
		{"role": "user", "content": "读一下那个文件"},
	}, d)

	if shells == 0 {
		t.Fatal("空壳轮没有写出 empty_toolcalls 事件 ⇒ 退化频率统计不到")
	}
	if shells > 2 {
		t.Errorf("空壳观测条数异常（%d 条）：同一轮重复发了？", shells)
	}

	var p map[string]any
	if err := json.Unmarshal([]byte(events[0]), &p); err != nil {
		t.Fatalf("payload 不是合法 JSON：%v（原文 %q）", err, events[0])
	}
	if _, ok := p["round"]; !ok {
		t.Errorf("payload 缺 round 格：%q", events[0])
	}
	if _, ok := p["nudged"]; !ok {
		t.Errorf("payload 缺 nudged 格（要能分辨「被提示过」与「首次发生」）：%q", events[0])
	}
}

// 非空壳轮不许发这条事件（✗ 把正常轮也算成退化）。
func TestNormalRoundEmitsNoEmptyShellEvent(t *testing.T) {
	shells := 0
	d := Deps{
		Events: func(name, payload string) {
			if name == "empty_toolcalls" {
				shells++
			}
		},
		Infer: func(ctx context.Context, model, sysPrompt string, msgs []map[string]any,
			onDelta func(deltaType, text string), tools []map[string]any) (*Response, error) {
			return &Response{Content: "好的。", Finish: "stop", EmptyShells: false}, nil
		},
	}
	_ = Run(context.Background(), Config{}, "m", "你是助手", []map[string]any{
		{"role": "user", "content": "在吗"},
	}, d)
	if shells != 0 {
		t.Errorf("正常轮发了 empty_toolcalls（%d 条）⇒ 误报", shells)
	}
	_ = strings.TrimSpace("")
}
