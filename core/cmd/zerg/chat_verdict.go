package main

// verdictBanner —— 把内核下发的交付判词折成一行（§D1）：
//
//   - line 为空 ⇒ 空串（无判词就不打）；
//   - line 非空 ⇒ "【交付判】"+line+"\n"（仅 stdout，stdout 只放正文/协议帧）。
//
// ★ 纯函数、无副作用：壳里原内联那两行 `if dl != "" { fmt.Fprintln(stdout, "【交付判】"+dl) }`
//
//	现收成它——测试只测这一枚，不动主控/API。
func verdictBanner(line string) string {
	if line == "" {
		return ""
	}
	return "【交付判】" + line + "\n"
}

// chatIsUndelivered —— 退码判据：本轮**跑完了但没交付**（★ 2026-11-18）。
//
// 为什么单独成函数：内核早就在 `done.delivery_verdict` 里判了 delivered/partial/undelivered，
// 但壳里只印一行判词、退码仍是 0 ⇒ 假回执只靠「人不看那行」就能混过去（实测 C3c 就这样）。
//
// 四条同时成立才算：
//   - 本轮正常结束（Ended）；
//   - ★ 2026-11-18 实测修正：中断档**也算未交付**。服务端把中断标成
//     `undelivered(interrupted)`，此刻若退 0，脚本会把「没写出任何东西」当成功。
//     原先写的「中断不算」是规则过窄，与实测冲突；以实测为准。
//   - 当前 rc 还是 0（别把已有错误码盖掉）；
//   - verdict 非空且不是 delivered（空 = 旧主控，向后兼容，行为不变）。
//
// chatExitForDelivery —— 未交付退码的**唯一**出口（GAP-20261205-02 · 2026-12-05）。
//
// 之前 `chat ask` 只在 `--json` 分支里 return 9，非 json 路径打印「⇒ 退码 9」后落到 `return rc`
// ⇒ 实退 0（两次实测：只读会话、零写盘、判词 partial，打印 9 实退 0）。`chat send` 路径成立 ⇒
// 两处各写一份退码 = 分叉。 ⇒ 退码只准走这一处。
func chatExitForDelivery(undelivered bool, rc int) int {
	if undelivered {
		return exitUndelivered
	}
	return rc
}

func chatIsUndelivered(ended, interrupted bool, rc int, verdict string) bool {
	return ended && !interrupted && rc == exitOK && verdict != "" && verdict != "delivered"
}
