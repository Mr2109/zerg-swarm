// Package prio —— 队列优先档（class）的**单一真源**：interactive > cocoon > batch。
//
// 为什么放在 shared：主控（core 的派发决策）与子端（agent 的等待队列）是两个 Go module，
// 档位字面量与权重各写一份**必然漂成两套**（与 shared/protocol 同一个理由）。本包只做纯计算：
// 不碰盘、不加锁、不读环境。
//
// 口径（与 core/internal/prioqueue 逐字一致；两侧同口径由
// core/internal/prioqueue/shared_parity_test.go 钉住 —— 改这里那边先红）：
//
//	① 三档闭集：interactive / cocoon / batch；**空 ⇒ cocoon**（Q-F：无 class 落中间档，
//	   老件、手搓结构体、解析失败三条路天然落到中间档，调用点不必各补一次判断）；
//	② 权重 200 / 120 / 60 —— 最小档差 60 ＞ 老化封顶 50 + 粘性加分 8 = 58
//	   ⇒ 低档**在算术上**永远追不上高档（不是审美，是不等式）；
//	③ 未知字面量：Parse 报错（调用方必须点名拒，**✗ 不许静默降档**）；
//	   OrDefault 落 cocoon（存量件 / 老盘数据：不认识就按 Q-F 落中间档，绝不 panic）。
package prio

import (
	"fmt"
	"strings"
)

// Class —— 档位（字符串型：落盘 / 日志 / CLI / HTTP 头全用它的 String()，✗ 不用序号）。
//
// ★ 零值是空串而不是 Batch：零值必须能安全地被 OrDefault 落到中间档（Q-F）。
type Class string

// 三档字面量（**有类型**的常量：这样 Interactive.Weight() 能在编译期解析，
// 不会退化成「一个裸字符串自称有方法」）。
const (
	Interactive Class = "interactive"
	Cocoon      Class = "cocoon"
	Batch       Class = "batch"
)

// 三档权重（依据见包注释 ②）。
const (
	WeightInteractive = 200
	WeightCocoon      = 120
	WeightBatch       = 60
)

// String —— 归一化字面量（未知值落 cocoon，与零值口径一致）。
func (c Class) String() string {
	switch c {
	case Interactive:
		return string(Interactive)
	case Batch:
		return string(Batch)
	default:
		return string(Cocoon)
	}
}

// Parse —— 严格解析（契约 / HTTP 头 / CLI 入参用：写错必须拒）。
// 空串 ⇒ cocoon（无 class 的合法形态）。
func Parse(s string) (Class, error) {
	switch Class(strings.ToLower(strings.TrimSpace(s))) {
	case "", Cocoon:
		return Cocoon, nil
	case Batch:
		return Batch, nil
	case Interactive:
		return Interactive, nil
	default:
		return Cocoon, fmt.Errorf("未知 class %q（只认 interactive / cocoon / batch）", s)
	}
}

// OrDefault —— 宽松解析（存量件 / 老盘数据用：不认识就按 Q-F 落中间档，绝不 panic）。
func OrDefault(s string) Class {
	c, err := Parse(s)
	if err != nil {
		return Cocoon
	}
	return c
}

// Weight —— 档位基础分。未知值走 default ⇒ cocoon（与零值口径一致）。
func (c Class) Weight() int {
	switch c {
	case Interactive:
		return WeightInteractive
	case Batch:
		return WeightBatch
	default:
		return WeightCocoon
	}
}

// Outranks —— a 是否严格优先于 b。
func (c Class) Outranks(other Class) bool { return c.Weight() > other.Weight() }
