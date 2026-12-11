package main

// zerg_egg_entrykeys_test.go —— `entry-keys` 可加面（`task-1794382507732749000`）的三枚牙：
//
//  1. `TestEggEntryKeysByteStable` —— 旧蛋索引字节逐字不变：读一枚既有蛋的索引 → 原样重写 →
//     sha256 必须与原来相同，并逐字检新键（role/bundled/sources）未落进老蛋索引。
//     ★ 去掉 `Bundled` 的 `omitempty` ⇒ 本用例必红（负控牙）。
//  2. `TestEggEntryKeysRoundTrip` —— 带 role/sources(local+upstream)/bundled 的条目序列化→反序列化字段全等。
//  3. `TestEggBundledAbsentIsFalse` —— 索引 JSON 不含 `bundled` 键 ⇒ 读回 false（不 panic）。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

func TestEggEntryKeysByteStable(t *testing.T) {
	dir := t.TempDir()
	src := dir + "/src"
	zegTBuildGoldenTree(t, src)
	egg := dir + "/g.egg"
	if _, err := zegPack(src, egg, 16384, "2000-01-01T00:00:00Z"); err != nil {
		t.Fatal(err)
	}

	// 1) 读老蛋索引字节 + 逐字检新键未落。
	orig := zegTIndexBytes(t, egg)
	for _, want := range []string{`"role"`, `"bundled"`, `"sources"`} {
		if strings.Contains(string(orig), want) {
			t.Fatalf("老蛋索引落进了新键 %s ⇒ 旧蛋字节被改：\n%s", want, string(orig))
		}
	}

	// 2) 解析 → 原样重写 → 逐字节比较。
	ix, err := zegParseIndex(egg)
	if err != nil {
		t.Fatal(err)
	}
	entries := make([]*zegEntry, 0, len(ix.Entries))
	for _, e := range ix.Entries {
		entries = append(entries, &zegEntry{
			Path: e.Path, Off: e.Off, Size: e.Size, SHA256: e.SHA256,
			Mode: e.Mode, MediaType: e.MediaType, LinkTarget: e.LinkTarget,
		})
	}
	written, err := zegMarshalIndex(entries, int(ix.Align), ix.CreatedAt, ix.CtxMax)
	if err != nil {
		t.Fatal(err)
	}
	if sha256Hex(written) != sha256Hex(orig) {
		t.Fatalf("旧蛋索引重写后字节漂移：\n orig=%s\n wten=%s", string(orig), string(written))
	}
}

func TestEggEntryKeysRoundTrip(t *testing.T) {
	e := zegEntryJSON{
		Path:    "engine/llama-server",
		Role:    "engine",
		Bundled: true,
		Sources: []zegSourceJSON{
			{URL: "https://local/w.gguf", SHA256: "aaaa", Origin: zegOriginLocal, Revision: "r1"},
			{URL: "https://upstream/w.gguf", SHA256: "bbbb", Origin: zegOriginUpstream, Revision: "r2"},
		},
	}
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	var back zegEntryJSON
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back.Role != "engine" {
		t.Fatalf("role 未回传：%q", back.Role)
	}
	if !back.Bundled {
		t.Fatalf("bundled 未回传：got=false")
	}
	if len(back.Sources) != 2 {
		t.Fatalf("sources 数量不符：got=%d", len(back.Sources))
	}
	if back.Sources[0].Origin != zegOriginLocal || back.Sources[1].Origin != zegOriginUpstream {
		t.Fatalf("sources origin 不符：got=%q/%q", back.Sources[0].Origin, back.Sources[1].Origin)
	}
	if back.Sources[0].Revision != "r1" || back.Sources[1].Revision != "r2" {
		t.Fatalf("sources revision 不符：got=%q/%q", back.Sources[0].Revision, back.Sources[1].Revision)
	}
	if back.Sources[0].SHA256 != "aaaa" || back.Sources[1].SHA256 != "bbbb" {
		t.Fatalf("sources sha256 不符：got=%q/%q", back.Sources[0].SHA256, back.Sources[1].SHA256)
	}
}

func TestEggBundledAbsentIsFalse(t *testing.T) {
	// 条目 JSON 不含 `bundled` 键。
	js := `{"path":"a.txt","off":10,"size":5,"sha256":"deadbeef","mode":420}`
	var e zegEntryJSON
	if err := json.Unmarshal([]byte(js), &e); err != nil {
		t.Fatal(err)
	}
	if e.Bundled {
		t.Fatalf("缺 `bundled` 键却读成 true（✗ 把缺键当 true）")
	}
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
