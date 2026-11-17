package chat

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
)

// TestChatCtxWindowMirrorMatchesAdapters — 镜像漂移守卫（chatCtxWindowFromAdapters 第三档）。
//
// core 与 agent 是两个 module（不能 import），镜像表只能靠对表：直接读 adapter 源码里
// ContextWindow() 的真值，与 chatCtxWindowFromAdapters 的前缀匹配表逐族比对。
// 失效方式：适配器已改窗口值、本表仍写旧值 ⇒ 紧 ctx 下「正文可得」算错，正文被截（GAP-20261029-12 的形状）。
func TestChatCtxWindowMirrorMatchesAdapters(t *testing.T) {
	cases := []struct {
		file string
		name string // adapter.Name() —— 镜像表里的前缀键
	}{
		{"example-35b-v2", "example-35b-v2"},
		{"qwen36", "qwen3"},
		{"qwen38flash", "qwen3.8-flash"},
		{"k2horizon", "example-moe-36b"},
		{"ds4", "deepseek"},
		{"gemma", "gemma"},
	}
	re := regexp.MustCompile(`ContextWindow\(\) int \{ return (\d+) \}`)
	dir := filepath.Join("..", "..", "..", "agent", "internal", "modeladapter")
	for _, tc := range cases {
		b, err := os.ReadFile(filepath.Join(dir, tc.file+".go"))
		if err != nil {
			if os.IsNotExist(err) {
				t.Skipf("拿不到适配器源码（%v）⇒ 本判据无锚，不猜", err)
			}
			t.Fatalf("读适配器 %s 失败: %v", tc.file, err)
		}
		m := re.FindSubmatch(b)
		if m == nil {
			t.Fatalf("%s 里找不到 ContextWindow() 声明（判据失锚，可能改了写法）", tc.file)
		}
		want, perr := strconv.Atoi(string(m[1]))
		if perr != nil {
			t.Fatalf("%s 的 ContextWindow() 值不可解析: %q", tc.file, m[1])
		}
		got, src := chatCtxWindowFromAdapters(tc.name)
		if got != want {
			t.Fatalf("镜像漂移：%s ⇒ 窗口记 %d，适配器声明 %d（source=%q）", tc.name, got, want, src)
		}
	}
}

// TestChatCtxWindowFromAdaptersLongestPrefixWins — 最长前缀优先（与 Dispatch 同口径）：
// qwen3.8-flash 必须匹配 qwen3.8-flash 而非更短的 qwen3，二者窗口同值但 source 口径要准。
func TestChatCtxWindowFromAdaptersLongestPrefixWins(t *testing.T) {
	cases := []struct {
		model  string
		want   int
		wantOK bool
	}{
		{"example-35b-v2", 262144, true},
		{"Qwen3.6-...", 262144, true},
		{"Qwen3.8-Flash-Next", 262144, true},
		{"example-moe-36b", 32768, true},
		{"deepseek-r1", 524288, true},
		{"gemma-...", 131072, true},
		{"", 0, false},
		{"totally-unknown-model", 0, false},
	}
	for _, tc := range cases {
		got, _ := chatCtxWindowFromAdapters(tc.model)
		if got != tc.want {
			t.Fatalf("%q ⇒ 窗口 %d，想 %d", tc.model, got, tc.want)
		}
	}
}

