// weight_identity.go —— 启动后的「名字 ⟷ 真权重」对账（fail-closed · 不写 ready）。
//
// # 病（真机证据 · 2026-11-05）
//
// `zerg model start example-35b-v2 --yes` 回「已提交加载（子端接管）」，而 80 秒后
// 端口上活着的进程是 `-m ~/.zerg/eggs/Qwen3.8-27B/model.gguf`。命令面报了成功、
// 真进程却加载了另一个模型的权重 —— 账与进程脱节，且没有任何一处回读真 argv。
//
// 根因不是「名字拼路径」写错（doStart 的 spawn 行确实拼的是请求名对应的蛋），
// 而是**起后没有任何身份对账**：
//
//	① waitForReady 只看端口 /health 是否 200 —— 端口上是谁的进程、加载的哪份权重，
//	   一概不问；端口被上一代进程/别的模型占着时，健康检查照样通过 ⇒ 直接置 ready；
//	② 池里分配的端口在 findFreePort 关闭探测监听之后到 exec 绑定之间有一段窗口，
//	   这期间别的进程绑上同一端口，本端仍会「起成功」；
//	③ 异常路径（进程静默消失/被换掉）只留日志，不改变 ready 的写法。
//
// # 治法（本件）
//
// 起（含孵化）就绪判据之后、写 ready 之前，**回读真进程 argv**（`ps -ww -o args=`，
// 只读、不动进程），把 `-m/--model` 的值与本次解析出的权重逐字对账；并把监听该端口的
// pid 与本进程 pid 对账。任一项不符 ⇒ 返回具名错误，调用方必须停掉刚起的进程、
// **不写 ready**（fail-closed）。
//
// 读不到（ps 失败 / 端口无人监听 / pid 不可用）同样**不当成功**：拿不到证据就不给结论。
package backend

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/agent/internal/registry"
)

// 可注入缝（测试用；生产恒为真实实现）。只在包内可见，避免外部误改。
var (
	readProcessArgvFn     = readProcessArgv
	portListenerPIDsFn    = portListenerPIDs
	listenerPIDsInRangeFn = listenerPIDsInRange
	verifyIdentityRetry   = 10 // ready 之后引擎可能晚一拍才 exec 完 argv 视图
	identityRetrySleep    = 200 * time.Millisecond
)

// readProcessArgv 回读**真进程**的命令行（macOS/Linux 的 `ps`，只读）。
//
// 为什么不用 sp.engineArgv：那是「我们打算起什么」，不是「内核里真起了什么」——
// 本缺陷要的正是后者。
func readProcessArgv(pid int) ([]string, error) {
	if pid <= 0 {
		return nil, fmt.Errorf("pid 不可用（%d）", pid)
	}
	out, err := exec.Command("ps", "-ww", "-o", "args=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return nil, fmt.Errorf("ps 读 pid=%d 失败: %w", pid, err)
	}
	line := strings.TrimSpace(string(out))
	if line == "" {
		return nil, fmt.Errorf("ps 对 pid=%d 返回空命令行（进程已不在？）", pid)
	}
	return strings.Fields(line), nil
}

// portListenerPIDs 返回监听该 TCP 端口的进程 pid（macOS `lsof -t`）。
func portListenerPIDs(port int) ([]int, error) {
	if port <= 0 {
		return nil, fmt.Errorf("端口不可用（%d）", port)
	}
	out, err := exec.Command("lsof", "-nP", "-iTCP:"+strconv.Itoa(port), "-sTCP:LISTEN", "-t").Output()
	if err != nil {
		// lsof 在「无人监听」时退码 1 —— 这不是执行失败，是「一个都没有」。
		if _, ok := err.(*exec.ExitError); ok && strings.TrimSpace(string(out)) == "" {
			return nil, nil
		}
		return nil, fmt.Errorf("lsof 读端口 %d 失败: %w", port, err)
	}
	var pids []int
	for _, f := range strings.Fields(string(out)) {
		if n, e := strconv.Atoi(f); e == nil && n > 0 {
			pids = append(pids, n)
		}
	}
	return pids, nil
}

