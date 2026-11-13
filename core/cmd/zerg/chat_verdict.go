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
