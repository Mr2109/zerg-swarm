package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 登记表边界（2026-12-05 · GAP-20261128-08）· 两态（修前 RED）
//
// 门现文档写「整件豁免 = 洗白 ⇒ 不批」，却又说「机读件也请写 ref_prefix: "docs/"」——
// 而本门只扫 `docs/…` 类引用 ⇒ `ref_prefix: "docs/"` 对那一件等于把该件全部引文一笔勾掉
// = 换名的整件豁免。合规形态只有两种：具体 ref，或比扫描面更具体的前缀（如 `docs/zh/`）。

func TestRegistryBlanketPrefixRejected(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "reg.json")
	os.WriteFile(p, []byte(`{"entries":[{"file":"core/cmd/zerg/x.go","ref_prefix":"docs/","class":"ledger","reason":"整件都是夹具","date":"2026-12-05"}]}`), 0o644)
	_, bad := cdrLoadRegistry(p)
	if len(bad) != 1 || !strings.Contains(bad[0], "洗白") {
		t.Errorf("通用前缀 `docs/`（= 扫描面本身）必须按换名整件豁免拒（实得 %v）", bad)
	}
	// 具体 ref 照旧收
	os.WriteFile(p, []byte(`{"entries":[{"file":"core/cmd/zerg/x.go","ref":"docs/件.md","class":"ledger","reason":"用例正文里的夹具串","date":"2026-12-05"}]}`), 0o644)
	if _, bad2 := cdrLoadRegistry(p); len(bad2) != 0 {
		t.Errorf("具体 ref 不该被拒（实得 %v）", bad2)
	}
	// 更具体前缀照旧收
	os.WriteFile(p, []byte(`{"entries":[{"file":"core/cmd/zerg/x.go","ref_prefix":"docs/zh/","class":"ledger","reason":"该件里 docs/zh/ 下都是形态描述","date":"2026-12-05"}]}`), 0o644)
	if _, bad3 := cdrLoadRegistry(p); len(bad3) != 0 {
		t.Errorf("比扫描面更具体的前缀不该被拒（实得 %v）", bad3)
	}
}
