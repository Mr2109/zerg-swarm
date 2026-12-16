package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/chunkxfer"
)

// cmdFSXferGc —— `zerg fs xfer gc` 命令壳：清理续写目录里的续写孤儿（`.part` 孤儿）。
//
// 行为（与任务契约逐字对齐）：
//   - 目录参数：取第一个位置参数；缺省 = 状态目录 `~/.zerg/state`（经 stateDirOf）。
//   - `--ttl <时长>`：time.ParseDuration 格式（`30m`/`2h`）；缺省 30m；解析失败 ⇒ 退码 2 并点名。
//   - `--dry-run`：只列出「将被清」的件（路径），不删，返回 0。
//   - 真跑未带 `--yes` ⇒ 退码 2 并提示「真跑要 --yes」（D2 口径）。
//   - 真跑要 `--yes`：调 chunkxfer.GC(dir, ttl)，打印「已清 N 件」与逐条路径；
//     目录不存在 ⇒ 打印「目录不存在」并返回 0（幂等，不算错）。
//   - 输出形态跟 fs 族一致：一行一项纯文本，别用 JSON 长格式。
func cmdFSXferGc(inv *invocation, stdout, stderr io.Writer) int {
	dir := ""
	if len(inv.args) > 0 {
		dir = inv.args[0]
	}
	if dir = strings.TrimSpace(dir); dir == "" {
		dir = stateDirOf()
	}

	ttl := 30 * time.Minute
	if s := strings.TrimSpace(inv.flagVal("--ttl")); s != "" {
		parsed, err := time.ParseDuration(s)
		if err != nil {
			fmt.Fprintf(stderr, "%s: --ttl 解析失败 %q：%v（要 30m/2h 这类 time.ParseDuration 格式）\n", progName, s, err)
			return exitUsage
		}
		ttl = parsed
	}

	// 目录不存在 = 幂等：不算错，打印「目录不存在」返回 0。
	if _, err := os.Stat(dir); err != nil {
		fmt.Fprintf(stdout, "目录不存在: %s\n", dir)
		return exitOK
	}

	// GC 只删不列 ⇒ dry-run 把目录拷进临时目录再跑 GC（真文件一字不动）。
	if inv.dryRun {
		removed, err := gcInCopy(dir, ttl)
		if err != nil {
			fmt.Fprintf(stderr, "%s: 扫描失败：%v\n", progName, err)
			return exitFail
		}
		for _, name := range removed {
			fmt.Fprintf(stdout, "%s\n", filepath.Join(dir, name))
		}
		return exitOK
	}

	if !inv.yes {
		fmt.Fprintf(stderr, "%s: 真跑要 --yes（D2：危险动作不给 --yes 即退 2）\n", progName)
		return exitUsage
	}

	removed, err := chunkxfer.GC(dir, ttl)
	if err != nil {
		fmt.Fprintf(stderr, "%s: 清理失败：%v\n", progName, err)
		return exitFail
	}
	fmt.Fprintf(stdout, "已清 %d 件\n", len(removed))
	for _, name := range removed {
		fmt.Fprintf(stdout, "%s\n", filepath.Join(dir, name))
	}
	return exitOK
}

// gcInCopy —— 把 dir 拷进临时目录再调 chunkxfer.GC（dry-run：真文件一字不动）。
// ttl 对齐真跑判定（否则拿不到真实锁时 dry-run 会按 ttl=0 全清）。返回「将被删的基名」。
func gcInCopy(dir string, ttl time.Duration) ([]string, error) {
	tmp, err := os.MkdirTemp("", "zerg-fs-xfer-gc-dryrun-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	if err := copyDir(dir, tmp); err != nil {
		return nil, err
	}
	return chunkxfer.GC(tmp, ttl)
}

// copyDir —— 把 src 下的文件（含子目录）递归拷进 dst，dst 自身不留。
func copyDir(src, dst string) error {
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		target := filepath.Join(dst, e.Name())
		if e.IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			if err := copyDir(filepath.Join(src, e.Name()), target); err != nil {
				return err
			}
			continue
		}
		if err := fsGcCopyFile(filepath.Join(src, e.Name()), target); err != nil {
			return err
		}
	}
	return nil
}

// copyFile —— 拷一件（含其 .lock / .manifest —— GC 一并处理，dry-run 要对齐）。
func fsGcCopyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	// 对齐 mtime：让 dry-run 的 ttl 判定与真跑一致（对齐失败不致命）。
	fi, err := in.Stat()
	if err == nil {
		_ = os.Chtimes(dst, fi.ModTime(), fi.ModTime())
	}
	return nil
}
