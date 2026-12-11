package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestAfmZeroStepRegistry —— GAP-20261126-03 的正门判据（零步脚本件登记表读取）。
//
// 口径：`scripts/gates/zero-step-scripts.json` 里登记了「路径 → 为什么不该挂门」的件，
// `--emit` 才给它们补 `steps: []` 的合法条目。本测试钉三件事：
//
//	① 正常读 ⇒ 拿到 path→理由
//	② 件不存在 ⇒ ok=false（调用方 fail-closed：全部仍算未声明，✗ 静默放行）
//	③ 理由为空串 ⇒ 原样返回空串（调用侧据此仍判未声明 —— 空理由不算声明）
func TestAfmZeroStepRegistry(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "scripts", "gates")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// ② 件不存在
	if _, ok := afmZeroStepRegistry(root); ok {
		t.Fatal("登记表不存在时应 ok=false（fail-closed），✗ 不许当空表放行")
	}
	// ① 正常
	body := `{"scripts":{"scripts/calib/calib-x3-model.sh":"标定工具，人工跑","scripts/svc/x.sh":"  "}}`
	if err := os.WriteFile(filepath.Join(dir, "zero-step-scripts.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	m, ok := afmZeroStepRegistry(root)
	if !ok {
		t.Fatal("登记表存在且形状对 ⇒ ok=true")
	}
	if m["scripts/calib/calib-x3-model.sh"] == "" {
		t.Fatal("有理由的件应原样读出理由")
	}
	// ③ 空理由原样返回（由调用侧 TrimSpace 后判空 ⇒ 仍算未声明）
	if got := m["scripts/svc/x.sh"]; got != "  " {
		t.Fatalf("空理由应原样返回（由调用侧判空），得到 %q", got)
	}
}
