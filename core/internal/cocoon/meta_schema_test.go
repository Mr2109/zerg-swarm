package cocoon

// meta_schema_test.go —— meta 信封版本协商（任务 cocoon-schema）。
//
// 判据（验收「旧 schema ⇒ rc≠0 且说清，不降级」）：
//
//	① 声明了本版不认的 schema（含旧版 "zerg/cocoon/v0"）⇒ Load **拒**，
//	   errors.Is(err, ErrSchemaUnsupported)，文案里同时点名「写的是什么」与「本版认什么」。
//	② 未标注 schema 的老 meta ⇒ 可读（不许让在跑的茧失联），但 `SchemaState()` 必须说 v0，
//	   ✗ 不许装作 v1。
//	③ 老 meta 一旦写回（Save / SetPhase）⇒ 落盘升到 v1（v0→v1 只多这一格标签）。
//	④ 本版写的 meta 读回是 v1、字段原样（别把 ID/phase 写丢）。

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeMetaJSON(t *testing.T, path string, kv map[string]any) {
	t.Helper()
	b, err := json.MarshalIndent(kv, "", "  ")
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}

// ① 旧/未知 schema 拒执，且说清两头。
func TestLoadRejectsUnsupportedSchema(t *testing.T) {
	for _, declared := range []string{MetaSchemaV0, "zerg/cocoon/v9", "whatever/v3"} {
		t.Run(declared, func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, "meta.json")
			writeMetaJSON(t, p, map[string]any{
				"schema": declared, "id": "c1", "phase": string(PhaseCreated),
			})
			_, err := Load(p)
			if err == nil {
				t.Fatalf("✗ 声明 schema=%q 的 meta 被读了（静默降级）", declared)
			}
			if !errors.Is(err, ErrSchemaUnsupported) {
				t.Fatalf("✗ 不是 ErrSchemaUnsupported（没法程序化区分）：%v", err)
			}
			msg := err.Error()
			if !strings.Contains(msg, declared) || !strings.Contains(msg, MetaSchema) {
				t.Fatalf("✗ 文案没说清「写的是 X / 只认 Y」：%v", msg)
			}
			// 拒执必须是**只读**的：meta 本身一个字节都不许被改（锁件是既有读面，不算改动）。
			after, _ := os.ReadFile(p)
			if !strings.Contains(string(after), declared) {
				t.Errorf("✗ 拒执路径改了 meta 本体")
			}
		})
	}
}

// ② 未标注即 v0：能读，且判词点明是 v0。
func TestLoadLegacyUnlabeledIsReadableAndNamed(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "meta.json")
	writeMetaJSON(t, p, map[string]any{"id": "legacy1", "phase": string(PhaseRunning)})
	m, err := Load(p)
	if err != nil {
		t.Fatalf("✗ 未标注 schema 的老 meta 读不了（在跑的茧会失联）：%v", err)
	}
	if m.Schema != "" {
		t.Fatalf("✗ Load 擅自把 v0 改写成 %q（读面不许动手）", m.Schema)
	}
	if got := m.SchemaState(); !strings.HasPrefix(got, "v0") {
		t.Fatalf("✗ 报话没点明 v0：%q", got)
	}
}

// ③ 老 meta 写回升 v1；④ 本版 meta 读回字段原样。
func TestSaveUpgradesLegacyAndRoundTrips(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "meta.json")
	writeMetaJSON(t, p, map[string]any{"id": "legacy2", "phase": string(PhaseStarting)})
	m, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if err := Save(p, m); err != nil {
		t.Fatalf("Save: %v", err)
	}
	var raw map[string]any
	b, _ := os.ReadFile(p)
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if raw["schema"] != MetaSchema {
		t.Fatalf("✗ 写回落盘 schema=%v，没升到 %s", raw["schema"], MetaSchema)
	}
	if raw["id"] != "legacy2" {
		t.Fatalf("✗ 升级把 id 写丢了：%v", raw["id"])
	}

	// 本版：New → Save → Load，四格关键字段原样。
	p2 := filepath.Join(t.TempDir(), "meta.json")
	n := New("c9", "egg9", "Mr2109")
	n.Phase = PhaseStarting
	n.PID = 4321
	if err := Save(p2, n); err != nil {
		t.Fatalf("Save(New): %v", err)
	}
	got, err := Load(p2)
	if err != nil {
		t.Fatalf("Load(New): %v", err)
	}
	if got.Schema != MetaSchema || got.ID != "c9" || got.Phase != PhaseStarting || got.PID != 4321 {
		t.Fatalf("✗ 往返丢字段：%+v", got)
	}
}
