package loopcore

import "testing"

// 预算分池的牙（2026-11-29 · 设计稿 v0.3 §4.9）。
//
// 要守住的是一条不对称：
//
//	只读（read / code show / code find / grep）⇒ **不记账**（记账只饿死采集，不防空转）
//	写类（write_file / zerg fs write / dev edit）⇒ **记账**（真空转的形态是「反复写不进去」）
//
// 为什么这条必须钉死：2026-11-28 夜四路对话全部零写盘，全部撞 turn_tool_budget_exhausted。
// 根因就是只读回执也记账 —— 模型「先看骨架、再取片段」两步就把 40000 吃光，
// 还没动手就被迫收口。要修那个 bug 的模型，被那个 bug 卡死（路3 自述原话）。
func TestShouldChargeTurnBudget_ReadOnlyNotCharged(t *testing.T) {
	readOnly := []struct {
		name string
		args map[string]any
		why  string
	}{
		{"read", map[string]any{"path": "x.go"}, "读文件：幂等、无副作用"},
		{"read_file", map[string]any{"path": "x.go"}, "同上（Hermes 侧工具名）"},
		{"grep", map[string]any{"pattern": "foo"}, "搜内容：幂等"},
		{"zerg", map[string]any{"command": "code show", "argv": []any{"x.go:795"}}, "取件口：本方案的命根子，绝不能记账"},
		{"zerg", map[string]any{"command": "code find", "argv": []any{"CurrentModel"}}, "符号检索：幂等"},
		{"zerg", map[string]any{"command": "gap show", "argv": []any{"GAP-1"}}, "只看账本：幂等"},
		{"zerg", map[string]any{"command": "agent ls"}, "看机器状态：幂等"},
	}
	for _, c := range readOnly {
		if shouldChargeTurnBudget(c.name, c.args) {
			t.Errorf("%s（%s）不该记账 —— 只读记账会把「先看再取」两步饿死，正是四路 0 写盘的病根", c.name, c.why)
		}
	}
}

func TestShouldChargeTurnBudget_WriteCharged(t *testing.T) {
	writes := []struct {
		name string
		args map[string]any
		why  string
	}{
		{"write_file", map[string]any{"path": "x.go"}, "写文件：有副作用"},
		{"patch_file", map[string]any{}, "打补丁：有副作用"},
		{"fs_write", map[string]any{}, "写面工具"},
		{"edit", map[string]any{}, "编辑"},
		{"zerg", map[string]any{"command": "fs write", "argv": []any{"--file", "x"}}, "zerg 的写面子命令"},
		{"zerg", map[string]any{"command": "dev edit", "argv": []any{"--file", "x"}}, "zerg 的写面子命令"},
		{"zerg", map[string]any{"command": "dev rollback", "argv": []any{"--session"}}, "回退也是改盘面"},
	}
	for _, c := range writes {
		if !shouldChargeTurnBudget(c.name, c.args) {
			t.Errorf("%s（%s）该记账 —— 写类不记账等于把真·空转的刹车拆了", c.name, c.why)
		}
	}
}

// 边界：zerg 的非写子命令不能被误判成写（否则又回到「取件也吃预算」）。
func TestShouldChargeTurnBudget_ZergNonWriteSubcommand(t *testing.T) {
	for _, cmd := range []string{"code show", "code find", "gap ls", "doctor", "help"} {
		args := map[string]any{"command": cmd, "argv": []any{"x"}}
		if shouldChargeTurnBudget("zerg", args) {
			t.Errorf("zerg %s 是只读子命令，被误判成写类 ⇒ 取件又吃预算", cmd)
		}
	}
}

// args 为 nil 时不许 panic（真机上工具可能不带参数）。
func TestShouldChargeTurnBudget_NilArgs(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("args=nil 时 panic：%v", r)
		}
	}()
	_ = shouldChargeTurnBudget("zerg", nil)
	_ = shouldChargeTurnBudget("read", nil)
}
