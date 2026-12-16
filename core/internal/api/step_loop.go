package api

// step_loop.go —— 「按步驱动」P5 主循环（终稿 §2 / §3 / §8）。
//
// 核心命题：任务执行 = 对 task.Steps 的顺序执行；每步是一次**独立回合**（新会话），
// 带该步 Do（目标）+ Check（判据）；产物落盘 && check 通过 ⇒ done；否则停在本步、任务 retry。
//
// 与既有路径的关系：
//   - 只在 ZERG_STEP_DRIVEN=on 且步不是空壳时启用（D12），否则 runChatTask 原路不动。
//   - 锁的纪律由调用方（runChatTask）负责：本文件**不碰 s.mu**。
//   - 绝不调用 settleChatStatusLocked（它 delete(running)+dispatch，步内调用会提前还槽）。

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// rollbackFailedStepWorktree —— 步判据未过时把任务树回滚到本步开始前（headBefore）。
// ★ 2026-12-15 治本（片2 Tier redeclared 事故）：步末系统先 CommitTaskWorktree，再跑判据；
//
//	判据红了提交却留在树里 ⇒ 下次重试换新会话在旧提交上又插一遍同一组字段 ⇒ 重复声明。
//	口径：一步失败 = 这步的改动全部撤销（保留 baseline），重试从同一起点开始。
func rollbackFailedStepWorktree(wt, headBefore, taskID string, step int) {
	if strings.TrimSpace(wt) == "" || strings.TrimSpace(headBefore) == "" {
		return
	}
	out, err := exec.Command("git", "-C", wt, "reset", "--hard", headBefore).CombinedOutput()
	if err != nil {
		log.Printf("⚠️ scheduler: task %s 第 %d 步回滚任务树失败：%v（%s）", taskID, step, err, strings.TrimSpace(string(out)))
		return
	}
	short := headBefore
	if len(short) > 8 {
		short = short[:8]
	}
	log.Printf("↩️ scheduler: task %s 第 %d 步未过 ⇒ 任务树已回滚到本步基线 %s（撤销本次失败改动，防重试叠加）", taskID, step, short)
}

// stepHeartbeatEvery —— 步内心跳间隔。必须 < StepWallClock/3（终稿 §4.2：600s ⇒ ≤200s）。
const stepHeartbeatEvery = 90 * time.Second

// stepCheckTimeout —— 单步判据命令的超时（超时归 budget，不计失败踢数）。
const stepCheckTimeout = 600 * time.Second

// stepIsVerifyOnly —— 「只验证不改码」的步（do 文本只要求跑测试/gofmt/go build/回报读数）。
// ★ 2026-12-16 治本 A（片7 教训）：explicit 步 kind 全默认 do ⇒ 末步「跑测试确认全绿、gofmt、go build，并回报读数」
//
//	被当改码步，仓库无改动 ⇒ 无产物 ⇒ 永远过不了。判据非空且 do 是纯验证口径 ⇒ 按验证型步结算（判据 rc 说了算）。
func stepIsVerifyOnly(st TaskStep) bool {
	d := strings.ToLower(strings.TrimSpace(st.Label()))
	if d == "" || strings.TrimSpace(st.Check) == "" {
		return false
	}
	for _, w := range []string{"改码", "修改", "新增", "新建", "实现", "加上", "写入", "重构", "修复", "改动"} {
		if strings.Contains(d, w) {
			return false
		}
	}
	for _, w := range []string{"跑测试", "测试确认", "gofmt", "go build", "跑一遍", "全绿", "回报读数", "验证"} {
		if strings.Contains(d, w) {
			return true
		}
	}
	return false
}

// acceptanceWeak —— 验收判据全是「存在性」弱判据（test -d/-f/-s/-e）⇒ 不可当「提前收口」依据。
// ★ 2026-12-15 治本（片8 教训）：acceptance = ["test -d scripts/auto","test -f scripts/auto/idea-collect-cron.sh"]
//
//	两条全过就早收，缺 3 个传递件照样 done。弱判据只配当底，不配跳过后续步/验收。
func acceptanceWeak(task *Task) bool {
	if task == nil || task.Acceptance == nil || len(*task.Acceptance) == 0 {
		return true
	}
	for _, a := range *task.Acceptance {
		t := strings.TrimSpace(a)
		weak := false
		for _, p := range []string{"test -f ", "test -d ", "test -s ", "test -e "} {
			if strings.HasPrefix(t, p) {
				weak = true
				break
			}
		}
		if !weak {
			return false
		}
	}
	return true
}

// stepArtifactPath —— 第 n 步的产物路径（D10：每步独立，末步才写 report.md）。
func stepArtifactPath(taskID string, n int) string {
	return filepath.Join(taskWorkRoot(), taskID, fmt.Sprintf("step-%d.md", n))
}

// stepStallBudget —— 步「无进展」预算：同一幂等键 pending 超过它就判滞留（GAP-07）。
// 6 分钟：单步正常 1–3 分钟；超过两倍仍无结账 ⇒ 模型已跑偏（实测反复 patch_file rc=1）。
const stepStallBudget = 6 * time.Minute

// coreBootAt —— 主控进程启动时刻（G1 重启宽限用）。
// ★ 2026-12-13 实测：重启后，重启前已跑 11 分钟的任务**立刻**被判「无进展 ⇒ 降级结账」，
//
//	等于重启自己把任务判死。口径：**重启不是无进展** —— 无进展起点取 max(键龄起点, bootAt)。
var coreBootAt = time.Now()

// restartGrace —— 重启宽限：启动后这段时间内一律不判无进展（等执行侧重新接上）。
const restartGrace = 90 * time.Second

// stallAge —— 无进展时长（重启前的时长不算本进程的账）。
// taskHasRecentActivity —— 该任务最近 window 内有没有新事件（task-trace 文件 mtime 为准）。
// ★ 2026-12-13（Mr2109：设备故障两条路）：无进展分两种 —— 模型跑偏（有活动但不结账）与
//
//	设备不可达（根本没活动）。后者不该降级结账，应挂起等设备（模式 A/B 的共同起点）。
func taskHasRecentActivity(taskID string, window time.Duration) bool {
	p := filepath.Join(statepath.Dir(), "task-trace", taskID+".jsonl")
	fi, err := os.Stat(p)
	if err != nil {
		return false
	}
	return time.Since(fi.ModTime()) < window
}

// machineReachableNow —— 设备此刻**真**可达吗（名册 host:port 的 /status 拉得到 ⇒ 在线）。
//
// ★ 2026-12-14（Mr2109 实测 · S-⑥）：原来「90s 无新活动 + 步超预算」直接判「设备不可达 ⇒
//
//	挂起等待」—— 但 edge-node/Mr2109 当时都在线，只是模型慢/卡没输出。静默 ≠ 掉线 ⇒ 好机被误挂起，
//	备注还写「设备不可达」误导人。口径：先真探一次设备；可达 ⇒ 不算设备不可达（走模型未结账
//	的降级路）；探不到/判不了（无名册项、无 host）⇒ 保守维持旧行为（返回 true 当可达？不——
//	判不了时按「不可达」处理会回到误挂起；按「可达」处理会误降级。这里返回 true 表示
//	「设备没坏」，由调用方决定：不可达才挂起）。
func (s *MasterScheduler) machineReachableNow(machine string) bool {
	if strings.TrimSpace(machine) == "" {
		return true // 没记设备名 ⇒ 不能断言设备坏；不误挂起
	}
	if s.fleetCfgSource == nil {
		return true
	}
	cfg := s.fleetCfgSource()
	if cfg == nil {
		return true
	}
	node, ok := cfg.Fleet[machine]
	if !ok || strings.TrimSpace(node.Host) == "" {
		return true
	}
	port := node.Port
	if port == 0 {
		port = 8100
	}
	return fetchStationStatus(strings.TrimSpace(node.Host), port, machine) != nil
}

