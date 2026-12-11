package main

import (
	"strings"
	"testing"
)

// 悬空引用门 · 三条客观口径（2026-12-05 · GAP-20261128-08）· 两态（修前 RED）
//
// ① 测试件/夹具树里的假路径 = 判据自喂的靶子 ⇒ ledger（门现口径把 live 说成「该改」，
//    但测试件里的 `docs/件.md` 本就不该存在，要求"改指向"就是把判据拆了）。
// ② 分家前缀（01-设计/02-调研/03-评审/03-计划/调研/notes/其他/档案）的语义是文仓根
//    （分家后主仓只剩 docs/{zh,en,site,skills,常青}）。
// ③ 发布面根：开源文档系统只有最新版的详细（正式面）——门脚本里 `docs/<X>` 讲的是
//    publish/docs/<X>；发布面在 ⇒ 不算悬空。
// 负控：三条都不得把真断链洗白。

func TestDanglingRefsThreeObjectives(t *testing.T) {
	ctx := &cdrCtx{root: "/Users/ms01/00Zerg", docsRoot: "/Users/ms01/Zerg-docs"}

	// ① 源件是测试件 ⇒ 同一行哪怕带指路措辞「见 `」也必须判 ledger
	cls, why := cdrClassify(ctx, "core/cmd/zerg/who_references_test.go", "docs/调研/旧稿.md", "见 `docs/调研/旧稿.md`")
	if cls != "ledger" {
		t.Errorf("① 测试件内假路径必须 ledger（实得 %q · %s）", cls, why)
	}

	// ② 分家前缀：存在性照旧判主仓（主仓没那一层 ⇒ 仍悬空），落点必须按文仓根解析 ⇒ 仍报 + 建议改指
	if cdrRefExists(ctx, "docs/01-设计/") {
		t.Errorf("② 分家前缀不该被当成主仓有件（洗白）")
	}
	if got := cdrXrepoTreeOf(ctx, "docs/01-设计/"); len(got) == 0 {
		t.Errorf("② 分家前缀的落点必须解析到文仓根（Zerg-docs/01-设计 现读在）")
	}

	// ③ 发布面根：存在性照旧判主仓（主仓没有 docs/QUICKSTART.en.md ⇒ 仍悬空），落点必须解析到发布面
	if cdrRefExists(ctx, "docs/QUICKSTART.en.md") {
		t.Errorf("③ 发布面不该被当成主仓有件（洗白）")
	}
	if got := cdrXrepoTreeOf(ctx, "docs/QUICKSTART.en.md"); len(got) == 0 {
		t.Errorf("③ 发布面必须作为落点解析（publish/docs/QUICKSTART.en.md 现读在）")
	}

	// 负控（洗白闸）：三条都不许把真断链说成在
	if cdrRefExists(ctx, "docs/NEVER-A-FILE.md") {
		t.Errorf("负控失效：真不存在的引用被洗白")
	}
	if strings.HasSuffix("core/cmd/zerg/check_dangling_refs.go", "_test.go") {
		t.Fatalf("① 判据必须只收测试件")
	}
}
