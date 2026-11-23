package subsession

import (
	"fmt"
)

// Ref 描述一条会话的挂载关系。
//
// 两级对话结构：主对话（kind=main，唯一）挂载多个子对话（kind=sub）。
// 子对话必须挂到一条 main 上，且不许再套子对话（深度只有 2 级）。
type Ref struct {
	ID     string
	Kind   string
	Parent string // parent_session_id
}

// Validate 校验一条会话挂载关系是否符合两级约束。
//
// 规则：
//  1. Kind 不在 main|sub 闭集内 ⇒ 错（错误文案含闭集）。
//  2. Kind==main 且 Parent!="" ⇒ 错（主对话不许挂父）。
//  3. Kind==sub 且 Parent=="" ⇒ 错（子对话必须挂主对话）。
//  4. Kind==sub：lookup(Parent) 找不到 ⇒ 错（错误文案含 Parent 值）。
//  5. 父的 Kind!=main ⇒ 错（不许子套子）。
//  6. 父再有自己的 Parent ⇒ 错（深度只有 2 级）。
func Validate(r Ref, lookup func(id string) (Ref, bool)) error {
	switch r.Kind {
	case "main":
		if r.Parent != "" {
			return fmt.Errorf("主对话（ID=%s）不许挂父：Parent 应为空，实为 %q", r.ID, r.Parent)
		}
		return nil
	case "sub":
		if r.Parent == "" {
			return fmt.Errorf("子对话（ID=%s）必须挂主对话：Parent 不能为空", r.ID)
		}
		parent, ok := lookup(r.Parent)
		if !ok {
			return fmt.Errorf("子对话（ID=%s）的父会话不存在：Parent=%q", r.ID, r.Parent)
		}
		if parent.Kind != "main" {
			return fmt.Errorf("子对话（ID=%s）不许套子对话：父会话（ID=%s）Kind=%q 不是 main", r.ID, parent.ID, parent.Kind)
		}
		if parent.Parent != "" {
			return fmt.Errorf("子对话（ID=%s）深度超出 2 级：父会话（ID=%s）还有父 Parent=%q", r.ID, parent.ID, parent.Parent)
		}
		return nil
	default:
		return fmt.Errorf("非法 Kind=%q：只接受闭集 {main,sub}", r.Kind)
	}
}