// stallExceeded —— 是否该判"无进展"：①过了重启宽限 ②且（扣掉重启前时长后）超预算。
func stallExceeded(pat time.Time) bool {
	return time.Since(coreBootAt) > restartGrace && stallAge(pat) > stepStallBudgetNow()
}

// stallExceededForTask —— 带任务上下文的版本（认 resume 宽限）。
func stallExceededForTask(task *Task, pat time.Time) bool {
	if time.Since(coreBootAt) <= restartGrace {
		return false
	}
	return stallAgeForTask(task, pat) > stepStallBudgetNow()
}

func stallAge(pat time.Time) time.Duration {
	start := pat
	if coreBootAt.After(start) {
		start = coreBootAt
	}
	return time.Since(start)
}

// stallAgeForTask —— 再加一条：人工 resume 的时刻之后才算无进展（暂停期间不算账）。
func stallAgeForTask(task *Task, pat time.Time) time.Duration {
	age := stallAge(pat)
	if task != nil && task.ResumedAt != nil {
		if since := time.Since(*task.ResumedAt); since < age {
			return since
		}
	}
	return age
}

// stepStallBudgetNow —— 实际预算：默认 6 分钟；`ZERG_STEP_STALL_S=<秒>` 可覆盖（**测试用**，
// 生产别设；设了也只在进程启动时读一次）。
func stepStallBudgetNow() time.Duration {
	if v := strings.TrimSpace(os.Getenv("ZERG_STEP_STALL_S")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return time.Duration(n) * time.Second
		}
	}
	return stepStallBudget
}

// stepKeyRoot —— 幂等键目录（每任务一处）。
func stepKeyRoot(taskID string) string {
	return filepath.Join(taskWorkRoot(), taskID)
}

// stepPrompt —— 单步回合的提示词（只给锚点：目标 / 判据 / 上一步产物路径 / 教训）。
func stepPrompt(task *Task, idx int) string {
	st := task.Steps[idx]
	var head strings.Builder
	// ★ 2026-12-13（H1-2 · Mr2109 拍板的设计稿 §三）：**交接单注入到提示最前**。
	//   理由：前位最稳（调研 10.2 · 前缀位置实测最准）；本步 do 仍是最后一句。
	//   三层降级：全量 ≤600 字 / 精简 ≤300 字 / 指针（只给权威件路径+命令，必须命名）。
	// ★ 片间：依赖片交接（Mr2109 指出的另一半注入链路）—— 放在最前，先给"上一片给了什么"。
	if sh := sliceHandoffText(task); sh != "" {
		head.WriteString("【片间交接 · 依赖片已交付的事实 —— **先读它，别重造**】\n")
		head.WriteString(sh)
		// 可观测：注入了就留一行账（否则"注入没注入"只能靠模型自述，验不了）。
		log.Printf("🧩 scheduler: task %s 注入片间交接（%d 字 · 依赖 %v）", task.ID, len([]rune(sh)), task.DependsOn)
		// ★ 契约卡（治本 §15.2 第三层）：依赖片导出签名有变 ⇒ 附上差异，下游不必按旧签名猜。
		if cc := contractCardText(task); cc != "" {
			head.WriteString("签名变化（**照这里的新签名写，旧签名已作废**）：\n")
			head.WriteString(cc)
			head.WriteString("\n")
			log.Printf("📐 scheduler: task %s 附契约卡（%d 字）", task.ID, len([]rune(cc)))
		}
		head.WriteString("\n\n")
	}
	if hb := handoffTextForStep(task, idx); hb != "" {
		head.WriteString("【交接单 · 上一步交给你的既成事实 —— **以它为准，不许重猜**】\n")
		head.WriteString(hb)
		head.WriteString("\n\n")
	}
	// ★ 2026-12-14（Mr2109 拍 · 治本）：每步自动注入「落点速查」—— 关键词 / 件:行 声明 /
	//   批量读口令（实测 066000 第 1 步 33 次调用里 22 次是一个个 code find/show）。
	if qr := quickRefText(task, idx); qr != "" {
		head.WriteString("【落点速查 · 系统自动生成（只当线索，以现盘为准）】\n")
		head.WriteString(qr)
		head.WriteString("\n")
		log.Printf("🔎 scheduler: task %s 第 %d 步注入落点速查（%d 字）", task.ID, st.N, len([]rune(qr)))
	}
	var prev string
	last := idx
	if last > 0 {
		prev = stepArtifactPath(task.ID, task.Steps[last-1].N)
	}
	var b strings.Builder
	// ★ 2026-12-15 治本 B+（片4/片7 教训）：任务描述 = 片规格（细节全在这里），必须随步提示给到模型。
	//   原来 stepPrompt 只给 ID/步标签/判据，Description 只被拿去抽 5 个关键词扫仓（quickref）
	//   ⇒ 模型从没看过片规格，只能靠猜（片2 tag 全错、片7 package 写错）。
	if d := strings.TrimSpace(task.Description); d != "" {
		fmt.Fprintf(&b, "任务总说明（片规格 · 必读）：\n%s\n\n", truncateRunes(d, 2400))
	}
	// ★ 2026-11-23（GAP-20261120-01）：措辞里必须带**任务 ID** —— 原来只写「第 N/M 步」，
	//   任何会话读到都以为是自己的任务（实测：改码会话把「第 3/3 步收口」当自己的活、去读别人的 step-2.md）。
	//   ✗ 不改注入内容本身（步目标/判据/上一步产物照旧），只在归属上点名。
	fmt.Fprintf(&b, "任务 %s 的第 %d/%d 步目标：%s\n", task.ID, st.N, len(task.Steps), st.Label())
	if strings.TrimSpace(st.Check) != "" {
		fmt.Fprintf(&b, "本步判据：%s\n", st.Check)
		if !strings.Contains(st.Check, "|") {
			fmt.Fprintf(&b, "自测命令（可直接跑）：%s\n", st.Check)
		}
		// ★ 2026-12-15（GAP-20261215-07）：判据用 `-run <Name>` / `--run <Name>` ⇒ 明说测试函数名必须含 <Name>
		//   （实测 approval-gate-v2：判据 `-run Approval`，模型起的测试名不含 Approval ⇒ 0 个用例 ⇒ 假绿退 1）
		for _, fl := range []string{"--run", "-run"} {
			if i := strings.Index(st.Check, fl); i >= 0 {
				rest := strings.TrimLeft(strings.TrimSpace(st.Check[i+len(fl):]), "= ")
				if fs := strings.Fields(rest); len(fs) > 0 {
					fmt.Fprintf(&b, "⚠️ 本步判据用了 %s %s ⇒ 你写的测试函数名**必须含 %q**（判据按名过滤；不含就 0 个用例 ⇒ 判假绿退 1）\n", fl, fs[0], fs[0])
				}
				break
			}
		}
	}
	if prev != "" {
		fmt.Fprintf(&b, "上一步产物：%s（要引用就自己读，不要猜）\n", prev)
	}
	// ★ 2026-12-13（病3 治本）：把**上一步判据的真实输出**喂进本步。
	//   实测 572000：第 1 步 grep 到了真签名 `probeStationReady(...)`，下一步仍按猜的
	//   `ProbeStationReady(3 参)` 写 ⇒ 编译失败。"读到了什么"必须随步传递，✗ 让模型重新猜。
	if last > 0 {
		if ev := strings.TrimSpace(task.Steps[last-1].Evidence); ev != "" {
			// ★ 2026-12-13（第三条）：**失败先说话** —— 上一步判据没过时，先把失败首行顶到最前，
			//   再给真实输出。实测真任务8（report-legend）：go test 的失败原因一直躺在证据里，
			//   模型没抓到，反复重跑；失败必须先可见。
			if pf := task.Steps[last-1].FailKind; pf != "" {
				fmt.Fprintf(&b, "⚠️ **上一步判据未过（%s）** —— 先按下面的真实输出修它，再往下走：\n", pf)
			}
			fmt.Fprintf(&b, "上一步判据真实输出（**以它为准：签名/路径/rc 都照抄，不许猜**）：\n%s\n", truncateRunes(ev, 1200))
		}
	}
	if strings.TrimSpace(st.Partial) != "" {
		b.WriteString("\n上次这一步已经做到这里（**接着做，不要重头**）：\n")
		b.WriteString(truncateRunes(st.Partial, 3000))
		b.WriteString("\n\n")
	}
	// ★ 2026-12-15 治本 A（片7/片4 教训）：本步自己上次失败的真实输出必须喂回本步重试。
	//   原来只喂「上一步」的 Evidence（见上），本步上一轮 red 在哪新会话完全看不到
	//   ⇒ 片7 package main/zerg 编译错原样重试 8 次。失败先说话。
	if !st.Done && strings.TrimSpace(st.Evidence) != "" {
		if st.FailKind != "" {
			fmt.Fprintf(&b, "⚠️ **本步上次判据未过（%s，第 %d 次）** —— 先照下面的真实输出修它，别重头：\n", st.FailKind, st.FailCount)
		} else {
			b.WriteString("⚠️ 本步上次未过 —— 先照下面的真实输出修它：\n")
		}
		fmt.Fprintf(&b, "%s\n\n", truncateRunes(st.Evidence, 1200))
	}
	if len(task.Notes) > 0 {
		b.WriteString("任务级教训：\n")
		for _, n := range task.Notes {
			fmt.Fprintf(&b, "- %s\n", n)
		}
	}
	b.WriteString("交付判定：改码步看仓库里是否真有改动（新增/修改文件），只写说明文字不算；文档步看 md 是否落盘。\n")
	fmt.Fprintf(&b, "产物写 %s（说明/结论写在正文里，系统会代落盘）。\n", stepArtifactPath(task.ID, st.N))
	b.WriteString("硬要求：**真的动手** —— 该改的文件必须用写盘工具真改掉（先定位再改），改完自己跑一次判据；" +
		"只产出说明文字 = 本步判失败，系统不会替你写代码，也不会代你改仓。\n")
	// ★ 2026-12-15 治本 B（片7 教训）：仓库约定必须注入 —— 模型在 core/cmd/zerg（package main）里
	//   新建了 package zerg 的文件 ⇒ setup failed；同目录既有文件看一眼就知道。改完自 compile 再收工。
	b.WriteString("仓库约定：改码前先读你要改/新建文件所在目录里已有 .go 文件的 package 行（例如 core/cmd/zerg 是 package main，新建文件必须同包）；" +
		"改完自己跑 cd core && go build ./... 确认通过再收工。\n")
	if st.N < len(task.Steps) && idx+1 < len(task.Steps) {
		fmt.Fprintf(&b, "这不是任务 %s 的最后一步：✗ 不要写 report.md。\n", task.ID)
	} else {
		fmt.Fprintf(&b, "这是任务 %s 的最后一步：另需汇总全部 step-*.md 写成 %s。\n",
			task.ID, filepath.Join(taskWorkRoot(), task.ID, chatTaskReportName))
	}
	// ★ 2026-12-13（H1-2）：**本步要做的事放在最后一句** —— 调研（§10.2 第 3 条）实测
	//   前位放背景、末位放指令最稳；do 被夹在中间时模型容易只回应背景。
	fmt.Fprintf(&b, "\n现在开始：%s\n", strings.TrimPrefix(st.Label(), "do:"))
	return head.String() + b.String()
}

