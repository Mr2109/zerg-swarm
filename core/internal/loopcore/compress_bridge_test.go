package loopcore

// compress_bridge_test.go — #11a 的判据：消息 ↔ Segment 的映射与锚点抽取。

import (
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/compress"
)

func TestMsgsToSegmentsRoundTrip(t *testing.T) {
	msgs := []map[string]any{
		{"role": "system", "content": "约束：不许 sudo"},
		// 真实的 tool 消息必带 tool_call_id（夹具此前缺 id，属不真实输入；
		// 缺 id 的 tool 消息现在会按约定降级成 user 文本，故补上）。
		{"role": "tool", "tool_call_id": "call_1", "content": "读取 core/x.go 成功；下一步执行 zerg gate run --fast"},
		{"role": "user", "content": "把 core/internal/chat/chat_store.go 里的字段改掉"},
	}

	segs := msgsToSegments(msgs)
	if len(segs) != len(msgs) {
		t.Fatalf("段数应等于消息数：want %d, got %d", len(msgs), len(segs))
	}
	if segs[0].Kind != compress.KindMemory {
		t.Errorf("system 应映射为 KindMemory，实得 %q", segs[0].Kind)
	}
	if segs[1].Kind != compress.KindObservation {
		t.Errorf("tool 应映射为 KindObservation，实得 %q", segs[1].Kind)
	}
	if segs[2].Kind != compress.KindTrajectory {
		t.Errorf("user 应映射为 KindTrajectory，实得 %q", segs[2].Kind)
	}
	for i, s := range segs {
		if s.Source != "loopcore" {
			t.Errorf("第 %d 段 Source 应为 loopcore，实得 %q", i, s.Source)
		}
		if s.Tokens != 0 {
			t.Errorf("第 %d 段 Tokens 应留 0（由 Apply 补），实得 %d", i, s.Tokens)
		}
	}

	// 锚点：文件路径与行首命令都要抽出来（这是「压缩不许丢证据」的落点）。
	if !hasAnchor(segs[1].Anchors, "core/x.go") {
		t.Errorf("工具输出里的文件路径 core/x.go 未进锚点：%v", segs[1].Anchors)
	}
	if !hasAnchorPrefix(segs[1].Anchors, "zerg gate run") {
		t.Errorf("工具输出里的命令 zerg gate run 未进锚点：%v", segs[1].Anchors)
	}
	if !hasAnchor(segs[2].Anchors, "core/internal/chat/chat_store.go") {
		t.Errorf("用户消息里的文件路径未进锚点：%v", segs[2].Anchors)
	}

	// 反向：Kind 能还原成 role。
	back := segmentsToMsgs(segs)
	if len(back) != len(msgs) {
		t.Fatalf("回程条数不符：want %d, got %d", len(msgs), len(back))
	}
	wantRoles := []string{"system", "tool", "user"}
	for i, w := range wantRoles {
		if got, _ := back[i]["role"].(string); got != w {
			t.Errorf("第 %d 条 role 应为 %q，实得 %q", i, w, got)
		}
	}
	if got, _ := back[1]["content"].(string); got != msgs[1]["content"] {
		t.Errorf("第 1 条内容回程不一致")
	}
}

// 非字符串 content 不能丢：序列化后仍要能进 Text。
func TestMsgsToSegmentsNonStringContent(t *testing.T) {
	msgs := []map[string]any{
		{"role": "tool", "content": map[string]any{"path": "core/y.go"}},
	}
	segs := msgsToSegments(msgs)
	if segs[0].Text == "" {
		t.Fatalf("非字符串 content 被吞成空串")
	}
	if !hasAnchor(segs[0].Anchors, "core/y.go") {
		t.Errorf("序列化后的路径未进锚点：%v", segs[0].Anchors)
	}
}

func hasAnchor(anchors []string, want string) bool {
	for _, a := range anchors {
		if a == want {
			return true
		}
	}
	return false
}

func hasAnchorPrefix(anchors []string, prefix string) bool {
	for _, a := range anchors {
		if strings.HasPrefix(a, prefix) {
			return true
		}
	}
	return false
}
