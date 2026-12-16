// family_task.go —— `task` 族**全动作面**（§三 D 族 12 个动作名 · §十二 `P-088`）。
//
// 12 个动作名（§3.1 逐字，一个不差）：`diff` `git` `logs` `ls` `move` `pause` `resume` `retry`
// `rm` `show` `submit` `terminate`。其中只读四条（`ls`/`show`/`diff`/`git`）· 危险五条
// （`terminate`/`rm`/`pause`/`resume`/`retry`/`move` —— 见 main.go 的 danger 登记）·
// 写面一条（`submit`）· 端点缺一条（`logs`）。
//
// 三条纪律：
//
//	① **`submit` 的旗标逐条对上 API 的请求体**（`description`/`model`/`priority`/`slice_id`/
//	   `depends_on`/`acceptance`）：名字不另造，映射写在本文件里，别处不再写第二份。
//	② **片的 400 语义透传不翻译**（§4.1 K7 的「薄壳不翻译」同一条纪律）：主控回什么码
//	   （`SLICE_MISSING_ID` / `SLICE_MISSING_ACCEPTANCE` / `SLICE_DEPENDS_CYCLE` /
//	   `SLICE_DEPENDS_DANGLING`）就**逐字**打出来，命令面**不**把它换成自己的话、也不**吞**。
//	③ `diff` / `git` 只跑**本机只读 git 子命令**（`diff --stat` · `rev-parse` · `branch` ·
//	   `rev-list`）—— 每一处调用都写在 `cmdTaskDiff`/`cmdTaskGit` 里（**没有**通用执行面：
//	   命令面不提供「跑任意 git 命令」这种口子）。
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
	"github.com/Mr2109/zerg-swarm/core/internal/store/zdb"
)

// ---- 只读：单条任务的现状（`/api/tasks/{id}`）----

// taskDetail 取一条任务的详情（只读 · 一次 GET · 不打第二枪）。
func taskDetail(inv *invocation, id string, stderr io.Writer) (jsonObj, int) {
	c := newClient()
	var d jsonObj
	if rc := fetchInv(inv, c, "/api/tasks/"+id, &d, stderr); rc != exitOK {
		return nil, rc
	}
	if len(d) == 0 {
		fmt.Fprintf(stderr, "%s: 主控返回了空对象 ⇒ 拿不到任务 %q 的详情（不给结论）\n", progName, id)
		inv.setErr("blocked", "empty_payload", "任务详情是空对象")
		return nil, exitBlocked
	}
	return d, exitOK
}

// runGit RO 跑一条白名单内的只读 git 命令（cwd 用 `-C` 指定，不 chdir）。
func runGitRO(workdir string, argv ...string) (string, error) {
	args := append([]string{"-C", workdir, "-c", "core.quotepath=false"}, argv...)
	out, err := exec.Command("git", args...).CombinedOutput()
	return strings.TrimRight(string(out), "\n"), err
}

// runGitRONoLock 与 `runGitRO` 同形，但走 `--no-optional-locks`（**一个可选锁都不取**）——
// 只读的**探读**面用它（照同族 `family_repo.go` 的 `gitRunNoLock`）：连 `git status` 的索引刷新
// 都不许发生（本命令是只读面，不许因为探读而在工作树里落任何痕迹）。
func runGitRONoLock(workdir string, argv ...string) (string, error) {
	args := append([]string{"-C", workdir, "-c", "core.quotepath=false", "--no-optional-locks"}, argv...)
	out, err := exec.Command("git", args...).CombinedOutput()
	return strings.TrimRight(string(out), "\n"), err
}

// cmdTaskDiff —— `zerg task diff <id>`：该任务工作树里的**只读** `git diff --stat`。
func cmdTaskDiff(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) == 0 {
		fmt.Fprintf(stderr, "%s: `task diff` 要一个任务 id（先 `zerg task ls`）\n", progName)
		inv.setErr("usage", "missing_target", "缺任务 id")
		return exitUsage
	}
	id := inv.args[0]
	d, rc := taskDetail(inv, id, stderr)
	if rc != exitOK {
		return rc
	}
	workdir := cell(d["workdir"])
	if workdir == "" {
		inv.setErr("blocked", "workdir_absent", "该任务没有 workdir（阶段未起或已回收）⇒ 没有可比的东西")
		fmt.Fprintf(stderr, "%s: 任务 %q 的载荷里**没有 workdir** ⇒ 不给结论（退码 8）\n", progName, id)
		fmt.Fprintf(stderr, "不做的：不拿别处的目录顶替、不猜一个路径（§九 M20 O2 不偷偷换源）\n")
		return exitBlocked
	}
	out, err := runGitRO(workdir, "diff", "--stat")
	if err != nil && strings.TrimSpace(out) == "" {
		inv.setErr("failed", "git_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 在 %s 里跑 `git diff --stat` 失败：%v\n", progName, workdir, err)
		return exitFail
	}
	row := map[string]string{"id": id, "workdir": workdir, "diff_stat": strings.TrimSpace(out)}
	if row["diff_stat"] == "" {
		row["diff_stat"] = "（工作树无改动）"
	}
	return listCmd(inv, stdout, stderr, []string{"id", "workdir", "diff_stat"}, []map[string]string{row})
}

// cmdTaskGit —— `zerg task git <id>`：该任务工作树的 git 面（分支 / HEAD / 有无未提交改动）。
func cmdTaskGit(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) == 0 {
		fmt.Fprintf(stderr, "%s: `task git` 要一个任务 id（先 `zerg task ls`）\n", progName)
		inv.setErr("usage", "missing_target", "缺任务 id")
		return exitUsage
	}
	id := inv.args[0]
	d, rc := taskDetail(inv, id, stderr)
	if rc != exitOK {
		return rc
	}
	workdir := cell(d["workdir"])
	if workdir == "" {
		inv.setErr("blocked", "workdir_absent", "该任务没有 workdir ⇒ 没有 git 面可读")
		fmt.Fprintf(stderr, "%s: 任务 %q 的载荷里**没有 workdir** ⇒ 不给结论（退码 8）\n", progName, id)
		return exitBlocked
	}
	// laneEV：git 读不到**不许再谎报「干净」**。照同族已治件 `family_repo.go` 的治法定型
	// （照它，禁自创）：读不到就**自报 + 不给结论（退码 8）**，且成因**分开报** ——
	//   ① 仓根下没有 `.git` ⇒ 这不是一个 git 工作树（与「git 命令失败」**不是一回事**）；
	//   ② `git status` 跑不动 ⇒ git 面读不到；
	//   ③ HEAD 读不到：同一份 porcelain 带「未出生」标记 ⇒ 空仓（另档），否则 `rev-parse` 读不到。
	// 探读一律走 `--no-optional-locks`（一个可选锁都不取 ⇒ 连索引刷新都不发生）。
	if _, err := os.Stat(filepath.Join(workdir, ".git")); err != nil {
		inv.setErr("blocked", "not_a_git_repo", "任务工作树里没有 .git")
		fmt.Fprintf(stderr, "%s: 任务 %q 的 workdir %s 下没有 .git ⇒ 这不是一个 git 工作树（不给结论 · 退码 8）\n",
			progName, id, workdir)
		return exitBlocked
	}
	porcelain, perr := runGitRONoLock(workdir, "status", "--porcelain=v1", "--branch")
	if perr != nil {
		inv.setErr("blocked", "git_status_failed", perr.Error())
		fmt.Fprintf(stderr, "%s: `git status` 在 %s 跑不动 ⇒ 读不到工作树 ⇒ 不给结论（退码 8）：%v\n",
			progName, workdir, perr)
		return exitBlocked
	}
	branch, _ := runGitRO(workdir, "branch", "--show-current")
	head, herr := runGitRO(workdir, "rev-parse", "HEAD")
	if herr != nil {
		if strings.HasPrefix(porcelain, repoUnbornHeadMark) {
			inv.setErr("blocked", "git_head_unborn", herr.Error())
			fmt.Fprintf(stderr, "%s: 任务 %q 的工作树**还没有任何提交**（HEAD 未出生）⇒ 读不到 HEAD ⇒ 不给结论（退码 8）\n",
				progName, id)
			return exitBlocked
		}
		inv.setErr("blocked", "git_rev_parse_failed", herr.Error())
		fmt.Fprintf(stderr, "%s: `rev-parse HEAD` 在 %s 跑不动 ⇒ 读不到 HEAD ⇒ 不给结论（退码 8）：%v\n",
			progName, workdir, herr)
		return exitBlocked
	}
	// `git diff --stat` 有输出 ⇒ 有未提交改动（只读；不写任何东西）。
	// ★ 本笔要治的**谎报**就在下面这一处：旧写法 `diff, _ := …` 把错丢掉、随后默认 `dirty="false"`
	//   ⇒ git 读不到时任务面报「干净」。现在 git 读不到 ⇒ **不给结论**（退码 8），绝不退化成「干净」。
	diff, derr := runGitRO(workdir, "diff", "--stat")
	if derr != nil {
		inv.setErr("blocked", "git_diff_failed", derr.Error())
		fmt.Fprintf(stderr, "%s: `git diff --stat` 在 %s 跑不动 ⇒ 读不到工作树改动 ⇒ 不给结论（退码 8）：%v\n",
			progName, workdir, derr)
		return exitBlocked
	}
	dirty := "false"
	if strings.TrimSpace(diff) != "" {
		dirty = "true"
	}
	// 与 main 的距离（`rev-list --count` · 只读）：判「产物有没有落回主分支」时要用。
	// ★ 这一格**不**跟着 fail-closed：默认分支不是 `main`（或仓里还没有 `main`）时它本来就跑不动，
	//   那时给空串是既有口径（判「有没有落回主分支」由调用方自己判）⇒ **不改**，免得把正常仓判死。
	ahead, _ := runGitRO(workdir, "rev-list", "--count", "HEAD", "--not", "main")
	row := map[string]string{"id": id, "workdir": workdir, "branch": branch,
		"head": head, "dirty": dirty, "ahead_of_main": strings.TrimSpace(ahead)}
	return listCmd(inv, stdout, stderr,
		[]string{"id", "workdir", "branch", "head", "dirty", "ahead_of_main"}, []map[string]string{row})
}

// cmdTaskLogs —— `zerg task logs <id>`：**任务维度**的日志（`/api/logs/task/{id}`）。
//
// 已红的现况（照实说，不粉饰）：处理器在 `core/internal/api/handlers.go:966` 三条
// （`/api/logs` · `/api/logs/task/{id}` · `/api/logs/agent/{machine}`），但**路由没接**
// ⇒ 现跑 `/api/logs*` 一律 `404`。本命令照实报这一档（`kind=blocked` · 退码 `8`），
// **不**去读本机文件顶替、**不**偷偷直连子端；接上路由（= 改主控源码 + 重启）是拍板项。
func cmdTaskLogs(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) == 0 {
		fmt.Fprintf(stderr, "%s: `task logs` 要一个任务 id（先 `zerg task ls`）\n", progName)
		inv.setErr("usage", "missing_target", "缺任务 id")
		return exitUsage
	}
	id := inv.args[0]
	c := newClient()
	var resp jsonObj
	err := c.getJSON("/api/logs/task/"+id, &resp)
	if err == nil {
		logs := cell(resp["logs"])
		if logs == "" {
			logs = cell(resp["log"])
		}
		row := map[string]string{"id": id, "available": "true", "detail": logs}
		return listCmd(inv, stdout, stderr, []string{"id", "available", "detail"}, []map[string]string{row})
	}
	var he *httpError
	if asHTTP(err, &he) && he.status == http.StatusNotFound {
		inv.setErr("failed", "logs_route_absent", "主控面 /api/logs/task/{id} 未注册（处理器在、路由没接）")
		fmt.Fprintf(stderr, "%s: `/api/logs/task/%s` ⇒ **404**（处理器在 core/internal/api/handlers.go:1278，路由没接）\n", progName, id)
		fmt.Fprintf(stderr, "⇒ 任务维度的日志**拿不到**，不给结论（退码 2 · kind=failed）\n")
		fmt.Fprintf(stderr, "不做的：不读本机文件顶替、不偷偷直连子端（§九 M20 O2）\n")
		return exitFail
	}
	inv.setErr("failed", "logs_unreadable", err.Error())
	fmt.Fprintf(stderr, "%s: 取任务日志失败：%v\n", progName, err)
	return exitFail
}

// asHTTP 把错误认成 HTTP 错误（本文件里只用于把 404 与别的错分开）。
func asHTTP(err error, out **httpError) bool {
	if he, ok := err.(*httpError); ok {
		*out = he
		return true
	}
	return false
}

// ---- 写面：`task submit`（D2 · 全旗标对得上 API 请求体）----

// taskSubmitCodes —— 片的 400 语义**逐字**列表（**透传不翻译**：主控回什么码就打什么码）。
// 出处：`core/internal/api/routes.go:128-135` 的 `/api/tasks` POST 声明。
var taskSubmitCodes = []string{"SLICE_MISSING_ID", "SLICE_MISSING_ACCEPTANCE",
	"SLICE_DEPENDS_CYCLE", "SLICE_DEPENDS_DANGLING"}