// handoffTextForStep —— 取**上一步**落的交接单（handoff-<i>.md），三层降级后返回给提示用。
//
//	全量 ≤600 字；超了就截到 300 字（精简层）并指回权威件；文件不存在 ⇒ 只给指针（权威件路径）。
func handoffTextForStep(task *Task, idx int) string {
	// idx 是**0-based 步下标**（与 runTaskSteps 的循环变量一致）：第 2 步 idx=1 ⇒ 读上一步 handoff-<步号>.md。
	if task == nil || idx < 1 || idx >= len(task.Steps) {
		return ""
	}
	dir := filepath.Join(taskWorkRoot(), task.ID)
	b, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("handoff-%d.md", task.Steps[idx-1].N)))
	art := stepArtifactPath(task.ID, task.Steps[idx-1].N)
	if err != nil || strings.TrimSpace(string(b)) == "" {
		if art == "" {
			return ""
		}
		// 指针层：交接单缺失时至少把权威件点出来（✗ 让模型自己去翻全树）
		return fmt.Sprintf("（交接单缺失 ⇒ 指针层）上一步权威产物：%s（先读它，再动手）\n", art)
	}
	body := strings.TrimSpace(string(b))
	if r := []rune(body); len(r) > 600 {
		body = string(r[:300]) + "\n…（精简层：全文见 " + art + "）"
	}
	return body
}

// ensureHandoffForStep —— 幂等落盘：本步（1-based i）开跑前把**上一步**的交接单写出来。
func ensureHandoffForStep(task *Task, i int) {
	// i 也是 0-based 步下标：i>=1 时先给第 i-1 步（步号 steps[i-1].N）落交接单。
	if task == nil || i < 1 || i >= len(task.Steps) {
		return
	}
	dir := filepath.Join(taskWorkRoot(), task.ID)
	prev := task.Steps[i-1].N
	// 文件名按**步号**对齐（handoff-<步号>.md）—— 注入端也按步号读，两边必须同一套编号。
	// （原来走 WriteHandoffBrief 的顺序编号，会和注入端的步号对不上，且重复调用会多写一份。）
	path := filepath.Join(dir, fmt.Sprintf("handoff-%d.md", prev))
	if _, err := os.Stat(path); err == nil {
		return // 已存在 ⇒ 不重写（append-only）
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Printf("⚠️ scheduler: task %s 建任务目录失败：%v", task.ID, err)
		return
	}
	body, rerr := RenderHandoffBrief(task, prev)
	if rerr != nil || strings.TrimSpace(body) == "" {
		log.Printf("⚠️ scheduler: task %s 第 %d 步交接单渲染失败：%v", task.ID, prev, rerr)
		return
	}
	if werr := os.WriteFile(path, []byte(body), 0o644); werr != nil {
		log.Printf("⚠️ scheduler: task %s 交接单落盘失败：%v", task.ID, werr)
		return
	}
	log.Printf("📮 scheduler: task %s 第 %d 步交接单 → %s", task.ID, prev, path)
}

// stepRequireWorktree —— 生产 true：没有任务级工作树就拒跑（GAP-20261209-15）。
// 单测直接调 runTaskSteps、不带树 ⇒ TestMain 里置 false（只影响测试，运行时恒 true）。
var stepRequireWorktree = true

