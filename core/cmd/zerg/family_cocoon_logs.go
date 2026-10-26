// family_cocoon_logs.go —— `zerg cocoon logs <id> [--tail N] [--follow] [--service <名>] [--json]`
// 示例虫茧报告 P1：`open` 起服务时日志落 `<茧目录>/logs/<服务名>.log`，但**没有读命令** ⇒ 长任务排障只能去翻盘。
//
// 只读面：不写盘、不删、不动进程。`--follow` 常驻（Ctrl-C 退），`--json` 时逐行 NDJSON（便于 agent 逐条读）。
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/cocoon"
)

var cocoonLogsFields = []string{"service", "line"}

// cocoonLogTailBytes —— 取文件末尾约 n 行（从尾部按块回读，✗ 不整文件读入）。
func cocoonLogTailBytes(path string, n int) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := st.Size()
	const chunk = 32 * 1024
	var buf []byte
	off := size
	for off > 0 && strings.Count(string(buf), "\n") <= n {
		step := int64(chunk)
		if off-step < 0 {
			step = off
		}
		off -= step
		b := make([]byte, step)
		if _, err := f.ReadAt(b, off); err != nil {
			return nil, err
		}
		buf = append(b, buf...)
	}
	lines := strings.Split(strings.TrimRight(string(buf), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	if len(lines) == 1 && lines[0] == "" {
		return nil, nil
	}
	return lines, nil
}

// cmdCocoonLogs —— `zerg cocoon logs <id> [--tail N] [--follow] [--service <名>] [--json]`。
func cmdCocoonLogs(inv *invocation, stdout, stderr io.Writer) int {
	tail := inv.orig
	if len(inv.path) <= len(inv.orig) {
		tail = inv.orig[len(inv.path):]
	}
	id := ""
	service := ""
	n := 100
	follow := false
	for i := 0; i < len(tail); i++ {
		a := tail[i]
		name, val, hasVal := a, "", false
		if k := strings.Index(a, "="); k >= 0 {
			name, val, hasVal = a[:k], a[k+1:], true
		}
		switch name {
		case "--tail":
			if !hasVal {
				if i+1 >= len(tail) {
					fmt.Fprintf(stderr, "%s: `--tail` 缺值\n", progName)
					return exitUsage
				}
				i++
				val = tail[i]
			}
			v, err := strconv.Atoi(val)
			if err != nil || v <= 0 {
				fmt.Fprintf(stderr, "%s: `--tail` 认不出（%q）⇒ 退码 2\n", progName, val)
				return exitUsage
			}
			n = v
		case "--service":
			if !hasVal {
				if i+1 >= len(tail) {
					fmt.Fprintf(stderr, "%s: `--service` 缺值\n", progName)
					return exitUsage
				}
				i++
				val = tail[i]
			}
			service = val
		case "--follow":
			follow = true
		case "--json":
			// 全局面消费
		default:
			if strings.HasPrefix(a, "-") {
				fmt.Fprintf(stderr, "✗ 未知参数: %s\n", a)
				return exitUsage
			}
			if id != "" {
				fmt.Fprintf(stderr, "%s: `cocoon logs` 只收一个茧 id（又给了 %q）⇒ 退码 2\n", progName, a)
				return exitUsage
			}
			id = a
		}
	}
	if id == "" {
		fmt.Fprintf(stderr, "用法：%s cocoon logs <id> [--tail <N>] [--follow] [--service <名>] [--json]\n", progName)
		return exitUsage
	}
	if !cocoonValidID(id) {
		inv.setErr("usage", "bad_cocoon_id", "茧 id 非法")
		fmt.Fprintf(stderr, "%s: 茧 id %q 非法 ⇒ 退码 2\n", progName, id)
		return exitUsage
	}
	cdir := cocoonMetaDir(id)
	if _, err := cocoonReadMeta(cocoon.MetaPath(cdir)); err != nil {
		inv.setErr("failed", "cocoon_not_found", "meta 不存在")
		fmt.Fprintf(stderr, "%s: 茧 %s 不存在（%s 读不到）⇒ 退码 1\n", progName, id, cocoon.MetaPath(cdir))
		return exitFail
	}
	logDir := filepath.Join(cdir, "logs")
	files, err := filepath.Glob(filepath.Join(logDir, "*.log"))
	if err != nil || len(files) == 0 {
		inv.setErr("failed", "no_logs", "没有日志件")
		fmt.Fprintf(stderr, "%s: 茧 %s 没有日志（%s 下没有 *.log）⇒ 退码 1\n", progName, id, logDir)
		return exitFail
	}
	sort.Strings(files)
	if service != "" {
		want := filepath.Join(logDir, service+".log")
		if got := filepath.Clean(want); got != want {
			fmt.Fprintf(stderr, "%s: `--service` 只收服务名（不能带路径）⇒ 退码 2\n", progName)
			return exitUsage
		}
		if _, err := os.Stat(want); err != nil {
			inv.setErr("failed", "service_not_found", "该服务没有日志件")
			fmt.Fprintf(stderr, "%s: 茧 %s 没有服务 %q 的日志（%s 不存在）⇒ 退码 1\n", progName, id, service, want)
			return exitFail
		}
		files = []string{want}
	}

	emit := func(svc, line string) {
		if inv.jsonGiven {
			fmt.Fprintf(stdout, "{\"service\":%q,\"line\":%q}\n", svc, line)
			return
		}
		if len(files) > 1 {
			fmt.Fprintf(stdout, "[%s] %s\n", svc, line)
			return
		}
		fmt.Fprintf(stdout, "%s\n", line)
	}

	offsets := map[string]int64{}
	for _, f := range files {
		svc := strings.TrimSuffix(filepath.Base(f), ".log")
		lines, err := cocoonLogTailBytes(f, n)
		if err != nil {
			fmt.Fprintf(stderr, "%s: 读 %s 失败：%v（跳过该件）\n", progName, f, err)
			continue
		}
		for _, l := range lines {
			emit(svc, l)
		}
		if st, err := os.Stat(f); err == nil {
			offsets[f] = st.Size()
		}
	}
	if !follow {
		return exitOK
	}

	// --follow：200ms 轮询增量（✗ 不重开文件句柄；按 offset 读新字节）。
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for range tick.C {
		for _, f := range files {
			st, err := os.Stat(f)
			if err != nil {
				continue
			}
			off := offsets[f]
			if st.Size() <= off {
				continue
			}
			fh, err := os.Open(f)
			if err != nil {
				continue
			}
			buf := make([]byte, st.Size()-off)
			_, rerr := fh.ReadAt(buf, off)
			fh.Close()
			if rerr != nil {
				continue
			}
			svc := strings.TrimSuffix(filepath.Base(f), ".log")
			for _, l := range strings.Split(strings.TrimRight(string(buf), "\n"), "\n") {
				if l != "" {
					emit(svc, l)
				}
			}
			offsets[f] = st.Size()
		}
	}
	return exitOK
}