// taskSubmitBody 把旗标映射成 API 请求体（`description`/`model`/`priority`/`slice_id`/
// `depends_on`/`acceptance`）。**只发用户真给了的键**：`acceptance` 的三态
// （没声明 / 显式空 / 有内容）在 API 那边是三件事（`nil` / `[]` / `[…]`）⇒ 这里不许合并。
func taskSubmitBody(inv *invocation) (string, error) {
	body := map[string]any{}
	if inv.desc != "" {
		body["description"] = inv.desc
	}
	if inv.modelWant != "" {
		body["model"] = inv.modelWant
	}
	if inv.priority != "" {
		p := 0
		if _, err := fmt.Sscanf(inv.priority, "%d", &p); err != nil {
			return "", fmt.Errorf("--priority 要是整数（给的是 %q）", inv.priority)
		}
		body["priority"] = p
	}
	if inv.sliceID != "" {
		body["slice_id"] = inv.sliceID
	}
	// 缺口关联（P3 · 2026-12-12）：`--gap GAP-…` ⇒ 体字段 gap_id（结构化落账，不靠提交信息文本）。
	if g := strings.TrimSpace(inv.gapID); g != "" {
		body["gap_id"] = g
	}
	// 任务性质（GAP-20261107-02）：`--kind` ⇒ 体字段 `kind`。只收闭集五值（实现/核查/负控/文档/废弃），
	// 缺省不下发（由 DB 落「实现」）；给了但不在闭集 ⇒ 点名退 2（✗ 不静默吞、✗ 不另抄五值）。
	if k := strings.TrimSpace(inv.flagVal("--kind")); k != "" {
		if !zdb.IsTaskKind(k) {
			return "", fmt.Errorf("--kind 只收 实现/核查/负控/文档/废弃（给的是 %q）", k)
		}
		body["kind"] = k
	}
	if len(inv.dependsOn) > 0 {
		body["depends_on"] = inv.dependsOn
	}
	// --paths <a,b>（可重复）⇒ scope_paths；显式空数组与「没给」是两件事。
	// ★ 判据用 inv.scopePaths（解析期累加值），✗ 不用 hasFlag：
	//   --paths 只进了 scopePaths、没进 kv ⇒ hasFlag 恒 false，整段会被静默跳过（实测踩过）。
	if len(inv.scopePaths) > 0 || inv.hasFlag("--paths") {
		paths := []string{}
		for _, v := range inv.scopePaths {
			for _, one := range strings.Split(v, ",") {
				if x := strings.TrimSpace(one); x != "" {
					paths = append(paths, x)
				}
			}
		}
		body["scope_paths"] = paths
	}
	if len(inv.apps) > 0 {
		body["apps"] = inv.apps // ★ 4-2 交付归属应用 id
	}
	if inv.acceptanceDeclared {
		// ★ 2026-12-15（GAP-20261215-04）：验收判据在**提交面**就校验「可机检」——
		//   只收单条命令（zerg/go/git/stat/test/cd/grep/rg/find/diff/cmp 开头）或「<路径> 存在/不存在」。
		//   人话多句（分号 / 「无错」「单测绿」「已接线」这类描述词）⇒ 退 2，别等收口才炸。
		for _, a := range inv.acceptance {
			t := strings.TrimSpace(a)
			if t == "" {
				continue
			}
			if strings.ContainsAny(t, "；;，,") || strings.Contains(t, "无错") || strings.Contains(t, "已接线") ||
				strings.Contains(t, "通过") || strings.Contains(t, "单测绿") || strings.Contains(t, "绿") {
				return "", fmt.Errorf("验收判据 %q 像自然语言（多句/描述词）—— 要写成单条可机检命令（zerg/go/git/stat/test/cd/grep/rg/find/diff/cmp 开头）或 `<路径> 存在`", t)
			}
		}
		body["acceptance"] = inv.acceptance // 显式空数组也发（与「没写」是两件事）
	}
	// ★ GAP-20261201-02（2026-12-01 修）：字段名曾发 "session_id"，而服务端
	//   SubmitTaskHandler 只认 `parent_session_id`（handlers.go:189）⇒ `--session`
	//   被静默丢弃（实测：任务落盘后 parent_session_id 恒空 ⇒ UI「本会话步进度」
	//   找不到任务）。改发服务端认的那个键。
	//
	//   口径：这格是**父**会话（任务由哪个会话派来），不是任务自己的执行会话
	//   —— Task 结构里两者并存（SessionID = 执行会话 · ParentSessionID = 父会话）。
	if inv.session != "" {
		body["parent_session_id"] = inv.session
	}
	if inv.stepsDeclared {
		// 复合任务步清单：CLI 收 `--step "do: 做甲"` 这种 `kind: 文本` 串，转成服务端要的对象数组
		// （TaskStep{kind,text,done}）；无冒号 ⇒ kind=do、整串作文本。
		steps := make([]map[string]any, 0, len(inv.steps))
		for _, raw := range inv.steps {
			// ★ 2026-12-13（Mr2109 拍板）：**每步自带判据** —— `--step "do: 跑状态 |check=zerg core status"`。
			//   原因（实测）：`check:` 是**独立一步**，于是前一个 do 步永远「无判据 ⇒ 降级」，
			//   而任务收口要求每步有 rc ⇒ 报告渲染拿不到事实（report.md 永远拒渲染）。
			inlineCheck := ""
			if i := strings.Index(raw, "|check="); i >= 0 {
				inlineCheck = strings.TrimSpace(raw[i+len("|check="):])
				raw = strings.TrimSpace(raw[:i])
			}
			kind, text, outKind := "do", raw, ""
			if k, v, ok := strings.Cut(raw, ":"); ok {
				k = strings.TrimSpace(k)
				switch {
				case k == "do" || k == "check" || k == "done":
					kind, text = k, strings.TrimSpace(v)
				// ★ D18（2026-11-20）：显式声明步性质 —— `--step "kind=doc: …"` / `kind=code: …`
				//   只读验证/文档步声明后不再被当改码步要求 git diff（实测误杀源头）。
				case strings.HasPrefix(k, "kind="):
					switch strings.TrimSpace(strings.TrimPrefix(k, "kind=")) {
					case "doc", "code":
						outKind = strings.TrimSpace(strings.TrimPrefix(k, "kind="))
						kind, text = "do", strings.TrimSpace(v)
					case "check":
						outKind, kind, text = "check", "check", strings.TrimSpace(v)
					}
				}
			}
			// ★ 2026-11-18：kind=check 的文本落到 check 字段（判据），否则步循环永远「无判据 ⇒ 降级」。
			if kind == "check" {
				m := map[string]any{"kind": kind, "text": text, "do": text, "check": text, "explicit": true}
				if outKind != "" {
					m["output_kind"] = outKind
				}
				steps = append(steps, m)
			} else {
				m := map[string]any{"kind": kind, "text": text, "do": text, "explicit": true}
				if inlineCheck != "" {
					m["check"] = inlineCheck // 每步自带判据（do + check 同步落一格）
				}
				if outKind != "" {
					m["output_kind"] = outKind
				}
				steps = append(steps, m)
			}
		}
		// ★ G-B（2026-12-13）：`--step-check <步号>:<命令>` —— 给指定步挂判据。
		//   步号 1-based，按 `--step` 出现顺序；与行内 `|check=` 等价，但命令里带 `|` 时更安全。
		for _, sc := range inv.stepChecks {
			i := strings.Index(sc, ":")
			if i <= 0 {
				return "", fmt.Errorf("--step-check 需要 `<步号>:<命令>`（例：--step-check '2:go test ./...'），收到 %q", sc)
			}
			n, nerr := strconv.Atoi(strings.TrimSpace(sc[:i]))
			cmd := strings.TrimSpace(sc[i+1:])
			if nerr != nil || n < 1 || n > len(steps) || cmd == "" {
				return "", fmt.Errorf("--step-check 步号越界或命令为空：%q（本任务共 %d 步）", sc, len(steps))
			}
			steps[n-1]["check"] = cmd
		}
		// ★ 病1 治本（2026-12-13）：**第一条读步**判据里引用的件必须真实存在。
		//   实测 474000：我在任务描述里把文件写成 core/internal/api/rate_window.go（真实在 gateway/），
		//   模型照着造出两处实现 ⇒ 结构性坏件。提交面就拦住（退码 2），✗ 派出去再发现。
		//   只查"第一条读步"：新建的文件本来就不存在，允许写在后续步。
		if len(steps) > 0 {
			if c, ok := steps[0]["check"].(string); ok && strings.TrimSpace(c) != "" {
				for _, p := range repoPathsIn(c) {
					if _, serr := os.Stat(p); serr != nil {
						return "", fmt.Errorf("第一条读步的判据引用了**不存在的件** %q —— 先核实真实路径（新建件请写在后续步的判据里）", p)
					}
				}
			}
		}
		if len(inv.deliveries) > 0 {
			body["expected_files"] = inv.deliveries // ★ 期望交付件（收口时系统核对）
		} else {
			// ★ 2026-12-15（GAP-20261215-04 · ②）：没显式 --deliver ⇒ 从判据里点到的路径自动推期望交付件
			//   （否则收口「交付件在盘」只看 report.md>200 字节，缺 CLI/注册/单测都看不见）。
			var derived []string
			seen := map[string]bool{}
			addPaths := func(cmd string) {
				for _, p := range repoPathsIn(cmd) {
					if !seen[p] {
						seen[p] = true
						derived = append(derived, p)
					}
				}
			}
			// ★ 2026-12-15（GAP-20261215-08 细修）：只从 acceptance 里写明「<路径> 存在」的判据推期望件，
			//   不再从各步 check 里顺带提到的源码路径推（那会把既有源码件误当必须交付）。
			for _, a := range inv.acceptance {
				if t := strings.TrimSpace(a); strings.HasSuffix(t, "存在") {
					addPaths(t)
				}
			}
			if len(derived) > 0 {
				body["expected_files"] = derived
			}
		}
		// ★ 2026-12-14（S-⑦ 治本 · 缺口② 同修）：**两条来源同一白名单**——
		//   `--step-check` 旗标 与 `--step "check:…"` / `|check=` 写进 steps 的判据文本都要校验。
		//   实测 GAP-20261208-02 判据写在 --step 文本里绕过提交面、跑到才拒 ⇒ 空转 3 轮 rc=-1。
		//   老夹具的占位（"check: 合成"）同步改成可机检命令，不改就拒 ⇒ 提交面早知道。
		{
			allow := []string{"zerg ", "go ", "git ", "stat ", "test ", "cd ", "grep ", "rg ", "find ", "diff ", "cmp "}
			allowed := func(t string) bool {
				for _, p := range allow {
					if strings.HasPrefix(t, p) {
						return true
					}
				}
				return false
			}
			for _, sc := range inv.stepChecks {
				i := strings.Index(sc, ":")
				if i <= 0 {
					continue
				}
				t := strings.TrimSpace(sc[i+1:])
				if t == "" {
					continue
				}
				if !allowed(t) {
					return "", fmt.Errorf("判据命令被拒：首词不在白名单（只收 zerg/go/git/stat/test/cd/grep/rg/find/diff/cmp 开头）——收到 %q", t)
				}
			}
			for i, st := range steps {
				c, _ := st["check"].(string)
				c = strings.TrimSpace(c)
				if c == "" {
					continue
				}
				if !allowed(c) {
					return "", fmt.Errorf("第 %d 步判据命令被拒：首词不在白名单（只收 zerg/go/git/stat/test/cd/grep/rg/find/diff/cmp 开头）——收到 %q", i+1, c)
				}
			}
		}
		body["steps"] = steps
	}
	// 单卵时限（GAP-20260926-201 全通路）：`--timeout` ⇒ 体字段 `egg_max_s`（**秒**）。
	// 不给 ⇒ **不下发**该键（子端回落 env）；给了但读不出 ⇒ 报错退 2（✗ 不静默回落默认）。
	if tv := strings.TrimSpace(inv.flagVal(wallclockFlag)); tv != "" {
		d, derr := parseWallclock(tv)
		if derr != nil {
			return "", derr
		}
		body["egg_max_s"] = strconv.FormatFloat(d.Seconds(), 'f', -1, 64)
	}
	// 提交来源（缺口 GAP-20261029-17）：`task submit` 是**人**在终端直调命令面 ⇒ human。
	// ★ 子代理不走这里（它调 API 并自报 agent ＋ 代理 id）；✗ 别在命令面猜「我是不是被谁调起的」。
	body["submitter"] = "human"
	b, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// cmdTaskSubmit —— `zerg task submit`（D2 写面 · 本版**开放**：这是 S5 的落地）。
//
// 三态：`--dry-run` 出计划件（零副作用 · rc=0）· 缺 `--yes` ⇒ 2（fail-closed）· 齐了才 POST。
// 失败面：主控的 **400 码逐字透传**（`taskSubmitCodes`），命令面不替换、不吞（§4.1 K7 的口径）。
// rc 只从契约退码表取：`400` 这类「你给的东西不合法」= 用法错 `2`。
// taskSubmitEggMaxWarn —— `--timeout` 在**任务面**的效力**明说**（响亮警告 · ✗ 不静默空转）。
//
// 病灶（缺口 `GAP-20261010-09` · 现读到底）：`taskSubmitBody` 把 `--timeout` 下发成体字段
// `egg_max_s`，主控 `core/internal/api/handlers.go` 收进 `Task.EggMaxS`（`core/internal/api/master_scheduler.go`）
// —— **此后再无读点**（`runTask`/executor 全不读）⇒ 死字段：用户以为设了「任务/单卵时限」，实际一字不生效。
//
// 档位：**响亮警告**（与 `family_gap_env.go` 的「非默认根来源点名」同档）—— 只点名一行 stderr、
// **不动退码、不动任何判定**。为什么不是拒执 2：`--timeout` 是**全局**旗标（`main.go` 咽喉点的墙钟上界
// `wallclockGuard` 真读它 ⇒ 在本趟命令上的墙钟语义**有效**）⇒ 一刀拒执会把这条**合法的**既有用法一并打断。
func taskSubmitEggMaxWarn(inv *invocation, stderr io.Writer) {
	if strings.TrimSpace(inv.flagVal(wallclockFlag)) == "" {
		return
	}
	fmt.Fprintf(stderr, "%s: ⚠ `%s` 在**任务面**收得下、**不生效**：下发的 `egg_max_s` 主控**无处消费**"+
		"（`handlers.go` 存进 `Task.EggMaxS`、`runTask`/executor 不读 ⇒ 死字段）⇒ 该旗标**只**是命令侧墙钟闸"+
		"（本趟 `wallclockGuard`），**任务/单卵时限**本版不生效（缺口 `GAP-20261010-09`）\n", progName, wallclockFlag)
}

// taskSubmitBindDashDashAcceptance —— `--acceptance -- <以减号开头的判据…>`（缺口 `GAP-20260926-31`）。
//
// 病（现读实测）：`zerg task submit --acceptance -某判据` ⇒ 解析器把 `-某判据` 当旗标 ⇒
// rc=2 `未知旗标 "-某判据"`；而 `--acceptance -- -某判据`（旗标紧邻 `--`）在改前更坏 ——
// `-某判据` 落进位置参数被**静默丢弃**、请求体出 `"acceptance":null`（rc=0 · 假绿）。
//
// 治法：与 `gap add --symptom` 同一份 `--` 分隔符语义（共用 `family_gap.go` 的 `dashDashValues`）——
// `--` 之后的 token 全部回填给 `--acceptance`（可重复旗标 ⇒ 多个 token = 多条判据）。
// 只认「旗标名紧邻 `--`」这一种写形；`--acceptance <普通值>` / `--acceptance=<值>` /
// `--acceptance=`（显式空 ⇒ 三态里的 `null`）**一字不动**。
func taskSubmitBindDashDashAcceptance(inv *invocation, stderr io.Writer) {
	vals, ok := dashDashValues(inv, "--acceptance")
	if !ok {
		return
	}
	n := 0
	for _, v := range vals {
		if strings.TrimSpace(v) == "" {
			continue
		}
		inv.acceptance = append(inv.acceptance, v)
		n++
	}
	inv.acceptanceDeclared = true
	if n > 0 {
		fmt.Fprintf(stderr, "%s: 注：本发走 `--` 分隔符档 ⇒ 上面那条「值按空收」的提醒**不适用**："+
			"`--` 之后的 %d 个 token 已回填给 --acceptance（以减号开头也收；其余旗标要写在 `--` 之前）\n",
			progName, n)
	}
}

// ---- 提交侧：`--depends-on` 悬空依赖预检（缺口 `GAP-20261029-10`）----
//
// 病灶（现读）：调度侧对悬空依赖有判据（`ValidateSliceMount` ③ ⇒ `SLICE_DEPENDS_DANGLING`），
// 而**提交侧一个字节都不核** —— 命令面把 `depends_on` 原样透传，计划件里只写一句
// 「缺失由主控判」；真跑要等主控回 400 才知道，且报错只点**第一条**、不逐项点名。
//
// 片表的**唯一来源**：主控 live 任务表（`GET /api/tasks` 的同一次快照），与调度侧
// `sliceBoardLocked`（queue + running + history）读的是同一批对象 —— 本预检只取
// `slice_id → depends_on` 两格。✗ 不另起一套：不扫本地状态目录、不读第二份账。
//
// 三态（本预检的全部口径）：全在 ⇒ 0 · 有悬空 ⇒ 2（逐项点名、不落账）· 片表读不到 ⇒ 8
// （✗ 不把「读不到」当成空表，也✗ 不拿空表去判「全都悬空」）。
type taskSubmitBoardRow struct {
	SliceID   string   `json:"slice_id"`
	DependsOn []string `json:"depends_on"`
}

// taskSubmitBoard 现读主控片表（一次 GET · 读不到返回 error 由调用方判 8）。
func taskSubmitBoard(c *client) (map[string][]string, error) {
	var resp struct {
		Tasks []taskSubmitBoardRow `json:"tasks"`
	}
	if err := c.getJSON("/api/tasks", &resp); err != nil {
		return nil, err
	}
	board := make(map[string][]string, len(resp.Tasks))
	for _, t := range resp.Tasks {
		id := strings.TrimSpace(t.SliceID)
		if id == "" {
			continue // 没声明片的任务不在板上（与调度侧 sliceBoardLocked 同一口径）
		}
		board[id] = append([]string(nil), t.DependsOn...)
	}
	return board, nil
}

// taskSubmitDanglingDeps 逐项判存在性：返回 `deps` 里**不在板上**的片（保序 · 去重）。
// 逐项点名要求「把不在的**全部**说出来」，所以这里不短路、不遇第一条就返回。
func taskSubmitDanglingDeps(board map[string][]string, deps []string) []string {
	var out []string
	seen := make(map[string]bool, len(deps))
	for _, raw := range deps {
		dep := strings.TrimSpace(raw)
		if dep == "" || seen[dep] {
			continue
		}
		seen[dep] = true
		if _, ok := board[dep]; !ok {
			out = append(out, dep)
		}
	}
	return out
}

// taskSubmitNearestSlice 在板上找与 want 最接近的片名（编辑距离最小；同距取字典序更小 ⇒ 确定性）。
// 只在「够近」（距离 ≤ 2）时给建议 —— 否则照实说没有相近的名字，✗ 不硬凑一个不相干的片。
func taskSubmitNearestSlice(board map[string][]string, want string) (string, bool) {
	best, bestDist := "", -1
	for id := range board {
		d := taskSubmitEditDistance(strings.ToLower(want), strings.ToLower(id))
		if bestDist < 0 || d < bestDist || (d == bestDist && id < best) {
			best, bestDist = id, d
		}
	}
	if best == "" || bestDist > 2 {
		return "", false
	}
	return best, true
}

// taskSubmitEditDistance —— 两个片名之间的编辑距离（Levenshtein · 按 rune 走，中文片名不按字节算）。
func taskSubmitEditDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := 0; j <= len(rb); j++ {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = taskSubmitMin3(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

// taskSubmitMin3 三个整数取最小（编辑距离内层循环用；不引入第二份实现）。
func taskSubmitMin3(a, b, c int) int {
	if b < a {
		a = b
	}
	if c < a {
		a = c
	}
	return a
}

// taskSubmitCheckDependsOn —— `task submit` 的**提交侧**依赖预检（三态见本节头注）。
// 返回 0/2/8；非 0 时调用方一个字节都不发（✗ 先 POST 再靠主控 400 兜）。
func taskSubmitCheckDependsOn(inv *invocation, stderr io.Writer) int {
	if len(inv.dependsOn) == 0 {
		return exitOK
	}
	board, err := taskSubmitBoard(newClient())
	if err != nil {
		inv.setErr("blocked", "slice_board_unreadable", "片表读不到 ⇒ 核不了 --depends-on（不默认为空）")
		fmt.Fprintf(stderr, "%s: 片表读不到 ⇒ 核不了 `--depends-on`：%v\n", progName, err)
		fmt.Fprintf(stderr, "⇒ **不默认为空、不提交**（退码 8 · kind=blocked）：片表 = 主控 live 任务表 `GET /api/tasks`（与调度侧同一份）\n")
		return exitBlocked
	}
	missing := taskSubmitDanglingDeps(board, inv.dependsOn)
	if len(missing) == 0 {
		return exitOK
	}
	inv.setErr("usage", "depends_on_dangling", fmt.Sprintf("%d 个 --depends-on 的片不在片表里", len(missing)))
	for _, dep := range missing {
		if near, ok := taskSubmitNearestSlice(board, dep); ok {
			fmt.Fprintf(stderr, "%s: 片 %q 不存在（最接近的片名 %q）\n", progName, dep, near)
		} else {
			fmt.Fprintf(stderr, "%s: 片 %q 不存在（板上没有相近的片名）\n", progName, dep)
		}
	}
	fmt.Fprintf(stderr, "%s: `--depends-on` 悬空 ⇒ **不提交、不落账**（%d 项不存在 · 退码 2）："+
		"先提交依赖片，或把上面的片名改成板上真实存在的 id（板上现有 %d 个片）\n", progName, len(missing), len(board))
	return exitUsage
}

func cmdTaskSubmit(inv *invocation, stdout, stderr io.Writer) int {
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	// ★ 缺口 `GAP-20260926-31` 的真修点（`--acceptance -- <值…>`）。
	taskSubmitBindDashDashAcceptance(inv, stderr)
	// ★ 2026-11-17 修：`--dry-run` 不写盘、不提交 ⇒ 不该被「复合任务必填 --step」拦（实测 dry-run 被退 2）。
	if !inv.stepsDeclared && !inv.dryRun {
		inv.setErr("usage", "missing_steps", "复合任务体必填 --step：单步也写 do/check/done 三步")
		fmt.Fprintf(stderr, "%s: `task submit` 缺 `--step` ⇒ **不提交**：%s\n", progName, "复合任务体必填 --step：单步也写 do/check/done 三步")
		return exitUsage
	}
	body, err := taskSubmitBody(inv)
	if err != nil {
		inv.setErr("usage", "bad_flag_value", err.Error())
		fmt.Fprintf(stderr, "%s: %v\n", progName, err)
		return exitUsage
	}
	// ★ 单卵时限在任务面的效力**明说**（`--timeout` 死字段 · 响亮警告 · ✗ 不静默空转 · 缺口 `GAP-20261010-09`）。
	taskSubmitEggMaxWarn(inv, stderr)
	if inv.desc == "" {
		inv.setErr("usage", "missing_desc", "缺 --desc（任务描述是自包含的，必须有）")
		fmt.Fprintf(stderr, "%s: `task submit` 缺 `--desc <任务描述>`（§4.1 K7：位置参数不够，要显式旗标）\n", progName)
		return exitUsage
	}
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	if inv.dryRun {
		fmt.Fprintln(stdout, "计划件（--dry-run · 零副作用 —— 未执行、未改任何状态）")
		fmt.Fprintf(stdout, "  动作     : %s task submit\n", progName)
		fmt.Fprintf(stdout, "  危险档   : D2（有影响但可逆 · 要 --yes）\n")
		fmt.Fprintf(stdout, "  请求     : POST %s/api/tasks\n", newClient().base)
		fmt.Fprintf(stdout, "  请求体   : %s\n", body)
		fmt.Fprintf(stdout, "  片字段   : 声明了任一片字段 ⇒ 该任务按「片」过挂板校验；缺失由主控判\n")
		if len(inv.dependsOn) > 0 {
			fmt.Fprintf(stdout, "  片表核对 : 真跑时按主控 live 任务表核 --depends-on（悬空 ⇒ 退 2、不落账；片表读不到 ⇒ 退 8）\n")
		}
		fmt.Fprintf(stdout, "  400 码   : %s（**逐字透传、不翻译** —— 出处 core/internal/api/routes.go）\n",
			strings.Join(taskSubmitCodes, " · "))
		fmt.Fprintf(stdout, "  留痕     : 一行一事件 · 追加只写 · **写失败即拒**（§九 M3 C5）\n")
		fmt.Fprintf(stdout, "  来源     : §三 D 族 · §十二 P-088 · 开工单 T-44\n")
		fmt.Fprintln(stderr, "（--dry-run：只出计划件 · 零副作用 —— 未执行、未改任何状态）")
		return exitOK
	}
	if !inv.yes {
		inv.setErr("usage", "yes_required", "D2 档缺 --yes ⇒ 不执行")
		fmt.Fprintf(stderr, "%s: `task submit` 是 D2 档 —— **缺 --yes ⇒ 不执行**（§九 M3 C2 fail-closed）\n", progName)
		fmt.Fprintf(stderr, "先看计划件：%s task submit --desc '…' --dry-run\n", progName)
		return exitUsage
	}
	// ★ 缺口 `GAP-20261029-10`：`--depends-on` 的每个片必须在**主控 live 片表**里存在
	// （与调度侧同一份快照）—— 悬空 ⇒ 逐项点名、退 2、**一个字节都不发**（不落账）。
	// 片表读不到 ⇒ 退 8（✗ 不默认为空、✗ 不拿「没查到」当「全都存在」）。
	if rc := taskSubmitCheckDependsOn(inv, stderr); rc != exitOK {
		return rc
	}
	status, respBody, err := postJSON(newClient(), "/api/tasks", body)
	var he *httpError
	if err != nil && asHTTP(err, &he) {
		// 主控**回话了**（非 2xx）⇒ 不是「打不到」：走下面的「逐字透传」分支。
		status, respBody, err = he.status, he.body, nil
	}
	if err != nil {
		inv.setErr("unreachable", "dial_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 提交失败（打不到主控）：%v\n", progName, err)
		return exitUnreachable
	}
	if status == 401 || status == 403 {
		inv.setErr("unauthenticated", fmt.Sprintf("http_%d", status), "未认证")
		fmt.Fprintf(stderr, "%s: 主控拒了这次提交（http_%d）—— 看 `zerg help credentials`\n", progName, status)
		return exitAuth
	}
	if status >= 400 {
		code := errorCodeOf(respBody)
		inv.setErr("usage", code, "主控拒绝入队")
		// ★ 透传不翻译：主控的码**逐字**打出来；命令面只补一句「它出自谁」。
		fmt.Fprintf(stderr, "%s: 主控拒绝入队（http_%d）· code=%s\n", progName, status, orDash(code))
		fmt.Fprintf(stderr, "主控原样响应: %s\n", strings.TrimSpace(respBody))
		if code != "" {
			fmt.Fprintf(stderr, "（码**逐字透传、命令面不翻译** —— 片的 400 语义见 §十二 P-088）\n")
		}
		return exitUsage
	}
	id := idOf(respBody)
	row := map[string]string{"id": id, "status": "submitted", "request": body}
	return listCmd(inv, stdout, stderr, []string{"id", "status", "request"}, []map[string]string{row})
}

// ---- 写面独立超时（GAP-20261005-03）--------------------------------------------
//
// 「写面」的判定口径（现读定的）：**写面 = 经 sendJSON 发出的非 GET 请求（POST / PUT）** ——
// sendJSON 是命令面**唯一**的写面出口（`postJSON` / `putJSON` 都转发到它）；读面 =
// `getJSON` 与 `sendJSON(GET)`（`zerg model opts get` / `zerg core logs` 那两处）。
// 依据：控制面 `forwardToNode` 打子端 `/load` 的超时是 60s（`core/internal/api/control.go:227`），
// 而子端 `/load` **同步阻塞**到装载完成（21GB/35B 冷装 >45s · `GAP-20260925-44`）⇒
// 客户端若与读面同用 10s（`client.go` 的 `hc`）会先超时退 12（unreachable）而真果已装成
// （`GAP-20261005-03`：`zerg egg run … --yes` 客户端读数与真果不一致）。
// ★ 只把**写面**抬到 60s；读面逐字保持 10s 快反馈（✗ 不许全局抬）。
const writeFaceTimeout = 60 * time.Second

// writeFaceClient —— 写面专用 `http.Client`（与读面的 `c.hc` 分开 · 互不影响）：
// 只有 `sendJSON` 的**非 GET** 请求走它 ⇒ 读面不受影响（仍 10s）。
var writeFaceClient = &http.Client{Timeout: writeFaceTimeout}

// postJSON —— 写面出口（POST）；失败面把 http 状态与**原样响应体**一起带回来。
func postJSON(c *client, path, body string) (int, string, error) {
	return sendJSON(c, http.MethodPost, path, body)
}

// sendJSON —— **两处写面出口共用的一处**（POST / PUT；body 为空则不带体）。
// 失败面一律把 http 状态与**原样响应体**带回来（「逐字透传」要能拿到原文）。
//
// ★ 写面独立超时（`GAP-20261005-03`）：**非 GET** 走 `writeFaceClient`（60s）·
// **GET** 走读面 `c.hc`（10s）—— 「写面」判定口径见本件上方 `writeFaceTimeout` 一节。
func sendJSON(c *client, method, path, body string) (int, string, error) {
	var rdr io.Reader
	if body != "" {
		rdr = bytes.NewReader([]byte(body))
	}
	req, err := http.NewRequest(method, c.base+path, rdr)
	if err != nil {
		return 0, "", err
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("X-Auth-Token", c.token)
	}
	hc := c.hc // 读面（GET）：快反馈，逐字保持 10s（`client.go` 的 hc）
	if !c.longOp && method != http.MethodGet {
		hc = writeFaceClient // 写面（POST/PUT）：独立超时 60s（GAP-20261005-03）
	}
	resp, err := hc.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		// 让调用方能按 http 状态分档（404 与 400 的处置不同）
		return resp.StatusCode, string(b), &httpError{path: path, status: resp.StatusCode, body: string(b)}
	}
	return resp.StatusCode, string(b), nil
}

// errorCodeOf 从主控的错误响应里取它的码 —— **两种真实现都认**（取不到 ⇒ 空串，不猜）：
//
//	① 顶层：`{"code":"SLICE_MISSING_ID"}`（`/api/tasks` POST 那一族）
//	② 嵌套：`{"error":{"message":"…","type":"MODEL_NO_ADAPTER"}}`（`writeErrorCode` 那一族）
//
// ★ 为什么两处都要认：命令面要的是「**逐字透传**主控的码」（§4.1 K7），只认一种写法
// 就会把另一种写成空 —— 那样的「透传」是假的。
func errorCodeOf(body string) string {
	var m map[string]any
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		return ""
	}
	for _, k := range []string{"code", "error", "kind"} {
		if v, ok := m[k].(string); ok && v != "" {
			return v
		}
	}
	if e, ok := m["error"].(map[string]any); ok {
		for _, k := range []string{"type", "code"} {
			if v, ok := e[k].(string); ok && v != "" {
				return v
			}
		}
	}
	return ""
}

// idOf 从创建成功的响应里取任务 id（`id` 优先，其次 `task_id`）。
func idOf(body string) string {
	var m map[string]any
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		return ""
	}
	for _, k := range []string{"id", "task_id"} {
		if v, ok := m[k].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

// ---- 写面：`task cancel`（D2 ＋ `--confirm=<任务 id>` ＋ `--yes` · 本版**已开放**）----

// taskCancelReasons —— `--reason` 的闭集（5 值 · **逐字**对齐主控）。
// 出处：`core/internal/api/master_scheduler.go` 的 `closedReasonSet`（5 值 · 顺序逐字相同）；
// 设计-任务退场正门-v0.2 §11.5（小闭集必填 + `other` 兜底）。命令面**照它原样**列，不自造第二份闭集。
var taskCancelReasons = []string{"superseded", "obsolete", "duplicate", "abandoned", "other"}

// taskCancelReasonOK 判一个取值在不在闭集内（**大小写敏感 · 逐字相同**；不 trim、不猜）。
func taskCancelReasonOK(v string) bool {
	for _, r := range taskCancelReasons {
		if r == v {
			return true
		}
	}
	return false
}

// taskCancelNotFound —— 从主控的 **400** 响应里认「任务不存在」这一档（T-14：不存在 ⇒ 退码 2）。
// 主控这一档的码恒为 `TASK_CANCEL_FAILED`（与「在跑 / 等恢复 / 理由非法」同一个码，
// `handlers.go` 的 `writeErrorCode(…, "TASK_CANCEL_FAILED", err.Error())`），唯一区分是 message 里的
// `not found`（`master_scheduler.go` 的 `task %s not found`）⇒ **只认 error.message 那一个串**，
// 不拿整份原文兜底（否则会把路由缺失的 `404 page not found` 误认成「任务不存在」）。
func taskCancelNotFound(body string) bool {
	var m map[string]any
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		return false
	}
	e, ok := m["error"].(map[string]any)
	if !ok {
		return false
	}
	msg, _ := e["message"].(string)
	return strings.Contains(strings.ToLower(msg), "not found")
}

// cmdTaskCancel —— `zerg task cancel <任务 id>`（D2 写面 · 本版**已开放**）。
//
// 三态：`--dry-run` 出计划件（零副作用 · rc=0）· 缺确认档 ⇒ 2（fail-closed）· 齐了才 POST。
// 幂等三成因（T-14 · 设计 §11.2）：id 不存在 ⇒ 2（detail=`not_found`）· 已 `cancelled` ⇒ 0
// （`already_cancelled`）· 已 `done`/`failed` ⇒ 0（`already_terminal`）· 可取消 ⇒ 0。
// ★ 铁律：**状态差异走 stdout 结构化字段、不走退码**；★ **单 id 绝不给 8**（本函数不返回 exitBlocked）。
// 与 `cmdTaskSubmit` 同形：互斥走**唯一**一处 `dryRunYesConflict`（本命令真判的互斥就这一条）；
// 请求走 `postJSON`；主控失败码**逐字透传**不翻译。
// cmdTaskReviewGuarded —— `task review`：人工裁定的**唯一出口**（缺口 建议池）。
//
// 病根：manual_review 是死状态 —— done/cancel/retry 三条路全拒 ⇒ 人审完没地方落账。
// 本命令两档：--accept（落 done · 证据 kind=manual 人签）｜--reject（落 cancelled · closed_reason=obsolete）。
func cmdTaskReviewGuarded(inv *invocation, stdout, stderr io.Writer) int {
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	if len(inv.args) == 0 {
		inv.setErr("usage", "missing_target", "缺任务 id")
		fmt.Fprintf(stderr, "%s: `task review` 要一个任务 id（先 `zerg task ls --where status=manual_review`）\n", progName)
		return exitUsage
	}
	id := strings.TrimSpace(inv.args[0])
	// ★ 用 hasFlag 而不是 flagVal：`--accept` 在名字表里是**取值旗标**（它族在用），
	// 裸形给会被收成空值 ⇒ 拿 flagVal 判会把「给了 --accept」误判成「没给」。
	accept := inv.hasFlag("--accept")
	reject := inv.hasFlag("--reject")
	if accept == reject { // 两个都给 / 都不给
		inv.setErr("usage", "decision_required", "要 --accept 或 --reject 二选一")
		fmt.Fprintf(stderr, "%s: `task review` 要 `--accept` 或 `--reject` **二选一**（都不给/都给 ⇒ 不执行）\n", progName)
		return exitUsage
	}
	decision := "accept"
	if reject {
		decision = "reject"
	}
	note := strings.TrimSpace(inv.flagVal("--note"))
	if inv.dryRun {
		fmt.Fprintln(stdout, schedPlanHeader)
		fmt.Fprintf(stdout, "  动作     : %s task review\n", progName)
		fmt.Fprintf(stdout, "  危险档   : %s（要 --confirm=<任务id> --yes）\n", dangerD2)
		fmt.Fprintf(stdout, "  目标     : %s\n", id)
		fmt.Fprintf(stdout, "  裁定     : %s ⇒ %s\n", decision, map[string]string{"accept": "status=done（证据 kind=manual · 人签）", "reject": "status=cancelled（closed_reason=obsolete）"}[decision])
		if note != "" {
			fmt.Fprintf(stdout, "  附注     : %s\n", note)
		}
		fmt.Fprintln(stderr, "（--dry-run：只出计划件 · 零副作用）")
		return exitOK
	}
	if !inv.confirmGiven || inv.confirm != id {
		msg := fmt.Sprintf("确认值不匹配目标（--confirm 给的是 %q，目标是 %q）⇒ 不执行", inv.confirm, id)
		if !inv.confirmGiven {
			msg = fmt.Sprintf("`task review` 是 D2 档 —— **缺 --confirm=%s ⇒ 不执行**", id)
		}
		inv.setErr("usage", "confirm_mismatch", msg)
		fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
		return exitUsage
	}
	if !inv.yes {
		inv.setErr("usage", "yes_required", "D2 档缺 --yes ⇒ 不执行")
		fmt.Fprintf(stderr, "%s: `task review` 是 D2 档 —— **缺 --yes ⇒ 不执行**\n", progName)
		fmt.Fprintf(stderr, "先看计划件：%s task review %s --%s --confirm=%s --dry-run\n", progName, id, decision, id)
		return exitUsage
	}
	q := url.Values{}
	q.Set("decision", decision)
	if note != "" {
		q.Set("note", note)
	}
	reqPath := "/api/tasks/" + url.PathEscape(id) + "/review?" + q.Encode()
	status, respBody, err := postJSON(newClient(), reqPath, "")
	var he *httpError
	if err != nil && asHTTP(err, &he) {
		status, respBody, err = he.status, he.body, nil
	}
	if err != nil {
		inv.setErr("unreachable", "dial_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 裁定失败（打不到主控）：%v\n", progName, err)
		return exitUnreachable
	}
	if status >= 400 {
		code := errorCodeOf(respBody)
		inv.setErr("declaration_rejected", code, "主控拒绝裁定")
		fmt.Fprintf(stderr, "%s: 主控拒绝裁定（http_%d）· code=%s\n", progName, status, orDash(code))
		fmt.Fprintf(stderr, "主控原样响应: %s\n", strings.TrimSpace(respBody))
		return exitUsage
	}
	outcome := decision
	if m := regexp.MustCompile(`"outcome"\s*:\s*"([^"]+)"`).FindStringSubmatch(respBody); len(m) == 2 {
		outcome = m[1]
	}
	fmt.Fprintf(stdout, "%s\t%s\n", id, outcome)
	return exitOK
}

func cmdTaskCancel(inv *invocation, stdout, stderr io.Writer) int {
	// ① 两道确认档自相矛盾（`--dry-run` 与 `--yes` 同给）⇒ 用法错 2（本命令唯一的互斥真判）。
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	// ② 目标：位置参数一个任务 id。
	if len(inv.args) == 0 {
		inv.setErr("usage", "missing_target", "缺任务 id")
		fmt.Fprintf(stderr, "%s: `task cancel` 要一个任务 id（先 `zerg task ls`）\n", progName)
		return exitUsage
	}
	id := inv.args[0]
	// ③ 结案理由：必填 · 闭集 5 值 · 无默认值（缺 / 出闭集都逐字印闭集）。
	reason := inv.flagVal("--reason")
	if reason == "" {
		inv.setErr("usage", "missing_reason", "缺 --reason（结案理由必填 · 闭集 5 值）")
		fmt.Fprintf(stderr, "%s: `task cancel` 缺 `--reason <结案理由>`（小闭集必填 · 不给默认值 · 设计 §11.5）\n", progName)
		fmt.Fprintf(stderr, "闭集（逐字）: %s\n", strings.Join(taskCancelReasons, " · "))
		return exitUsage
	}
	if !taskCancelReasonOK(reason) {
		inv.setErr("usage", "bad_reason", "结案理由不在闭集内")
		fmt.Fprintf(stderr, "%s: `--reason` 的值 %q **不在闭集内** ⇒ 用法错 2（不给结论）\n", progName, reason)
		fmt.Fprintf(stderr, "闭集（逐字）: %s\n", strings.Join(taskCancelReasons, " · "))
		return exitUsage
	}
	// ④ `--dry-run`：只出计划件 · 零副作用 · rc=0（照同族 `cmdGuarded` 的档序：干跑先于确认档）。
	if inv.dryRun {
		fmt.Fprintln(stdout, "计划件（--dry-run · 零副作用 —— 未执行、未改任何状态）")
		fmt.Fprintf(stdout, "  动作     : %s task cancel\n", progName)
		fmt.Fprintf(stdout, "  危险档   : %s（有影响但可逆 · 要 --confirm=<任务 id> 与 --yes）\n", dangerD2)
		fmt.Fprintf(stdout, "  目标     : %s\n", id)
		fmt.Fprintf(stdout, "  结案理由 : %s\n", reason)
		if inv.hasFlag("--note") {
			fmt.Fprintf(stdout, "  备注     : %s\n", inv.flagVal("--note"))
		}
		fmt.Fprintf(stdout, "  请求     : POST %s/api/tasks/%s/cancel?reason=%s\n", newClient().base, id, reason)
		fmt.Fprintf(stdout, "  它会动   : 把该任务从 queue 摘出 → 置 status=cancelled → 落 history（可逆面：队列位次；在飞的件本版不给撤）\n")
		fmt.Fprintf(stdout, "  结局字段 : cancelled / already_cancelled / already_terminal（三值互斥 · 走 stdout 不走退码 · T-14）\n")
		fmt.Fprintf(stdout, "  来源     : 设计-任务退场正门-v0.2 §4.1/§11.2 · 开工单 T-11…T-14/T-17\n")
		fmt.Fprintln(stderr, "（--dry-run：只出计划件 · 零副作用 —— 未执行、未改任何状态）")
		return exitOK
	}
	// ⑤ 危险档确认面（D2）：`--confirm=<任务 id>` 必带，且值必须与位置参数的任务 id **逐字相同**。
	// 口径逐字照同族四条（`task move/pause/resume/retry` → `guard.go`）：缺 / 值不匹配 ⇒ 用法错 2（fail-closed）。
	if !inv.confirmGiven || inv.confirm != id {
		msg := fmt.Sprintf("确认值不匹配目标（--confirm 给的是 %q，目标是 %q）⇒ 不执行", inv.confirm, id)
		if !inv.confirmGiven {
			msg = fmt.Sprintf("`task cancel` 是 D2 档 —— **缺 --confirm=%s ⇒ 不执行**", id)
		}
		inv.setErr("usage", "confirm_mismatch", msg)
		fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
		fmt.Fprintf(stderr, "`--confirm` 的值必须与位置参数的任务 id **逐字相同**（§4.1 K7）—— 给错值一律拒绝，不许「当没给」\n")
		return exitUsage
	}
	// ⑥ `--yes`（fail-closed：缺就拒 —— 与 `cmdTaskSubmit` 同一条）。
	if !inv.yes {
		inv.setErr("usage", "yes_required", "D2 档缺 --yes ⇒ 不执行")
		fmt.Fprintf(stderr, "%s: `task cancel` 是 D2 档 —— **缺 --yes ⇒ 不执行**（§九 M3 C2 fail-closed）\n", progName)
		fmt.Fprintf(stderr, "先看计划件：%s task cancel %s --reason %s --confirm=%s --dry-run\n", progName, id, reason, id)
		return exitUsage
	}
	// ⑦ 真写：POST /api/tasks/{id}/cancel?reason=…[&note=…]（handler 从 query 取参）。
	// ★ `--note` **无默认值**：未声明就不发这个键（「给过」与「没给」是两件事 —— 与 `--ttl` 同口径）。
	q := url.Values{}
	q.Set("reason", reason)
	if inv.hasFlag("--note") {
		q.Set("note", inv.flagVal("--note"))
	}
	reqPath := "/api/tasks/" + url.PathEscape(id) + "/cancel?" + q.Encode()
	status, respBody, err := postJSON(newClient(), reqPath, "")
	var he *httpError
	if err != nil && asHTTP(err, &he) {
		// 主控**回话了**（非 2xx）⇒ 不是「打不到」：走下面的分档。
		status, respBody, err = he.status, he.body, nil
	}
	if err != nil {
		inv.setErr("unreachable", "dial_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 撤下失败（打不到主控）：%v\n", progName, err)
		return exitUnreachable
	}
	if status == 401 || status == 403 {
		inv.setErr("unauthenticated", fmt.Sprintf("http_%d", status), "未认证")
		fmt.Fprintf(stderr, "%s: 主控拒了这次撤下（http_%d）—— 看 `zerg help credentials`\n", progName, status)
		return exitAuth
	}
	if status >= 400 {
		code := errorCodeOf(respBody)
		detail := code
		// T-14：id 不存在 ⇒ 退码 2（detail=`not_found`）。**只在主控的 400 档**上认 ——
		// 404 是「这条路由没接」（本版主控未重编/未重启时就是这样），与本档**不是一回事**，不许混。
		if status == 400 && taskCancelNotFound(respBody) {
			detail = "not_found"
		}
		inv.setErr("usage", detail, "主控拒绝撤下")
		fmt.Fprintf(stderr, "%s: 主控拒绝撤下（http_%d）· code=%s\n", progName, status, orDash(code))
		fmt.Fprintf(stderr, "主控原样响应: %s\n", strings.TrimSpace(respBody))
		if detail == "not_found" {
			fmt.Fprintf(stderr, "（任务 %q **不存在** ⇒ 退码 2 · detail=not_found · T-14）\n", id)
		}
		if status == 404 {
			fmt.Fprintf(stderr, "⇒ 主控**没有这条路由**（`POST /api/tasks/{id}/cancel` 未接）—— 需重编 + 重启主控后才有（开工单刀 1 / 刀 7）\n")
			fmt.Fprintf(stderr, "（此时**不给结论**：退码 2 · 不给 8 —— 单 id 绝不给 8 · T-14）\n")
		}
		return exitUsage
	}
	// ⑧ 成功（2xx）：三种结局都落这里，靠响应体的 outcome 派生三个互斥布尔（状态差异走 stdout）。
	var resp jsonObj
	_ = json.Unmarshal([]byte(respBody), &resp)
	outcome := cell(resp["outcome"])
	switch outcome {
	case "cancelled", "already_cancelled", "already_terminal":
	default:
		// 2xx 却给不出三值闭集里的结局 —— 主控契约面坏了：不给结论，但**不**用 8（单 id 绝不给 8）。
		inv.setErr("upstream_error", "bad_cancel_outcome", "主控回了 2xx 但 outcome 不在三值闭集")
		fmt.Fprintf(stderr, "%s: 主控回了 2xx 但响应体里的 outcome=%q 不在三值闭集 ⇒ 不给结论（退码 1）\n", progName, outcome)
		return exitFail
	}
	tid := cell(resp["task_id"])
	if tid == "" {
		tid = cell(resp["id"])
	}
	if tid == "" {
		tid = id
	}
	row := map[string]string{
		"id":                tid,
		"outcome":           outcome,
		"cancelled":         fmt.Sprintf("%t", outcome == "cancelled"),
		"already_cancelled": fmt.Sprintf("%t", outcome == "already_cancelled"),
		"already_terminal":  fmt.Sprintf("%t", outcome == "already_terminal"),
	}
	// meta.changed（§九 M4）：真撤 ⇒ true；两种幂等结局（no-op）⇒ false。
	changed := outcome == "cancelled"
	inv.changed = &changed
	return listCmd(inv, stdout, stderr,
		[]string{"id", "outcome", "cancelled", "already_cancelled", "already_terminal"},
		[]map[string]string{row})
}

// ---- 写面：`task terminate`（D3 ＋ `--confirm=<任务 id>` ＋ `--yes` · 本版**已开放**）----
//
// 与同族 `task cancel`（D2）同形，只升一档危险级（D3：`--confirm` 与 `--yes` **同时到**才执行），
// 并多一条 `--reason`（闭集 5 值必填 —— 杀任务必须留理由）。
// ★ 核侧路由 `POST /api/tasks/{id}/terminate` 早已接（`zerg-core/main.go:344` → `TaskTerminateHandler`）
//   ⇒ 本刀**只开命令面**、不动核侧（核侧 handler 现读不读 query，理由仍照发以示同源、待核侧接上读参）。

// taskTerminateTerminalStatuses —— 核侧的**终态**闭集（`master_scheduler.go:44-47` 逐字）。
// `already_terminal` 这一结局的判据（终态件无需强杀）；其余非 running 的态归 `not_running`。
var taskTerminateTerminalStatuses = []string{"done", "failed", "cancelled"}

// taskTerminateClassify —— 核侧按「不在跑」拒了之后，**再读一次**任务现状，把结局分成
// `already_terminal`（已终态 · 无需终止）与 `not_running`（非终态不在跑 · 要撑它走 `task cancel`）。
//
// ★ 为什么命令面要补这一读（而 `task cancel` 不用）：核侧 `TerminateTask` 只对 **running** 成功，
//
//	对其余一切（不存在 / 排队 / 暂停 / 等恢复 / 已终态）**回同一条** `not running` 错
//	（`master_scheduler.go:999`）⇒ 不补这一读，命令面就拿不到 T-14 要的结构化结局（三值出不来）。
//
// ★ 读回「任务不存在」⇒ 返回空 outcome（调用方按 T-14 给 rc 2 · detail=not_found）。
// ★ 读不回（打不到 / 主控抖动）⇒ 空 outcome + detail=state_probe_failed（**不猜**、不退 8）。
func taskTerminateClassify(c *client, id string) (outcome, detail string) {
	var d jsonObj
	err := c.getJSON("/api/tasks/"+url.PathEscape(id), &d)
	if err != nil {
		var he *httpError
		if asHTTP(err, &he) && he.status == http.StatusNotFound {
			return "", "not_found"
		}
		return "", "state_probe_failed"
	}
	st := cell(d["status"])
	for _, t := range taskTerminateTerminalStatuses {
		if st == t {
			return "already_terminal", st
		}
	}
	return "not_running", st
}

// cmdTaskTerminate —— `zerg task terminate <任务 id>`（D3 写面 · 本版**已开放**）。
//
// 三态（照同族 `task cancel`）：`--dry-run` 出计划件（零副作用 · rc=0）· 缺确认档 ⇒ 2（fail-closed）· 齐了才 POST。
// 结局三值（T-14 · 只走 stdout、不走退码）：`terminated`（真杀）· `not_running`（非终态不在跑 —— 要撑它走
// `task cancel`）· `already_terminal`（已终态 · 无需强杀）；三值互斥、皆 rc=0。
// ★ 铁律：**状态差异走 stdout 结构化字段、不走退码**；★ **单 id 绝不给 8**（本函数不返回 exitBlocked）。
func cmdTaskTerminate(inv *invocation, stdout, stderr io.Writer) int {
	// ① 两道确认档自相矛盾（`--dry-run` 与 `--yes` 同给）⇒ 用法错 2（本命令唯一的互斥真判）。
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	// ② 目标：位置参数一个任务 id。
	if len(inv.args) == 0 {
		inv.setErr("usage", "missing_target", "缺任务 id")
		fmt.Fprintf(stderr, "%s: `task terminate` 要一个任务 id（先 `%s task ls`）\n", progName, progName)
		return exitUsage
	}
	id := inv.args[0]
	// ③ 终止理由：必填 · 闭集 5 值 · 无默认值（缺 / 出闭集都逐字印闭集）。
	// ★ 与 `task cancel` **共用同一份闭集**（`taskCancelReasons`）—— 不自造第二份（设计 §11.5 小闭集必填）。
	reason := inv.flagVal("--reason")
	if reason == "" {
		inv.setErr("usage", "missing_reason", "缺 --reason（终止理由必填 · 闭集 5 值）")
		fmt.Fprintf(stderr, "%s: `task terminate` 缺 `--reason <终止理由>`（小闭集必填 · 不给默认值 · 照同族 `task cancel`）\n", progName)
		fmt.Fprintf(stderr, "闭集（逐字）: %s\n", strings.Join(taskCancelReasons, " · "))
		return exitUsage
	}
	if !taskCancelReasonOK(reason) {
		inv.setErr("usage", "bad_reason", "终止理由不在闭集内")
		fmt.Fprintf(stderr, "%s: `--reason` 的值 %q **不在闭集内** ⇒ 用法错 2（不给结论）\n", progName, reason)
		fmt.Fprintf(stderr, "闭集（逐字）: %s\n", strings.Join(taskCancelReasons, " · "))
		return exitUsage
	}
	// ④ `--dry-run`：只出计划件 · 零副作用 · rc=0（照同族 `cmdTaskCancel` 的档序：干跑先于确认档）。
	if inv.dryRun {
		fmt.Fprintln(stdout, "计划件（--dry-run · 零副作用 —— 未执行、未改任何状态）")
		fmt.Fprintf(stdout, "  动作     : %s task terminate\n", progName)
		fmt.Fprintf(stdout, "  危险档   : %s（不可逆 · 要 --confirm=<任务 id> 与 --yes **同时到**）\n", dangerD3)
		fmt.Fprintf(stdout, "  目标     : %s\n", id)
		fmt.Fprintf(stdout, "  终止理由 : %s\n", reason)
		if inv.hasFlag("--note") {
			fmt.Fprintf(stdout, "  备注     : %s\n", inv.flagVal("--note"))
		}
		fmt.Fprintf(stdout, "  请求     : POST %s/api/tasks/%s/terminate?reason=%s\n", newClient().base, id, reason)
		fmt.Fprintf(stdout, "  它会动   : 停该任务的 CA 侧执行（强杀）→ 迁移出 running → 置终态；已产出的工作树不自动回收\n")
		fmt.Fprintf(stdout, "  结局字段 : terminated / not_running / already_terminal（三值互斥 · 走 stdout 不走退码 · T-14）\n")
		fmt.Fprintf(stdout, "  来源     : 同族写面先例 `task cancel`（D2）· §三 D 族 · §4.1 K7 · §九 M3 C1/C4 · 开工单 T-44\n")
		fmt.Fprintln(stderr, "（--dry-run：只出计划件 · 零副作用 —— 未执行、未改任何状态）")
		return exitOK
	}
	// ⑤ 危险档确认面（D3）：`--confirm=<任务 id>` 必带，且值必须与位置参数的任务 id **逐字相同**。
	if !inv.confirmGiven {
		msg := fmt.Sprintf("`task terminate` 是 D3 档（不可逆）——**缺确认 ⇒ 不执行**（缺 --confirm=%s）", id)
		inv.setErr("usage", "confirm_required", msg)
		fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
		fmt.Fprintf(stderr, "要执行得给：--confirm=%s --yes\n", id)
		fmt.Fprintf(stderr, "先看计划件：%s task terminate %s --reason %s --dry-run\n", progName, id, reason)
		fmt.Fprintf(stderr, "error.kind=usage · detail=confirm_required · retryable=false · remedy=fix_usage\n")
		return exitUsage
	}
	if inv.confirm != id {
		msg := fmt.Sprintf("确认值不匹配目标（--confirm 给的是 %q，目标是 %q）⇒ 不执行", inv.confirm, id)
		inv.setErr("usage", "confirm_mismatch", msg)
		fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
		fmt.Fprintf(stderr, "`--confirm` 的值必须与位置参数的任务 id **逐字相同**（§4.1 K7）—— 给错值一律拒绝，不许「当没给」\n")
		return exitUsage
	}
	// ⑥ `--yes`（fail-closed：缺就拒 —— 与 `cmdTaskCancel` 同一条）。
	if !inv.yes {
		inv.setErr("usage", "yes_required", "D3 档缺 --yes ⇒ 不执行")
		fmt.Fprintf(stderr, "%s: `task terminate` 是 D3 档 —— **缺 --yes ⇒ 不执行**（§九 M3 C2 fail-closed）\n", progName)
		fmt.Fprintf(stderr, "确认档齐了才真跑：%s task terminate %s --reason %s --confirm=%s --yes\n", progName, id, reason, id)
		return exitUsage
	}
	// ⑦ 真写：POST /api/tasks/{id}/terminate?reason=…[&note=…]（与 `task cancel` 同形）。
	//   ★ 核侧 handler 现读**不读 query**（`handlers.go:1614`）—— 仍照发以示同源；等核侧接上读参（另立账）。
	q := url.Values{}
	q.Set("reason", reason)
	if inv.hasFlag("--note") {
		q.Set("note", inv.flagVal("--note"))
	}
	reqPath := "/api/tasks/" + url.PathEscape(id) + "/terminate?" + q.Encode()
	status, respBody, err := postJSON(newClient(), reqPath, "")
	var he *httpError
	if err != nil && asHTTP(err, &he) {
		status, respBody, err = he.status, he.body, nil
	}
	if err != nil {
		inv.setErr("unreachable", "dial_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 终止失败（打不到主控）：%v\n", progName, err)
		return exitUnreachable
	}
	if status == 401 || status == 403 {
		inv.setErr("unauthenticated", fmt.Sprintf("http_%d", status), "未认证")
		fmt.Fprintf(stderr, "%s: 主控拒了这次终止（http_%d）—— 看 `zerg help credentials`\n", progName, status)
		return exitAuth
	}
	// ⑧ 成功（2xx）：核侧 `TerminateTask` 只对 running 成功 ⇒ 真杀 ⇒ outcome=terminated。
	//   （核侧 2xx 响应体没有 outcome 字段 —— 与 `task cancel` 不同；这里由协议面派生三值。）
	if status < 400 {
		t := true
		inv.changed = &t
		return listCmd(inv, stdout, stderr,
			[]string{"id", "outcome", "terminated", "not_running", "already_terminal"},
			[]map[string]string{{
				"id":               id,
				"outcome":          "terminated",
				"terminated":       "true",
				"not_running":      "false",
				"already_terminal": "false",
			}})
	}
	// ⑨ 非 2xx 分档。
	code := errorCodeOf(respBody)
	if status == http.StatusNotFound {
		// 404 = 「这条路由没接」（本版主控未重编/未重启时）—— 与本档不是一回事，不给结论（单 id 绝不给 8）。
		inv.setErr("usage", "route_missing", "主控没有这条路由")
		fmt.Fprintf(stderr, "%s: 主控拒绝终止（http_404）· code=%s\n", progName, orDash(code))
		fmt.Fprintf(stderr, "主控原样响应: %s\n", strings.TrimSpace(respBody))
		fmt.Fprintf(stderr, "⇒ 主控**没有这条路由**（`POST /api/tasks/{id}/terminate` 未接）—— 需重编 + 重启主控后才有\n")
		fmt.Fprintf(stderr, "（此时**不给结论**：退码 2 · 不给 8 —— 单 id 绝不给 8 · T-14）\n")
		return exitUsage
	}
	// 400（`TASK_TERMINATE_FAILED`）：核侧按「不在跑」拒 ⇒ **再读一次**现状把「已终态」与「非终态不在跑」分开。
	outcome, detail := taskTerminateClassify(newClient(), id)
	if outcome == "" {
		inv.setErr("usage", detail, "主控拒绝终止且现状读不回")
		fmt.Fprintf(stderr, "%s: 主控拒绝终止（http_%d）· code=%s · detail=%s\n", progName, status, orDash(code), detail)
		fmt.Fprintf(stderr, "主控原样响应: %s\n", strings.TrimSpace(respBody))
		if detail == "not_found" {
			fmt.Fprintf(stderr, "（任务 %q **不存在** ⇒ 退码 2 · detail=not_found · T-14）\n", id)
		}
		return exitUsage
	}
	f := false
	inv.changed = &f
	return listCmd(inv, stdout, stderr,
		[]string{"id", "outcome", "terminated", "not_running", "already_terminal"},
		[]map[string]string{{
			"id":               id,
			"outcome":          outcome,
			"terminated":       "false",
			"not_running":      fmt.Sprintf("%t", outcome == "not_running"),
			"already_terminal": fmt.Sprintf("%t", outcome == "already_terminal"),
		}})
}

// ---- sched 族: 暂停派活 / 并发旋钮 / 调度器状态（缺口 GAP-20260927-210 · GAP-20260929-26）----
//
// 三条纪律：
//  ① `show` 是**只读**面（GET /api/sched）—— 调度器状态 + 在跑条目的领取/心跳面；
//  ② `pause`/`resume` 是「暂停**派活**」一等入口（≠ 终止在跑: 要停在跑的走 `task terminate`）；
//  ③ `set <N>` 给并发度一枚显式旋钮（N 走位置参数，免再往 main.go 的名字表加旗标）。
// ★ 命令面只做出口: 数值口径、持久化、派生有效并发全在服务端（master_scheduler.go）。

// schedStateRows 把一份调度器状态载荷摊成摘要行 + 领取行（单一表格 + 单一 --json）。
func schedStateRows(resp jsonObj) []map[string]string {
	paused := cell(resp["dispatch_paused"]) == "true"
	status := "running"
	if paused {
		status = "paused"
	}
	rows := []map[string]string{{
		"kind":          "scheduler",
		"id":            "（调度器）",
		"status":        status,
		"model":         "",
		"concurrency":   cell(resp["effective_max"]) + "/" + cell(resp["max_concurrent"]),
		"queued":        cell(resp["queued"]),
		"paused":        cell(resp["paused"]),
		"waiting_retry": cell(resp["waiting_retry"]),
		"claimed_by":    "",
		"claimed_at":    "",
		"heartbeat_at":  "",
	}}
	for _, it := range asList(resp["claimed"]) {
		o := asObj(it)
		if o == nil {
			continue
		}
		r := project(o, []string{"id", "status", "model", "claimed_by", "claimed_at", "heartbeat_at"})
		r["kind"] = "claimed"
		r["concurrency"] = ""
		r["queued"] = ""
		r["paused"] = ""
		r["waiting_retry"] = ""
		rows = append(rows, r)
	}
	return rows
}

// renderSchedState 渲染一份调度器状态载荷（show / pause / resume / set 共用出口）。
func renderSchedState(inv *invocation, stdout, stderr io.Writer, resp jsonObj) int {
	return listCmd(inv, stdout, stderr,
		[]string{"kind", "id", "status", "model", "concurrency", "queued", "paused", "waiting_retry",
			"claimed_by", "claimed_at", "heartbeat_at"},
		schedStateRows(resp))
}

// schedGet 取调度器状态（GET /api/sched）。
func schedGet(inv *invocation, stdout, stderr io.Writer) int {
	c := newClient()
	var resp jsonObj
	if rc := fetchInv(inv, c, "/api/sched", &resp, stderr); rc != exitOK {
		return rc
	}
	return renderSchedState(inv, stdout, stderr, resp)
}

// schedPost 打一发 sched 写面（pause/resume/set 共用）—— 失败面把 http 状态与主控原文一起带回来。
func schedPost(inv *invocation, stdout, stderr io.Writer, path string) int {
	status, body, err := postJSON(newClient(), path, "")
	var he *httpError
	if err != nil && asHTTP(err, &he) {
		status, body, err = he.status, he.body, nil
	}
	if err != nil {
		inv.setErr("unreachable", "dial_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 打不到主控：%v\n", progName, err)
		return exitUnreachable
	}
	if status == 401 || status == 403 {
		inv.setErr("unauthenticated", fmt.Sprintf("http_%d", status), "未认证")
		fmt.Fprintf(stderr, "%s: 主控拒了这次调度变更（http_%d）—— 看 `zerg help credentials`\n", progName, status)
		return exitAuth
	}
	if status >= 400 {
		code := errorCodeOf(body)
		inv.setErr("usage", code, "主控拒绝调度变更")
		fmt.Fprintf(stderr, "%s: 主控拒绝调度变更（http_%d）· code=%s\n", progName, status, orDash(code))
		fmt.Fprintf(stderr, "主控原样响应: %s\n", strings.TrimSpace(body))
		if status == 404 {
			fmt.Fprintf(stderr, "⇒ 主控**没有这条路由**（`POST %s` 未接）—— 需重编 + 重启主控后才有\n", path)
		}
		return exitUsage
	}
	var resp jsonObj
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		inv.setErr("upstream_error", "bad_sched_payload", err.Error())
		fmt.Fprintf(stderr, "%s: 主控回了 2xx 但响应体不是对象 ⇒ 不给结论（退码 1）\n", progName)
		return exitFail
	}
	return renderSchedState(inv, stdout, stderr, resp)
}

