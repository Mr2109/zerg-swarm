package main

// gap_idea_l2.go —— IDEA-3a · **L2 语义闸**（第二道：只标注、不拒执）
//
// 与 L1 的分工（设计稿 `设计-意见池准入与格式-v0.3-20261210.md` L1/L2 两节）：
//   L1（结构）问「这条记录**长得对不对**」—— 缺字段就拒，rc=2。
//   L2（语义）问「这条记录**够不够判真伪**」—— 不够**不拒**，只标 `admit`。
//
// 为什么 L2 不能退化成拒执（今晚实测的教训）：
//   池里 1355 条几乎全是"没有可核判据"的老套话。如果在入口把它们全拒，
//   采集侧会反复重试同一句话、把重试日志灌满，而池子一个字都不会变干净 —— 死循环。
//   标注的好处：行还是落，但 `admit=needs-info` 让**扫描器跳过它**（一眼看出"这条不值得核"），
//   同时给采集侧一个可统计的口径（"我们产出的意见里有多少条够格"）。
//
// **本片绝不改 fp**（Mr2109 2026-12-10 拍 3a/3b 分治）：`gapSuggestionFP` 一字不动。
// 改指纹 = 给全池换身份证号，必须走影子列比对（3b），不能混在语义标注里悄悄生效。

import "strings"

// gapIdeaAdmits —— `admit` 闭集（两值 · 只有这两值；空串 = 无需标注/够格）。
//
//	needs-info   信息不够判真伪（缺期望、缺判据命令、种类未定）
//	cannot-repro 有判据命令但**跑不出失败**（核的时候才发现 ⇒ 只能由核证侧写）
var gapIdeaAdmits = []string{"needs-info", "cannot-repro"}

// gapIdeaL2In —— L2 只看这几格（与 L1 同形，便于上层一次构造两遍判）。
type gapIdeaL2In struct {
	Kind       string // 缺陷|安全|优化|疑点|""（缺 kind 由 L1 标 missing_kind）
	Expected   string // 期望（缺 ⇒ 多数情况 needs-info）
	ExpectFail string // 判据命令（期望它会失败的跑法）
}

// gapIdeaL2Admit 返回 (admit, why)。admit 为空串表示**无需标注**（够格，可直接核）。
// 纯函数：不读盘、不跑命令 —— `cannot-repro` 只能由核证侧（真跑过一次失败）写，
// 所以这里**永远不返回它**（形状与 `gapIdeaL2CannotRepro` 分开，防止被误用成"猜"）。
func gapIdeaL2Admit(in gapIdeaL2In) (admit, why string) {
	kind := strings.TrimSpace(in.Kind)
	exp := strings.TrimSpace(in.Expected)
	ef := strings.TrimSpace(in.ExpectFail)

	switch kind {
	case "缺陷":
		// 缺陷的门槛最高：既要"期望是什么"，也要"怎么跑出失败"。
		if exp == "" {
			return "needs-info", "缺陷缺 `--expected`（期望是什么）—— 无期望则无法判真伪"
		}
		if ef == "" {
			return "needs-info", "缺陷缺 `--expect-fail`（能跑出失败的命令）—— 无判据命令则核不动"
		}
	case "疑点":
		// 疑点本来就是"是不是问题都未定" ⇒ 缺期望/判据属常态，但仍标 needs-info 提醒补。
		if exp == "" && ef == "" {
			return "needs-info", "疑点既无期望也无判据命令 —— 只能当线索，不能当缺口"
		}
	case "安全":
		// 安全常无可复现失败（是"可能被绕过"）⇒ 只要求说清后果，不硬要判据命令。
		if exp == "" {
			return "needs-info", "安全类缺 `--expected`（被绕过会造成什么）—— 说不清后果就无法评估"
		}
	case "优化":
		// 优化不要求判据（"更快更简"未必可自动判）⇒ 不标注。
	case "":
		// 缺 kind（L1 已标 missing_kind）：先按 needs-info 分桶，等补上种类再分流。
		return "needs-info", "缺 `--kind` —— 未分类的意见无法判断该用什么判据"
	}
	return "", ""
}

// gapIdeaL2CannotRepro —— 核证侧专用：判据命令**没按预期失败**（rc 与期望不符）⇒ cannot-repro。
// 只在真跑过之后调用（`expectFailRan=true`），杜绝"没跑就猜"。
func gapIdeaL2CannotRepro(expectFailRan bool, rc int) (admit, why string) {
	if !expectFailRan {
		return "", ""
	}
	if rc == 0 {
		return "cannot-repro", "判据命令跑了但没失败（rc=0）—— 复现不了 ⇒ cannot-repro"
	}
	return "", ""
}

func gapIdeaAdmitOK(a string) bool {
	if a == "" {
		return true
	}
	for _, v := range gapIdeaAdmits {
		if v == a {
			return true
		}
	}
	return false
}
