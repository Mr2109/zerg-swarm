package chat

import (
	"strings"
	"testing"
)

// TestStripMemoryContextBlockOnEgress —— P0-7 的判据：记忆块**不得随回复下发**。
//
// 病灶：`chat_memory_wire.go` 早就有围栏与 `StripMemoryContextBlock`，但**全仓零调用** ⇒
// 模型若把记忆块复述进正文，用户就会看到 `<memory-context>` 与召回内容。
// T1 把它接到了 `ChatInfer.Infer`（:662）与 `InferStream`（:889）两个出站口；本用例钉住剥法本身。
func TestStripMemoryContextBlockOnEgress(t *testing.T) {
	block := MemContextOpenTag + "\n" + MemContextNotice + "\n用户偏好：回答要短。\n" + MemContextCloseTag

	cases := []struct {
		name string
		in   string
		want string
	}{
		{"整段剥掉", "答复如下：\n" + block + "\n完毕。", "答复如下：\n\n完毕。"},
		{"孤立开标签也清", "前文" + MemContextOpenTag + "后文", "前文后文"},
		{"孤立闭标签也清", "前文" + MemContextCloseTag + "后文", "前文后文"},
		{"普通正文不动", "这是正常回答，没有任何标签。", "这是正常回答，没有任何标签。"},
		{"空串安全", "", ""},
	}
	for _, c := range cases {
		got := StripMemoryContextBlock(c.in)
		if got != c.want {
			t.Errorf("[%s] 剥后不符\n  入: %q\n 得: %q\n 应: %q", c.name, c.in, got, c.want)
		}
		if strings.Contains(got, MemContextOpenTag) || strings.Contains(got, MemContextCloseTag) {
			t.Errorf("[%s] 结果里仍残留围栏标签: %q", c.name, got)
		}
	}

	// 关键：记忆正文里的内容也必须一起消失（不是只删标签）
	if out := StripMemoryContextBlock("A" + block + "B"); strings.Contains(out, "用户偏好") {
		t.Fatalf("块内正文未被剥掉：%q", out)
	}
}
