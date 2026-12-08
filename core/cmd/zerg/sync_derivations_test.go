package main

// 2026-12-08 · SD-14（设计稿《提交门减负》§7 V1–V2）
// 只测**干跑档**：真跑档会 exec 子命令（拿外部状态），不属单元测试范围。
// 三态：① 干跑幂等（两遍逐字节相同）② 未知面名 = 用法错（rc=2 并列出可用面）
//       ③ --no-sync 直接跳过（rc=0，一行说明）。

import (
	"bytes"
	"strings"
	"testing"
)

func runSync(t *testing.T, argv ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	rc := syncDerivationsGateMain(&out, &errb, argv)
	return rc, out.String(), errb.String()
}

// V1：干跑幂等 —— 同一棵树上跑两遍，输出必须逐字节相同。
func TestSyncDerivationsDryRunIdempotent(t *testing.T) {
	rc1, out1, _ := runSync(t, "--dry-run")
	rc2, out2, _ := runSync(t, "--dry-run")
	if rc1 != 0 || rc2 != 0 {
		t.Fatalf("干跑应 rc=0：第一遍 %d · 第二遍 %d", rc1, rc2)
	}
	if out1 != out2 {
		t.Fatalf("干跑不幂等（两遍输出不同）\n--- 1 ---\n%s\n--- 2 ---\n%s", out1, out2)
	}
	// 八面必须都出现在计划里（缺一面＝设计稿 §3.1 的 D 表漏了）
	for _, name := range []string{"d1-help", "d2-docs", "d3-fam", "d5a-markers", "d5b-excludes", "d6-matrix", "d7-errdetail", "d8-inventory"} {
		if !strings.Contains(out1, name) {
			t.Fatalf("计划里缺面 %s", name)
		}
	}
	// 干跑绝不能写盘：计划尾行必须自陈
	if !strings.Contains(out1, "未真跑、未写盘") {
		t.Fatalf("干跑尾行应自陈「未真跑、未写盘」，实得：%q", out1)
	}
}

// V2：未知面名 = 用法错（rc=2），且必须列出可用面（用户不用去翻设计稿）。
func TestSyncDerivationsUnknownFaceIsUsageError(t *testing.T) {
	rc, _, errs := runSync(t, "--only", "nosuch")
	if rc != 2 {
		t.Fatalf("未知面名应 rc=2，实得 %d", rc)
	}
	if !strings.Contains(errs, "可用面") || !strings.Contains(errs, "d1-help") {
		t.Fatalf("错误串应列出可用面，实得：%q", errs)
	}
}

// V3：--no-sync 旁路（与 repo commit 同名旗标）—— 直接跳过，rc=0。
func TestSyncDerivationsNoSyncSkips(t *testing.T) {
	rc, out, _ := runSync(t, "--no-sync")
	if rc != 0 {
		t.Fatalf("--no-sync 应 rc=0，实得 %d", rc)
	}
	if !strings.Contains(out, "跳过") {
		t.Fatalf("--no-sync 应明说跳过，实得：%q", out)
	}
}

// V4：--help 退 0 且带用法首行（命令面契约要求）。
func TestSyncDerivationsHelp(t *testing.T) {
	rc, out, _ := runSync(t, "-h")
	if rc != 0 {
		t.Fatalf("-h 应 rc=0，实得 %d", rc)
	}
	if !strings.HasPrefix(out, "usage: ") {
		t.Fatalf("-h 首行应是 usage:，实得：%q", sdFirstLine(out))
	}
}

// sdFirstLine —— 本文件私有小工具（包内已有同名函数，避免重声明）。
func sdFirstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// V5（SD-07 收口）：d5a 一旦接上生成器，**缺生成器数必须同步变小**。
//
// 病（2026-12-08 前）：d5a 是 nil ⇒ 计划里永远「缺 3 面」，而 `zerg registry sync`
// 早就是补行器 ⇒ 读者按计划去「等 SD-07」纯属白等。
// 判据：① d5a 那一行打印真命令；② 合计行缺生成器 = 1（只剩 d5b —— SD-09 定按建议不做）。
func TestSyncDerivationsD5aWiredToRegistrySync(t *testing.T) {
	rc, out, _ := runSync(t, "--dry-run")
	if rc != 0 {
		t.Fatalf("干跑应 rc=0，实得 %d", rc)
	}
	if !strings.Contains(out, "zerg registry sync") {
		t.Fatalf("d5a 应打印真命令 `zerg registry sync`，实得：\n%s", out)
	}
	if !strings.Contains(out, "缺生成器 1 面") {
		t.Fatalf("d5a/d7 都接上后应只剩 d5b 缺生成器（1 面），实得：\n%s", out)
	}
}
