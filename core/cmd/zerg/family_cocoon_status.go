// family_cocoon_status.go —— `zerg cocoon status <id> [--json <字段>]`（B3 · 示例虫茧报告 P2）。
//
// 病：`inspect` 有 phase，但**进程可能已经死了而 phase 仍是 running**（meta 是 open 时写的，
// 进程死了不会自己改）；长任务排障因此会把「已经挂了」误当「还在跑」。
//
// 判据（本仓既有口径）：phase 只作背景；**活判 = pid 还真在**（`childTreeAlive`：EPERM 也算活），
// 再把声明的端口逐个 dial 一次作为佐证（进程在但服务没起来 ⇒ pid_alive=true / 端口不可达）。
// ★ 退码：**判成功就是 0**（dead 是有效结论，不是命令失败）；判不了（meta 读不到）才非 0。
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/cocoon"
)

var cocoonStatusFields = []string{"id", "phase", "pid", "pid_alive", "ports", "alive", "alive_state", "reason"}

// cocoonPortProbe —— 探宿主端口是否可连（200ms 上限；连不上就是连不上，不重试）。
func cocoonPortProbe(hostPort int) bool {
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(hostPort)), 200*time.Millisecond)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// 三态常量 —— pid=0 不等于起茧失败：fake 后端本就不供进程（B3 报告 P2 追问）。
const (
	aliveStateAlive   = "alive"
	aliveStateNA      = "n/a"
	aliveStateDead    = "dead"
	aliveStateUnknown = "unknown"
)

// cocoonStatusState —— 活判三态。依据是 meta.backend（open 必写）+ 该后端是否供 pid；
// 不读环境变量、不拿端口可达当死证（fake 的 Expose 只记账、不转发）。
func cocoonStatusState(m *cocoon.Meta, pidAlive bool) string {
	if m.Phase == cocoon.PhaseFailed || m.Phase == cocoon.PhaseGone {
		return aliveStateDead
	}
	if m.PID > 0 {
		if pidAlive {
			return aliveStateAlive
		}
		return aliveStateDead
	}
	if m.Backend == "fake" && len(m.BackendPIDs) == 0 {
		return aliveStateNA
	}
	return aliveStateUnknown
}

// cocoonStatusPidCell —— 人读行的 pid 格：不适用时不写「不在」，免得被读成起茧失败。
func cocoonStatusPidCell(m *cocoon.Meta, state string) string {
	switch state {
	case aliveStateNA:
		return "—（本后端不供进程）"
	case aliveStateAlive:
		return strconv.Itoa(m.PID) + "（在）"
	case aliveStateDead:
		return strconv.Itoa(m.PID) + "（不在）"
	default:
		return strconv.Itoa(m.PID) + "（未登记）"
	}
}