// cmdSchedShow —— `zerg sched show`: 只读调度器状态（缺口 GAP-20260927-210 ② / GAP-20260929-26 ①）。
func cmdSchedShow(inv *invocation, stdout, stderr io.Writer) int {
	return schedGet(inv, stdout, stderr)
}

// cmdSchedPause —— `zerg sched pause`: 暂停派活（不再起新的；在跑的不动）。
func cmdSchedPause(inv *invocation, stdout, stderr io.Writer) int {
	return schedPost(inv, stdout, stderr, "/api/sched/pause")
}

// cmdSchedResume —— `zerg sched resume`: 恢复派活（回到设定并发并立即派发积压）。
func cmdSchedResume(inv *invocation, stdout, stderr io.Writer) int {
	return schedPost(inv, stdout, stderr, "/api/sched/resume")
}

// cmdSchedSet —— `zerg sched set <N>`: 设并发上限（显式旋钮 —— 缺口 GAP-20260929-26 ②）。
func cmdSchedSet(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) == 0 {
		inv.setErr("usage", "missing_target", "缺并发上限 N")
		fmt.Fprintf(stderr, "%s: `sched set` 要一个非负整数 N（如 `%s sched set 2`）\n", progName, progName)
		return exitUsage
	}
	n := strings.TrimSpace(inv.args[0])
	if _, err := strconv.Atoi(n); err != nil {
		inv.setErr("usage", "bad_flag_value", "并发上限要非负整数")
		fmt.Fprintf(stderr, "%s: `sched set` 的 N 要非负整数（给的是 %q）\n", progName, inv.args[0])
		return exitUsage
	}
	return schedPost(inv, stdout, stderr, "/api/sched/set?max="+url.QueryEscape(n))
}

