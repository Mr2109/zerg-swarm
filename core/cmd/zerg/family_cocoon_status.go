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
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/cocoon"
)

var cocoonStatusFields = []string{"id", "phase", "pid", "pid_alive", "ports", "alive", "alive_state", "bridge_alive", "bridge_state", "reason"}

// cocoonBridgeState —— AI 桥（broker 的 unix socket 面）此刻的判词。
//
// ★ 为什么与 `alive` **正交**：`alive` 判的是「茧的进程在不在」，判不出「茧拿模型的腿通不通」。
// 断网茧（net=none）唯一的模型通路就是这条 socket —— 进程活得好好的、socket 面没绑或
// broker 崩了，茧照样一句模型都拿不到，而旧 status 会报 alive=true 让人以为一切正常。
const (
	bridgeUp     = "up"     // 状态件有、socket 是 socket 件、dial 得通
	bridgeStale  = "stale"  // socket 件还在但 dial 不通（broker 崩了，文件没来得及收）
	bridgeAbsent = "absent" // 没有状态件 / 状态件没记 socket（broker 从没起，或这档没开 socket 面）
	bridgeDown   = "down"   // 状态件记了 pid，但进程已不在
)

// cocoonBridgeProbe —— 真探一次 AI 桥：状态件 → pid 活 → socket 件是 socket → dial 200ms。
//
// ★ 四步缺一不可，任何一步「看着在」都不算通：只查 `os.Stat(socket)` 会把僵尸 socket 报成 up；
// 只查 pid 活会把「socket 没绑」报成 up（broker 的 socket 面绑不上时**不**让 broker 起不来，
// 这一档是常态而非异常，见 `cocoonBroker` 的 berr 分支）。
func cocoonBridgeProbe() (bool, string) {
	st, ok := cocoonBrokerReadState()
	if !ok {
		return false, bridgeAbsent
	}
	if st.PID <= 0 || !childTreeAlive(st.PID) {
		return false, bridgeDown
	}
	if st.Socket == "" {
		return false, bridgeAbsent
	}
	fi, err := os.Stat(st.Socket)
	if err != nil || fi.Mode()&os.ModeSocket == 0 {
		return false, bridgeStale
	}
	c, err := net.DialTimeout("unix", st.Socket, 200*time.Millisecond)
	if err != nil {
		return false, bridgeStale
	}
	_ = c.Close()
	return true, bridgeUp
}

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
		// ★ 信封版本不兼容 ≠ 茧不存在：把后者报成前者会让人去删一个还在跑的茧。
		if errors.Is(err, cocoon.ErrSchemaUnsupported) {
			inv.setErr("failed", "meta_read_failed", err.Error())
			fmt.Fprintf(stderr, "%s: 茧 %s 的 meta 读得到，但信封版本不兼容（拒执，不降级）：%v\n", progName, id, err)
			fmt.Fprintf(stderr, "  件：%s（本版只认 %s）⇒ 退码 1\n", cocoon.MetaPath(cdir), cocoon.MetaSchema)
			return exitFail
		}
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
	// 信封版本兼容读要**说出来**：不拒执 ≠ 静默当本版（v0 与 v1 的差别只有这一格标签）。
	if m.Schema == "" {
		reason += "（meta 未标 schema ⇒ 按 " + cocoon.MetaSchemaV0 + " 兼容读，写回时升 " + cocoon.MetaSchema + "）"
	}
	alive := m.Phase == cocoon.PhaseRunning && state == aliveStateAlive
	bridgeAlive, bridgeState := cocoonBridgeProbe()

	row := map[string]string{
		"id":           id,
		"phase":        string(m.Phase),
		"pid":          strconv.Itoa(m.PID),
		"pid_alive":    strconv.FormatBool(pidAlive),
		"ports":        dashIfEmpty(strings.Join(portCells, " ")),
		"alive":        strconv.FormatBool(alive),
		"alive_state":  state,
		"bridge_alive": strconv.FormatBool(bridgeAlive),
		"bridge_state": bridgeState,
		"reason":       reason,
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
	fmt.Fprintf(stdout, "  AI 桥：bridge_alive=%v · bridge_state=%s（与 alive 正交：alive 判茧的进程，bridge_alive 判茧拿模型的腿）\n",
		bridgeAlive, bridgeState)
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
