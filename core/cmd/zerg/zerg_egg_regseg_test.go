package main

// zerg_egg_regseg_test.go —— E3（登记段）的判据件。
//
// ① 打包：源目录根 `registry.json` 声明的段 ⇒ size=0、无载荷、Role 落索引；清单本身不入载荷。
// ② 孵化闸：登记段即便 mediaType 在闭集外，也**不判 D6a 拒**（未实装是合法形态）。
// 负控：去掉 ② 的降级分支 ⇒ 该用例必红。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func zegTWriteFile(t *testing.T, p string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// ① 打包登记段。
func TestRegisterSegPack(t *testing.T) {
	src := t.TempDir()
	zegTWriteFile(t, filepath.Join(src, "weights", "real.gguf"), []byte("REAL"))

	reg := []map[string]string{
		{"path": "weights/q2_k.gguf", "role": "weights"},
		{"path": "weights/q8_0.gguf", "role": "weights"},
		{"path": "engines/darwin-arm64/llama-server", "role": "engine"},
	}
	b, _ := json.Marshal(reg)
	zegTWriteFile(t, filepath.Join(src, zegRegistryFileName), b)

	egg := filepath.Join(t.TempDir(), "g.egg")
	if _, _, err := zegPackV2Tree(src, egg, 16384, "2026-01-01T00:00:00Z", nil, nil); err != nil {
		t.Fatalf("打包失败：%v", err)
	}
	idx, err := zegParseIndex(egg)
	if err != nil {
		t.Fatalf("读索引失败：%v", err)
	}

	byPath := map[string]zegEntryJSON{}
	for _, e := range idx.Entries {
		byPath[e.Path] = e
	}
	if _, ok := byPath[zegRegistryFileName]; ok {
		t.Fatalf("registry.json 不该作为载荷段入索引")
	}
	if e := byPath["weights/real.gguf"]; e.Size != 4 {
		t.Fatalf("真实文件段 size 应=4，实得 %d", e.Size)
	}
	for _, rel := range []string{"weights/q2_k.gguf", "weights/q8_0.gguf", "engines/darwin-arm64/llama-server"} {
		e, ok := byPath[rel]
		if !ok {
			t.Fatalf("登记段 %s 未入索引", rel)
		}
		if e.Size != 0 {
			t.Fatalf("登记段 %s 应 size=0，实得 %d", rel, e.Size)
		}
		if e.Bundled {
			t.Fatalf("登记段 %s 不该标 bundled", rel)
		}
		if e.Role == "" {
			t.Fatalf("登记段 %s 丢了 role", rel)
		}
		if e.SHA256 != zegEmptySHA256 {
			t.Fatalf("登记段 %s 的 sha 应为空载荷 sha，实得 %s", rel, e.SHA256)
		}
	}
}

// ② 孵化闸：登记段不被判「必需段缺失」。
func TestRegisterSegHatchGateGreen(t *testing.T) {
	const unknown = "application/vnd.acme.weights+json"
	idx := &zegIndex{Entries: []zegEntryJSON{
		{Path: "weights/q2_k.gguf", Size: 0, Bundled: false, Role: "weights", MediaType: unknown},
		{Path: "weights/q8_0.gguf", Size: 0, Bundled: false, Role: "weights", MediaType: unknown},
		{Path: "weights/real.gguf", Size: 4, Bundled: true, Role: "weights", MediaType: zegMediaLayer},
	}}
	notes, err := hgtMediaTypeGate(idx)
	if err != nil {
		t.Fatalf("登记段被判 D6a 拒（未实装本是合法形态）：%v", err)
	}
	found := false
	for _, n := range notes {
		if strings.Contains(n, "登记段") {
			found = true
		}
	}
	if !found {
		t.Fatalf("notes 里应记下「登记段 · 未实装」的降级，实得：%v", notes)
	}
}