// cmdTaskRunGuarded —— `task run <id> [<id>…]`：立刻派这几条（★ 2026-11-19 Mr2109 定）。
//
// 语义（刻意保守，不新增队列语义）：
//
//	· 不改优先级、不改队列构成 —— 只是把这几件按**参数顺序**挪到队首（逆序 move top）；
//	· 然后 `sched resume` 把派活打开（原本暂停也一并恢复：这是「立刻跑」的应有之义）；
//	· 槽位满则它们仍在队首等槽位，回执里说明，不假装已在跑。
func cmdTaskRunGuarded(inv *invocation, stdout, stderr io.Writer) int {
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	ids := make([]string, 0, len(inv.args))
	seen := map[string]bool{}
	for _, a := range inv.args {
		id := strings.TrimSpace(a)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		inv.setErr("usage", "missing_target", "缺任务 id")
		fmt.Fprintf(stderr, "%s: `task run` 要至少一个任务 id（先 `%s task ls --where status=queued`）\n", progName, progName)
		return exitUsage
	}
	if inv.dryRun {
		fmt.Fprintln(stdout, schedPlanHeader)
		fmt.Fprintf(stdout, "  动作     : %s task run\n", progName)
		fmt.Fprintf(stdout, "  危险档   : %s（可逆 —— 再 `task move --to bottom` 即回原序；要 --yes）\n", dangerD2)
		fmt.Fprintf(stdout, "  目标     : %d 条 —— %s\n", len(ids), strings.Join(ids, " → "))
		fmt.Fprintf(stdout, "  它会动   : ① 按参数顺序把这些件挪到队首 ② 打开派活（sched resume）\n")
		fmt.Fprintln(stderr, "（--dry-run：只出计划件 · 零副作用 —— 未执行、未改任何状态）")
		return exitOK
	}
	if rc := guardedControlConfirmGate(inv, stderr, ids[0]); rc != exitOK {
		return rc
	}
	// 逆序抬优先级：最后抬的那件分数最高 ⇒ 参数顺序 = 派发顺序（配 sched once N 正好按序跑 N 条）
	for i := len(ids) - 1; i >= 0; i-- {
		path := "/api/tasks/" + url.PathEscape(ids[i]) + "/move?action=next"
		status, body, err := postJSON(newClient(), path, "")
		if err != nil || status >= 400 {
			detail := errorCodeOf(body)
			inv.setErr("usage", orDash(detail), "控制面拒了 task run")
			fmt.Fprintf(stderr, "%s: %s ⇒ 失败（http=%d）：%s\n", progName, ids[i], status, strings.TrimSpace(body))
			fmt.Fprintf(stderr, "已成功的 %d 条保持队首；未处理的不再继续（✗ 半途假装成功）\n", len(ids)-1-i)
			return exitFail
		}
		fmt.Fprintf(stdout, "✅ %s 已抬到最前（priority 已抬到全队列之上）\n", ids[i])
	}
	if rc := schedPost(inv, stdout, stderr, "/api/sched/resume"); rc != exitOK {
		return rc
	}
	fmt.Fprintf(stdout, "➡️ 已打开派活：这 %d 条按上面的顺序领槽位；槽位满则在队首等待\n", len(ids))
	return exitOK
}

