package agent

import "testing"

// readonly_code_family_test.go —— GAP-20261129-10 的牙（P0）。
//
// 病（2026-11-29 实测）：`agentReadOnlyZergVerbs` 是硬闭集，`code` 族 11 条动作只放行
// `show` / `find`。模型在只读会话里想「反查谁在调这个函数」「这行谁改的」「改前改后差什么」
// 时全都无工具可用 —— 实测一路只能用 `code find` 双正则拼调用点，还拼漏了 2 处。
//
// 这条测试锁两件事：
//   1. code 族其余 9 条只读动作必须放行
//   2. **旗标写在动词前面时也不能被误拒**（zergValueFlags 漏登记 flag ⇒ 旗标值被当成第二个动词）

func TestZergReadOnlyCodeFamilyAllowed(t *testing.T) {
	allow := []string{
		"zerg code callers CurrentModel",
		"zerg code blame core/internal/agent/exec.go:1569",
		"zerg code diff core/internal/agent/exec.go --stat",
		"zerg code json core/package.json name",
		"zerg code audit-readings --path core/internal/agent",
		"zerg code const-dup --path core/internal/agent",
		"zerg code denom-recount a.txt b.txt",
		"zerg code git-two-way --stat -- --shortstat",
		"zerg code py --limit 5",
	}
	for _, c := range allow {
		if !zergCommandIsReadOnly(c) {
			t.Errorf("应放行却拒了: %q", c)
		}
	}
}

// ★ 关键：旗标写在动词**前面**时，zergValueFlags 必须吃掉它的值，否则旗标值会被
// 当成第二个动词 ⇒ 前缀匹配失败 ⇒ 明明只读却被误拒。
func TestZergReadOnlyFlagBeforeVerb(t *testing.T) {
	cases := []string{
		"zerg code callers --path core/ CurrentModel",
		"zerg code callers --glob *.go CurrentModel",
		"zerg code find --path core/ --limit 5 CurrentModel",
		"zerg code show --path core/ exec.go",
		"zerg code json --json name core/package.json name",
		"zerg code py --root core/ --limit 5",
		"zerg code audit-readings --glob *.go --path core/",
	}
	for _, c := range cases {
		if !zergCommandIsReadOnly(c) {
			t.Errorf("旗标在前的只读命令被误拒了: %q（多半是 zergValueFlags 漏登记该旗标）", c)
		}
	}
}

// 反面：放行面扩大不许把写类也带进来。
func TestZergReadOnlyCodeFamilyStillDeniesWrites(t *testing.T) {
	deny := []string{
		"zerg code pack",
		"zerg fs write /tmp/x --content hi",
		"zerg dev edit --file x --from y",
		"zerg task submit --slice-id s1",
		"zerg code callers x; rm -rf /", // shell 元字符
		"zerg code callers ../../etc/x", // 路径穿越
	}
	for _, c := range deny {
		if zergCommandIsReadOnly(c) {
			t.Errorf("写类/危险命令不许放行: %q", c)
		}
	}
}
