// Package placement 实现规则 25 的过程声明：主/子对话应落在不同机器，同卡不许同跑。
package placement

import "fmt"

// Machine 是一台物理机。Tier 越小越强。
type Machine struct {
	Name string
	Tier int
	Card string
	Busy bool
}

// Lane 是一条待分配的车道。PreferHighTier=true 为主对话。
type Lane struct {
	Name           string
	PreferHighTier bool
}

// Assign 是一次成功分配。
type Assign struct {
	Lane    string
	Machine string
	Why     string
}

// better 判断候选 c 是否优于当前 best（在满足所有排除条件后）。
// preferHigh=true 取 Tier 最小，否则取 Tier 最大；同 Tier 按 Name 字典序。
func better(c, cur *Machine, preferHigh bool) bool {
	if c.Tier != cur.Tier {
		if preferHigh {
			return c.Tier < cur.Tier
		}
		return c.Tier > cur.Tier
	}
	return c.Name < cur.Name
}

// Place 按 lanes 顺序逐条分配。
// 返回成功分配清单与未分配的车道名（按 lanes 顺序）。
//
// 选机规则（对每条车道）：
//  1. 排除已分配给其它车道的机器（主/子不同机）
//  2. 排除 Busy 的机器
//  3. 排除「卡已被先分配的车道占用」的机器（同卡不许同跑）
//  4. PreferHighTier=true 取 Tier 最小；否则取 Tier 最大
//  5. 同 Tier 按 Name 字典序（确定性）
func Place(lanes []Lane, ms []Machine) ([]Assign, []string) {
	assignedMachine := make(map[string]string) // machine.Name -> 已占用车道
	ownedCard := make(map[string]string)       // card -> 已占用车道

	var result []Assign
	var unassigned []string

	for _, lane := range lanes {
		var best *Machine
		for i := range ms {
			m := &ms[i]
			if m.Busy {
				continue
			}
			if _, taken := assignedMachine[m.Name]; taken {
				continue
			}
			if owner, ok := ownedCard[m.Card]; ok && owner != lane.Name {
				continue
			}
			if best == nil || better(m, best, lane.PreferHighTier) {
				best = m
			}
		}

		if best == nil {
			unassigned = append(unassigned, lane.Name)
			continue
		}

		assignedMachine[best.Name] = lane.Name
		ownedCard[best.Card] = lane.Name
		why := fmt.Sprintf("落档 %d 的空闲机 %s（%s）", best.Tier, best.Name, best.Card)
		if lane.PreferHighTier {
			why = "优先落在能力档最高的空闲机：" + why
		} else {
			why = "落到次档空闲机：" + why
		}
		result = append(result, Assign{Lane: lane.Name, Machine: best.Name, Why: why})
	}

	return result, unassigned
}
