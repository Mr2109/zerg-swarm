package loopcore

// compress_bridge_test.go — #11a 的判据：消息 ↔ Segment 的映射与锚点抽取。

import (
	"os"
	"path/filepath"
	"strconv"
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

// 工具结果的「来历」：桥接层必须把**件路径**带进 Source —— 折叠文案就靠它给出
// 可执行回指（路径 + offset）。
//
// 修前 Source 一律写死 "loopcore"：模型不再被假读数骗，但中段一律取不回来。
func TestBridgeToolSourceCarriesFilePath(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "big sample.go") // 件名带空格：回指要能自己加引号
	if err := os.WriteFile(p, []byte("package x\n"), 0o644); err != nil {
		t.Fatalf("写夹具件: %v", err)
	}
	cases := []struct{ name, cmd string }{
		{"work read 绝对件", "zerg work read --path '" + p + "' --offset 3 --limit 20"},
		{"work read 等号式", "zerg work read --path='" + p + "'"},
		{"code show 带行选择器", "zerg code show '" + p + ":12-40' --ctx 2"},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			msgs := []map[string]any{
				{"role": "user", "content": "读一下"},
				{"role": "assistant", "tool_call_id": "c1", "content": "{\"command\":" + strconv.Quote(c.cmd) + "}"},
				{"role": "tool", "tool_call_id": "c1", "content": "输出的头一段"},
			}
			segs := msgsToSegments(msgs)
			if segs[2].Source != p {
				t.Fatalf("Source 应带上真实件路径 %q，实得 %q", p, segs[2].Source)
			}
			if segs[1].Source != "loopcore" || segs[0].Source != "loopcore" {
				t.Fatalf("非工具段不该挂来历：assistant=%q user=%q", segs[1].Source, segs[0].Source)
			}
		})
	}
}

// 拿不到「件正文」的命令（work diff 输出是 hunk / 件已不在盘上 / 根本不是读面）
// ⇒ 只挂命令，✗ 不挂路径；连命令都拿不到 ⇒ 保持旧口径 "loopcore"。
func TestBridgeToolSourceFallsBackWithoutFilePath(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "gone.go")
	cases := []struct{ name, cmd, want string }{
		{
			"work diff 的输出不是件正文",
			"zerg work diff --file core/x.go --max-chars 8000",
			"cmd:zerg work diff --file core/x.go --max-chars 8000",
		},
		{
			"件不在盘上就不写路径",
			"zerg work read --path " + missing,
			"cmd:zerg work read --path " + missing,
		},
		{"非读面命令", "zerg gap ls --limit 5", "cmd:zerg gap ls --limit 5"},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			msgs := []map[string]any{
				{"role": "assistant", "tool_call_id": "c1", "content": "{\"command\":" + strconv.Quote(c.cmd) + "}"},
				{"role": "tool", "tool_call_id": "c1", "content": "输出的头一段"},
			}
			if got := msgsToSegments(msgs)[1].Source; got != c.want {
				t.Fatalf("Source 想 %q，实得 %q", c.want, got)
			}
		})
	}

	// 没有配对命令（模型直接说话 / 工具消息孤立）⇒ 不猜，退回旧口径。
	noCmd := []map[string]any{
		{"role": "assistant", "content": "我先读一下件"},
		{"role": "tool", "tool_call_id": "c9", "content": "输出的头一段"},
	}
	if got := msgsToSegments(noCmd)[1].Source; got != "loopcore" {
		t.Fatalf("没有命令却挂了来历：%q", got)
	}
}
