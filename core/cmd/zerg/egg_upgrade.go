package main

// egg_upgrade.go —— `zerg egg engine-swap`：把「升引擎」能力接进命令树（E4 · 2026-11-11）。
//
// 为什么需要这条：`zegV2UpgradeEngine` 一直只在**引擎替换路径内部**被调用，
// 命令行拿不到 ⇒ 想验「升级不踩坏尾签 / 数据区字节不变」只能跑整条替换流程。
// 本件只做**接线**：✗ 不改 `zegV2UpgradeEngine` 的任何语义。
//
// 用法（位置参数两枚，✗ 不新增旗标）：
//
//	zerg egg engine-swap <卵包.egg> <新引擎源目录>
//
// 语义：源目录里的引擎段与旧表对比，变了的整段追加到尾部，其余段复用旧偏移；
// 数据区前段一个字节不碰（`rep.DataSHABefore == rep.DataSHAAfter`）。
//
// ★ 尾签：升级前若有尾块会被**抹掉**（`rep.SigStripped=true`）——重签走既有 `zerg egg sign`。

import (
	"fmt"
	"io"
	"os"
	"time"
)

func cmdEggUpgrade(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) != 2 {
		fmt.Fprintf(stderr, "%s: `%s egg engine-swap` 要两枚位置参数：<卵包.egg> <新引擎源目录> ⇒ 用法错 2\n",
			progName, progName)
		fmt.Fprintf(stderr, "See '%s egg engine-swap --help'。\n", progName)
		return exitUsage
	}
	egg, src := inv.args[0], inv.args[1]
	if _, err := os.Stat(egg); err != nil {
		fmt.Fprintf(stderr, "%s: 卵件不存在：%v\n", progName, err)
		return exitFail
	}
	if fi, err := os.Stat(src); err != nil || !fi.IsDir() {
		fmt.Fprintf(stderr, "%s: 第二枚参数必须是**目录**（新引擎源目录）\n", progName)
		return exitUsage
	}

	now := time.Now().UTC().Format(time.RFC3339)
	rep, err := zegV2UpgradeEngine(egg, src, now)
	if err != nil {
		fmt.Fprintf(stderr, "%s: 升引擎失败：%v\n", progName, err)
		return exitFail
	}

	fmt.Fprintf(stdout, "已升引擎：%s\n", egg)
	fmt.Fprintf(stdout, "  gen %d → %d · uuid=%s\n", rep.GenOld, rep.GenNew, rep.UUID)
	same := rep.DataSHABefore == rep.DataSHAAfter
	verdict := "**一字未动**"
	if !same {
		verdict = "被改动（✗ 不该发生）"
	}
	fmt.Fprintf(stdout, "  数据区 sha 前=%s 后=%s ⇒ %s\n",
		zegShortSHA(rep.DataSHABefore), zegShortSHA(rep.DataSHAAfter), verdict)
	fmt.Fprintf(stdout, "  追加 %d 字节 @ off=%d · 引擎段变 %v · 丢 %v\n",
		rep.BytesAppended, rep.FirstWriteOff, rep.EnginesChanged, rep.EnginesDropped)
	if rep.SigStripped {
		fmt.Fprintln(stdout, "  ★ 尾签：旧尾块已抹掉 ⇒ **已修改·未签名**（补签：zerg egg sign <卵包.egg>）")
	} else {
		fmt.Fprintln(stdout, "  尾签：本机无尾块（未签名蛋）⇒ 无需抹签")
	}
	if !rep.Changed {
		fmt.Fprintln(stdout, "  （无变化：引擎段与旧表一致 ⇒ 零字节写，gen 不增）")
	}
	return exitOK
}