// listenerPIDsInRange 一次 lsof 取「端口区间内全部 LISTEN 者」（pid → 它听的端口；-1 = 同 pid 多端口）。
//
// 为什么不逐端口调 portListenerPIDs：找回在跑的那一枚时要在整个池内找，
// 逐端口是上百次 fork（一次 stop 就卡在那儿），一次区间查询就够。
func listenerPIDsInRange(lo, hi int) (map[int]int, error) {
	if lo <= 0 || hi < lo || hi > 65535 {
		return nil, fmt.Errorf("端口区间不可用（%d-%d）", lo, hi)
	}
	out, err := exec.Command("lsof", "-nP", "-iTCP:"+strconv.Itoa(lo)+"-"+strconv.Itoa(hi),
		"-sTCP:LISTEN", "-Fpn").Output()
	if err != nil {
		// lsof 在「一个都没有」时退码 1 —— 不是执行失败，是空集。
		if _, ok := err.(*exec.ExitError); ok && strings.TrimSpace(string(out)) == "" {
			return map[int]int{}, nil
		}
		return nil, fmt.Errorf("lsof 读端口区间 %d-%d 失败: %w", lo, hi, err)
	}
	pids := map[int]int{}
	cur := 0
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		switch line[0] {
		case 'p':
			if n, e := strconv.Atoi(line[1:]); e == nil && n > 0 {
				cur = n
			} else {
				cur = 0
			}
		case 'n':
			if cur <= 0 {
				continue
			}
			i := strings.LastIndexByte(line, ':')
			if i <= 0 {
				continue
			}
			p, e := strconv.Atoi(line[i+1:])
			if e != nil || p <= 0 {
				continue
			}
			if prev, seen := pids[cur]; !seen {
				pids[cur] = p
			} else if prev != p {
				pids[cur] = -1 // 同 pid 听多个端口 ⇒ 不参与判定（调用方据此跳过）
			}
		}
	}
	return pids, nil
}

// portArgValue 从 argv 取 `--port N` / `--port=N`（引擎自称的监听端口）。
//
// 用处：找回在跑的那一枚时，argv 自称的端口必须与它**真在听**的端口一致；
// 不一致说明这条 argv 不是那个监听者的（pid 复用 / 包装脚本）⇒ 该证据不成立。
func portArgValue(argv []string) (int, bool) {
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		if a == "--port" {
			if i+1 < len(argv) {
				if n, e := strconv.Atoi(argv[i+1]); e == nil && n > 0 {
					return n, true
				}
			}
			return 0, false
		}
		if strings.HasPrefix(a, "--port=") {
			if n, e := strconv.Atoi(strings.TrimPrefix(a, "--port=")); e == nil && n > 0 {
				return n, true
			}
			return 0, false
		}
	}
	return 0, false
}

// weightArgNames 承载权重路径的参数名（llama.cpp 系用 -m/--model；ds4/其它 fork 用 --model）。
var weightArgNames = []string{"-m", "--model", "--model-path"}

// modelArgValue 从 argv 里取权重参数的值（按 `-m X` / `--model=X` 两种写法）。
func modelArgValue(argv []string) (string, bool) {
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		for _, name := range weightArgNames {
			if a == name {
				if i+1 < len(argv) {
					return argv[i+1], true
				}
				return "", false
			}
			if strings.HasPrefix(a, name+"=") {
				return strings.TrimPrefix(a, name+"="), true
			}
		}
	}
	return "", false
}

// sameWeightPath 判两个路径是否指向同一份文件。
//
// 先逐字比（filepath.Clean），再落到 inode 比（os.SameFile）——后者吃掉符号链接
// 与 `~` 展开差异（/var vs /private/var 这类是 macOS 上真会踩的）。
func sameWeightPath(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == "" || b == "" {
		return false
	}
	if a == b || filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	sa, ea := os.Stat(a)
	sb, eb := os.Stat(b)
	if ea == nil && eb == nil && os.SameFile(sa, sb) {
		return true
	}
	return false
}

// argvPointsAt 判 argv 里是否有某个参数就是 want 指向的文件（含 `--flag=/path` 形态）。
func argvPointsAt(argv []string, want string) bool {
	if strings.TrimSpace(want) == "" {
		return false
	}
	for _, a := range argv {
		if sameWeightPath(a, want) {
			return true
		}
		if i := strings.IndexByte(a, '='); i > 0 && sameWeightPath(a[i+1:], want) {
			return true
		}
	}
	return false
}

// weightIdentityError 具名拒因（调用方原样写进 error/message 与日志）。
type weightIdentityError struct {
	Model    string
	Egg      string
	Expected string
	Actual   string
	PID      int
	Port     int
	Reason   string
}

func (e *weightIdentityError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "权重身份对账不符：请求模型 %s", e.Model)
	if e.Egg != "" {
		fmt.Fprintf(&b, "（蛋 %s）", e.Egg)
	}
	fmt.Fprintf(&b, " 期望权重 %q", e.Expected)
	if e.Actual != "" {
		fmt.Fprintf(&b, "，真进程 pid=%d 的 -m 却是 %q", e.PID, e.Actual)
	} else {
		fmt.Fprintf(&b, "，但真进程 pid=%d 的 argv 里没有 -m/--model", e.PID)
	}
	if e.Port > 0 {
		fmt.Fprintf(&b, "（port=%d）", e.Port)
	}
	if e.Reason != "" {
		fmt.Fprintf(&b, " —— %s", e.Reason)
	}
	b.WriteString("；按 fail-closed 拒起，不写 ready")
	return b.String()
}