// cmdTaskResetGuarded —— `task reset <id>`：完全重新跑（初始化后回队）。
//
// 与 retry/resume 的分界：那两个是「续」，本命令是「当它从没跑过」——
// 清步进度与证据、清结构判定（让评估回合重判普通/复合与步数）、换新会话、
// 工作目录改名备份（不删）。默认连结构一起清；`--keep-structure` 只清进度。
func cmdTaskResetGuarded(inv *invocation, stdout, stderr io.Writer) int {
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	if len(inv.args) == 0 {
		inv.setErr("usage", "missing_target", "缺任务 id")
		fmt.Fprintf(stderr, "%s: `task reset` 要一个任务 id\n", progName)
		return exitUsage
	}
	id := strings.TrimSpace(inv.args[0])
	keep := strings.TrimSpace(inv.flagVal("--keep-structure")) != ""
	keepProg := strings.TrimSpace(inv.flagVal("--keep-progress")) != ""
	if inv.dryRun {
		fmt.Fprintln(stdout, schedPlanHeader)
		fmt.Fprintf(stdout, "  动作     : %s task reset\n", progName)
		fmt.Fprintf(stdout, "  危险档   : %s（不可逆：步进度/证据清空、工作目录改名备份；要 --confirm=<任务id> --yes）\n", dangerD3)
		fmt.Fprintf(stdout, "  目标     : %s\n", id)
		fmt.Fprintf(stdout, "  保留结构 : %v（false ⇒ 连步清单一起清，评估回合重判）\n", keep)
		fmt.Fprintf(stdout, "  保留进度 : %v（true ⇒ 已完成步保留、只从第一个未完成步续跑；工作树对齐最后完成步）\n", keepProg)
		fmt.Fprintln(stderr, "（--dry-run：只出计划件 · 零副作用）")
		return exitOK
	}
	if !inv.confirmGiven || inv.confirm != id {
		inv.setErr("usage", "confirm_mismatch", "--confirm 必须与任务 id 逐字相同")
		if !d3InteractiveConfirm(progName, id, os.Stdin, d3StdinIsTTY(), stderr) {
			return exitUsage
		}
		inv.confirm, inv.confirmGiven = id, true
	}
	if !inv.yes {
		inv.setErr("usage", "yes_required", "D3 档缺 --yes ⇒ 不执行")
		fmt.Fprintf(stderr, "%s: 缺 --yes ⇒ 不执行\n", progName)
		return exitUsage
	}
	path := "/api/tasks/" + url.PathEscape(id) + "/reset"
	if keep {
		path += "?keep_structure=1"
	}
	if keepProg {
		if strings.Contains(path, "?") {
			path += "&keep_progress=1"
		} else {
			path += "?keep_progress=1"
		}
	}
	status, body, err := postJSON(newClient(), path, "")
	if err != nil || status >= 400 {
		inv.setErr("usage", orDash(errorCodeOf(body)), "控制面拒了 reset")
		fmt.Fprintf(stderr, "%s: reset 失败（http=%d）：%s\n", progName, status, strings.TrimSpace(body))
		return exitFail
	}
	if keepProg {
		fmt.Fprintf(stdout, "♻️ %s 已保留进度回队（保留前几已完成步，从第一个未完成步续跑；工作树对齐最后完成步）\n", id)
		return exitOK
	}
	fmt.Fprintf(stdout, "🆕 %s 已完全重置并回队（保留结构=%v）—— 下次派发按全新任务跑\n", id, keep)
	return exitOK
}

// ---- 只读：`task ls`（分页壳 · 缺口 `GAP-20261102-07` 第三步）----------------------------------
//
// ★ 落点说明（文件所有权窗口）：本笔只许动 task 族件 ⇒ 分页壳落在本件、命令表改指
//   `cmdTaskLsPaged`。`readonly.go` 里的旧 `cmdTaskLs` 本笔一个字节不动，自本笔起**不再被
//   命令表引用**；它的删除属于 `readonly.go` 的所有权窗口 ⇒ 记作交接项（✗ 别在两处各维护
//   一份语义：分页/过滤的真源只有下面这一份）。

// taskLsFields —— `task ls` 的取数投影列（与 `cmdtable_task.go` 的 `fields` 逐字同序）。
// GAP-20261029-17：末两格 = 提交来源（human/chat/agent/unknown ＋ 会话/代理 id）。
// 末格 `has_acceptance` = 布尔投影（该任务验收非空）；✗ 不拖 `acceptance` 数组全文 —— 列表面不该长成一页。
var taskLsFields = []string{"id", "status", "terminated", "group", "attempt", "fail_reason", "issue_status", "artifact_present", "status_conflict",
	"conflict_reason", "model", "machine", "priority", "created_at", "description", "slice_id",
	"submitter", "submitter_ref", "has_acceptance", "kind",
	// ★ 2026-11-26（GAP-20261126-04）：派生列 —— 由 heartbeat_at 现算「是否卡死」，
	//   ✗ 不落状态列（那会是第二套状态）、✗ 默认进人面表（先只给 --json 判活用）。
	"stall"}

// taskHasAcceptance —— `has_acceptance` 一格的判据：账上 acceptance **非空** ⇒ true。
//
// 三种落盘形态都认（账上是数组，别处见过字符串）：非空数组 / 非空字符串 / 非空对象。
// 缺键 · null · `[]` · `""` ⇒ **false**（✗ 出 null / 空串 —— 布尔列只许两态，读面不许第三态）。
func taskHasAcceptance(o jsonObj) bool {
	switch v := o["acceptance"].(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(v) != ""
	case []any:
		return len(v) > 0
	case map[string]any:
		return len(v) > 0
	default:
		return strings.TrimSpace(cell(o["acceptance"])) != ""
	}
}

// taskSubmitterProject —— 提交来源两格的读面投影（缺口 GAP-20261029-17）。
//
// 三态在**一行数据**里的落法：
//   - 新件有值      ⇒ row["submitter"] / row["submitter_ref"] 原样落；
//   - 旧件（未迁移）⇒ **把键从行里摘掉**：emitSelected 对「在册但本行缺值」的字段恒出 `null`
//     （main.go 的「登记即认 · 缺值出 null」口径）⇒ `--json` 拿到 null，而不是 ""；
//   - 表头显示：另落一格 `submitter_text`，旧件写「未迁移」（✗ 不拿它冒充 unknown）。
func taskSubmitterProject(o jsonObj, row map[string]string) {
	for _, k := range []string{"submitter", "submitter_ref"} {
		if v := cell(o[k]); v != "" {
			row[k] = v
			continue
		}
		delete(row, k)
	}
	text := row["submitter"]
	if text == "" {
		text = "未迁移"
	}
	row["submitter_text"] = text
}

// taskLsPage —— 一页的读数。三格口径：
//   - `count`：**本页**条数（信封框架按 `len(Rows)` 自动给，本件不重复写）；
//   - `total`：`--where` 过滤之后、`--offset`/`--limit` 之前的**匹配总数**；
//   - `has_more`：本页之后再取还有没有（`offset+len(Rows) < total`）。
type taskLsPage struct {
	Rows    []map[string]string
	Total   int
	Offset  int
	Limit   int // 0 = 不限（`--limit` 缺省）
	HasMore bool
}

// taskLsBounds 解析 `--limit` / `--offset`（语义与同族 `chat ls` 一致）：
//   - `--limit` 必须是**正整数**；`0` 不是「不限」—— 要全量就**不给**这个旗标（给了 0 = 用法错 2）；
//   - `--offset` 必须是**非负整数**（0 = 不跳）。
//
// 两者都在**碰目标之前**判完（§4.1 K14 四件套：rc=2 · stdout 0 字节 · 报话点名 · 不碰目标）。
func taskLsBounds(inv *invocation) (limit, offset int, err error) {
	if inv.hasFlag("--limit") {
		raw := strings.TrimSpace(inv.flagVal("--limit"))
		n, aerr := strconv.Atoi(raw)
		if aerr != nil || n <= 0 {
			return 0, 0, fmt.Errorf("`--limit %s` 不是正整数（要全量就别给这个旗标）", raw)
		}
		limit = n
	}
	if inv.hasFlag("--offset") {
		raw := strings.TrimSpace(inv.flagVal("--offset"))
		n, aerr := strconv.Atoi(raw)
		if aerr != nil || n < 0 {
			return 0, 0, fmt.Errorf("`--offset %s` 不是非负整数", raw)
		}
		offset = n
	}
	return limit, offset, nil
}

// taskLsPaginate 把「`--where` 过滤后的全量」切成**一页**，三格读数一次算齐。
// 越界 offset **不是错**：返回空页、`has_more=false`（与 `chat ls` 的服务端分页同口径）。
func taskLsPaginate(rows []map[string]string, limit, offset int) taskLsPage {
	total := len(rows)
	if offset > total {
		offset = total
	}
	end := total
	if limit > 0 && offset+limit < total {
		end = offset + limit
	}
	return taskLsPage{Rows: rows[offset:end], Total: total, Offset: offset, Limit: limit, HasMore: end < total}
}

// ── 人面状态释义（D18）──
// 病根：`task ls` 的 status 列直出英文（queued/done/…），首次使用者看不懂。
// 口径：人面 `英文（中文）` 并列；**`--json` 的 status 仍是英文原值**（机读面一个字节不改）。
// 未登记状态 ⇒ **直出英文**（✗ 不编、不猜、不给空中文）。
var taskStatusLabels = map[string]string{
	"queued":        "排队",
	"paused":        "暂停",
	"done":          "完成",
	"cancelled":     "已取消",
	"failed":        "失败",
	"running":       "运行中",
	"waiting_retry": "等重试",
}

// taskStatusLabel —— 一枚状态的**人面**文本：在册 ⇒ `queued（排队）`；不在册 ⇒ 原样英文。
func taskStatusLabel(status string) string {
	if zh := taskStatusLabels[status]; zh != "" {
		return status + "（" + zh + "）"
	}
	return status
}

// taskLsDisplayRows —— 只为人面复制一份行（status 换成中英并列）。
// ✗ 不改原行：`--json` 走 page.Rows 原件，机读面零变化。
func taskLsDisplayRows(rows []map[string]string) []map[string]string {
	out := make([]map[string]string, len(rows))
	for i, r := range rows {
		d := make(map[string]string, len(r))
		for k, v := range r {
			d[k] = v
		}
		if s, ok := d["status"]; ok {
			d["status"] = taskStatusLabel(s)
		}
		out[i] = d
	}
	return out
}

