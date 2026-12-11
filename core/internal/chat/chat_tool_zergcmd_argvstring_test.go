package chat

// chat_tool_zergcmd_argvstring_test.go —— GAP-20261108（实测 chat_20261108_023859_76a39f）
//
// 病象：模型把 argv 填成「整个数组的 JSON 字符串」
//       {"argv":"[\"zerg\",\"code\",\"show\",\"x.go\"]"}
// 旧行为：判词只写「实得 string」⇒ 它连撞三次同一形态，整轮报废（只交过程草稿）。
// 现行为：① 内容是合法 JSON 数组 ⇒ 按数组解析（无歧义，不是修补瞎猜）
//         ② 内容不是数组 ⇒ 判词点名「去掉最外层那对引号」，给可照抄正解。

import (
	"strings"
	"testing"
)

func TestZergCmdArgvFromListAcceptsJSONStringEncodedArray(t *testing.T) {
	argv, why := zergCmdArgvFromList(`["zerg", "code", "show", "core/cmd/zerg/helpfind_find.go"]`)
	if why != "" {
		t.Fatalf("数组的 JSON 字符串应被按数组解析，却被拒：%s", why)
	}
	want := []string{"zerg", "code", "show", "core/cmd/zerg/helpfind_find.go"}
	if len(argv) != len(want) {
		t.Fatalf("格数不符：得 %d 格 %v", len(argv), argv)
	}
	for i := range want {
		if argv[i] != want[i] {
			t.Fatalf("第 %d 格不符：得 %q 期望 %q", i, argv[i], want[i])
		}
	}
}

func TestZergCmdArgvFromListStringRefusalTeachesNextStep(t *testing.T) {
	_, why := zergCmdArgvFromList(`zerg code show x.go`)
	if why == "" {
		t.Fatal("非数组字符串必须拒执（不能靠空格切分猜命令）")
	}
	for _, want := range []string{"数组", "去掉最外层"} {
		if !strings.Contains(why, want) {
			t.Fatalf("判词必须教下一步（缺 %q）：%s", want, why)
		}
	}
}