// resolveStartWeight —— 「模型名 → 蛋 → 主权重」的**唯一**解析点（启动前；不 spawn）。
//
// 返回 (权重路径, 蛋展开落点, 错误码, error)。错误码沿用既有面，避免命令面口径漂移：
//
//	egg_expand_failed     蛋件读不到 / 展不开（具名：模型 + 蛋件 + 落点）
//	egg_weight_ambiguous  展开后挑不出唯一主权重（零/多/读不到）
//	weight_source_missing 既没 egg 也没 file，或裸权重文件读不到 / 空文件
//
// 口径：**名字决定权重** —— 声明了蛋就只认蛋展开后的那唯一一份；不许静默回落 entry.File。
func resolveStartWeight(modelName string, entry *registry.ModelEntry) (weight, eggDir, code string, err error) {
	if entry == nil {
		return "", "", "weight_source_missing", fmt.Errorf("模型 %s：注册表里没有条目 —— 名字对应不到任何权重，拒起", modelName)
	}
	egg := strings.TrimSpace(entry.Egg)
	if egg != "" {
		res, xerr := ensureEggExpanded(modelName, entry)
		if xerr != nil {
			return "", "", "egg_expand_failed",
				fmt.Errorf("模型 %s 的蛋 %q 展不开 —— 拒起，✗ 不回落裸权重：%w", modelName, egg, xerr)
		}
		dir := res.Dst
		// `cmd-only` / 引擎驱动：蛋里可能没有 .gguf（MLX 是 safetensors + 清单），
		// 权重由引擎定义里的 {egg}/{manifest} 指过去 ⇒ 期望值就是蛋根。
		if entry.Backend == "cmd-only" || strings.TrimSpace(entry.Engine) != "" {
			if strings.TrimSpace(dir) == "" {
				return "", "", "egg_expand_failed",
					fmt.Errorf("模型 %s 的蛋 %q 展开后落点为空 —— 拒起（无法对账）", modelName, egg)
			}
			return dir, dir, "", nil
		}
		w, werr := pickMainWeight(dir)
		if werr != nil {
			return "", dir, "egg_weight_ambiguous",
				fmt.Errorf("模型 %s 的蛋 %q 展开到 %s 后取不到唯一主权重 —— 拒起：%w", modelName, egg, dir, werr)
		}
		if st, serr := os.Stat(w); serr != nil {
			return "", dir, "egg_weight_ambiguous",
				fmt.Errorf("模型 %s 的蛋 %q 选出的主权重 %s 读不到（%v）—— 拒起", modelName, egg, w, serr)
		} else if !st.Mode().IsRegular() {
			return "", dir, "egg_weight_ambiguous",
				fmt.Errorf("模型 %s 的蛋 %q 选出的主权重 %s 不是普通文件 —— 拒起", modelName, egg, w)
		} else if st.Size() <= 0 {
			return "", dir, "egg_weight_ambiguous",
				fmt.Errorf("模型 %s 的蛋 %q 选出的主权重 %s 是空文件（0 B）—— 拒起", modelName, egg, w)
		}
		return w, dir, "", nil
	}

	f := strings.TrimSpace(expandTilde(entry.File))
	if f == "" {
		return "", "", "weight_source_missing",
			fmt.Errorf("模型 %s 既没有 `egg:` 也没有 `file:` —— 名字对应不到任何权重，拒起", modelName)
	}
	st, serr := os.Stat(f)
	switch {
	case serr != nil:
		return "", "", "weight_source_missing",
			fmt.Errorf("模型 %s 的权重 %s 读不到（%v）—— 拒起（名字对应不到可用权重）", modelName, f, serr)
	case !st.Mode().IsRegular():
		return "", "", "weight_source_missing",
			fmt.Errorf("模型 %s 的权重 %s 不是普通文件 —— 拒起", modelName, f)
	case st.Size() <= 0:
		return "", "", "weight_source_missing",
			fmt.Errorf("模型 %s 的权重 %s 是空文件（0 B）—— 拒起", modelName, f)
	}
	return f, "", "", nil
}

