package api

// judge_discrimination.go — 判别力硬门槛（判官层 P0·J2 · §16 B1）
//
// 恒真判据硬门槛：提案阶段做 baseline 求值（动手前快照）。
//   - baseline 已绿（动手前该判据就通过）⇒ 该判据无判别力 ⇒ unjudgeable
//     （不是通过，整步不得 done）。
//   - baseline 红、交付绿 ⇒ 有判别力 ⇒ green（真·通过）。
//   - baseline 红、交付红 ⇒ red（没修好）。
//
// count_delta 方向性交 J6 的规则判；本文件只负责「基线两态」这一道门槛。
//
// 规则表（基线态 × 交付态 ⇒ verdict）：
//
//	baseline  delivered  verdict      含义
//	green     any         unjudgeable  恒真判据，提案阶段即拒（不是通过）
//	red       green       green        有判别力，真·通过
//	red       red         red          未修好
//
// 该函数是「不是「一律拒」」的判官核心：基线绿一律拒，基线红才谈判别力。

// JudgeDiscrimination 按「基线态 × 交付态」给出判官 verdict。
//
// 入参取判官账 Verdict.Verdict 的同值约定：
//   - "green"  基线/交付测试已通过
//   - "red"    基线/交付测试未通过（fail/weak/unknown 等非绿一律当红）
//
// 返回值 ∈ {"unjudgeable", "green", "red"}。
func JudgeDiscrimination(baseline, delivered string) string {
	switch {
	case baseline == "green":
		// 恒真判据：动手前基线就过，改没改无从分辨 ⇒ 无判别力 ⇒ unjudgeable。
		return "unjudgeable"
	case baseline == "red" && delivered == "green":
		// 有判别力：动手前红、动手后绿 ⇒ 真·通过。
		return "green"
	default:
		// 基线红且未转绿 ⇒ 未修好。
		return "red"
	}
}

