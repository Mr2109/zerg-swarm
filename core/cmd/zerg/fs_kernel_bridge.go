package main

// fs_kernel_bridge.go —— T6 薄壳：`fs write` 的落件改走 internal/write 内核。
//
// 开关：ZERG_FS_KERNEL=1（默认不设 ⇒ cmdFSWrite 走既有内联落件，一个字节不变）。
//
// 分工（2026-11-07 定）：
//   - 审计：仍由 cmdFSWrite 按既有形状写（fs_file_written + confirm/rollback_to/sibling_*），
//     内核侧走 ApplyNoAudit ⇒ 不重复、不丢字段。
//   - 落件：内核负责同件 flock、原子 temp+rename、写后读回对拍、不等即回滚。
//   - 回执：仍由 cmdFSWrite 的既有分支打印（本函数成功时不打印，失败时才落 stderr）。
//
// ✗ 这里绝不改语义：`after` 是 CLI 已经算好的**最终整件字节**，所以一律用 OpWrite，
//   （用 OpAppend 会让内核把 after 再追加一遍 ⇒ 内容翻倍）。

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	zwrite "github.com/Mr2109/zerg-swarm/core/internal/write"
)

// fsWriteKernel 用内核完成一次落件；成功返回 exitOK（回执由调用方打印），失败返回对应退码。
func fsWriteKernel(inv *invocation, stderr io.Writer, abs string, after []byte, by string) int {
	p, err := zwrite.BuildPlan(zwrite.Op{Kind: zwrite.OpWrite, Path: abs, Content: after}, repoRoot())
	if err != nil {
		return fsKernelErr(stderr, err)
	}
	// ★ T8（2026-11-10）：来源不再硬写 "parent"。
	// 人工放行（ZERG_WRITE_ALLOW=1）与虫族对话父进程走**同一个写面**，硬写就分不出
	// 「对话写的」与「人手动写的」。判据 = 与角色闸同一个函数 writeActorAllowed()：
	// 它返回的第二个值就是理由串（「人工放行（…=1）」/「虫族对话（父进程 …）」/「测试进程（…）」）。
	// 闭集 {parent, env, token} 见 internal/write/gate.go:55 —— ✗ 不在此自造第四类，
	// 所以「测试进程」那一档仍记 parent（它不是独立来源，只是同进程内直调）。
	actorSrc := "parent"
	if _, why := writeActorAllowed(); strings.Contains(why, writeActorAllowEnv+"=1") {
		actorSrc = "env"
	}
	meta := zwrite.Meta{
		Source:      "cli",
		Actor:       strings.TrimSpace(by),
		ActorSource: actorSrc,
		PlanID:      planTraceID(inv),
		Session:     strings.TrimSpace(os.Getenv("ZERG_CHAT_SESSION")),
	}
	if gerr := zwrite.Gate(p, meta); gerr != nil {
		return fsKernelErr(stderr, gerr)
	}
	if _, aerr := zwrite.ApplyNoAudit(p, meta); aerr != nil {
		return fsKernelErr(stderr, aerr)
	}
	return exitOK
}

// fsKernelErr 把内核错误翻成人面一行 + 退码（三分类对齐既有档位：
// modify ⇒ 2（改参数重发）、switch_tool ⇒ 8（换门/补前置）、retry ⇒ 1（可再试））。
func fsKernelErr(stderr io.Writer, err error) int {
	var we *zwrite.Error
	rc := exitFail
	hint := ""
	if errors.As(err, &we) {
		switch we.Kind {
		case zwrite.ErrModify:
			rc = exitUsage
		case zwrite.ErrSwitchTool:
			rc = exitBlocked
		}
		hint = "（" + we.Code + "）"
		if len(we.Next) > 0 {
			hint += " 下一步：" + strings.Join(we.Next, "；")
		}
	}
	fmt.Fprintf(stderr, "%s: 内核落件失败%s：%v ⇒ 退码 %d\n", progName, hint, err, rc)
	return rc
}