// verifyWeightIdentity 起后对账（唯一入口）。
//
//	expectedWeight 本次按「模型名 → 蛋 → 主权重」解析出的真路径（逐字来自展开结果）
//	eggDir         蛋展开落点（引擎驱动/cmd-only 的蛋里可能没有 -m，靠它兜底对账）
//	pid            本端刚 spawn 的 pid；<=0 时从端口的监听者反查（孵化路径）
//	port           引擎端口
//
// 返回 nil 仅当：端口确实由 pid 在听，且真 argv 指向 expectedWeight（或包含 eggDir）。
// 证据面刚 ready 时可能有极短窗口（引擎 exec 后 ps/lsof 视图滞后）⇒ 有界重试；
// 重试仍不符即 fail-closed。
func verifyWeightIdentity(model, egg, expectedWeight, eggDir string, pid, port int) error {
	attempts := verifyIdentityRetry
	if attempts < 1 {
		attempts = 1
	}
	var last error
	for i := 0; i < attempts; i++ {
		last = verifyWeightIdentityOnce(model, egg, expectedWeight, eggDir, pid, port)
		if last == nil {
			return nil
		}
		if i+1 < attempts {
			time.Sleep(identityRetrySleep)
		}
	}
	return last
}

// verifyListenerOwner 只核对「这个端口由谁在听」（孵化单元 / 引擎驱动蛋用）。
//
// 为什么不在这里也查 `-m`：孵化单元的引擎命令来自蛋内声明（`cmd:` / engine 定义），
// 真 argv 里可能根本没有 `-m`（MLX 蛋、包装脚本、验收用的 noop 引擎）——
// 拿 `-m` 当硬判据会把合法卵一律拒掉。孵化面的权重由「单元名 = 模型名 + 蛋展开落点」
// 保证，运行面能证的是「端口归属本单元的那一枚」，这一条的证据强度与 `-m` 对账同源：
// 拿不到监听者 / 多监听者 / ping 不到 → 一律 fail-closed。
func verifyListenerOwner(model string, port int) (int, error) {
	listeners, err := portListenerPIDsFn(port)
	if err != nil {
		return 0, &weightIdentityError{Model: model, Port: port,
			Reason: fmt.Sprintf("读不到端口监听者（%v）", err)}
	}
	if len(listeners) == 0 {
		return 0, &weightIdentityError{Model: model, Port: port, Reason: "端口无人监听（进程没绑上）"}
	}
	if len(listeners) != 1 {
		sort.Ints(listeners)
		return 0, &weightIdentityError{Model: model, Port: port,
			Reason: fmt.Sprintf("端口有 %d 个监听者 %v，无法判定归属", len(listeners), listeners)}
	}
	return listeners[0], nil
}

func verifyWeightIdentityOnce(model, egg, expectedWeight, eggDir string, pid, port int) error {
	fail := func(actual, reason string, atPID int) error {
		return &weightIdentityError{
			Model: model, Egg: egg, Expected: expectedWeight, Actual: actual,
			PID: atPID, Port: port, Reason: reason,
		}
	}

	if strings.TrimSpace(expectedWeight) == "" && strings.TrimSpace(eggDir) == "" {
		return fail("", "既没有解析出权重路径、也没有蛋展开落点 —— 无从对账", pid)
	}

	// 端口必须由「本端这一枚进程」在听：否则 healthCheck 是在拿别的服务当自己。
	listeners, lerr := portListenerPIDsFn(port)
	if lerr != nil {
		return fail("", fmt.Sprintf("读不到端口监听者（%v）", lerr), pid)
	}
	if len(listeners) == 0 {
		return fail("", "端口无人监听（进程没绑上）", pid)
	}
	if pid > 0 {
		found := false
		for _, lp := range listeners {
			if lp == pid {
				found = true
				break
			}
		}
		if !found {
			sort.Ints(listeners)
			return fail("", fmt.Sprintf("监听该端口的进程是 %v，不是本端刚起的 pid=%d —— 端口被别的进程占着", listeners, pid), pid)
		}
	} else {
		if len(listeners) != 1 {
			sort.Ints(listeners)
			return fail("", fmt.Sprintf("端口有 %d 个监听者 %v，无法判定权重身份", len(listeners), listeners), pid)
		}
		pid = listeners[0]
	}

	argv, aerr := readProcessArgvFn(pid)
	if aerr != nil {
		return fail("", fmt.Sprintf("回读真进程 argv 失败（%v）", aerr), pid)
	}
	actual, hasArg := modelArgValue(argv)

	// ① 有 -m：必须逐字指到本次解析出的权重。
	if hasArg {
		if !sameWeightPath(actual, expectedWeight) {
			return fail(actual, "名字解析出的权重 ≠ 真进程加载的权重", pid)
		}
		return nil
	}
	// ② 引擎驱动 / cmd-only：没有 -m，权重由引擎定义里的 {egg} 指过去 ⇒ 真 argv 必须含蛋根。
	if strings.TrimSpace(eggDir) != "" && argvPointsAt(argv, eggDir) {
		return nil
	}
	return fail("", "真 argv 里既没有 -m/--model，也不含蛋展开落点", pid)
}