// runTaskSteps —— 逐 step 执行；返回五格与 runChatTask 的 chatRunner 完全同形。
//
// 结算纪律（终稿 §4.1）：
//
//	产物非空 + check 通过 ⇒ Done；产物在但 check 不可判 ⇒ Degraded；否则 FailCount++。
//	任何一步没走完 ⇒ 返回 kind="partial"（映射到 waiting_retry），并把 StopStep 记进 task。
func (s *MasterScheduler) runTaskSteps(ctx context.Context, task *Task, run func(context.Context, string, string, string) (string, bool, string, bool, error)) (string, bool, string, bool, error) {
	// ★ 2026-12-09：任务身份进 ctx —— 额度闸包在 Infer 层，只有 ctx 能把它带下去。
	ctx = WithQuotaCallInfo(ctx, task.ID, task.Machine, task.SessionID)
	// ★ 2026-12-12：**任务身份也进 ctx** —— 轨迹按任务 id 落（`task-trace/<task>.jsonl`）。
	//   不加这条，多步任务的每步会话会把轨迹写到 `chat_<会话>.jsonl` ⇒ `task activity` 永远 0 事件
	//   （实测 lane A2 第 2 步已 rc=0 通过，activity 却显示 trace 0）。
	ctx = WithTaskID(ctx, task.ID)
	// run 是可选回调（与 chatRunner 同源）：nil ⇒ 别硬调，直接当失败返回（保住 nil 语义）。
	if run == nil {
		return "failed", false, "", false, fmt.Errorf("runTaskSteps: 执行体为 nil（调度器未装配 chatRunner）")
	}
	var (
		lastContent  string
		firstWrote   bool
		anyDelivered bool
		stopAt       int
		stopReason   string
		useStore     = s.chatStore
		stepSessions []string
	)
	if useStore == nil {
		useStore, _ = chat.OpenChatStore()
	}
	// ★ P0-8 断点续跑：起点 = 「任务账说 done」∪「跑账本说 ok」。
	//   任务账会被 reset/落盘滞后抹掉，跑账本（<状态>/runs/<id>.jsonl）是旁证 ⇒ 取并集。
	// ★ 2026-12-08（Q2′）：只认**本轮之后**的账行 —— 同 id 重提不得被上一轮的账判成已跑。
	ledgerDone := taskRunDoneStepsSinceFP(task.ID, task.CreatedAt, task.Steps)
	if len(ledgerDone) > 0 {
		log.Printf("📒 scheduler: task %s %s", task.ID, taskRunLedgerLine(task.ID))
	}
	startIdx := resumeStartIdx(task.Steps, ledgerDone)
	for i := 0; i < startIdx; i++ {
		if !task.Steps[i].Done && ledgerDone[task.Steps[i].N] {
			log.Printf("📒 scheduler: task %s 第 %d 步任务账没记但跑账本有 ⇒ 跳过（不重跑）", task.ID, task.Steps[i].N)
		}
	}

	// ★ GAP-20261209-10（2026-12-09 实测）：**任务级单树**。
	// 病：每步建新会话 ⇒ 各自懒建工作树（chat-<ts>-<rand>）⇒ 第 2 步看不见第 1 步的改动，
	//     多步任务就算每步都成功也拼不起来。
	// 治：整条任务只建一棵（~/zerg-wt/task-<id>），所有步复用；步末提交一次。
	if strings.TrimSpace(task.WorktreePath) == "" || !dirIsDir(task.WorktreePath) {
		if tree, terr := EnsureTaskWorktree(task.ID); terr != nil {
			log.Printf("⚠️ scheduler: task %s 建任务级工作树失败（各步回落实例默认工作目录）：%v", task.ID, terr)
		} else {
			task.WorktreePath = tree
			log.Printf("🌳 scheduler: task %s 任务级单树 = %s", task.ID, tree)
		}
	}

	// ★ GAP-20261209-15（2026-12-09 实测）：**没有任务树就一步都不跑**。
	//   实测事故：探针任务的写盘落到了**主仓**，把未提交的真件 `step_worktree.go` 覆盖成 3 行。
	//   口径：任务的一切写盘只允许在任务树里；建不出树 ⇒ 本任务直接 failed（fail-closed），
	//   ✗ 不许「回落到主仓照跑」—— 那等于让任务改人正在改的代码。
	if stepRequireWorktree && strings.TrimSpace(task.WorktreePath) == "" {
		msg := fmt.Sprintf("任务 %s 没有任务级工作树（EnsureTaskWorktree 失败）⇒ 拒跑：任务写盘不许落主仓", task.ID)
		log.Printf("⛔ scheduler: %s", msg)
		return "failed", false, "", false, fmt.Errorf("%s", msg)
	}

	// ★ 2026-12-16 治本②（先红契约验收 · 独立 oracle）：把系统预写的契约测试件盖进任务树
	//   （模型开工就看到红的契约；每次验收前还会再盖一遍 ⇒ 改测试无效）。
	if n := injectTaskOracles(task); n > 0 {
		log.Printf("🧪 scheduler: task %s 已注入 %d 个契约测试件（oracle · 先红后绿）", task.ID, n)
	}

	for i := startIdx; i < len(task.Steps); i++ {
		st := &task.Steps[i]
		// ★ 片4（让路）：步顶安全点 —— 读 task.YieldRequested（YieldRequested==true）⇒ 只结账回队列（不动 attempt/降级/已完成步）
		if yieldAtStepTop(task) {
			reason := yieldSettleTask(task, st.N, "step-top")
			log.Printf("🟡 scheduler: task %s 第 %d 步让路结账（%s）⇒ 回候选队列，保留已完成步", task.ID, st.N, reason)
			return "yield", false, "", false, nil
		}
		// ★ 2026-12-13（验收早收工）：进下一步之前先跑一次**任务验收判据**。
		//   实测真任务5：验收判据（TestSummaryListsFileLineAnchors）在步 3 就已通过，
		//   系统却继续跑步 4/5，空转 100+ 次工具调用 40 分钟。判据过了就是做完了。
		//   代价：验收一般 1–2 条（test -f / go test -run），秒级；一条任务最多多跑几步的次数。
		// ★ 2026-12-15（片8 教训）：验收判据全是「存在性」弱判据（test -d/-f/-s）时**不许早收**
		//   —— slice8 两条 acceptance 全过就跳过第 2 步，11+3 个脚本缺 3 个传递件照样 done。
		if i > startIdx && acceptanceSatisfied(task) && !acceptanceWeak(task) {
			for j := i; j < len(task.Steps); j++ {
				s := &task.Steps[j]
				if s.Done {
					continue
				}
				s.Done = true
				s.Evidence = "任务验收判据已满足 ⇒ 提前收口（不再空跑后续步）"
			}
			task.Notes = append(task.Notes, fmt.Sprintf("第 %d 步前验收判据已全过 ⇒ 其余步标结账（早收工）", st.N))
			log.Printf("🏁 scheduler: task %s 第 %d 步前验收判据已全过 ⇒ 提前收口（剩 %d 步标结账）",
				task.ID, st.N, len(task.Steps)-i)
			break
		}
		if st.Done && !st.Degraded {
			continue
		}
		// ★ 2026-11-18：空壳步（Do 与 Check 都空）不是执行单元 —— 直接跳过。
		// 成因：submit 会强制补 3 步、或历史件留下空壳；不跳过就会让它当"一回合"空跑，
		// 并且会污染 steps_total / 收口闸的"全 done"判定（实测 6 步里 3 步是壳）。
		if strings.TrimSpace(st.Label()) == "" && strings.TrimSpace(st.Check) == "" {
			log.Printf("⏭️ scheduler: task %s 第 %d 步是空壳（Do/Check 皆空）⇒ 跳过", task.ID, st.N)
			continue
		}
		// ★ 2026-12-13（实测：terminate 只改账，执行体继续跑完后续步）：每步开跑前看一眼
		//   "用户是否已终止" —— 已终止就**立刻停**，✗ 继续做后续步（那会把账上的 terminated 覆盖掉）。
		if task.UserTerminated {
			log.Printf("🛑 scheduler: task %s 已被用户终止 ⇒ 停在第 %d 步（不做后续步）", task.ID, st.N)
			stopAt, stopReason = st.N, "用户已终止"
			break
		}
		key := fmt.Sprintf("%s#%d", task.ID, st.N)
		// ★ 2026-12-13（GAP-07 治本·最终落点）：**判滞留必须在 stepKeyBegin 之前**。
		//   原因（实测两轮未触发后才查到）：`stepKeyBegin` 对「pending 且已过期」会**允许接管并
		//   重写 At**，于是键龄永远回到 0 ⇒ 后面再判键龄永不成立，任务就无限重派。
		//   口径：滞留 = pending 且键龄超预算 ⇒ 降级结账（Done+Degraded+stall 证据），✗ 不算完成。
		if pst, pat, perr := stepKeyState(stepKeyRoot(task.ID), key); perr == nil &&
			pst == StepKeyPending && !pat.IsZero() && stallExceededForTask(task, pat) {
			age := stallAge(pat)
			// ★ 模式 A/B 起点：超预算且**90 秒内没有任何新活动** ⇒ 判设备不可达，
			//   挂起等待（保留步键/Partial/交接单），✗ 不降级结账 —— 降级会把"设备掉线"记成"任务做完"。
			if !taskHasRecentActivity(task.ID, 90*time.Second) && !s.machineReachableNow(task.Machine) {
				ws := time.Now()
				task.WaitingSince = &ws
				task.DeviceDownSince = &ws // 模式 A 专用计时：等 10 分钟不通 ⇒ 换机
				task.applyStatus(StatusRetry, ws)
				task.Notes = append(task.Notes, fmt.Sprintf("第 %d 步无进展 %s 且 90s 无新活动 ⇒ 判设备不可达：挂起等待（不降级）", st.N, age.Round(time.Second)))
				log.Printf("🛑 scheduler: task %s 第 %d 步无进展 %s 且 90s 无活动 ⇒ 判设备不可达：挂起等待（不降级·可续跑）", task.ID, st.N, age.Round(time.Second))
				stopAt, stopReason = st.N, "设备不可达（无活动）⇒ 挂起等待"
				break
			}
			if !taskHasRecentActivity(task.ID, 90*time.Second) && age < 10*time.Minute {
				// ★ 2026-12-15（GAP-20261215-06）：设备可达 + 短时（<10m）无活动 ≠ 模型死了。
				//   实测：4 条 paused 都是「6m 无进展 ⇒ 立刻降级结账 ⇒ 不算交付 ⇒ attempt++ ⇒ paused」。
				//   改：先挂起等待（保留步键/Partial/交接单，可续跑）；10 分钟仍无进展才降级结账。
				ws := time.Now()
				task.WaitingSince = &ws
				task.applyStatus(StatusRetry, ws)
				task.Notes = append(task.Notes, fmt.Sprintf("第 %d 步无进展 %s 且 90s 无新活动（设备 %s 可达）⇒ 先挂起等待（不立刻降级结账）", st.N, age.Round(time.Second), task.Machine))
				log.Printf("⏳ scheduler: task %s 第 %d 步无进展 %s（设备 %s 可达但短时无活动）⇒ 挂起等待（GAP-20261215-06）", task.ID, st.N, age.Round(time.Second), task.Machine)
				stopAt, stopReason = st.N, "可达但短时无活动 ⇒ 挂起等待"
				break
			}
			if !taskHasRecentActivity(task.ID, 90*time.Second) {
				// ★ 2026-12-14（S-⑥）：设备探得到 ⇒ 不是掉线，是模型未结账 ⇒ 走降级结账（不误挂起）。
				task.Notes = append(task.Notes, fmt.Sprintf("第 %d 步无进展 %s 且 90s 无新活动，但设备 %s 可达 ⇒ 判模型未结账（不判设备不可达）→ 降级结账", st.N, age.Round(time.Second), task.Machine))
				log.Printf("⏰ scheduler: task %s 第 %d 步 90s 无活动，但设备 %s 可达 ⇒ 判模型未结账（降级结账，不挂起）", task.ID, st.N, task.Machine)
			}
			st.Done = true
			st.Degraded = true
			st.FailKind = "stall"
			st.Evidence = fmt.Sprintf("cmd=%s · rc=-1 · 步无进展 %s（模型未结账）⇒ 降级结账",
				strings.TrimSpace(st.Check), age.Round(time.Second))
			// ★ 2026-12-16 治本 B（片7 教训）：降级结账 ≠ 完成 ⇒ 不许把步键写 done（否则之后永远
			//   「幂等键=done 跳过重跑」+ 降级污点 ⇒「含降级步不算交付」死循环）。删键落回首跑口径，
			//   下次派发该步会重新执行（成功时 default 分支会清 Degraded）。
			_ = os.Remove(stepKeyPath(stepKeyRoot(task.ID), key))
			task.Notes = append(task.Notes, fmt.Sprintf("第 %d 步无进展 %s ⇒ 降级结账", st.N, age.Round(time.Second)))
			log.Printf("⏰ scheduler: task %s 第 %d 步无进展 %s ⇒ 降级结账（GAP-07）", task.ID, st.N, age.Round(time.Second))
			continue
		}
		take, kstate, kerr := stepKeyBegin(stepKeyRoot(task.ID), key, time.Now())
		if kerr != nil {
			log.Printf("⚠️ scheduler: task %s 第 %d 步幂等键读失败：%v", task.ID, st.N, kerr)
		} else if !take {
			if kstate == StepKeyDone {
				// 真已完成 ⇒ 不重复执行副作用
				st.Done = true
				log.Printf("🔑 scheduler: task %s 第 %d 步幂等键=done ⇒ 跳过重跑", task.ID, st.N)
				continue
			}
			// ★ 2026-11-18 修：pending 不是「已完成」，是「上一次开始过、未必做完」。
			// 原实现把 !take 一律当 done ⇒ 失败步在重试时被静默跳过（实测 23:45:48 两条假跳过）。
			// 调度器对同一任务只有一个 goroutine，不存在并发持有者 ⇒ 直接接管（续租）。
			// ★ 2026-12-13（GAP-07 治本）：pending 且**键龄超预算** ⇒ 判滞留，降级结账并写证据。
			//   实测事故：模型跑偏（反复 patch_file rc=1、不调 step done）⇒ 步永不结账
			//   ⇒ 无证据 ⇒ 报告拒渲染 ⇒ partial 重派 ⇒ **无限循环**（八验连跑 2 次卡在同一处）。
			//   口径：滞留不是"已完成"，按 degraded 结账让任务往前走，账上写明"无进展"。
			if _, at, serr := stepKeyState(stepKeyRoot(task.ID), key); serr == nil && !at.IsZero() {
				if age := stallAgeForTask(task, at); stallExceededForTask(task, at) {
					st.Done = true
					st.Degraded = true
					st.FailKind = "stall"
					st.Evidence = fmt.Sprintf("cmd=%s · rc=-1 · 步无进展 %s（模型未结账）⇒ 降级结账",
						strings.TrimSpace(st.Check), age.Round(time.Second))
					_ = stepKeyFinish(stepKeyRoot(task.ID), key)
					log.Printf("⏰ scheduler: task %s 第 %d 步无进展 %s（键龄 %s）⇒ 降级结账（GAP-07）",
						task.ID, st.N, age.Round(time.Second), age.Round(time.Second))
					task.Notes = append(task.Notes, fmt.Sprintf("第 %d 步无进展 %s ⇒ 降级结账", st.N, age.Round(time.Second)))
					continue
				}
			}
			log.Printf("🔑 scheduler: task %s 第 %d 步幂等键=pending ⇒ 接管续跑（不算完成）", task.ID, st.N)
			// ★ 2026-12-13 实测：这里原来会**重写 pending**，于是键的 mtime 每轮都被刷新，
			//   滞留判据（键龄 > 预算）永远不成立 —— 无限重派照旧。接管时**不刷新**：
			//   mtime 保持首次开始时刻，作为「无进展」计时起点。
		}

		// 每步新会话（D2/§3.2：同 session 跨步必爆上下文）
		sid := ""
		if useStore != nil {
			title := fmt.Sprintf("%s · 第%d步", task.Description, st.N)
			if se, err := useStore.CreateSession(task.Model, "agent", task.ParentSessionID, title); err != nil {
				log.Printf("⚠️ scheduler: task %s 第 %d 步建会话失败：%v", task.ID, st.N, err)
			} else {
				sid = se.ID
				stepSessions = append(stepSessions, sid)
				// ★ 2026-11-23（UI 对话树）：挂到任务名下 + 记步号 ⇒ 树可查、可按步折叠
				if err := useStore.SetSessionParentTask(sid, task.ID); err != nil {
					log.Printf("⚠️ scheduler: task %s 第 %d 步写 parent_task_id 失败：%v", task.ID, st.N, err)
				}
				if err := useStore.SetSessionStep(sid, st.N); err != nil {
					log.Printf("⚠️ scheduler: task %s 第 %d 步写 step_n 失败：%v", task.ID, st.N, err)
				}
				// ★ 2026-11-21：登记到任务账 —— terminate/暂停 时按会话掐服务端在飞轮
				//   （只掐客户端 ctx 停不住服务端生成，实测 terminate 后会话仍在出消息）
				registerTaskSession(task.ID, sid)
				// ★ GAP-20261209-10/15：把这一步的会话**钉到任务级单树**；钉不上 ⇒ 本任务直接 failed。
				//   ✗ 不许「钉不上就各自建树/落主仓」—— 实测那样会把主仓未提交件写坏。
				if wt := strings.TrimSpace(task.WorktreePath); wt != "" {
					if rerr := RegisterChatWorkdir(sid, wt); rerr != nil {
						msg := fmt.Sprintf("任务 %s 第 %d 步钉树失败 ⇒ 拒跑（写盘不许落主仓）：%v", task.ID, st.N, rerr)
						log.Printf("⛔ scheduler: %s", msg)
						return "failed", false, "", false, fmt.Errorf("%s", msg)
					}
				} else if stepRequireWorktree {
					return "failed", false, "", false, fmt.Errorf("任务 %s 第 %d 步无任务树 ⇒ 拒跑", task.ID, st.N)
				}
			}
		}

		// 步内心跳：防 reclaimStaleRunning（6 分钟）把半截步当死件回收
		hbStop := make(chan struct{})
		go func(p *TaskStep) {
			tk := time.NewTicker(stepHeartbeatEvery)
			defer tk.Stop()
			for {
				select {
				case <-hbStop:
					return
				case now := <-tk.C:
					p.HeartbeatAt = &now
				}
			}
		}(st)

		// ★ G16（2026-11-20 Mr2109 拍板）：改码步的产物 = 仓库里真有改动（两态快照）。
		// 动手前先记下仓内改动集，动手后再取一次比对 —— 模型写段正文不算交付。
		var beforeDirty map[string]string
		var headBefore string
		// ★ GAP-20261209-06：快照取在**会话工作树**（写盘落点），没有树才回落主仓。
		if !stepIsDocStepFor(*st) {
			beforeDirty, _ = repoDirtySet(stepRepoRootForSession(sid))
			// ★ 2026-12-13：连 HEAD 一起记 —— 步末系统自己会提交一次，脏集又变干净，
			//   只看脏集必然误判「无产物」（真任务 6/7 就是这么被判死的）。
			headBefore = repoHead(stepRepoRootForSession(sid))
			// ★ 治本⑥：记本步步级基线（失败回滚/续跑用）
			st.BaseSHA = headBefore
		}
		stepStart := time.Now()
		// ★ 2026-12-13（H1-2）：本步开跑前，确保**上一步**的交接单已落盘（幂等：有就不重写）。
		//   这样注入端一定拿得到；写失败只记日志，不阻断本步。
		if i > 0 {
			ensureHandoffForStep(task, i)
		}
		kind, delivered, content, fw, rerr := run(ctx, sid, task.Model, stepPrompt(task, i))
		close(hbStop)
		// ★ 片4（让路）：轮次边界安全点（本步 run 返回后、结账前）—— 让路请求优先结账回队列
		if yieldAtRoundBoundary(task) {
			reason := yieldSettleTask(task, st.N, "round-boundary")
			log.Printf("🟡 scheduler: task %s 第 %d 步轮次边界让路（%s）⇒ 回候选队列", task.ID, st.N, reason)
			return "yield", false, "", fw, nil
		}
		// ★ GAP-20261209-10：步末把树里的改动提交一次 —— 不提交则下一步的「两态快照」看不出前一步的账，
		//   收尾合流也没有可读的提交面。空改动不产生空提交（CommitTaskWorktree 返回 false）。
		if wt := strings.TrimSpace(task.WorktreePath); wt != "" {
			if submitted, cerr := CommitTaskWorktree(wt, fmt.Sprintf("zerg(%s) 第%d步", task.ID, st.N)); cerr != nil {
				log.Printf("⚠️ scheduler: task %s 第 %d 步提交失败：%v", task.ID, st.N, cerr)
			} else if submitted {
				log.Printf("📌 scheduler: task %s 第 %d 步已提交到任务树", task.ID, st.N)
			}
			// ★ 治本⑥：记本步提交后的 HEAD（续跑把树回滚到最后一个已完成步的 CommitSHA）
			if h := repoHead(wt); h != "" {
				st.CommitSHA = h
			}
		}
		now := time.Now()
		st.HeartbeatAt = &now
		firstWrote = firstWrote || fw
		anyDelivered = anyDelivered || delivered
		if strings.TrimSpace(content) != "" {
			lastContent = content
		}

		// 产物判定（D16：非空才算有产物）
		preSHA := st.ArtifactSHA // 重跑前的基线（D3 用）
		artifact := stepArtifactPath(task.ID, st.N)
		sha, aerr := stepArtifactSHA(artifact)
		// ★ 旧产物不算：重跑时上一轮留下的 step-N.md 会让 sha 非空 ⇒ 直接判有产物。
		// 产物 mtime 必须晚于本步开始时刻（ArtifactFresh），否则按无产物处理。
		if sha != "" && !ArtifactFresh(artifact, stepStart) {
			log.Printf("🕒 scheduler: task %s 第 %d 步产物是旧件（mtime 早于本步开始）⇒ 按无产物处理", task.ID, st.N)
			sha = ""
		}
		// ★ 2026-11-19：模型写不出产物时，由系统落盘。
		// 实测：`zerg fs write --content "多行"` 被工具面拒执（禁用字符：多行），
		// 于是 10 条任务全部"没产物 ⇒ 停步"，而模型正文其实已经写好了。
		// 这不是模型不做，是系统没给它一个能落盘的通道 —— 系统代落盘，内容仍归模型。
		// 改码步是否有真产物（仓库两态对比）；文档步恒真。
		codeOK, codeWhy := stepCodeArtifactOKHead(*st, beforeDirty, headBefore, stepRepoRootForSession(sid))
		if codeWhy != "" {
			// ★ G17：降级放行必须留痕（否则仓不可读时所有步都"有产物"，谁也查不出）
			log.Printf("🟡 scheduler: task %s 第 %d 步 %s", task.ID, st.N, codeWhy)
			st.Degraded = true
			task.Notes = append(task.Notes, fmt.Sprintf("第 %d 步降级：%s", st.N, codeWhy))
		}
		if sha == "" && strings.TrimSpace(content) != "" && codeOK {
			if werr := os.MkdirAll(filepath.Dir(artifact), 0o755); werr == nil {
				body := "<!-- 系统代落盘：模型本轮正文（工具面拒绝了多行 fs write） -->\n\n" + content
				if werr := os.WriteFile(artifact, []byte(body), 0o644); werr == nil {
					log.Printf("💾 scheduler: task %s 第 %d 步产物由系统代写（%d 字）", task.ID, st.N, len([]rune(content)))
					sha, aerr = stepArtifactSHA(artifact)
				}
			}
		}
		if aerr != nil {
			log.Printf("⚠️ scheduler: task %s 第 %d 步产物哈希失败：%v", task.ID, st.N, aerr)
		}

		// ★ 2026-12-13：**末步无判据 ⇒ 继承任务级验收判据**（收口步该干的就是验收）。
		//   实测真任务 6 第 4 步「跑测试验证 TestProbeTTLFromEnv 通过」判据为空 ⇒
		//   改码步无仓库改动 ⇒ 判无产物 ⇒ 任务永远卡在这一步（重派 2 次都死在同一处）。
		if strings.TrimSpace(st.Check) == "" && i == len(task.Steps)-1 {
			if c := lastAcceptanceCheck(task); c != "" {
				st.Check = c
				task.Notes = append(task.Notes, fmt.Sprintf("第 %d 步无判据 ⇒ 继承任务验收判据", st.N))
				log.Printf("🧷 scheduler: task %s 第 %d 步无判据 ⇒ 继承验收判据：%s", task.ID, st.N, truncateRunes(c, 60))
			}
		}
		// ★ 恒真判据（git diff 裸用等）一律当「无判据」——它永远返回 0，测不出没做。
		if strings.TrimSpace(st.Check) != "" && stepCheckVacuous(st.Check) {
			task.Notes = append(task.Notes, "第 "+strconv.Itoa(st.N)+" 步判据恒真（列举类无断言）⇒ 按无判据处理")
			log.Printf("🟡 scheduler: task %s 第 %d 步判据恒真 ⇒ 按无判据降级：%s", task.ID, st.N, truncateRunes(st.Check, 50))
			st.Check = ""
		}
		// ★ 2026-11-19：**判据先于产物** —— 验证型步（只跑 go build/cargo test，不产文件）
		// 不该被判「没产物」。判据 rc=0 就是这步做成了，产物只是旁证。
		// ★ 改码步例外：仓库没改动 ⇒ 判据过也不算完成（否则 `test 1 -eq 1` 这类恒过判据
		// 会让"只写正文"的改码步判 done —— 今晚 4 次假完成就是这么来的）。
		// ★ GAP-20261209-06 同源：写盘落在会话工作树，判据也必须在同一棵树里跑，
		//   否则「改在工作树、判据在主仓」⇒ 步永远判不过。回填一次并持久化到任务账。
		if task.WorktreePath == "" {
			if wt := GetChatSessionWorkdir(sid); wt != "" {
				task.WorktreePath = wt
			}
		}
		// ★ 2026-12-13（实测：三条取证任务第 1/2 步「找配置并取证」被判「改码步无改动 ⇒ 无产物」，
		//   整单废掉）：**中间步只认判据，产物在收口核对**。理由：取证/调查步本来就不改仓库，
		//   而"有没有真交付"由收口的 --deliver 核对（件在盘且非空）兜底，不需要每步都产出文件。
		//   末步仍要求产物，除非任务声明了期望件（由收口统一判）。
		midStep := st.N < len(task.Steps) || len(task.ExpectedFiles) > 0
		if sha == "" && strings.TrimSpace(st.Check) != "" && (codeOK || midStep || stepIsVerifyOnly(*st)) {
			rc, out, cerr := runStepCheckIn(task.WorktreePath, st.Check, stepCheckTimeout)
			if cerr == nil && rc == 0 {
				st.Done = true
				st.Degraded = false
				st.ArtifactSHA = ""
				st.Partial = ""
				// ★ 2026-12-13（治本第二步）：判据过但模型没落件 ⇒ **系统按 trace 代写证据**。
				//   取证步的价值就是"真读到了什么"，这在 trace 里；逼模型再抄一遍只会卡死
				//   （实测意见转化单：168 次只读、0 写盘）。代写只列真跑过的命令与 rc，✗ 不编。
				if ap, asha := writeSystemStepArtifact(task, st.N, st.Check, rc); ap != "" {
					st.ArtifactSHA = asha
					task.Notes = append(task.Notes, "第 "+strconv.Itoa(st.N)+" 步无产物但判据通过 ⇒ 系统代写证据 "+ap)
					log.Printf("🧾 scheduler: task %s 第 %d 步系统代写证据 → %s", task.ID, st.N, ap)
				} else {
					task.Notes = append(task.Notes, "第 "+strconv.Itoa(st.N)+" 步无产物但判据通过（验证型步）")
				}
				log.Printf("✅ scheduler: task %s 第 %d 步无产物但判据过 ⇒ 按判据结算", task.ID, st.N)
				if err := stepKeyFinish(stepKeyRoot(task.ID), key); err != nil {
					log.Printf("⚠️ scheduler: task %s 第 %d 步键落 done 失败：%v", task.ID, st.N, err)
				}
				continue
			}
			_ = out
			_ = cerr
		}
		if sha == "" {
			if !codeOK && !stepIsDocStepFor(*st) && !stepIsVerifyOnly(*st) {
				task.Notes = append(task.Notes, "第 "+strconv.Itoa(st.N)+" 步是改码步但仓库无改动 ⇒ 无产物")
				log.Printf("🚫 scheduler: task %s 第 %d 步改码步仓库无改动 ⇒ 判无产物", task.ID, st.N)
			}
			// ★ 阶梯（Mr2109 2026-11-19 拍）：① 有产出 ⇒ 续跑；② 零产出第 1 次 ⇒ 原样重试；
			//   ③ 零产出第 2 次 ⇒ 细分该步。判定只看事实（本轮正文是否为空），不看模型自述。
			hasPartial := strings.TrimSpace(content) != ""
			if hasPartial {
				st.Partial = truncateRunes(content, 8000)
				st.FailKind = "continue"
				st.FailCount++
				log.Printf("↩️ scheduler: task %s 第 %d 步有产出但未收口 ⇒ 存续跑内容（%d 字），下次接着做",
					task.ID, st.N, len([]rune(content)))
			} else {
				st.FailKind = "empty"
				st.FailCount++
				log.Printf("🕳 scheduler: task %s 第 %d 步零产出（第 %d 次）", task.ID, st.N, st.FailCount)
			}
			stopAt, stopReason = st.N, "产物缺失或为空"
			if rerr != nil && strings.Contains(rerr.Error(), "timeout") {
				st.FailKind = "budget"
			}
			// ③ 零产出的第 2 次起 ⇒ 细分该步（受深度/总步数边界约束）
			if !hasPartial && st.FailCount >= 2 {
				if refined, rferr := s.refineStep(ctx, task, st); rferr != nil {
					log.Printf("⚠️ scheduler: task %s 第 %d 步细分未成：%v（按原步重试）", task.ID, st.N, rferr)
				} else if refined {
					st.FailCount = 0
					stopReason = "该步过重 ⇒ 已细分为子步"
				}
			}
			_ = stepKeyWrite(stepKeyRoot(task.ID), key, StepKeyPending)
			log.Printf("❌ scheduler: task %s 第 %d 步没产物 ⇒ 停在本步（kind=%q）", task.ID, st.N, kind)
			rollbackFailedStepWorktree(task.WorktreePath, headBefore, task.ID, st.N)
			st.CommitSHA = ""
			break
		}

		// 判据（可空：无判据 ⇒ 只能 degraded）
		if strings.TrimSpace(st.Check) == "" {
			st.Done = true
			st.Degraded = true
			st.ArtifactSHA = sha
			log.Printf("🟡 scheduler: task %s 第 %d 步无判据 ⇒ 降级结算（degraded）", task.ID, st.N)
			if err := stepKeyFinish(stepKeyRoot(task.ID), key); err != nil {
				log.Printf("⚠️ scheduler: task %s 第 %d 步键落 done 失败：%v", task.ID, st.N, err)
			}
			continue
		}

		rc, out, cerr := runStepCheckIn(task.WorktreePath, st.Check, stepCheckTimeout)
		switch {
		case errors.Is(cerr, ErrStepCheckBudget):
			st.FailKind = "budget"
			stopAt, stopReason = st.N, "判据超时（归 budget，不计踢数）"
			log.Printf("⏳ scheduler: task %s 第 %d 步判据超时 ⇒ 停在本步", task.ID, st.N)
		case cerr != nil && rc < 0:
			st.FailKind = "exec"
			st.FailCount++
			stopAt, stopReason = st.N, "判据不可执行："+cerr.Error()
		case rc == 8 || rc == 12:
			// ★ 2026-11-19：判据「不可用」不等于「步骤没做」——
			// rc=8 不给结论（如 task diff 缺 workdir）、rc=12 打不到主控（重启窗口/鉴权）——判据侧环境问题。
			// 这类按 degraded 处理：产物有了就认，但账上标明"判据弱"，不冒充真通过。
			st.Done = true
			st.Degraded = true
			st.ArtifactSHA = sha
			log.Printf("🟡 scheduler: task %s 第 %d 步判据不可用（rc=%d）⇒ 降级结算（不踢数）：%s",
				task.ID, st.N, rc, truncateRunes(out, 60))
			_ = stepKeyFinish(stepKeyRoot(task.ID), key)
		case rc == 2:
			// ★ 2026-12-13（病2 治本）：rc=2 原来被并进"判据不可用 ⇒ 降级"，于是
			//   `grep 不存在的文件`（返回 2）被系统当成环境问题放过 ⇒ **真红被吞**（474000 就是这么过的）。
			//   真「拒执」走的是 rc=-1 + 拒执错误（上面 cerr 分支），不是 2。
			//   所以：2 = 命令自身报错 ⇒ 判红，并把输出首行写进证据。
			st.FailKind = "exec"
			st.FailCount++
			stopAt, stopReason = st.N, fmt.Sprintf("判据命令返回 2（命令自身报错）：%s", truncateRunes(out, 80))
			task.Notes = append(task.Notes, fmt.Sprintf("第 %d 步判据 rc=2（命令自身报错）：%s", st.N, truncateRunes(out, 300)))
			log.Printf("❌ scheduler: task %s 第 %d 步判据 rc=2（命令自身报错）⇒ 停：%s",
				task.ID, st.N, truncateRunes(out, 80))
		case rc != 0:
			st.FailKind = "exec"
			st.FailCount++
			stopAt, stopReason = st.N, fmt.Sprintf("判据不通过（rc=%d）", rc)
			task.Notes = append(task.Notes, fmt.Sprintf("第 %d 步判据未过（rc=%d）：%s", st.N, rc, truncateRunes(out, 400)))
			log.Printf("❌ scheduler: task %s 第 %d 步判据 rc=%d ⇒ 停（输出前 80 字：%s）",
				task.ID, st.N, rc, truncateRunes(out, 80))
		default:
			st.Done = true
			st.Degraded = false
			st.Partial = "" // 通过即清空续跑内容
			// D3：重跑后产物变了 ⇒ 下游全作废（哈希不变则保留，不白跑）
			if preSHA != "" && sha != preSHA {
				if cleared := invalidateStaleDownstream(task, st.N); cleared > 0 {
					log.Printf("🧹 scheduler: task %s 第 %d 步产物已变（%s→%s）⇒ 作废下游 %d 步",
						task.ID, st.N, preSHA[:8], sha[:8], cleared)
				}
			}
			st.ArtifactSHA = sha
			if err := stepKeyFinish(stepKeyRoot(task.ID), key); err != nil {
				log.Printf("⚠️ scheduler: task %s 第 %d 步键落 done 失败：%v", task.ID, st.N, err)
			}
			log.Printf("✅ scheduler: task %s 第 %d 步通过（rc=0 · sha=%s）", task.ID, st.N, sha[:8])
		}
		// ★ 2026-12-13（F-1 报告靠账渲染）：每步结束**立刻写证据**（rc + 命令 + 输出首行）。
		//   实测：done=true 但 evidence=null ⇒ 报告渲染判「锚点 0<3」拒渲染，压根出不了报告。
		st.Evidence = fmt.Sprintf("cmd=%s · rc=%d · %s", strings.TrimSpace(st.Check), rc, truncateRunes(strings.TrimSpace(out), 80))
		// ★ 账本两态都记：通过 ok=true；失败/降级 ok=false（✗ 只记成功 —— 失败任务更需要事实）。
		if !ledgerDone[st.N] {
			if err := appendTaskRunStep(task.ID, taskRunRow{
				Step: st.N, OK: st.Done && !st.Degraded, SHA: st.ArtifactSHA, FP: StepFingerprint(*st),
			}); err != nil {
				log.Printf("⚠️ scheduler: task %s 第 %d 步跑账本落盘失败：%v", task.ID, st.N, err)
			} else {
				ledgerDone[st.N] = true
			}
		}
		if stopAt != 0 {
			if stopAt == st.N {
				rollbackFailedStepWorktree(task.WorktreePath, headBefore, task.ID, st.N)
				st.CommitSHA = ""
			}
			break
		}
	}

	if len(stepSessions) > 0 {
		task.StepSessions = append(task.StepSessions, stepSessions...)
	}
	task.DegradedSteps = 0
	for _, st := range task.Steps {
		if st.Degraded {
			task.DegradedSteps++
		}
	}
	if stopAt != 0 {
		task.StopStep = stopAt
		task.Notes = append(task.Notes, fmt.Sprintf("停在第 %d 步：%s", stopAt, stopReason))
		// partial ⇒ chatExitToTaskStatus 映射到 waiting_retry
		sweepTaskSuggestions(task, lastContent)
		return "partial", false, lastContent, firstWrote, nil
	}
	// 全过 ⇒ 清掉上一轮留下的停步标记与失败分类（否则账本一直显示"停在第3步"）
	task.StopStep = 0
	// 空壳步不算"没做完"：把它们标 done，让收口闸按真步判定
	for i := range task.Steps {
		if strings.TrimSpace(task.Steps[i].Label()) == "" && strings.TrimSpace(task.Steps[i].Check) == "" {
			task.Steps[i].Done = true
		}
	}
	for i := range task.Steps {
		task.Steps[i].FailKind = ""
	}
	if n := len(task.Steps); n > 0 && task.Steps[n-1].Degraded {
		task.TailDegraded = true
	}
	// ★ 2026-12-13（实测 T9/T10 空壳交付）：收口前核对**期望交付件** —— 声明的件必须真实存在且有提交。
	//   实测：T10 只往匿名 struct 加了一个从不赋值的字段、T9 只删了一行重复代码，判据照样过。
	if miss := missingDeliverables(task); len(miss) > 0 {
		task.Notes = append(task.Notes, "期望交付件缺失："+strings.Join(miss, "；"))
		log.Printf("🚫 scheduler: task %s 期望交付件缺失 ⇒ 不算交付：%s", task.ID, strings.Join(miss, "；"))
		sweepTaskSuggestions(task, lastContent)
		return "partial", false, lastContent, firstWrote, nil
	}
	// ★ 2026-12-13（病4 治本）：全步过之后，在**任务树**里跑一次 `go build ./...`。
	//   实测 474000：在 internal/gateway 下写了 package api 的测试文件，各步判据"通过"，
	//   整树根本编不过 ⇒ 结构性坏件。口径：编不过不许当交付（partial，交人工/重派）。
	if wt := strings.TrimSpace(task.WorktreePath); wt != "" {
		if rc, out, err := runStepCheckIn(filepath.Join(wt, "core"), "go build ./...", 240*time.Second); err != nil || rc != 0 {
			task.Notes = append(task.Notes, "整树 go build 失败："+truncateRunes(out, 300))
			log.Printf("❌ scheduler: task %s 全步过但**整树 go build 失败**（rc=%d）⇒ 判 partial：%s",
				task.ID, rc, truncateRunes(out, 120))
			sweepTaskSuggestions(task, lastContent)
			return "partial", false, lastContent, firstWrote, nil
		}
	}
	sweepTaskSuggestions(task, lastContent)
	return "natural", true, lastContent, firstWrote, nil
}

// writeStepReportIfNeeded —— 末步汇总校验：report.md 必须存在且非空（D10 闸）。
func writeStepReportIfNeeded(task *Task) bool {
	p := filepath.Join(taskWorkRoot(), task.ID, chatTaskReportName)
	fi, err := os.Stat(p)
	if err != nil || fi.IsDir() || fi.Size() == 0 {
		return false
	}
	return true
}

// itoaBanner —— 供日志用的小工具（避免多处 strconv 引用混乱）。
func itoaBanner(n int) string { return strconv.Itoa(n) }