// cmdCocoonStatus —— `zerg cocoon status <id> [--json <字段>]`。
func cmdCocoonStatus(inv *invocation, stdout, stderr io.Writer) int {
	tail := inv.orig
	if len(inv.path) <= len(inv.orig) {
		tail = inv.orig[len(inv.path):]
	}
	id := ""
	// ★ `verify` 是**位置词**、不是新旗标：`--verify` 要在 main.go 的旗标注册表里登记，
	//   而那份表是冻结面（本单不许动）⇒ 用 `cocoon status verify <id>` 表达同一个意思。
	//   唯一歧义是「真有个叫 verify 的茧」—— id 由 cocoonAllocID 签发（<名>-<8 位 hex>），
	//   不会等于这个词；再加「后面还有一枚」这条边界，`status verify` 单独给也不会被静默吞。
	verifyStub := false
	for i := 0; i < len(tail); i++ {
		a := tail[i]
		if a == "--json" {
			if i+1 < len(tail) && !strings.HasPrefix(tail[i+1], "-") {
				i++
			}
			continue
		}
		if strings.HasPrefix(a, "-") {
			fmt.Fprintf(stderr, "✗ 未知参数: %s\n", a)
			return exitUsage
		}
		if id == "" && !verifyStub && a == "verify" && i+1 < len(tail) {
			verifyStub = true
			continue
		}
		if id != "" {
			fmt.Fprintf(stderr, "%s: `cocoon status` 只收一个茧 id（又给了 %q）⇒ 退码 2\n", progName, a)
			return exitUsage
		}
		id = a
	}
	if id == "" {
		fmt.Fprintf(stderr, "用法：%s cocoon status <id> [--json <字段>]\n", progName)
		return exitUsage
	}
	if !cocoonValidID(id) {
		inv.setErr("usage", "bad_cocoon_id", "茧 id 非法")
		fmt.Fprintf(stderr, "%s: 茧 id %q 非法 ⇒ 退码 2\n", progName, id)
		return exitUsage
	}
	cdir := cocoonMetaDir(id)
	m, err := cocoonReadMeta(cocoon.MetaPath(cdir))
	if err != nil {
		inv.setErr("failed", "cocoon_not_found", "meta 不存在")
		fmt.Fprintf(stderr, "%s: 茧 %s 不存在（%s 读不到）⇒ 退码 1\n", progName, id, cocoon.MetaPath(cdir))
		return exitFail
	}

	if verifyStub {
		return cocoonStubVerify(inv, stdout, stderr, id, cdir)
	}

	pidAlive := m.PID > 0 && childTreeAlive(m.PID)
	// 端口佐证：inner→host，逐个 dial。
	inners := make([]int, 0, len(m.Ports))
	for in := range m.Ports {
		inners = append(inners, in)
	}
	sort.Ints(inners)
	portCells := make([]string, 0, len(inners))
	anyReach := false
	for _, in := range inners {
		host := m.Ports[in]
		ok := cocoonPortProbe(host)
		if ok {
			anyReach = true
		}
		mark := "✗"
		if ok {
			mark = "✓"
		}
		portCells = append(portCells, fmt.Sprintf("%d→%d%s", in, host, mark))
	}

	state := cocoonStatusState(m, pidAlive)
	reason := ""
	switch state {
	case aliveStateNA:
		reason = "本后端 " + m.Backend + " 不提供进程（无 pid 可判）⇒ 不是起茧失败；端口仅记账、不转发"
	case aliveStateUnknown:
		reason = "meta 未登记可判后端且无 pid ⇒ 判不了（不算死）"
	case aliveStateDead:
		if m.Phase != cocoon.PhaseRunning {
			reason = "phase=" + string(m.Phase) + "（进程不会因为 phase 而活）"
		} else {
			reason = "pid " + strconv.Itoa(m.PID) + " 已不在"
		}
	default:
		if len(inners) > 0 && !anyReach {
			reason = "进程在，但声明的端口一个都连不上（服务没起来 / 还在启动）"
		} else {
			reason = "进程在" + map[bool]string{true: "，端口可达", false: ""}[anyReach]
		}
	}
	alive := m.Phase == cocoon.PhaseRunning && state == aliveStateAlive

	row := map[string]string{
		"id":          id,
		"phase":       string(m.Phase),
		"pid":         strconv.Itoa(m.PID),
		"pid_alive":   strconv.FormatBool(pidAlive),
		"ports":       dashIfEmpty(strings.Join(portCells, " ")),
		"alive":       strconv.FormatBool(alive),
		"alive_state": state,
		"reason":      reason,
	}
	if inv.jsonGiven {
		fs := inv.fields
		if len(fs) == 0 {
			fs = cocoonStatusFields
		}
		sel := map[string]string{}
		for _, f := range fs {
			if v, ok := row[f]; ok {
				sel[f] = v
			}
		}
		b, _ := json.Marshal(sel)
		fmt.Fprintln(stdout, string(b))
		return exitOK
	}
	fmt.Fprintf(stdout, "%s: 茧 %s · phase=%s · pid=%s · alive=%v · alive_state=%s\n", progName, id, m.Phase,
		cocoonStatusPidCell(m, state), alive, state)
	if len(portCells) > 0 {
		fmt.Fprintf(stdout, "  端口：%s\n", strings.Join(portCells, "  "))
	}
	fmt.Fprintf(stdout, "  判定：%s\n", reason)
	return exitOK
}

// cocoonStubVerify — `cocoon status verify <id>`：只核替身完整性（不起进程、不探端口）。
//
// 退码：0 一致 / 1 不符或漂移（逐项点名：茧内件被替换、源件改了而 stub 未重生）/
// 2 判不了（没有 stub.json 或四格不全 —— ✗ 不当成一致）。
func cocoonStubVerify(inv *invocation, stdout, stderr io.Writer, id, cdir string) int {
	// ✗ 不给 --json：逐项点名要按行读（哪一件、want/got）；机器面要看结构化字段请走
	// `cocoon status <id> --json`（那面不判替身）。宁可按「没有这个用法」退 2，也不静默换个输出形。
	if inv.jsonGiven {
		fmt.Fprintf(stderr, "%s: `cocoon status verify` 只有人面（逐项点名）—— ✗ 不给 --json ⇒ 退码 2\n", progName)
		return exitUsage
	}
	r := cocoon.VerifyStub(cdir)
	fmt.Fprintf(stdout, "%s: 茧 %s 的替身 · %s\n", progName, id, r.Dir)
	for _, c := range r.Checks {
		mark := "✓"
		switch c.State {
		case cocoon.StubCheckMismatch, cocoon.StubCheckDrift:
			mark = "✗"
		case cocoon.StubCheckUnjudgeable:
			mark = "?"
		}
		fmt.Fprintf(stdout, "  %s %-28s %s\n", mark, c.Name, c.Detail)
	}
	switch rc := r.ExitCode(); rc {
	case 0:
		fmt.Fprintf(stdout, "结论：替身完整（茧内件 · meta · 源件 三方 sha 一致）\n")
		return exitOK
	case 1:
		// ★ 不新开 detail 词条：`setErr` 第二参是登记式棘轮（新增取值即红）。
		//   验收面 = 退码 + 逐项点名（上面那些 ✗ 行）。
		fmt.Fprintf(stderr, "%s: ✗ 替身完整性不符（%d 项）⇒ 退码 1\n", progName, len(r.Failed()))
		return exitFail
	default:
		fmt.Fprintf(stderr, "%s: 替身判不了（meta 缺或四格不全）⇒ 退码 2\n", progName)
		return exitUsage
	}
}
