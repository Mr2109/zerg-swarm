package write

// 本件只做一件事：把内核的落件能力拆成**两条导出面**，供不同调用方按需选。
//
// 为什么要拆（2026-11-07 实测）：
//   CLI 的 `fs write` 现有审计行（fs_file_written）比内核审计多几格——
//   confirm（"——yes"）、rollback_to（回滚指令）、sibling_repo / sibling_root（兄弟仓）。
//   若薄壳直接调 Apply，审计会由内核写一遍、CLI 再写一遍（重复），
//   或者只留内核那份（丢字段 ⇒ 审计形状退化，回滚指令没了）。
//   ⇒ 薄壳走 ApplyNoAudit：**审计仍由 CLI 按既有形状写**，内核只负责
//     BuildPlan/Gate/同件锁/原子落件/读回对拍/失败回滚。
//
// 默认面不动：Apply 仍是「审计先落 + 落件」的完整语义（内核自用/未来直连方用）。

// Apply 完整语义：审计先落（AppendAudit）→ 原子落件 → 写后读回对拍 → 不等即回滚。
func Apply(p Plan, meta Meta) (Receipt, error) {
	return apply(p, meta, true)
}

// ApplyNoAudit 与 Apply 同一条落件路径，**唯独不写内核审计行**。
//
// 调用方必须自己先落审计（且失败即不写件），否则这一笔就没有账——
// 这条约束写在这里是给下一个人看的：省掉审计不是「更轻」，是把责任挪给了你。
func ApplyNoAudit(p Plan, meta Meta) (Receipt, error) {
	return apply(p, meta, false)
}
