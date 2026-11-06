// gen_cli_reference_ident_fp_test.go —— 面 `zh`/`en` 的**身份行归一**（`Q-211` 方案 B 的对偶面）。
//
// 病灶（实测两笔）：`--emit` 用现跑制品渲染 ⇒ 页里身份行带**制品**的 commit/build_time；提交
// 之后重编 `bin/zerg`，制品身份前进一格 ⇒ 整页指纹恒红；把页重 emit 一次再提交只换来下一格。
// 本测锁三格（`gcrFaceJudge` 直调 · 合成仓根 · 不碰真目标）：
//
//	① 只差身份行的值 ⇒ 面判绿（正是「提交后再重编」那一态 · 方案 B：`build_time` 不比）；
//	② 正文改一个字 ⇒ 面判红（归一 ✗ 吞内容差）；
//	③ 身份行整行被删 ⇒ 面判红（行数照判 —— 归一不是「身份行可有可无」）。
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	gcrTIdentOld = "> 身份 / identity：zerg 2.5.16 c25051ee6 2026-11-06T05:17:34Z"
	gcrTIdentNew = "> 身份 / identity：zerg 2.5.16 dcbb38f13 2026-11-06T05:22:14Z"
)

// gcrTPage —— 最小正式面：抬头 + 身份行 + 一张两列表（行数/字节都稳定）。
func gcrTPage(ident string) string {
	return strings.Join([]string{
		"# 参考 · 命令行",
		"",
		ident,
		"",
		"## 命令族与全部命令",
		"",
		"| 命令 | 档 |",
		"| --- | --- |",
		"| `zerg gate check` | D1 |",
		"",
	}, "\n")
}

func gcrTWrite(t *testing.T, root, rel, text string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// gcrTJudge —— 盘上 = `disk`、现渲染 = `want`（两页同文；生成区目标为空）。
func gcrTJudge(t *testing.T, disk, want string) []string {
	t.Helper()
	root := t.TempDir()
	gcrTWrite(t, root, gcrZHRel, disk)
	gcrTWrite(t, root, gcrENRel, disk)
	pages := &gcrPages{zh: want, en: want, data: &gcrData{}}
	return gcrFaceJudge(root, pages, nil, nil)
}

func TestGcrFaceIdentOnlyDriftGreen(t *testing.T) {
	if errs := gcrTJudge(t, gcrTPage(gcrTIdentOld), gcrTPage(gcrTIdentNew)); len(errs) != 0 {
		t.Fatalf("只差身份行的值 ⇒ 该判绿（方案 B：`build_time` 不比 · commit 不要求逐字相等），实得 %d 条红：%v",
			len(errs), errs)
	}
}

func TestGcrFaceContentDriftStillRed(t *testing.T) {
	disk := strings.Replace(gcrTPage(gcrTIdentOld), "| D1 |", "| D2 |", 1)
	if errs := gcrTJudge(t, disk, gcrTPage(gcrTIdentNew)); len(errs) == 0 {
		t.Fatal("正文改了一个字 ⇒ 面指纹必须判红（归一只许动身份行的值）")
	}
}

func TestGcrFaceMissingIdentStillRed(t *testing.T) {
	disk := strings.Replace(gcrTPage(gcrTIdentOld), gcrTIdentOld+"\n\n", "", 1)
	if errs := gcrTJudge(t, disk, gcrTPage(gcrTIdentNew)); len(errs) == 0 {
		t.Fatal("身份行整行缺失 ⇒ 面指纹必须判红（行数照判）")
	}
}
