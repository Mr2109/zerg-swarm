package api

import "testing"

// TestInferKind —— 四类描述各一条断言（实现/核查/待拍/缺省空）。
func TestInferKind(t *testing.T) {
	cases := []struct {
		desc string
		want string
	}{
		{"实现任务派发入口的 kind 回填", "实现"},
		{"修复 handlers.go 的解析错误", "实现"},
		{"补齐缺口账的销案记录", "实现"},
		{"调研 zerg 命令树的覆盖情况", "核查"},
		{"量化各闸的通过率并出报告", "核查"},
		{"待拍：是否开源公开镜像", "核查"}, // 「待拍」不在 zdb.TaskKinds 闭集 ⇒ 归入核查
		{"须人拍：判据阈值档位", "核查"},
		{"随便写点什么", ""},
	}
	for _, c := range cases {
		if got := inferKind(c.desc); got != c.want {
			t.Errorf("inferKind(%q) = %q, want %q", c.desc, got, c.want)
		}
	}
}