// cmdTaskLsPaged —— `zerg task ls`：取数 → 截描述 → `--where` 过滤 → `--offset`/`--limit` 切页。
//
//	① 旗标本地先判：`--limit 0` / `--limit -1` / `--limit x` / `--offset -1` ⇒ rc=2，不碰目标；
//	② 取数面与旧实现**逐字一致**（`GET /api/tasks` · 同 12 列投影 · description 截 40 字，且截断
//	   仍在过滤之前 —— `--where description=…` 的匹配面因此不变，本笔不改这一档）；
//	③ 三格读数：`meta.count`（框架给本页条数）/ `meta.total`（匹配总数）/ `meta.has_more`；
//	④ 不给旗标 ⇒ `limit=0 & offset=0` ⇒ **全量**（旧行为零变化，只多出两格 meta）；
//	⑤ `--where` 的**语法与字段名在解析档校验**（`whereParse`）：非法 ⇒ rc=2、零输出、零请求；
//	   合法但空集 ⇒ rc=0、0 行（✗ 不许把合法的空集误判成错误）。
//
// cmdTaskLsPaged —— `--out <件>` 外壳（task-1793899372646745000 · 三族试点）。
//
//	不给 `--out` ⇒ **直通** `taskLsRunPaged(stdout)`：旧路径一个字节都不经外壳（旧行为逐字节不变）；
//	给了 ⇒ 正文（表头 + 逐行 / `--json` 包封）**逐字节**落盘，stdout 只回一行回执。
//
// ★ `--out` 的值在**这里**读（✗ 不在共用助手里读）—— 面⑤ 的可达闭包只认本命令自己的读点。
// taskStuckFilter —— `--stuck` 的单一真源（2026-12-14 Mr2109 定）。
//
// 口径：只留**卡住**的件 —— 复用同一份 `stall` 派生列（由 heartbeat_at 现算，见 taskStallNoteISO），
// ✗ 不另立一套「多久算卡」的阈值：两个阈值 = 两真源，界面与 CLI 迟早各说各话。
// 返回值语义：`stall` 非空（非终态且心跳过期 / 从未心跳）⇒ 卡住。
// taskStuckFilter —— `--stuck` 的单一真源（2026-12-14 Mr2109 定）。
//
// 口径（照任务描述）：**非终态**（queued/retry/waiting_retry/paused）且 `updated_at` 距今 >15 分钟。
// 为什么不用 `stall` 列：`stall` 只对"在跑/排队"看心跳，`paused` 件一律空
// ⇒ 实测 10 条 paused 全判不出卡住 —— 而 paused 恰恰是最需要人看的那一档（续跑耗尽）。
func taskStuckFilter(rows []map[string]string, now time.Time) []map[string]string {
	const stuckAfter = 15 * time.Minute
	out := make([]map[string]string, 0, len(rows))
	for _, r := range rows {
		switch r["status"] {
		case "queued", "retry", "waiting_retry", "paused":
		default:
			continue // 终态（done/failed/cancelled）与 running（有心跳）不算卡住
		}
		ts, ok := parseISOTimeCell(r["_updated"])
		if !ok || now.Sub(ts) <= stuckAfter {
			continue
		}
		out = append(out, r)
	}
	return out
}

// parseISOTimeCell —— 解析 `updated_at` 这类 RFC3339 格；解析不了就判"不知道"（不当卡住）。
func parseISOTimeCell(v string) (time.Time, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05"} {
		if t, err := time.Parse(layout, v); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func cmdTaskLsPaged(inv *invocation, stdout, stderr io.Writer) int {
	return outEmitRun(inv, stdout, stderr, strings.TrimSpace(inv.flagVal("--out")),
		func(w io.Writer) int { return taskLsRunPaged(inv, w, stderr) })
}

func taskLsRunPaged(inv *invocation, stdout, stderr io.Writer) int {
	// ★ 未知旗标 fail-closed（P93 实测）：`--state` 在**全族共用的值旗标名字表**上 ⇒ 解析器收下、
	//   本命令一个字不读 ⇒ 静默吞 ⇒ rc=0 返**全量** 461 条（同机 `--where status=done` 是 165 条）。
	//   这正是 `foreignFlag` 注释里那类 P0：用户以为筛过，拿到的却是未筛的全集，且 rc=0 不报错。
	//   判在 `taskLsBounds` / 解析 `--where` / `newClient` **之前** ⇒ 零请求、stdout 0 字节。
	//   ✗ 不动解析器、✗ 不改 `--where` 语义：只在本命令实现件里把「不归我的」点出来。
	if bad := foreignFlag(inv, "--where", "--limit", "--offset", "--out", "--json", "--stuck"); bad != "" {
		fmt.Fprintf(stderr, "未知旗标 %q（本命令可用：--where/--limit/--offset/--out/--json/--stuck）⇒ 不执行\n", bad)
		return exitUsage
	}
	limit, offset, err := taskLsBounds(inv)
	if err != nil {
		inv.setErr("usage", "bad_limit", err.Error())
		fmt.Fprintf(stderr, "%s: %v\n", progName, err)
		return exitUsage
	}
	// ★ `--where` 在这里**解析并校验**，早于 newClient / 取数：
	//   谓词非法 ⇒ 退 2、stdout 0 字节、0 次请求；字段表读不到 ⇒ 退 8。
	//   ✗ 不许「先查一遍再看条数」猜 —— 合法的空集必须仍是 rc=0。
	wheres := inv.flagVals("--where")
	var clauses []whereClause
	if len(wheres) > 0 {
		if len(taskLsFields) == 0 {
			msg := "字段表读不到（taskLsFields 为空）⇒ --where 判不了 ⇒ 不执行查询"
			inv.setErr("blocked", "read_target_failed", msg)
			fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
			return exitBlocked
		}
		var werr error
		clauses, werr = whereParse(wheres, taskLsFields)
		if werr != nil {
			inv.setErr("usage", "bad_flag_value", werr.Error())
			fmt.Fprintf(stderr, "%s: %v\n", progName, werr)
			return exitUsage
		}
	}
	c := newClient()
	var resp jsonObj
	if rc := fetchInv(inv, c, "/api/tasks", &resp, stderr); rc != exitOK {
		return rc
	}
	rows := []map[string]string{}
	for _, it := range asList(resp["tasks"]) {
		if o := asObj(it); o != nil {
			row := project(o, taskLsFields)
			// ★ GAP-20261126-04 接线：心跳读数早就有（heartbeat_at），缺的是**过期判定**。
			//   这里只往行里塞一格派生值，✗ 不加新状态列、✗ 不动默认人面列（要看用 --json stall）。
			row["stall"] = taskStallNoteISO(row["status"], cell(o["heartbeat_at"]), timeNowFn())
			row["_updated"] = cell(o["updated_at"]) // 仅 `--stuck` 用，不是对外列
			row["group"] = taskGroupOf(row["status"], row["attempt"], row["fail_reason"])
			// ★ 归组（Mr2109 定 · 2026-11-22）：跑过且未成功 ⇒ 「🔁 失败 / 待续」，
			// 只有从未跑过的才留「待跑」；病是暂停件 retry 回队后与首跑件同为 queued。
			row["group"] = taskGroupOf(row["status"], row["attempt"], row["fail_reason"])
			taskSubmitterProject(o, row) // GAP-20261029-17：旧件摘键 ⇒ --json 出 null
			taskKindProject(o, row)      // GAP-20261107-02：kind_text —— 空（老行）印「未标」
			// has_acceptance：布尔两态恒在（缺键 / null / 空数组 ⇒ false，✗ 出 null / 空串）。
			row["has_acceptance"] = strconv.FormatBool(taskHasAcceptance(o))
			rows = append(rows, row)
		}
	}
	// 列宽保护：description 是长文本列，整列铺开会吃满对话面 8000 字符输出上限
	// （实测 22 条 P10 在对话里只看到尾部 5 条）。默认截 40 字，全文走 `zerg task show <id>`。
	for _, row := range rows {
		if d := row["description"]; d != "" {
			row["description"] = truncRunes(d, 40)
		}
	}
	rows = filterRowsByWhere(rows, clauses)
	// ★ 2026-12-14（Mr2109 定）：`--stuck` = 只列卡住的件（复用 stall 派生列，单一真源）。
	//   为什么放在 --where 之后：两者是**与**关系（--where 先筛全集，--stuck 再筛卡住）。
	if inv.stuck {
		rows = taskStuckFilter(rows, timeNowFn())
	}
	// ★ 按组排序（Mr2109 定 · 2026-11-22）：失败/待续 → 待跑 → 完成 → 已撤销；同组内新的在前。
	// 病：三组混在一张长表里，仅靠一列文字仍难分辨。
	// 排序：**不动**原来的顺序语义（分页用例钉着 created_at 序）。
	// 归组只做「多一列 + 可过滤」：`task ls --where group=…`。要看某组，用过滤，不靠重排。
	page := taskLsPaginate(rows, limit, offset)
	// ★ 三格读数：`count` 由信封框架按本页条数给；`total` / `has_more` 只在这里给。
	inv.metaAddJSON("total", strconv.Itoa(page.Total))
	inv.metaAddJSON("has_more", strconv.FormatBool(page.HasMore))
	if !inv.jsonGiven && (inv.hasFlag("--limit") || inv.hasFlag("--offset")) {
		limitWord := "不限"
		if page.Limit > 0 {
			limitWord = strconv.Itoa(page.Limit)
		}
		fmt.Fprintf(stderr, "%s: 匹配 %d 条 · 本页 %d 条（offset=%d limit=%s）· has_more=%t\n",
			progName, page.Total, len(page.Rows), page.Offset, limitWord, page.HasMore)
	}
	display := []string{"id", "status", "group", "attempt", "issue_status", "artifact_present", "model", "machine", "priority", "created_at", "description", "kind_text"}
	if inv.jsonGiven {
		// 机读面：走**原行**（status 仍是英文原值）—— 中英并列只在人面。
		// ★ `has_acceptance` 走 raw 行 ⇒ 直出**裸布尔** `true`/`false`（✗ 落成字符串 "true" ——
		//   同族 `artifact_present` 的历史形态就是字符串，那一格本刀不动；新列照契约给真布尔）。
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		raw := make([]map[string]string, len(page.Rows))
		for i, r := range page.Rows {
			raw[i] = map[string]string{"has_acceptance": r["has_acceptance"]}
		}
		rc := emitSelected(stdout, stderr, inv, inv.path, inv.fields, page.Rows, raw)
		if rc == exitOK && len(page.Rows) == 0 {
			fmt.Fprintln(stderr, emptyResultNotice(listCond(inv)))
		}
		return rc
	}
	return listCmd(inv, stdout, stderr, display, taskLsDisplayRows(page.Rows))
}

// ══════════════════════════════════════════════════════════════════════════════
// 只读：`task next`（队列「下一件」· 把取件顺序从记忆搬到盘上）
// ══════════════════════════════════════════════════════════════════════════════
//
// 为什么要有它：取件顺序过去只活在使用者/助手的上下文里（「按优先级手写」），
// 跑久了就飘 —— 同一时刻两处各按各的记性领件，谁先谁后没有盘上依据。
// 本命令把这件事变成一次只读查询：状态 = queued，排序与主控
// `TaskQueue.Less`（core/internal/api/master_scheduler.go:207-222）同序：
// 优先级高者先 → 同优先级 created_at 早者先 → 再按 id 定序（保稳定）。
//
// ✗ 不做 `--claim`：`claimed_by` / `claimed_at` / `heartbeat_at`
// 已被调度器占用（派发即写 master_scheduler.go:656-660、终态即清 :1784-1786），
// 再拿它记「人领了这件」会与「主控正在跑这件」串成一套语义 —— 那是另一件事，
// 要另立 picked_by/picked_at 才不会打架。
func cmdTaskNext(inv *invocation, stdout, stderr io.Writer) int {
	if bad := foreignFlag(inv, "--json", "--claim"); bad != "" {
		fmt.Fprintf(stderr, "未知旗标 %q（本命令可用：--json、--claim）⇒ 不执行\n", bad)
		return exitUsage
	}
	// 本命令 arity=none：不收位置参数。显式判一次（✗ 依赖上层派发路径 ——
	// 声成危险档后走的派发链与只读链不同，实测 `task next extra` 曾漏接成 rc=0）。
	if len(inv.args) > 0 {
		fmt.Fprintf(stderr, "%s: `task next` 不收位置参数（多给了 %q）⇒ 不执行\n", progName, inv.args[0])
		return exitUsage
	}
	c := newClient()
	var resp jsonObj
	if rc := fetchInv(inv, c, "/api/tasks", &resp, stderr); rc != exitOK {
		return rc
	}
	type cand struct {
		row map[string]string
		pri int
	}
	cands := make([]cand, 0, 32)
	for _, it := range asList(resp["tasks"]) {
		o := asObj(it)
		if o == nil {
			continue
		}
		row := project(o, taskLsFields)
		row["group"] = taskGroupOf(row["status"], row["attempt"], row["fail_reason"])
		if strings.TrimSpace(row["status"]) != "queued" {
			continue
		}
		taskSubmitterProject(o, row)
		taskKindProject(o, row)
		row["has_acceptance"] = strconv.FormatBool(taskHasAcceptance(o))
		pri := 0
		if v, err := strconv.ParseFloat(strings.TrimSpace(row["priority"]), 64); err == nil {
			pri = int(v)
		}
		cands = append(cands, cand{row: row, pri: pri})
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].pri != cands[j].pri {
			return cands[i].pri > cands[j].pri
		}
		if ci, cj := cands[i].row["created_at"], cands[j].row["created_at"]; ci != cj {
			return ci < cj
		}
		return cands[i].row["id"] < cands[j].row["id"]
	})
	if len(cands) == 0 {
		if inv.jsonGiven {
			if rc := requireFields(inv, stderr); rc != exitOK {
				return rc
			}
			return emitSelected(stdout, stderr, inv, inv.path, inv.fields, nil, nil)
		}
		fmt.Fprintf(stderr, "%s: 队列里没有 queued 任务 ⇒ 无件可领\n", progName)
		return exitOK
	}
	row := cands[0].row
	// ── --claim：把「谁在何时认领了这件」记进任务账（✗ 不改 status）───────────────
	// 口径见 Task.ReservedBy/ReservedAt 的注释：Claimed* 是调度器「派发即写」（正在执行），
	// 本档记的是「人领了但还没开始」—— 两件事，拆两对字段，✗ 混用会让审计读不准。
	if inv.hasFlag("--claim") {
		if !inv.yes {
			fmt.Fprintf(stderr, "%s: `--claim` 会往任务账里记一笔（谁在何时认领了这件）：确认请加 `--yes`（缺 --yes 一律不写 · 退码 2）\n", progName)
			return exitUsage
		}
		c2 := newClient()
		st, body, err := postJSON(c2, "/api/tasks/"+row["id"]+"/claim", `{"by":"cli"}`)
		if err != nil {
			fmt.Fprintf(stderr, "%s: 认领打不到主控：%v ⇒ 账未改\n", progName, err)
			return exitFail
		}
		switch st {
		case http.StatusOK:
			outcome := "reserved"
			var obj map[string]any
			if json.Unmarshal([]byte(body), &obj) == nil {
				if v, ok := obj["outcome"].(string); ok && v != "" {
					outcome = v
				}
			}
			fmt.Fprintf(stdout, "已认领 %s（by=cli，outcome=%s）· status 未改（仍是 queued）\n", row["id"], outcome)
			return exitOK
		case http.StatusNotFound:
			fmt.Fprintf(stderr, "%s: 认领被拒：not_found（任务 %s）\n", progName, row["id"])
			return exitFail
		case http.StatusConflict:
			fmt.Fprintf(stderr, "%s: 认领被拒：该任务当前状态不许认领（原文：%s）\n", progName, strings.TrimSpace(body))
			return exitUsage
		default:
			fmt.Fprintf(stderr, "%s: 认领失败（HTTP %d）：%s\n", progName, st, strings.TrimSpace(body))
			return exitFail
		}
	}
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		return emitSelected(stdout, stderr, inv, inv.path, inv.fields, []map[string]string{row}, nil)
	}
	display := []string{"id", "status", "model", "machine", "priority", "created_at", "slice_id", "description", "kind_text"}
	if d := row["description"]; d != "" {
		row["description"] = truncRunes(d, 40)
	}
	return listCmd(inv, stdout, stderr, display, taskLsDisplayRows([]map[string]string{row}))
}

// ══════════════════════════════════════════════════════════════════════════════
// 写面：`task done`（D3 · 缺口 GAP-20261027-01 · 设计-task-done写入面-20261104）
// ══════════════════════════════════════════════════════════════════════════════
//
// 修前现读（三处**物理缺失** ⇒ 真做完的活只能 `task cancel`）：
//
//	① 状态机没有转移表：`applyStatus` 纯赋值、收任何字符串（master_scheduler.go:1912-1935）；
//	② 命令面 `zerg help task` 13 个动作**无 done**；
//	③ 主控 7 条写路由**无 /done**。
//
//	现病（设计稿 317 行逐字）：cancelled 143 条里 90 条（63%）的 closed_note 写着
//	「已完成·证据见判定表」—— 用「撤下」的理由表达「做完」，这就是病根。
//
// 本命令的四条口径（逐条对设计稿）：
//
//	① 前态白名单 §2.2：queued / paused / waiting_retry → done；running ⇒ `in_flight`；
//	   failed ⇒ `state_failed`（先 retry）；cancelled ⇒ `state_cancelled`；
//	   （2026-11-26 摘除自动复查：`reviewing`/`awaiting_review` 两条分支已随功能删除）
//	   已是 done ⇒ 幂等（**同指纹 0 变** · 异指纹 2 = `evidence_conflict`）。
//	② 三格证据 §2.4：cmd / rc / reading 逐格必填（**复用缺口销案那套** `gapTwoStateParse`，
//	   不另造第二套解析）；rc 必须 = `--expect`（默认 0）⇒ 不符 `evidence_rc_mismatch`，**一字节不落账**。
//	③ 锚定 §2.4（本刀加强 · 缺口 GAP-20261105-07）：**真跑** `cmd` 那一格，rc 与 reading
//	   逐字比对 ⇒ 才算 `anchor=strong`；跑不了的那一档**明说「未强校验」**且锚封顶
//	   `anchor=weak`（含 slice_id 或任务 id）；两者都不沾 ⇒ `evidence_not_anchored`。
//	   ★ 明确不收：`gap show` 读的缺口账自身状态、`--help` 的旗标存在性（退 2 ·
//	   `evidence_weak_source`）—— 它们是自述，不是「跑过」。
//	④ 落账 §2.5：**只新增** `done_evidence{kind,at,machine,expected_rc,anchor,before,after}`，
//	   **绝不写 closed_***：`closed_reason` 的闭集（superseded/obsolete/duplicate/abandoned/other）
//	   全是「撤下」的理由 —— 拿它表达「做完」正是病根；status 走 `done` 而非 `cancelled`。
//
// 写者边界（§2.6「唯一写者」）：账 `<状态目录>/zerg-tasks.json` 的唯一写者是主控。
// 本刀禁动 `zerg-core/main.go`（`POST /api/tasks/{id}/done` 那一行路由不在本单）⇒ 主控在跑时
// **拒执**（退 8 · `core_running`），绝不写主控看不见的第二份真相；主控停着时按同一份 schema
// 原子落账 + 读回（T-02：queue 位次与 history 同一次落盘）。
//
// ★ 旗标（照实）：设计稿的 `--expect-rc` / `--before-read` 要在 main.go 的 `valueFlagName`
//   名字表里登记（本单禁动 main.go）⇒ 本刀用**已登记**的 `--expect` 承载期望退码（语义逐字相同），
//   `before` 本版恒为 `null`（设计 §2.4 允许 before 为空）。

const (
	taskDoneLedgerName   = "zerg-tasks.json" // 与 api.tasksStateFileName 逐字相同（同一份账，不是第二份）
	taskDoneKindManual   = "manual"          // §2.3：手报件 —— **不进**自动化完成率的分母
	taskDoneAnchorStrong = "strong"
	taskDoneAnchorWeak   = "weak"
)

// taskDoneReading —— 一格读数（cmd/rc/reading），与缺口销案同一套三格。
type taskDoneReading struct {
	Cmd     string `json:"cmd"`
	RC      int    `json:"rc"`
	Reading string `json:"reading"`
}

