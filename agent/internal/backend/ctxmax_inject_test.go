// ctxmax_inject_test.go —— 「名册不声明 ctx ⇒ 用蛋里的 ctx_max 兜底」的判据（★ 2026-11-01 Mr2109 定）。
//
// 只测**纯函数**（无 IO、无蛋文件）：注入规则本身就是全部风险所在 ——
// ① 没写上下文旗标 ⇒ 补 `-c <ctx_max>`；
// ② 已写（四种同义写法任一）⇒ **一个字节不动**；
// ③ ctx_max<=0（旧蛋/读不到）⇒ **一个字节不动**（老行为逐字不变）。
package backend

import (
	"reflect"
	"testing"
)

func TestInjectCtxMaxIfAbsent(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		ctx  int
		want []string
	}{
		{"没写旗标 ⇒ 补 -c", []string{"-m", "/x.gguf", "-ngl", "999"}, 524288,
			[]string{"-m", "/x.gguf", "-ngl", "999", "-c", "524288"}},
		{"已写 -c ⇒ 不动", []string{"-m", "/x.gguf", "-c", "32768"}, 524288,
			[]string{"-m", "/x.gguf", "-c", "32768"}},
		{"已写 --ctx-size ⇒ 不动", []string{"--ctx-size", "65536"}, 524288,
			[]string{"--ctx-size", "65536"}},
		{"已写 --ctx-size=… ⇒ 不动", []string{"--ctx-size=131072"}, 524288,
			[]string{"--ctx-size=131072"}},
		{"已写 --context-limit（rec）⇒ 不动", []string{"--context-limit", "4096"}, 524288,
			[]string{"--context-limit", "4096"}},
		{"已写 --ctx（ds4）⇒ 不动", []string{"--ctx", "8192"}, 524288,
			[]string{"--ctx", "8192"}},
		{"ctx_max=0（旧蛋）⇒ 不动", []string{"-m", "/x.gguf"}, 0,
			[]string{"-m", "/x.gguf"}},
		{"空 argv + ctx_max ⇒ 只补 -c", []string{}, 524288,
			[]string{"-c", "524288"}},
	}
	for _, c := range cases {
		got := injectCtxMaxIfAbsent(append([]string(nil), c.in...), c.ctx)
		if !reflect.DeepEqual(got, c.want) {
			t.Fatalf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestHasCtxFlag(t *testing.T) {
	yes := [][]string{{"-c", "1"}, {"--ctx-size", "1"}, {"--ctx-size=1"}, {"--context-limit", "1"}, {"--ctx", "1"}}
	for _, a := range yes {
		if !hasCtxFlag(a) {
			t.Fatalf("应认出上下文旗标: %v", a)
		}
	}
	no := [][]string{{}, {"-m", "/x.gguf"}, {"-ctk", "q8_0"}, {"-ngl", "999"}}
	for _, a := range no {
		if hasCtxFlag(a) {
			t.Fatalf("不该误认: %v", a)
		}
	}
}
