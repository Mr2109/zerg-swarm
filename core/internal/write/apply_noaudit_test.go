package write

// apply_noaudit_test.go —— T6 薄壳的契约测试（2026-11-07）。
//
// 薄壳（CLI `fs write` 的 ZERG_FS_KERNEL=1 档）依赖一条分工：
//   内核负责落件，**审计仍由 CLI 按既有形状写** ⇒ ApplyNoAudit 必须
//     ① 真的把字节落到盘上、回执的 sha 与盘上一致；
//     ② 一行审计都不写（否则 CLI 那边再写一遍 = 同一笔两行账）。
// 同时钉住反面：Apply（默认面）仍要写审计——拆分不是把审计能力弄丢。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplyNoAuditWritesFileWithoutAuditLine(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	t.Setenv("ZERG_STATE_DIR", state)

	target := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(target, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	p, err := BuildPlan(Op{Kind: OpWrite, Path: target, Content: []byte("new\n")}, dir)
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	meta := Meta{Source: "test", Actor: "tester", ActorSource: "parent", PlanID: "p-noaudit"}
	rc, err := ApplyNoAudit(p, meta)
	if err != nil {
		t.Fatalf("ApplyNoAudit: %v", err)
	}

	// ① 盘上事实
	got, rerr := os.ReadFile(target)
	if rerr != nil {
		t.Fatalf("读回: %v", rerr)
	}
	if string(got) != "new\n" {
		t.Fatalf("盘上内容 %q ≠ new\\n", string(got))
	}
	if rc.AfterSHA != p.AfterSHA || rc.Bytes != len("new\n") {
		t.Fatalf("回执与计划不一致：rc.AfterSHA=%s plan.AfterSHA=%s bytes=%d",
			rc.AfterSHA, p.AfterSHA, rc.Bytes)
	}

	// ② 一行审计都没有
	if b, aerr := os.ReadFile(filepath.Join(state, "edit_audit.jsonl")); aerr == nil && len(strings.TrimSpace(string(b))) > 0 {
		t.Fatalf("ApplyNoAudit 竟写了审计行：%s", string(b))
	}
}

func TestApplyStillWritesAuditLine(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	t.Setenv("ZERG_STATE_DIR", state)

	target := filepath.Join(dir, "b.txt")
	if err := os.WriteFile(target, []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := BuildPlan(Op{Kind: OpWrite, Path: target, Content: []byte("two\n")}, dir)
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	if _, err := Apply(p, Meta{Source: "test", Actor: "tester", ActorSource: "parent", PlanID: "p-audit"}); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	b, aerr := os.ReadFile(filepath.Join(state, "edit_audit.jsonl"))
	if aerr != nil {
		t.Fatalf("默认面必须写审计，但读不到：%v", aerr)
	}
	if !strings.Contains(string(b), "fs_after") || !strings.Contains(string(b), "p-audit") {
		t.Fatalf("审计行缺字段：%s", string(b))
	}
}
