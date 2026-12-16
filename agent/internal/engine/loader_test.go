package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatalf("写测试件失败：%v", err)
	}
}

const goodYAML = `id: rec-mlx
version: "0.1.1"
entry: "{egg}/engine/engine/rec-mlx"
serve:
  argv: ["--port", "{port}", "serve", "{served_model}"]
ready:
  kind: tcp
  url: "127.0.0.1:{port}"
caps:
  slots_kind: none
  served_model: flint
`

// 目录不存在 ≠ 错误：从没配过引擎定义的机器应该拿到空表。
func TestLoadAllMissingDirIsEmpty(t *testing.T) {
	m, err := Loader{Root: filepath.Join(t.TempDir(), "nope")}.LoadAll()
	if err != nil {
		t.Fatalf("目录不存在不该报错：%v", err)
	}
	if len(m) != 0 {
		t.Fatalf("期望空表，实际 %d 条", len(m))
	}
}

func TestLoadAllReadsSpec(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "rec.yaml", goodYAML)
	m, err := Loader{Root: dir}.LoadAll()
	if err != nil {
		t.Fatalf("合法定义加载失败：%v", err)
	}
	s, ok := m["rec-mlx"]
	if !ok {
		t.Fatalf("没读到 rec-mlx（拿到 %v）", IDs(m))
	}
	if s.Caps.ServedModel != "flint" || s.Ready.Kind != ReadyTCP {
		t.Fatalf("字段没解析对：%+v", s)
	}
}

// 坏 YAML 必须报错，不许跳过 —— 跳过会让「引擎存在却查不到」。
func TestLoadAllBadYAMLFails(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "bad.yaml", "id: [unclosed\n")
	if _, err := (Loader{Root: dir}).LoadAll(); err == nil {
		t.Fatal("坏 YAML：期望报错，却通过了")
	}
}

// 不合格定义必须报错（这里缺 ready.kind）。
func TestLoadAllInvalidSpecFails(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "x.yaml", "id: x\nserve:\n  argv: []\n")
	if _, err := (Loader{Root: dir}).LoadAll(); err == nil {
		t.Fatal("缺 ready.kind：期望报错，却通过了")
	}
}

// 同一 id 两份文件必须报错 —— 否则有一份在暗处生效。
func TestLoadAllDuplicateIDFails(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.yaml", goodYAML)
	writeFile(t, dir, "b.yaml", goodYAML)
	_, err := (Loader{Root: dir}).LoadAll()
	if err == nil || !strings.Contains(err.Error(), "重复声明") {
		t.Fatalf("重复 id：期望报「重复声明」，实际 %v", err)
	}
}

// 非 .yaml 后缀不参与（避免编辑器备份文件被当成定义）。
func TestLoadAllIgnoresNonYAML(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "rec.yaml", goodYAML)
	writeFile(t, dir, "rec.yaml.bak", "id: [bad\n")
	m, err := (Loader{Root: dir}).LoadAll()
	if err != nil {
		t.Fatalf(".bak 不该被读：%v", err)
	}
	if len(m) != 1 {
		t.Fatalf("期望 1 条，实际 %d", len(m))
	}
}

// 四个内置定义必须都过 Validate —— 内置定义本身不合格是最难查的一类。
func TestBuiltinSpecsAllValid(t *testing.T) {
	bs := BuiltinSpecs()
	if got := IDs(bs); len(got) != 4 {
		t.Fatalf("期望 4 个内置引擎，实际 %d: %v", len(got), got)
	}
	for id, s := range bs {
		if s.ID != id {
			t.Fatalf("内置 %s 的 id 字段是 %q（键与 id 必须一致）", id, s.ID)
		}
		if err := s.Validate(); err != nil {
			t.Fatalf("内置 %s 不合格：%v", id, err)
		}
	}
}

// 盘上定义覆盖内置同名 id —— 本地改写不必改代码。
func TestMergeDiskWins(t *testing.T) {
	disk := map[string]*EngineSpec{"llama": {ID: "llama", Ready: ReadySpec{Kind: ReadyTCP}}}
	merged := Merge(BuiltinSpecs(), disk)
	if merged["llama"].Ready.Kind != ReadyTCP {
		t.Fatal("盘上定义没覆盖内置定义")
	}
	if len(merged) != 4 {
		t.Fatalf("合并后应仍是 4 条，实际 %d", len(merged))
	}
}

// 查不到引擎必须报错并列出已知项 —— 不回落默认引擎。
func TestGetUnknownFails(t *testing.T) {
	_, err := Get(BuiltinSpecs(), "no-such-engine")
	if err == nil || !strings.Contains(err.Error(), "查不到") {
		t.Fatalf("未知引擎：期望报「查不到」，实际 %v", err)
	}
	if _, err := Get(BuiltinSpecs(), ""); err == nil {
		t.Fatal("空 id：期望报错")
	}
}
