package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestChsecGuardJSONInRepo —— 治本判据：JSON 报告默认不许落进仓内。
//
// 背景（2026-12-11 实测）：`--json entries` 在仓根产出一份 194,366,820 B（666 万行）
// 的报告，被提交 b11f4422c 顺手带进历史 ⇒ `code find` 永远跳过它、仓体积涨到 8.4GB。
// 本判据钉死四件事：
//
//	① 相对路径按**仓根**解析（不信 CWD）——正是事故形态
//	② 仓内绝对路径同样拒
//	③ 仓外（/tmp）照常放行
//	④ 根未知（root=""）不拦（不拿"不知道"当"违规"）
func TestChsecGuardJSONInRepo(t *testing.T) {
	root := t.TempDir()

	// ① 事故原形：`--json entries`
	if err := chsecGuardJSONInRepo(root, "entries"); err == nil {
		t.Fatalf("仓内相对路径必须被拒（事故原形 --json entries），实际放行")
	} else if !strings.Contains(err.Error(), "--allow-in-repo") {
		t.Fatalf("拒绝时必须指路 --allow-in-repo，实际：%v", err)
	}

	// ①b 子目录相对路径同样在仓内
	if err := chsecGuardJSONInRepo(root, filepath.Join("tmp", "report.json")); err == nil {
		t.Fatalf("仓内子目录相对路径必须被拒")
	}

	// ② 仓内绝对路径
	if err := chsecGuardJSONInRepo(root, filepath.Join(root, "out.json")); err == nil {
		t.Fatalf("仓内绝对路径必须被拒")
	}

	// ③ 仓外照常
	outside := filepath.Join(os.TempDir(), "chsec-guard-test.json")
	if err := chsecGuardJSONInRepo(root, outside); err != nil {
		t.Fatalf("仓外落点必须放行，实际拒了：%v", err)
	}

	// ③b 用 .. 跳出仓外也算仓外
	if err := chsecGuardJSONInRepo(root, filepath.Join("..", "chsec-out.json")); err != nil {
		t.Fatalf("跳出仓外的相对路径必须放行，实际拒了：%v", err)
	}

	// ④ root 未知不拦
	if err := chsecGuardJSONInRepo("", "entries"); err != nil {
		t.Fatalf("root 未知时不许拦（不拿不知道当违规）：%v", err)
	}
}
