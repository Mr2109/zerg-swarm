package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 二期减负（O7）负控：单测步识别**只认显式标记** —— 步名怎么改都不影响。
func TestGateUnitTestStepsByKindNotName(t *testing.T) {
	const renamed = "乙: 整模块单测（改了名 · 不含 go 字样）"
	steps := []pgsStep{
		{Name: renamed, kind: gateUnitTestKind, kindOK: true},
		{Name: "甲: go test ./... -count=1", kind: "", kindOK: true},  // 名字像单测步但**没标记**
		{Name: "丙: go test -race ./...", kind: "race", kindOK: true}, // 别的标记 ⇒ 不认
	}
	got := gateUnitTestSteps(steps)
	if len(got) != 1 || got[0] != renamed {
		t.Fatalf("单测步识别必须只认 kind 标记（改名不影响）· ✗ 不看步名；实得 %q", got)
	}
}

// 机读面 `kind` 格 ⇒ pgsStep.kind / kindOK（缺格向后兼容：不判、不炸）。
func TestGateUnitTestStepsParseKindCell(t *testing.T) {
	doc := `{"count":2,"steps":[` +
		`{"scope":"go","mode":"rc","name":"core: go test ./... -count=1","kind":"unit-test","fast":false},` +
		`{"scope":"go","mode":"tri","name":"core: 受影响包 go test","fast":true}]}`
	steps, _, isM, perr := pgsParseListJSON(doc)
	if !isM || perr != "" {
		t.Fatalf("机读面该认出来且无形状错，实得 isM=%v perr=%q", isM, perr)
	}
	if steps[0].kind != gateUnitTestKind || !steps[0].kindOK {
		t.Errorf("第一格 kind 该读成 %q（kindOK=true），实得 %q/%v", gateUnitTestKind, steps[0].kind, steps[0].kindOK)
	}
	if steps[1].kindOK {
		t.Errorf("缺 kind 格的步该判 kindOK=false（向后兼容：不判），实得 %v", steps[1].kindOK)
	}
	if got := gateUnitTestSteps(steps); len(got) != 1 || got[0] != "core: go test ./... -count=1" {
		t.Errorf("只该认带标记的那一步，实得 %q", got)
	}
}

// 全量档 fail-closed：机读面**没有 kind 格** ⇒ 认不出单测步 ⇒ 必须报错（✗ 退回步名猜）。
func TestGateUnitTestStepsNoKindFaceFailsClosed(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, filepath.Dir(gateScriptRel)), 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/bash\n" +
		"printf '%s\\n' '{\"count\":1,\"steps\":[{\"scope\":\"go\",\"mode\":\"rc\",\"name\":\"core: go test ./... -count=1\",\"fast\":false}]}'\n"
	if err := os.WriteFile(filepath.Join(root, gateScriptRel), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := gateFullStepRows(root); err == nil || !strings.Contains(err.Error(), "kind") {
		t.Fatalf("无 kind 格 ⇒ 必须 fail-closed 且点名 kind，实得 err=%v", err)
	}
}

// 正控（全量档）：机读面带 kind 格 ⇒ 逐条读回、单测步按标记挑出（改名也认）。
func TestGateUnitTestStepsReadsKindFromScript(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, filepath.Dir(gateScriptRel)), 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/bash\n" +
		"printf '%s\\n' '{\"count\":2,\"steps\":[" +
		"{\"scope\":\"go\",\"mode\":\"rc\",\"name\":\"乙: 整模块单测（改名后）\",\"kind\":\"unit-test\",\"fast\":false}," +
		"{\"scope\":\"go\",\"mode\":\"tri\",\"name\":\"core: 受影响包 go test\",\"kind\":\"\",\"fast\":true}]}'\n"
	if err := os.WriteFile(filepath.Join(root, gateScriptRel), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	rows, err := gateFullStepRows(root)
	if err != nil {
		t.Fatalf("机读面带 kind 格 ⇒ 该读回，实得 err=%v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("该读回 2 条，实得 %d", len(rows))
	}
	if got := gateUnitTestSteps(rows); len(got) != 1 || got[0] != "乙: 整模块单测（改名后）" {
		t.Errorf("按 kind 该只挑出那一条（步名已改），实得 %q", got)
	}
}