// taskDoneEvidence —— `done_evidence` 的七格（§2.5 逐字；**不多一格、不少一格**）。
type taskDoneEvidence struct {
	Kind       string           `json:"kind"`
	At         string           `json:"at"`
	Machine    string           `json:"machine"`
	ExpectedRC int              `json:"expected_rc"`
	Anchor     string           `json:"anchor"`
	Before     *taskDoneReading `json:"before"`
	After      taskDoneReading  `json:"after"`
	// ★ GAP-20261209-11：`--steps-covered` 的申报值（空 = 走的常规步闸 ⇒ 不下发这一格）。
	StepsCovered string `json:"steps_covered,omitempty"`
}

// fingerprint —— 证据指纹（§2.5「cmd+rc+reading 的 sha256」）。
//
// ★ **不含 at**：同一个人把同一件事重跑一次，证据没变就是同一件事；at 只记「哪一次」，不参与判同
// —— 否则第二次 done 会因为时间不同被判成新证据（幂等就永远不成立）。
func (e taskDoneEvidence) fingerprint() string {
	h := sha256.New()
	for _, s := range []string{
		e.Kind, e.Machine, strconv.Itoa(e.ExpectedRC), e.Anchor,
		e.After.Cmd, strconv.Itoa(e.After.RC), e.After.Reading,
	} {
		_, _ = h.Write([]byte(s))
		_, _ = h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// taskDoneLedgerPath —— 统一状态目录下的任务账（与主控同一路径口径）。
func taskDoneLedgerPath() string { return statepath.File(taskDoneLedgerName) }

// taskDoneReadLedger —— 把账读成「无类型 JSON 树」。
//
// ★ UseNumber：整数按字面量留着 —— 走 float64 会把大整数写成 1.234e+18（账不是我们的私有格式）。
// ★ 未识别键原样留着：账里还有 schema / saved_at 这类键，写回时一个都不许丢。
func taskDoneReadLedger() (map[string]any, []byte, error) {
	p := taskDoneLedgerPath()
	raw, err := os.ReadFile(p)
	if err != nil {
		return nil, nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		return nil, raw, fmt.Errorf("%s 不是合法 JSON：%w", p, err)
	}
	return doc, raw, nil
}

// taskDoneStr —— 从无类型 JSON 树里取一格字符串（数字按字面量取回，布尔转 true/false）。
func taskDoneStr(m map[string]any, k string) string {
	if m == nil {
		return ""
	}
	switch v := m[k].(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	}
	return ""
}

// taskDoneFind —— 分区互斥（设计 I3）下定位一件任务：queue → waiting → running → history，
// 只认第一处（同一 id 出现在两处本身就是账坏了，第一处优先、不猜）。
func taskDoneFind(doc map[string]any, id string) (map[string]any, string, int) {
	if q, ok := doc["queue"].([]any); ok {
		for i, v := range q {
			if m, ok := v.(map[string]any); ok && taskDoneStr(m, "id") == id {
				return m, "queue", i
			}
		}
	}
	for _, part := range []string{"waiting", "running", "history"} {
		m, ok := doc[part].(map[string]any)
		if !ok {
			continue
		}
		if t, ok := m[id].(map[string]any); ok {
			return t, part, -1
		}
	}
	return nil, "", -1
}

// taskDoneEvidenceFromMap —— 读回已落账的证据（账里的 `done_evidence` 是无类型树）。
func taskDoneEvidenceFromMap(v any) *taskDoneEvidence {
	if v == nil {
		return nil
	}
	bs, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var ev taskDoneEvidence
	if json.Unmarshal(bs, &ev) != nil {
		return nil
	}
	return &ev
}

// taskDoneCmdFormFragment —— 从一条判据里抠「命令形片段」（§2.4 强锚的原料）。
//
//	① 判据里用反引号包起来的命令（本仓判据的既有写法：`` `zerg gap show GAP-x` ``）⇒ 取第一段；
//	② 裸命令形：首个词是下列命令之一 ⇒ 整段（去掉句末标点）。
//
// ★ 抠不出命令形（纯中文散文判据）⇒ 返回空串，退到弱锚（含 id / slice_id）。
func taskDoneCmdFormFragment(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, "`"); i >= 0 {
		if j := strings.Index(s[i+1:], "`"); j >= 0 {
			if f := strings.TrimSpace(s[i+1 : i+1+j]); f != "" {
				return f
			}
		}
	}
	if f := strings.Fields(s); len(f) > 0 {
		switch f[0] {
		case "zerg", "go", "python3", "python", "bash", "sh", "make", "git", "curl":
			return strings.TrimRight(s, "。；;，, ")
		}
	}
	return ""
}

// taskDoneAnchorOf —— 定弱锚（§2.4 的老口径）：reading 逐字含判据里的命令形片段 / 任务 id / slice_id。
//
// ★ 强锚**不再由这里定**（GAP-20261105-07）：字符串里出现命令形 ≠ 跑过 —— 强锚只由
//
//	`taskDoneRunCheck` 真跑相符给出；本函数给出的 strong 在调用方会被封顶成 weak。
//
// 返回 (anchor, 说明)；anchor 为空 ⇒ 不许落账（`evidence_not_anchored`）。
func taskDoneAnchorOf(task map[string]any, id, reading string) (string, string) {
	var acc []string
	switch v := task["acceptance"].(type) {
	case []any:
		for _, x := range v {
			acc = append(acc, fmt.Sprint(x))
		}
	case string:
		if strings.TrimSpace(v) != "" {
			acc = append(acc, v)
		}
	}
	for _, a := range acc {
		if f := taskDoneCmdFormFragment(a); f != "" && strings.Contains(reading, f) {
			return taskDoneAnchorStrong, "reading 含判据里的命令形片段 `" + f + "`"
		}
	}
	if id != "" && strings.Contains(reading, id) {
		return taskDoneAnchorWeak, "reading 含任务 id"
	}
	if sid := taskDoneStr(task, "slice_id"); sid != "" && strings.Contains(reading, sid) {
		return taskDoneAnchorWeak, "reading 含 slice_id"
	}
	return "", "reading 既不含判据里的命令形片段、也不含任务 id / slice_id（自由心证不收）"
}

// ---- 强锚真校验（缺口 GAP-20261105-07）----
//
// 病根：此前「强锚」只是**字符串**比对 —— reading 里出现判据里的命令形片段就算强。
// 于是 `zerg gap show GAP-x` 打出来自己那一行、`zerg task done --help` 打出一段用法，
// 都能冒充「跑过了」。现在：**真跑** cmd 那一格（用本族既有 runner `gateFourStatesRun`：
// 切词 · 无 shell · 60s 上限 · 收 stdout+stderr），rc 与 reading 逐字比对；
// 跑不了的（命令不存在 / 要外网 / 超时）⇒ **明说「未强校验」**、锚封顶 weak
// —— `--expect` 与 reading 都是申报，申报不是强证据。

// taskDoneRun —— 一次真跑的结果（Verdict 为空串 = 相符）。
type taskDoneRun struct {
	Ran     bool // 真起过进程并拿到退码
	RC      int
	Out     string
	Verdict string // "" / rc_mismatch / reading_mismatch / not_runnable
	Why     string
}

// taskDoneForbiddenSource —— 明确**不收**的弱证据源（缺口 ④ 逐条）。
//
//   - `--help` / `-h` / `help`：只证明旗标存在，不证明跑过；
//   - `zerg gap show …`：读的是缺口账自身状态（自述），不是判据真跑；
//   - `zerg task done …`：自我递归。
func taskDoneForbiddenSource(cmd string) (bool, string) {
	f := strings.Fields(cmd)
	if len(f) == 0 {
		return false, ""
	}
	for _, a := range f[1:] {
		if a == "--help" || a == "-h" || a == "help" {
			return true, "`--help` 只证明旗标存在，不证明跑过（弱证据不收）"
		}
	}
	if len(f) >= 3 && filepath.Base(f[0]) == "zerg" {
		if f[1] == "gap" && f[2] == "show" {
			return true, "`gap show` 读的是缺口账自身状态，不是判据真跑（弱证据不收）"
		}
		if f[1] == "task" && f[2] == "done" {
			return true, "`task done` 会自我递归（不收）"
		}
	}
	return false, ""
}

// taskDoneClip —— 把一次输出压成一行（判词里带一小段就够，别把整屏塞进账/终端）。
func taskDoneClip(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) > 160 {
		return string([]rune(s)[:160]) + "…"
	}
	if s == "" {
		return "（空输出）"
	}
	return s
}

// taskDoneRunCheck —— 真跑 cmd，比对 rc 与 reading 子串。
//
// ★ 复用 `gateFourStatesRun`（本族唯一执行面）：不另造第二套 runner，口径不二分
//
//	—— 切词直跑、无 shell 展开、60s 上限、收 stdout+stderr。
//
// ★ 跑不起来（`Empty` / rc∈{126,127}）⇒ `not_runnable` —— **不许**把它当 0 算过。
func taskDoneRunCheck(cmdStr string, wantRC int, reading string) taskDoneRun {
	if strings.TrimSpace(cmdStr) == "" {
		return taskDoneRun{Verdict: "not_runnable", Why: "cmd 那格是空的"}
	}
	cell := gateFourStatesRun(cmdStr, nil)
	if cell.Empty || cell.RC == 126 || cell.RC == 127 {
		why := "命令跑不起来（不存在 / 不可执行）"
		if cell.Err != "" {
			why += "：" + cell.Err
		}
		return taskDoneRun{Verdict: "not_runnable", Why: why}
	}
	r := taskDoneRun{Ran: true, RC: cell.RC, Out: string(cell.Out)}
	if r.RC != wantRC {
		r.Verdict = "rc_mismatch"
		r.Why = fmt.Sprintf("真跑 rc=%d ≠ 证据里申报的 rc=%d（真跑输出：%s）", r.RC, wantRC, taskDoneClip(r.Out))
		return r
	}
	if !strings.Contains(r.Out, reading) {
		r.Verdict = "reading_mismatch"
		r.Why = "reading 不在真跑输出里（真跑输出：" + taskDoneClip(r.Out) + "）"
		return r
	}
	return r
}

// taskDoneRunNote —— 「校验档」一格人话（干跑计划件与真跑判词共用，口径不二分）。
func taskDoneRunNote(cmd string, r taskDoneRun) string {
	if r.Verdict == "" && r.Ran {
		return fmt.Sprintf("真跑 `%s` rc=%d · reading 逐字含于真跑输出 ⇒ 强证据", cmd, r.RC)
	}
	return "**未强校验**（" + r.Why + "）· 只有 `--expect` 与 reading 自述 ⇒ 锚封顶 weak"
}

// taskDoneHost —— 本机短主机名（`--confirm` 的比对基准）。
func taskDoneHost() string {
	h := strings.TrimSpace(os.Getenv("ZERG_HOST"))
	if h == "" {
		h, _ = os.Hostname()
	}
	h = strings.TrimSpace(h)
	if i := strings.Index(h, "."); i > 0 {
		h = h[:i]
	}
	if h == "" {
		return "unknown"
	}
	return h
}

// taskDoneCoreLive —— 主控在不在（GET /api/health，400ms）。
//
// ★ 任何 HTTP 状态码都算「在」：401/403 也说明**有进程在听这个端口** —— 那就有内存里的账。
func taskDoneCoreLive() bool {
	hc := &http.Client{Timeout: 400 * time.Millisecond}
	resp, err := hc.Get(strings.TrimRight(statepath.CoreBaseURL(), "/") + "/api/health")
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return true
}

