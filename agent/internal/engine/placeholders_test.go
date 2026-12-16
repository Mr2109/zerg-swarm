package engine

import (
	"strings"
	"testing"
)

func ctx() PlaceholderCtx {
	return PlaceholderCtx{
		Egg:         "/eggs/flint",
		File:        "/eggs/flint/model.gguf",
		Port:        9400,
		Ctx:         262144,
		ServedModel: "flint",
		ModelDir:    "/eggs/flint",
		Manifest:    "/eggs/flint/flint-int4.json",
	}
}

// 每个占位符都要能展开成真值。
func TestExpandAllPlaceholders(t *testing.T) {
	c := ctx()
	c.Home = "/eggs/flint/engine/engine"
	cases := map[string]string{
		"{egg}":          "/eggs/flint",
		"{file}":         "/eggs/flint/model.gguf",
		"{port}":         "9400",
		"{ctx}":          "262144",
		"{home}":         "/eggs/flint/engine/engine",
		"{served_model}": "flint",
		"{model_dir}":    "/eggs/flint",
		"{manifest}":     "/eggs/flint/flint-int4.json",
	}
	for in, want := range cases {
		got, err := c.ExpandString(in)
		if err != nil {
			t.Fatalf("%s 展开失败：%v", in, err)
		}
		if got != want {
			t.Fatalf("%s 展开成 %q，期望 %q", in, got, want)
		}
	}
}

// 未知占位符必须报错，不能把 {foo} 原样塞给引擎。
func TestExpandUnknownFails(t *testing.T) {
	_, err := ctx().ExpandString("--port {port} --x {foo}")
	if err == nil {
		t.Fatal("未知占位符：期望报错")
	}
	if !strings.Contains(err.Error(), "未知占位符") {
		t.Fatalf("错误信息没说清：%v", err)
	}
}

// 已知但无值必须报错 —— 空串会让引擎带着空路径起来。
func TestExpandMissingValueFails(t *testing.T) {
	c := ctx()
	c.Egg = ""
	_, err := c.ExpandString("--model-dir {egg}")
	if err == nil {
		t.Fatal("空 egg：期望报错")
	}
	if !strings.Contains(err.Error(), "没有真值") {
		t.Fatalf("错误信息没说清：%v", err)
	}
}

// 端口未分配（0）也算无值。
func TestExpandZeroPortFails(t *testing.T) {
	c := ctx()
	c.Port = 0
	if _, err := c.ExpandString("--port {port}"); err == nil {
		t.Fatal("端口 0：期望报错")
	}
}

// 路径里的孤立 '{' 不该被当成占位符（真实路径可能带花括号）。
func TestExpandLoneBracePassesThrough(t *testing.T) {
	got, err := ctx().ExpandString("/tmp/a{b")
	if err != nil {
		t.Fatalf("孤立 '{' 不该报错：%v", err)
	}
	if got != "/tmp/a{b" {
		t.Fatalf("原样保留失败：%q", got)
	}
}

// 无占位符的普通参数原样返回。
func TestExpandPlainPassthrough(t *testing.T) {
	got, err := ctx().ExpandList([]string{"serve", "flint"})
	if err != nil {
		t.Fatalf("普通参数不该报错：%v", err)
	}
	if len(got) != 2 || got[0] != "serve" {
		t.Fatalf("普通参数被改了：%v", got)
	}
}

// Resolve 必须先算 home，再算 entry/argv —— 否则 {home} 拿不到值。
func TestResolveOrdersHomeFirst(t *testing.T) {
	spec := &EngineSpec{
		ID:    "rec-mlx",
		Home:  "{egg}/engine/engine",
		Entry: "{home}/rec-mlx",
		Serve: ServeSpec{Argv: []string{"--model-dir", "{egg}", "--port", "{port}", "serve", "{served_model}"}},
		Ready: ReadySpec{Kind: ReadyTCP, URL: "127.0.0.1:{port}"},
	}
	r, err := Resolve(spec, ctx())
	if err != nil {
		t.Fatalf("Resolve 失败：%v", err)
	}
	if r.Home != "/eggs/flint/engine/engine" {
		t.Fatalf("home 没展开对：%q", r.Home)
	}
	if r.Entry != "/eggs/flint/engine/engine/rec-mlx" {
		t.Fatalf("entry 没吃到 home：%q", r.Entry)
	}
	if len(r.Argv) != 6 || r.Argv[5] != "flint" {
		t.Fatalf("argv 展开不对：%v", r.Argv)
	}
}

// 没有 entry 必须拒 —— 不猜默认名。
func TestResolveNeedsEntry(t *testing.T) {
	spec := &EngineSpec{ID: "x", Ready: ReadySpec{Kind: ReadyTCP}}
	if _, err := Resolve(spec, ctx()); err == nil {
		t.Fatal("缺 entry：期望报错")
	}
}

// 不合格定义在 Resolve 就要拦住，别等到起进程。
func TestResolveRejectsInvalid(t *testing.T) {
	spec := &EngineSpec{ID: "x", Entry: "{egg}/x", Ready: ReadySpec{Kind: "grpc"}}
	if _, err := Resolve(spec, ctx()); err == nil {
		t.Fatal("非法 ready.kind：期望报错")
	}
}

func TestPlaceholderNamesSorted(t *testing.T) {
	n := PlaceholderNames()
	if len(n) != 8 {
		t.Fatalf("期望 8 个占位符，实际 %d: %v", len(n), n)
	}
	for i := 1; i < len(n); i++ {
		if n[i-1] > n[i] {
			t.Fatalf("没排序：%v", n)
		}
	}
}
