package main

import "testing"

// TestIsZergFamilyProc —— 端口预检的"本族"判定（GAP-20261125-04）。
//
// 病态：macOS 的 lsof COMMAND 列截断到 9 字符 ⇒ 本族 agentd 显示成 "zerg-agen"，
// 原来只做单向 HasPrefix ⇒ 判成"非本族" ⇒ agent load 被自家进程挡住（退码 14）。
func TestIsZergFamilyProc(t *testing.T) {
	cases := []struct {
		name string
		want bool
	}{
		{"zerg-agentd", true}, // 全名
		{"zerg-agen", true},   // lsof 截断（实测形态）
		{"zerg-agent", true},  // 恰好截到常量
		{"llama-ser", false},  // 引擎进程，不是本族
		{"python3", false},
		{"", false},
		{"zerg", false}, // 太短，不认（防误放行）
	}
	for _, c := range cases {
		if got := isZergFamilyProc(c.name); got != c.want {
			t.Errorf("isZergFamilyProc(%q) = %v，期望 %v", c.name, got, c.want)
		}
	}
}
