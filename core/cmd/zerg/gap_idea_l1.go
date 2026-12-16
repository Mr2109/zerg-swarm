package main

// gap_idea_l1.go —— IDEA-2 · **L1 结构闸**（意见入池前的第一道，纯函数，cmd 层）
//
// 设计出处：`~/.zerg/state/design/设计-意见池准入与格式-v0.3-20261210.md`（L1/L2 分桶）
//          + `实施清单-意见池-20261210.md` 阶段 2。
//
// 三条设计原则（照稿，不自行发挥）：
//  ① **纯函数**：不读盘、不读环境、不读时钟 —— 同一个入参永远同一个结论（可单测、可预判）。
//  ② **闸在 cmd 层，不在池层**：`gapPoolApply` 一个判断都不许加（池层只负责落行与幂等）。
//  ③ **缺 kind 不硬拒**：既有调用方（扫描链、门判红入池）都不带 `--kind`，
//     硬拒会把它们一并打死 ⇒ `missing_kind` 只作**标注**（留给 L2 分桶 `needs-info`），不升成拒执。
//     硬拒只给「给了但错」的三态：`bad_kind` / `missing_expected` / `too_long` / `empty_symptom`。
//
// 拒执口径（与全仓写面一致）：rc=2、**stdout 恒 0 字节**、话走 stderr 且给可照抄示例。

import (
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
)

// gapIdeaKinds —— 意见种类闭集（Mr2109 2026-12-10 定四类：缺陷 / 安全 / 优化 / 疑点）。
// 为什么要四种而不是"缺陷+优化"两种：安全类常常**没有可复现失败**（是"可能被绕过"），
// 疑点类**连是不是问题都未定**；二者若都塞进"缺陷"，`expect_fail` 就永远给不出，池子会被这两种污染。
var gapIdeaKinds = []string{"缺陷", "安全", "优化", "疑点"}

// gapIdeaL1MaxRunes —— 现象一句的上限（超过就不是"一句"了，多半是把整段日志贴进来）。
const gapIdeaL1MaxRunes = 200

// gapIdeaL1In —— L1 只看这四个格；不给的一律当空串（不做缺省猜测）。
type gapIdeaL1In struct {
	Kind     string // 缺陷|安全|优化|疑点（可空 ⇒ missing_kind 标注）
	Symptom  string // 现象（必填 · ≤200 rune）
	Expected string // 期望（kind=缺陷 时必填）
	Anchor   string // 锚（本闸只判"给了但形状坏"；缺失归 L2）
}

// gapIdeaL1Check 返回 (code, msg)。
// code="ok" 表示**放行**；其余值表示**拒执**（调用方据此 rc=2 并保持 stdout 0 字节）。
// `missing_kind` 是**唯一不拒**的标注码：调用方照落，但要在回执里点名（留给 L2 分桶）。
func gapIdeaL1Check(in gapIdeaL1In) (code, msg string) {
	sym := strings.TrimSpace(in.Symptom)
	if sym == "" {
		return "empty_symptom", "缺现象（`--symptom`/`--observed` 至少要给一句）"
	}
	if n := len([]rune(sym)); n > gapIdeaL1MaxRunes {
		return "too_long", fmt.Sprintf("现象 %d 字 > 上限 %d —— 请压成一句（细节放 `--expected` 或附件）", n, gapIdeaL1MaxRunes)
	}
	kind := strings.TrimSpace(in.Kind)
	if kind == "" {
		return "missing_kind", "没给 `--kind`（缺陷|安全|优化|疑点）—— 本次照落，但 L2 会按 needs-info 分桶"
	}
	if !gapIdeaKindOK(kind) {
		return "bad_kind", fmt.Sprintf("`--kind %s` 不在闭集 %s 里", kind, strings.Join(gapIdeaKinds, "|"))
	}
	if kind == "缺陷" && strings.TrimSpace(in.Expected) == "" {
		return "missing_expected", "`--kind 缺陷` 必须给 `--expected` —— 缺陷的价值全在「期望是什么」，没有它无法判真伪"
	}
	return "ok", ""
}

func gapIdeaKindOK(k string) bool {
	for _, v := range gapIdeaKinds {
		if v == k {
			return true
		}
	}
	return false
}

// gapIdeaL1Example —— 拒执时给**可照抄**的一句（照抄就过，不用猜格式）。
func gapIdeaL1Example() string {
	return "zerg gap idea add --kind 缺陷 --symptom '<一句现象>' --expected '<期望应该怎样>' --expect-fail '<能跑出失败的命令>' --anchor <件:行> --yes"
}

// gapPoolSHA256Text —— 池件整件 sha256（check 模式零写盘的判据：前后必须相同）。
// 池件不存在时返回 "absent"（这也是一种稳定态，不能当成"读失败"）。
func gapPoolSHA256Text(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "absent"
		}
		return "unreadable"
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
