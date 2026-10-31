package backend

import (
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/agent/internal/registry"
)

// 没声明 engine ⇒ 走老路（ok=false），这是兼容路径而不是错误。
func TestEngineArgvNotDeclared(t *testing.T) {
	e := &registry.ModelEntry{Backend: "llama-server"}
	if _, _, ok, err := engineArgv(e, 9400, "/eggs/x"); ok || err != nil {
		t.Fatalf("未声明 engine 却进了引擎路径：ok=%v err=%v", ok, err)
	}
}

// 声明了 rec-mlx ⇒ 入口与 argv 全由引擎定义给出，且占位符吃到真值。
func TestEngineArgvRecMlx(t *testing.T) {
	e := &registry.ModelEntry{
		Engine:      "rec-mlx",
		Ctx:         262144,
		ServedModel: "flint",
		Manifest:    "flint-int4.json",
	}
	path, args, ok, err := engineArgv(e, 9400, "/eggs/flint")
	if err != nil || !ok {
		t.Fatalf("rec-mlx 解析失败：ok=%v err=%v", ok, err)
	}
	if path != "/eggs/flint/engine/engine/rec-mlx" {
		t.Fatalf("入口不对：%q", path)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"--model-dir /eggs/flint",
		"--manifest /eggs/flint/flint-int4.json",
		"--context-limit 262144",
		"--port 9400",
		"serve flint",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("argv 缺 %q：%s", want, joined)
		}
	}
}

// 未知引擎 ⇒ 必须报错（不回落默认引擎）。
func TestEngineArgvUnknownEngine(t *testing.T) {
	e := &registry.ModelEntry{Engine: "no-such", Ctx: 4096}
	_, _, ok, err := engineArgv(e, 9400, "/eggs/x")
	if !ok || err == nil {
		t.Fatalf("未知引擎：期望 ok=true 且 err≠nil，实际 ok=%v err=%v", ok, err)
	}
}

// ctx 与 served_model 留空 ⇒ 用引擎定义的缺省值（rec-mlx: 4096 / 未声明则报错）。
func TestEngineArgvCtxDefaultsFromSpec(t *testing.T) {
	e := &registry.ModelEntry{Engine: "rec-mlx", ServedModel: "flint", Manifest: "f.json"}
	_, args, ok, err := engineArgv(e, 9400, "/eggs/flint")
	if err != nil || !ok {
		t.Fatalf("解析失败：%v", err)
	}
	if !strings.Contains(strings.Join(args, " "), "--context-limit 4096") {
		t.Fatalf("没吃到 caps.ctx_default：%v", args)
	}
}

// 端到端：buildEngineArgv 对声明 engine 的模型必须整份走引擎定义。
func TestBuildEngineArgvUsesEngineSpec(t *testing.T) {
	e := &registry.ModelEntry{Engine: "rec-mlx", Ctx: 2048, ServedModel: "flint", Manifest: "flint-int4.json"}
	path, args := buildEngineArgv("x", e, 9500, "/eggs/x")
	if path != "/eggs/x/engine/engine/rec-mlx" {
		t.Fatalf("没走引擎定义：%q", path)
	}
	if len(args) == 0 || !strings.Contains(strings.Join(args, " "), "--port 9500") {
		t.Fatalf("argv 不对：%v", args)
	}
}

// raw 是逃生门：不进驱动层，回落老路（由 cmd 决定一切）。
func TestEngineArgvRawFallsBackToLegacy(t *testing.T) {
	e := &registry.ModelEntry{Engine: "raw", Cmd: registry.CmdString("echo hi")}
	if _, _, ok, err := engineArgv(e, 9500, "/eggs/x"); ok || err != nil {
		t.Fatalf("raw 应走老路：ok=%v err=%v", ok, err)
	}
}

// 未知引擎 ⇒ buildEngineArgv 返回空入口（调用方据此报 engine_argv_empty 拒起）。
func TestBuildEngineArgvUnknownYieldsEmpty(t *testing.T) {
	e := &registry.ModelEntry{Engine: "no-such"}
	path, _ := buildEngineArgv("x", e, 9500, "/eggs/x")
	if path != "" {
		t.Fatalf("未知引擎应返回空入口，实际 %q", path)
	}
}
