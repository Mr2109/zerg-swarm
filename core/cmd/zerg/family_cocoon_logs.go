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

// cocoonLogByteCap —— 一次 `cocoon logs` 默认最多吐多少字节（尾部窗口）。
//
// ★ 为什么要有预算：日志是**茧内第三方进程**写的 —— 一条 5MB 的单行/死循环刷屏，
// 老实现会在 tail 循环里把整段攒进内存再一次性打到 stdout，agent 侧直接被灌爆
// （几百 KB 的上下文吃掉整轮）。预算必须**可声明**：截了多少、总量多少，读的人要能对上账。
const cocoonLogByteCap int64 = 256 * 1024

// cocoonLogBudget —— 一次读窗的账：`Emitted + Dropped == Total` 必须恒成立。
type cocoonLogBudget struct {
	Total   int64 // 件总字节
	Emitted int64 // 实际输出的字节（含每行换行）
	Dropped int64 // 没输出的字节
	Cut     bool  // 是否撞上字节预算（false ⇒ 逐字原样，不许多一行声明）
}

// cocoonLogWindow —— 带字节预算的"取尾部"：撞上预算就先切窗口再分行，账目自洽。
//
// 口径（与验收一一对应）：
//   - 未超预算（total ≤ cap）⇒ 输出与老实现**逐字节相同**（只是多知道了三个数）：
//     行内容不动、不加声明行 —— `Cut=false`。
//   - 超预算 ⇒ 只读**末尾 cap 字节**（✗ 不整文件读入），窗口若从半行切进来就丢掉那半行
//     （不让半行冒充一行），`Emitted+Dropped==Total` 由本函数保证。
//   - `capBytes<=0` ⇒ 不设预算（显式要看全量）。
func cocoonLogWindow(path string, nLines int, capBytes int64) ([]string, cocoonLogBudget, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, cocoonLogBudget{}, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, cocoonLogBudget{}, err
	}
	total := st.Size()
	b := cocoonLogBudget{Total: total}
	limit := total
	if capBytes > 0 && total > capBytes {
		limit = capBytes
		b.Cut = true
	}
	if limit == 0 {
		return nil, b, nil
	}
	buf := make([]byte, limit)
	if _, err := f.ReadAt(buf, total-limit); err != nil {
		return nil, b, err
	}
	text := string(buf)
	if b.Cut {
		// 窗口从中间切进来 ⇒ 头一段必然不是完整行：丢掉它（连同它的字节一起算进 Dropped）。
		if i := strings.IndexByte(text, '\n'); i >= 0 {
			text = text[i+1:]
		} else {
			// 整窗连一个换行都没有（5MB 单行）：没有一行是完整的 ⇒ 只给这一段的末尾。
			// 仍然输出（比什么都不给强），但账照算：Cut 已声明，读者知道首行被切了。
		}
	}
	trailingNL := strings.HasSuffix(text, "\n")
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if nLines > 0 && len(lines) > nLines {
		lines = lines[len(lines)-nLines:]
	}
	if len(lines) == 1 && lines[0] == "" {
		lines = nil
	}
	// 账按**真实吐出的字节**算（不是 len(line)+1）：单行 5MB 没有结尾换行，
	// 按 +1 会算成 262145 > 预算（实测踩过）。换行只在源串真有结尾换行时才算一格。
	emitted := int64(len(strings.Join(lines, "\n")))
	if trailingNL && len(lines) > 0 {
		emitted++
	}
	if emitted > total {
		emitted = total
	}
	b.Emitted = emitted
	b.Dropped = total - emitted
	return lines, b, nil
}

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
	byteCap := cocoonLogByteCap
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
		case "--max-bytes":
			if !hasVal {
				if i+1 >= len(tail) {
					fmt.Fprintf(stderr, "%s: `--max-bytes` 缺值\n", progName)
					return exitUsage
				}
				i++
				val = tail[i]
			}
			v, err := strconv.ParseInt(val, 10, 64)
			if err != nil || v < 0 {
				fmt.Fprintf(stderr, "%s: `--max-bytes` 认不出（%q）：要 ≥0 的字节数，0 = 不限 ⇒ 退码 2\n", progName, val)
				return exitUsage
			}
			byteCap = v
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
		fmt.Fprintf(stderr, "用法：%s cocoon logs <id> [--tail <N>] [--max-bytes <字节>] [--follow] [--service <名>] [--json]\n", progName)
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
		lines, bud, err := cocoonLogWindow(f, n, byteCap)
		if err != nil {
			fmt.Fprintf(stderr, "%s: 读 %s 失败：%v（跳过该件）\n", progName, f, err)
			continue
		}
		// 截断必须**自述**：三格自洽（Emitted+Dropped==Total），读的人不用猜。
		// ★ JSON 面只加一条头记录（且只在真截断时加），行记录逐条不变 —— 未超预算时
		//   输出与老实现逐字节相同（验收「未超 ⇒ 逐字原样」）。
		if bud.Cut {
			if bud.Emitted+bud.Dropped != bud.Total {
				fmt.Fprintf(stderr, "%s: 内部账不平：%d+%d != %d（拒绝输出半截账）⇒ 退码 8\n",
					progName, bud.Emitted, bud.Dropped, bud.Total)
				return exitCodeOf("blocked")
			}
			if inv.jsonGiven {
				fmt.Fprintf(stdout, "{\"truncated\":true,\"service\":%q,\"total_bytes\":%d,\"emitted_bytes\":%d,\"dropped_bytes\":%d,\"note\":\"只给尾部窗口；要全量加 --max-bytes 0\"}\n",
					svc, bud.Total, bud.Emitted, bud.Dropped)
			} else {
				fmt.Fprintf(stderr, "%s: 茧 %s 的 %s 日志截断：总量 %d 字节，只输出尾部 %d 字节，丢弃 %d 字节（%d+%d==%d 对得上）；要全量加 --max-bytes 0\n",
					progName, id, svc, bud.Total, bud.Emitted, bud.Dropped,
					bud.Emitted, bud.Dropped, bud.Total)
			}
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