// taskDoneWriteAtomic —— 同目录临时件 + fsync + rename（与主控的落盘同一个纪律）。
func taskDoneWriteAtomic(p string, raw []byte) error {
	dir := filepath.Dir(p)
	tmp, err := os.CreateTemp(dir, ".zerg-tasks-done-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if st, err := os.Stat(p); err == nil {
		_ = os.Chmod(name, st.Mode().Perm())
	}
	if err := os.Rename(name, p); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

// taskDonePreState —— 前态白名单（§2.2 逐条）。
// outcome = done（可写）/ already_done（幂等 · 0 变）；outcome 为空 ⇒ detail 是拒绝码。
func taskDonePreState(task map[string]any, ev taskDoneEvidence) (string, string) {
	status := taskDoneStr(task, "status")
	switch status {
	case "queued", "paused", "waiting_retry":
		return "done", ""
	case "running":
		return "", "in_flight"
	case "failed":
		return "", "state_failed"
	case "cancelled":
		return "", "state_cancelled"
	case "done":
		old := taskDoneEvidenceFromMap(task["done_evidence"])
		if old != nil && old.fingerprint() == ev.fingerprint() {
			return "already_done", ""
		}
		return "", "evidence_conflict" // 同 id 不同证据 ⇒ 不许覆盖（换证据要另立账）
	case "":
		return "", "not_found"
	}
	return "", "state_unknown"
}

// taskDoneRejectText —— 拒绝码 → 一句人话（判词要能直接贴进工单）。
func taskDoneRejectText(detail, id, status string) string {
	switch detail {
	case "not_found":
		return fmt.Sprintf("账里没有任务 %q（`zerg task ls` 看现存 id）", id)
	case "in_flight":
		return "任务**在飞**（status=running）—— 本版不给 done：等它自己跑完落 done；要中止走 `zerg task terminate`（另立账）"
	case "state_failed":
		return "任务已是 failed —— 先 `zerg task retry` 重跑；真做完了再 done（不许把 failed 直接涂成 done）"
	case "state_cancelled":
		return "任务已 cancelled —— 撤下是**另一条**语义（closed_reason 闭集），不许拿 done 洗白"
	case "evidence_conflict":
		return "任务已是 done，但这次的证据指纹与已落账的**不同** ⇒ 不给结论（换证据要另立账，不许覆盖）"
	}
	return fmt.Sprintf("任务现态 %q 不在前态白名单（queued / paused / waiting_retry）⇒ 不给结论", status)
}

// cmdTaskDone —— `zerg task done <id> --evidence … --confirm=<短主机名> --yes`。
func cmdTaskDone(inv *invocation, stdout, stderr io.Writer) int {
	// ① 干跑与执行自相矛盾 ⇒ 用法错 2（本命令唯一的互斥真判 · 同 `task cancel`）。
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	// ② 目标：位置参数一个任务 id。
	if len(inv.args) == 0 {
		inv.setErr("usage", "missing_target", "缺任务 id")
		fmt.Fprintf(stderr, "%s: `task done` 要一个任务 id（先 `zerg task ls`）\n", progName)
		return exitUsage
	}
	if len(inv.args) > 1 {
		inv.setErr("usage", "too_many_targets", "只收一个任务 id")
		fmt.Fprintf(stderr, "%s: 只收一个任务 id，收到 %d 个\n", progName, len(inv.args))
		return exitUsage
	}
	id := strings.TrimSpace(inv.args[0])

	// ③ 三格证据：必填 · 复用缺口销案那套解析（不另造第二套）。
	evRaw := inv.flagVal("--evidence")
	if strings.TrimSpace(evRaw) == "" {
		inv.setErr("usage", "missing_evidence", "缺 --evidence（三格证据必填）")
		fmt.Fprintf(stderr, "%s: `task done` 缺 `--evidence` —— 不写「我跑过了」，要**三格证据**（§2.4 · 退 2 · missing_evidence）\n", progName)
		fmt.Fprintf(stderr, "三格（逐字）: cmd=<命令> %s rc=<退码> %s reading=<一行读数>\n", gapTwoStateSep, gapTwoStateSep)
		return exitUsage
	}
	cmd, rcStr, reading, why, ok := gapTwoStateParse(evRaw)
	if !ok {
		inv.setErr("usage", "bad_evidence", why)
		fmt.Fprintf(stderr, "%s: `--evidence` 读不出来（退 2 · bad_evidence）：%s\n", progName, why)
		fmt.Fprintf(stderr, "三格（逐字）: cmd=<命令> %s rc=<退码> %s reading=<一行读数>\n", gapTwoStateSep, gapTwoStateSep)
		return exitUsage
	}
	gotRC, err := strconv.Atoi(strings.TrimSpace(rcStr))
	if err != nil {
		inv.setErr("usage", "bad_evidence", "rc 那一格不是整数")
		fmt.Fprintf(stderr, "%s: `--evidence` 的 rc=%q 不是整数 ⇒ 不算证据\n", progName, rcStr)
		return exitUsage
	}

	// ④ 期望退码：rc 必须逐字等于它（防「拿 1 当 0 报绿」· §2.3 防刷绿 E1）。
	//   ★ 这一格是**申报**（人给的人信），不是强证据 —— 强证据只来自下一条真跑。
	expect := 0
	if s := strings.TrimSpace(inv.flagVal("--expect")); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil {
			inv.setErr("usage", "bad_expect_rc", "--expect 不是整数")
			fmt.Fprintf(stderr, "%s: `--expect` 的值 %q 不是整数（要一个退码 · 默认 0）\n", progName, s)
			return exitUsage
		}
		expect = n
	}

	// ④′ 强锚真校验（GAP-20261105-07）：**先判证据配不配当强证据**，再碰账。
	//   ① 弱证据源（`gap show` 自身状态 / `--help` 存在性）⇒ 直接拒，不进真跑；
	//   ② `rc` 那一格先与期望退码对齐（最便宜的一条，先判）；
	//   ③ 其余：真跑 cmd，rc 与 reading 逐字比对；跑不了才退到申报档并明说「未强校验」。
	if bad, why := taskDoneForbiddenSource(cmd); bad {
		inv.setErr("usage", "evidence_weak_source", why)
		fmt.Fprintf(stderr, "%s: 拒收这条证据（退 2 · evidence_weak_source）—— %s\n", progName, why)
		fmt.Fprintf(stderr, "  要的是「判据**真跑**的 rc + 读数」，不是缺口账自述、也不是旗标存在性（一字节未落账）\n")
		printNomination(stderr,
			"把 cmd 换成**判据本体**（真跑读数会变的那条，如 `zerg gap ls --state 仍缺`）",
			"要说明旗标存在，用 `<命令> --json <字段>` 的真值，✗ 用 `--help` 的存在性",
			evidenceShapeNomination,
		)
		return exitUsage
	}
	if gotRC != expect {
		inv.setErr("usage", "evidence_rc_mismatch", "证据里的 rc 与期望退码不一致")
		fmt.Fprintf(stderr, "%s: 证据里的 rc=%d ≠ 期望退码 %d ⇒ 这条证据**不算数**（退 2 · evidence_rc_mismatch · 一字节未落账）\n", progName, gotRC, expect)
		printNomination(stderr,
			fmt.Sprintf("把证据里的 rc 改成**真跑退码** %d（先自己跑一遍那条命令）", gotRC),
			"换成一条真能回 0 的判据命令（如 `zerg gap ls --state 仍缺`）",
			evidenceShapeNomination,
		)
		return exitUsage
	}
	var run taskDoneRun
	if inv.dryRun {
		run = taskDoneRun{Verdict: "not_runnable", Why: "干跑不真跑 cmd（真跑会执行它）"}
	} else {
		run = taskDoneRunCheck(cmd, gotRC, reading)
	}
	switch run.Verdict {
	case "", "not_runnable":
	case "rc_mismatch":
		inv.setErr("usage", "evidence_run_rc_mismatch", run.Why)
		fmt.Fprintf(stderr, "%s: 真跑与证据不符（退 2 · evidence_run_rc_mismatch）—— %s\n", progName, run.Why)
		fmt.Fprintf(stderr, "（盘上账一字节未改）\n")
		printNomination(stderr,
			"先自己跑一遍 `cmd=` 里那条命令，把**真实退码**填进证据",
			"命令里别带管道（`|` 会被拆开，`-c` 之类成了主命令的未知旗标）",
			"要么换成一条本来就回 0 的判据命令",
		)
		return exitUsage
	case "reading_mismatch":
		inv.setErr("usage", "evidence_run_reading_mismatch", run.Why)
		fmt.Fprintf(stderr, "%s: 真跑与证据不符（退 2 · evidence_run_reading_mismatch）—— %s\n", progName, run.Why)
		fmt.Fprintf(stderr, "（盘上账一字节未改）\n")
		printNomination(stderr,
			"把 reading 改成**真跑输出的逐字子串**（从输出里整段复制，别改写、别解释）",
			"若要锚任务，就让 reading 里含任务 id 或 cmd 的命令片段",
			"先干跑看闸怎么说：同一条命令加 `--dry-run`（零副作用）",
		)
		return exitUsage
	}

	host := taskDoneHost()
	ledger := taskDoneLedgerPath()

	// ★ 确认档先于「碰账」：缺 --confirm / 缺 --yes 一律在**读账之前**判完
	// （§4.1 K14 四件套：用法错要在碰目标之前判 —— 账也是目标）。干跑不走这一闸。
	if !inv.dryRun {
		// ⑤ 确认档（D3 · 先于碰账）：`--confirm=<短主机名>` 必带，且逐字等于本机短主机名（fail-closed）。
		if !inv.confirmGiven || inv.confirm != host {
			msg := fmt.Sprintf("确认值不匹配本机（--confirm 给的是 %q，本机短主机名是 %q）⇒ 不执行", inv.confirm, host)
			if !inv.confirmGiven {
				msg = fmt.Sprintf("`task done` 是 D3 档 —— **缺 --confirm=%s ⇒ 不执行**", host)
			}
			inv.setErr("usage", "confirm_mismatch", msg)
			fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
			fmt.Fprintf(stderr, "`--confirm` 的值必须与本机短主机名**逐字相同**（%s）—— 给错值一律拒绝，不许「当没给」\n", host)
			return exitUsage
		}
		// ⑥ `--yes`（fail-closed：缺就拒）。
		if !inv.yes {
			inv.setErr("usage", "yes_required", "D3 档缺 --yes ⇒ 不执行")
			fmt.Fprintf(stderr, "%s: `task done` 是 D3 档 —— **缺 --yes ⇒ 不执行**（§九 M3 C2 fail-closed）\n", progName)
			fmt.Fprintf(stderr, "先看计划件：%s task done %s --evidence '<三格>' --confirm=%s --dry-run\n", progName, id, host)
			return exitUsage
		}
	}

	// ⑦ 读账（只读）· 定位 · 前态白名单 —— 干跑与真跑共用同一条判据（干跑不许另判一套）。
	doc, _, err := taskDoneReadLedger()
	if err != nil {
		inv.setErr("blocked", "ledger_unreadable", err.Error())
		fmt.Fprintf(stderr, "%s: 读不到任务账 %s：%v\n", progName, ledger, err)
		fmt.Fprintf(stderr, "（只认统一状态目录的账：ZERG_STATE_DIR → ~/.zerg/state/zerg-tasks.json）\n")
		return exitBlocked
	}
	stepsCovered := ""
	task, where, idx := taskDoneFind(doc, id)
	// ★ 全步 done 才许 task done（§17.2 第三片）：读任务件后、写证据前拒未完成的步
	//
	// ★ GAP-20261209-11（2026-12-09）：**对话路完成**的活没有步账 —— 它的步从没被调度器跑过，
	//   永远到不了 done，于是「真做完了」也只能降级 cancel，队列里留一坨假欠账。
	//   口子：`--steps-covered <all|n,m,...>` 显式申报「哪些步已由人/对话路覆盖」，
	//   申报值必须**覆盖全部未 done 步**（少报一个照样拒），并在 done 证据里留痕。
	if task != nil {
		if raw, mErr := json.Marshal(task); mErr == nil {
			if sd, pErr := taskStepsParse(raw); pErr == nil {
				if dgErr := taskStepsDoneGate(sd); dgErr != nil {
					covered := strings.TrimSpace(inv.flagVal("--steps-covered"))
					if covered == "" {
						inv.setErr("usage", "steps_not_all_done", dgErr.Error())
						fmt.Fprintf(stderr, "%s: %s（盘上账一字节未改）\n", progName, dgErr)
						fmt.Fprintf(stderr, "  若这些步是**对话路**做完的（从未被调度器跑过）⇒ 显式申报：`--steps-covered all`（或 `--steps-covered 1,2,3`）\n")
						return exitUsage
					}
					missing, cErr := stepsUncoveredBy(sd, covered)
					if cErr != nil {
						inv.setErr("usage", "bad_steps_covered", cErr.Error())
						fmt.Fprintf(stderr, "%s: `--steps-covered` 读不出来：%v\n", progName, cErr)
						return exitUsage
					}
					if len(missing) > 0 {
						inv.setErr("usage", "steps_not_all_done", "申报未覆盖全部未 done 步")
						fmt.Fprintf(stderr, "%s: `--steps-covered=%s` 没覆盖第 %v 步（少报一步也拒 · 盘上账一字节未改）\n", progName, covered, missing)
						return exitUsage
					}
					// 显式申报成立：不再拒，但必须让人看见「这是申报、不是调度器跑出来的」
					fmt.Fprintf(stderr, "🟡 %s: 步闸按 `--steps-covered=%s` 免除 —— 这些步由对话路完成，非调度器执行（已记入 done 证据）\n", progName, covered)
					stepsCovered = covered
				}
			}
		}
	}
	status := taskDoneStr(task, "status")
	ev := taskDoneEvidence{
		Kind:         taskDoneKindManual,
		At:           time.Now().UTC().Format(time.RFC3339),
		Machine:      host,
		ExpectedRC:   expect,
		Before:       nil, // 本版不接 --before-read（名字表在 main.go · 本单禁动）⇒ 恒 null（§2.4 允许）
		After:        taskDoneReading{Cmd: cmd, RC: gotRC, Reading: reading},
		StepsCovered: stepsCovered,
	}
	var anchor, anchorWhy string
	if task != nil {
		anchor, anchorWhy = taskDoneAnchorOf(task, id, reading)
	}
	// 真跑相符 ⇒ strong（真跑是强证据的**唯一**来路）；跑不了 ⇒ 锚封顶 weak（申报不是强证据）。
	switch {
	case run.Verdict == "" && run.Ran:
		anchor = taskDoneAnchorStrong
		anchorWhy = fmt.Sprintf("真跑 `%s` rc=%d 且 reading 逐字含于真跑输出", cmd, run.RC)
	case inv.dryRun:
		// 干跑不真跑 ⇒ 只给**预判**：cmd 过得了真跑那一关才会是 strong（别把计划写成判决）。
		anchor = taskDoneAnchorStrong
		anchorWhy = "干跑预判：`" + cmd + "` 可真跑，真跑相符才定强锚（本次未执行）"
	case anchor == taskDoneAnchorStrong:
		anchor = taskDoneAnchorWeak
		anchorWhy += "（**未强校验**：cmd 未真跑 —— " + run.Why + "）"
	}
	ev.Anchor = anchor // ★ 指纹含 anchor ⇒ 必须在判前态**之前**定锚，否则同一份证据永远判不成「同指纹」
	outcome, reject := "", ""
	if task != nil {
		outcome, reject = taskDonePreState(task, ev)
	} else {
		reject = "not_found"
	}

	// ⑧ 干跑：只出计划件 · 零副作用 · rc=0（干跑**不过** ⑤⑥ 两道确认闸 —— 只读账、不写账）。
	if inv.dryRun {
		fmt.Fprintln(stdout, "计划件（--dry-run · 零副作用 —— 未执行、未改任何状态）")
		fmt.Fprintf(stdout, "  动作     : %s task done\n", progName)
		fmt.Fprintf(stdout, "  危险档   : %s（不可逆 · 要 --confirm=<短主机名> 与 --yes）\n", dangerD3)
		fmt.Fprintf(stdout, "  目标     : %s\n", id)
		fmt.Fprintf(stdout, "  账文件   : %s\n", ledger)
		fmt.Fprintf(stdout, "  本机     : %s（`--confirm` 必须逐字等于它）\n", host)
		if task == nil {
			fmt.Fprintf(stdout, "  前态     : （账里没有这件 ⇒ 真跑退 2 · not_found）\n")
		} else {
			fmt.Fprintf(stdout, "  前态     : %s（分区 %s）%s\n", status, where, taskDonePreStateNote(outcome, reject))
		}
		fmt.Fprintf(stdout, "  证据     : cmd=%s %s rc=%d %s reading=%s\n", cmd, gapTwoStateSep, gotRC, gapTwoStateSep, reading)
		fmt.Fprintf(stdout, "  期望退码 : %d\n", expect)
		fmt.Fprintf(stdout, "  强校验   : 干跑未执行（真跑相符 ⇒ 强证据；跑不了 ⇒ 未强校验 · 锚封顶 weak）\n")
		if anchor != "" {
			fmt.Fprintf(stdout, "  锚定     : %s（%s）\n", anchor, anchorWhy)
		} else if task != nil {
			fmt.Fprintf(stdout, "  锚定     : 不成立（%s）⇒ 真跑退 2 · evidence_not_anchored\n", anchorWhy)
		}
		fmt.Fprintf(stdout, "  落账     : done_evidence{kind=%s,at,machine=%s,expected_rc=%d,anchor,before=null,after{cmd,rc,reading}}（**不写 closed_***）\n", taskDoneKindManual, host, expect)
		fmt.Fprintf(stdout, "  它会动   : 把该任务从 %s 摘出 → status=done → 落 history（不可逆面：队列位次；在飞的件给 in_flight）\n", where)
		fmt.Fprintf(stdout, "  结局字段 : done / already_done（同指纹 0 变 · 异指纹 2 · 走 stdout 不走退码 · T-14）\n")
		fmt.Fprintf(stdout, "  来源     : 设计-task-done写入面-20261104 §2.2–§2.8 · 缺口 GAP-20261027-01\n")
		fmt.Fprintln(stderr, "（--dry-run：只出计划件 · 零副作用 —— 未执行、未改任何状态）")
		return exitOK
	}

	// ⑨ 前态白名单 / 锚定：拒绝路径一律**先拒后写**（不会先写一半再退）。
	if reject != "" {
		inv.setErr("usage", reject, taskDoneRejectText(reject, id, status))
		fmt.Fprintf(stderr, "%s: 拒绝 `task done %s`（退 2 · %s）—— %s\n", progName, id, reject, taskDoneRejectText(reject, id, status))
		fmt.Fprintf(stderr, "（盘上账一字节未改）\n")
		return exitUsage
	}
	if anchor == "" {
		inv.setErr("usage", "evidence_not_anchored", anchorWhy)
		fmt.Fprintf(stderr, "%s: 证据**定不住锚**（退 2 · evidence_not_anchored）—— %s\n", progName, anchorWhy)
		fmt.Fprintf(stderr, "（盘上账一字节未改）\n")
		return exitUsage
	}
	if outcome == "already_done" {
		// ⑩ 幂等：同指纹 ⇒ 0 变、rc=0、结局走 stdout 字段（T-14）。
		changed := false
		inv.changed = &changed
		old := taskDoneEvidenceFromMap(task["done_evidence"])
		row := map[string]string{
			"id": id, "outcome": "already_done",
			"done": "false", "already_done": "true",
			"anchor": old.Anchor, "status": "done",
		}
		return listCmd(inv, stdout, stderr, []string{"id", "outcome", "done", "already_done", "anchor", "status"}, []map[string]string{row})
	}

	// ⑪ 唯一写者闸：主控在跑 ⇒ 拒执…
	if taskDoneCoreLive() {
		evLine := fmt.Sprintf("cmd=%s · rc=%d · reading=%s", ev.After.Cmd, ev.After.RC, ev.After.Reading)
		// ★ 弱锚结账新路：--expect≠0 时请求 weak（三格齐全、rc 合法即可放行），否则按现行判据。
		// ★ 主控侧最高只能给 weak 锚（它无从真跑客户端递来的 cmd）⇒ 一律请求 weak：
		//   三格与 rc 仍由主控校验；reading 含任务号时主控自己也算出 weak，行为不变。
		anchorReq := "weak"
		if ok, code, resp, err := settleTaskDoneViaCore(id, evLine, anchorReq); ok {
			fmt.Fprintf(stdout, "%s: 已由主控结算 ← POST /api/tasks/%s/done\n%s\n", progName, id, strings.TrimSpace(resp))
			return exitOK
		} else {
			inv.setErr("blocked", "core_running", fmt.Sprintf("主控在跑且 HTTP 结算失败（http=%d err=%v）：账的唯一写者是主控", code, err))
			fmt.Fprintf(stderr, "%s: 主控在跑（%s 可连）⇒ **盘上一字节未改**（退 8 · core_running）\n", progName, statepath.CoreBaseURL())
			fmt.Fprintf(stderr, "  HTTP 读数：code=%d err=%v resp=%s\n", code, err, strings.TrimSpace(resp))
			return exitBlocked
		}
	}

	// ⑫ 落账：改态 + 迁移 + **只加** done_evidence（不碰 closed_*）+ 一次整体落盘。
	task["status"] = "done"
	task["completed_at"] = ev.At
	delete(task, "waiting_since")
	task["done_evidence"] = ev
	switch where {
	case "queue":
		if q, ok := doc["queue"].([]any); ok && idx >= 0 && idx < len(q) {
			doc["queue"] = append(q[:idx], q[idx+1:]...)
		}
	case "waiting":
		if m, ok := doc["waiting"].(map[string]any); ok {
			delete(m, id)
		}
	case "running":
		if m, ok := doc["running"].(map[string]any); ok {
			delete(m, id)
		}
	}
	hist, _ := doc["history"].(map[string]any)
	if hist == nil {
		hist = map[string]any{}
		doc["history"] = hist
	}
	hist[id] = task
	out, err := json.Marshal(doc)
	if err != nil {
		inv.setErr("upstream_error", "encode_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 账序列化失败（未写盘）：%v\n", progName, err)
		return exitFail
	}
	if err := taskDoneWriteAtomic(ledger, out); err != nil {
		inv.setErr("upstream_error", "write_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 落账失败（未改内存、盘上仍是旧账）：%v\n", progName, err)
		return exitFail
	}

	// ⑬ 读回确认（§2.5）：status=done 且 after.reading 逐字在盘上 —— 写成功但读不回 ⇒ 不给结论。
	doc2, _, rerr := taskDoneReadLedger()
	if rerr != nil {
		inv.setErr("upstream_error", "readback_failed", rerr.Error())
		fmt.Fprintf(stderr, "%s: 写后读回失败 ⇒ 不给结论：%v\n", progName, rerr)
		return exitFail
	}
	t2, _, _ := taskDoneFind(doc2, id)
	ev2 := taskDoneEvidenceFromMap(t2["done_evidence"])
	if taskDoneStr(t2, "status") != "done" || ev2 == nil || ev2.After.Reading != reading {
		inv.setErr("upstream_error", "readback_mismatch", "写后读回与本次证据不一致")
		fmt.Fprintf(stderr, "%s: 写后读回与本次证据不一致 ⇒ 不给结论（盘上现状：status=%q）\n", progName, taskDoneStr(t2, "status"))
		return exitFail
	}

	// ⑭ 成功：结局走 stdout 字段（T-14）。
	fmt.Fprintf(stderr, "（校验档：%s）\n", taskDoneRunNote(cmd, run))
	changed := true
	inv.changed = &changed
	row := map[string]string{
		"id": id, "outcome": "done",
		"done": "true", "already_done": "false",
		"anchor": ev2.Anchor, "status": "done",
	}
	return listCmd(inv, stdout, stderr, []string{"id", "outcome", "done", "already_done", "anchor", "status"}, []map[string]string{row})
}

// taskDonePreStateNote —— 干跑里那一格前态的人话注脚（不参与判据，只帮人读计划件）。
func taskDonePreStateNote(outcome, reject string) string {
	if reject != "" {
		return "⇒ 真跑会被拒：" + reject
	}
	if outcome == "already_done" {
		return "⇒ 真跑是幂等（同指纹 0 变）"
	}
	return "⇒ 可转 done"
}

// cmdTaskRm —— D3 删除任务（2026-12-07 · Mr2109 拍：开 D3 清账）。
// 口径：队列里的任务照旧删；**历史里只删终结态**（done/failed/cancelled），服务端删前先归档。
func cmdTaskRm(inv *invocation, stdout, stderr io.Writer) int {
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	if len(inv.args) == 0 {
		inv.setErr("usage", "missing_target", "缺任务 id")
		fmt.Fprintf(stderr, "%s: `task rm` 要一个任务 id（先 `%s task ls`）\n", progName, progName)
		return exitUsage
	}
	id := inv.args[0]
	if inv.dryRun {
		fmt.Fprintln(stdout, "计划件（--dry-run · 零副作用 —— 未执行、未改任何状态）")
		fmt.Fprintf(stdout, "  动作     : %s task rm %s\n", progName, id)
		fmt.Fprintf(stdout, "  危险档   : %s（不可逆 · 服务端删前归档到 <状态目录>/task-archive-<日期>.jsonl）\n", dangerD3)
		fmt.Fprintf(stdout, "  真跑需   : --confirm=%s --yes\n", id)
		return exitOK
	}
	if !inv.confirmGiven || inv.confirm != id {
		msg := fmt.Sprintf("确认值不匹配目标（--confirm 给的是 %q，目标是 %q）⇒ 不执行", inv.confirm, id)
		if !inv.confirmGiven {
			msg = fmt.Sprintf("`task rm` 是 D3 档 —— **缺 --confirm=%s ⇒ 不执行**", id)
		}
		inv.setErr("usage", "confirm_mismatch", msg)
		fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
		return exitUsage
	}
	status, body, err := sendJSON(newClient(), http.MethodDelete, "/api/tasks/"+id, "")
	if err != nil {
		inv.setErr("blocked", "unreachable", err.Error())
		fmt.Fprintf(stderr, "%s: 删除失败：%v\n", progName, err)
		return exitBlocked
	}
	if status != http.StatusOK {
		inv.setErr("failed", "task_delete_failed", body)
		fmt.Fprintf(stderr, "%s: 删除被拒（HTTP %d）：%s\n", progName, status, body)
		return exitCodeOf("failed")
	}
	fmt.Fprintf(stdout, "%s\tdeleted\ttrue\n", id)
	return exitOK
}
