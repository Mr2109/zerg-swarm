package chat

// truncRunes — 按 **rune** 截断（不是字节）。
//
// 为什么必须存在（2026-11-07 实测事故）：
//
//	doc_search 原先把长行截成 150 字时写成 `if len(ln) > 150 { ln = string([]rune(ln)[:150]) }`。
//	len(ln) 量的是**字节**，[]rune 切的是**字符** —— 一行中文 60 字就是 180 字节，
//	于是判定「超长」、实际只有 60 个 rune，[:150] 直接越界 panic：
//	    panic: runtime error: slice bounds out of range [:150] with capacity 60
//	panic 发生在 filepath.Walk 回调里、没有 recover ⇒ **整个主控进程退出**，
//	客户端只看到 `读 /send 的事件流中断：unexpected EOF`（rc=8），看起来像超时，实为崩溃。
//
// 规矩：凡是「截断给人看的文本」，一律先转 []rune 再按 rune 数判、按 rune 数切。
// 不要用 len() 判中文长度，也不要用 s[:n] 切中文（会切出半个字符）。
func truncRunes(s string, n int, ellipsis string) string {
	if n <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + ellipsis
}
