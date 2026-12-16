package main

// plan_run.go —— 计划件**执行段**（L1-T4b）：六道门，一道不过就一步不跑。
//
// 病：机检（plan_check.go）只说「这份计划像不像样」，验签（family_approval.go）只说「这枚批是不是真的」，
// 一次性账（plan_ledger.go）只说「用过没有」，陈旧校验（plan_stale.go）只说「件还对不对」，回执
// （plan_receipt.go）只提供形状 —— 五件各自都硬，**合起来却没人负责**：谁先谁后、哪一门不过要停在哪、
// 停下之后「哪些步真跑了」怎么记账，此前一处都没有。于是「照着计划做」仍然是人手一路走一路猜。
//
// 治法（本件只做**编排**，判据一件不重写 —— 全部调现成函数；括号里是那条判据的出处）：
//
//	① 机检  planCheckLoad ＋ planCheckFindings（plan_check.go）—— 十九条任一判红 ⇒ rc=2，一步不跑；
//	② 验签  approvalVerifyPlan（family_approval.go）—— 不过 ⇒ rc=2；
//	③ 陈旧  planStaleCheck（plan_stale.go）—— 任一件已变 / 已不存在 ⇒ rc=2，一步不跑，**账一格不动**；
//	④ 消费  planLedgerConsume（plan_ledger.go）—— already=true ⇒ rc=2「此计划已消费」；
//	⑤ 执行  逐步跑 `cmd`（/bin/sh -c），rc 与 `expect_rc` 不等 ⇒ 停，本步记 partial；
//	⑥ 自检  逐步跑 `check_cmd`（有才跑），rc 与 `check_expect_rc` 不等 ⇒ 停，本步记 partial；
//	⑦ 回执  三段 done / partial / not_run（plan_receipt.go）—— 守恒通过才落盘。
//
// ★ ③ 必须排在 ④ 之前：一枚批只对「一次动手机会」。件飘了（③ 陈旧）本来一步都不许跑 —— 若先记账，
// 一份**根本不该跑**的计划倒把签名吃掉了：把件改回去也不再能跑，人只剩「重出新计划重批」一条路，
// 而账上留下的「此计划已消费」还谎称「跑过了」。先判陈旧 ⇒ 签名留着，件修好即能接着跑。
//
// ★ 「已消费」压在「已陈旧」之上（③ 不过时先只读看账）：同一枚批已经兑现过一遍，再拿它来跑
// （此时件往往已被上一次动手改过）必须报「已消费」—— ✗ 让「件陈了」盖住「已经跑过一遍」。
//
// 边界（照实）：
//   - 只新建本件与 plan_run_test.go：✗ 不碰 family_fusion.go / family_approval.go / cmdtable_* / main.go；
//   - 件形按 plan_check.go 那三种读（包封 / 裸计划对象 / 裸步数组）；执行侧另用**本件自有**视图，
//     只为多读两格：`id`（给回执当步名）、`check_cmd`/`check_expect_rc`（第 ⑥ 门要用）；
//   - 陈旧那门的件清单取两份快照的并集：件级 `snapshot` 与每步 `preconditions.snapshot` 里**带 sha256
//     的对象**（即 planStaleEntry 的形）。产侧 `zerg plan --out` 写的是 `{target,expect}`（expect 里是
//     真 sha256）⇒ 本件把三形归一到 planStaleEntry（见 planRunSnapEntry.planStale）。
//     一条都没有 ⇒ planStaleCheck 自己就拒（「没有可核的件」✗ 不许当「全都对」）⇒ rc=2；
//   - `--dry-run`：四门**真判**（消费那一门只**看账**、不记账 ⇒ 不建锁件、不追加行），✗ 不跑任何步、
//     ✗ 不消费签名、✗ 不落回执；
//   - 退码两档分明：四门任一不过 ⇒ 2（不给结论）；动手之后对不上 ⇒ 1（跑起来了，但没照计划落）。

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const planRunUsage = "zerg plan run <件> --sig <批件> [--dry-run]"

// planRunExitShellUnavailable —— 默认执行器的**兜底退码**：`/bin/sh` 起不动（✗ ExitError ⇒ 命令找不到）。
//
// 值照搬 shell 惯例 `127`（command-not-found）⇒ **行为零变更**；它不进 `expect_rc` 闭集
// ⇒ 第 ⑤ 门当场判「不符」并停步，✗ 落成「成功」。
// ★ 属**底层壳件自有码空间**：命令面真源退码表 = `core/cmd/zerg/exitcodes.go` 的 `exitcodeTable`（只收 3–63 自留区；`127` 不占号、不入表）。
// ⇒ 本件按同族先例写成具名常量，✗ 写裸数字（门⑪ T3）；先例 = `deploy_launch.go`/`dplRCSSHAbsent` · `pack_release.go`/`prExitSpawnFail`。
const planRunExitShellUnavailable = 127

// planRunExitTimeout —— 本步执行超时（`cmd` 或 `check_cmd` 跑过墙钟上限）的专属退码。
// 为什么不复用 127：127 的语义是「起不动」；超时是「跑了但没跑完」，两者要能分开读。
// 124 沿用 coreutils `timeout` 的惯例；它不在任何 expect_rc 闭集里 ⇒ 步必判不符、当场停。
const planRunExitTimeout = 124

// planRunDefaultStepTimeout —— 单步默认墙钟（0=不限；调用方可显式覆盖）。
// 缺口（2026-12-09 实测）：`plan_run` 原来用 `exec.Command` 裸跑，`check_cmd` 一旦卡住
// （等 stdin / 死循环 / 网络挂死）⇒ **整条计划永远不返回**，任务侧只能靠 1800s 墙钟兜底。
const planRunDefaultStepTimeout = 300 * time.Second

// planRunExecFunc —— 「跑一条 shell 命令、交回退码」的全部契约（单测换掉它 ⇒ 不打真命令）。
type planRunExecFunc func(cmd string, stdout, stderr io.Writer) int

// planRunOpts —— 执行段的旋钮与**三个注入点**（零值 ⇒ 全走真路径：验签 / 记账 / 真 shell）。
//
// 注入点是本件的测试面，不是旁路：生产调用方一个字都不填 ⇒ 走的就是 ②③⑤⑥ 那三门。
type planRunOpts struct {
	DryRun  bool
	Stdout  io.Writer
	Stderr  io.Writer
	Verify  func(planPath, sigPath string) error
	Consume func(planID, revision string, allowResume bool, sigSHA, approver, fpr string) (already bool, err error)
	Exec    planRunExecFunc
}

// planRunStep —— 执行侧的步视图（本件自有 · ✗ 借 planDoc：那结构另有其在改的一路）。
type planRunStep struct {
	ID            string `json:"id"`
	Step          *int   `json:"step"`
	Cmd           string `json:"cmd"`
	ExpectRC      *int   `json:"expect_rc"`
	CheckCmd      string `json:"check_cmd"`
	CheckExpectRC *int   `json:"check_expect_rc"`
	// Outputs —— T4 产物契约：本步声明要产出的东西（path + 一种校验）。
	// 复用 plan_check.go 的同名类型（同一包 · 一件两处读，✗ 各写一套）。
	Outputs map[string]planCheckOutput `json:"outputs"`
}

// planRunDoc —— 执行侧的件视图（包封 `items` 里那枚 / 裸计划对象 / 裸步数组，三形都收）。
type planRunDoc struct {
	PlanID string        `json:"plan_id"`
	Steps  []planRunStep `json:"steps"`
	Items  []planRunDoc  `json:"items"`
	// 版本位（T5）：消费账的键是 (plan_id, revision) —— 没有它，r1 与 r2 会互相顶替。
	Revision    string `json:"revision"`
	SigRevision string `json:"sig_revision"`
	// 审查要求（T6b）：在已签件里声明 ⇒ 必须有审查件才许动手。
	RequireReview bool `json:"require_review,omitempty"`
}

// planRunLoad —— 与 plan_check.go 同一套件形归一（包封取 items[0]；裸数组无 plan_id）。
func planRunLoad(b []byte) (planRunDoc, error) {
	trim := strings.TrimSpace(string(b))
	if trim == "" {
		return planRunDoc{}, errors.New("件是空的（0 字节 / 只有空白）")
	}
	if strings.HasPrefix(trim, "[") {
		var steps []planRunStep
		if err := json.Unmarshal([]byte(trim), &steps); err != nil {
			return planRunDoc{}, err
		}
		return planRunDoc{Steps: steps}, nil
	}
	var doc planRunDoc
	if err := json.Unmarshal([]byte(trim), &doc); err != nil {
		return planRunDoc{}, err
	}
	if len(doc.Steps) == 0 && len(doc.Items) > 0 {
		doc = doc.Items[0]
	}
	return doc, nil
}

// planRunSnapEntry —— 快照的一条，**三形都收**：夹具/老件的 `{path,sha256}` · 产侧
// `zerg plan --out` 写的 `{target,expect}` · 简写 `{ref,expect}`。
//
// 为什么要在执行侧收三种形：产侧按 `plan check` 的口径把落点写成 `target`（`kind:名字`），
// 摘要写进 `expect`（那是第 13 条判「占位符」的那一格）；而陈旧判据 `planStaleCheck` 吃的是
// `planStaleEntry{path,sha256}`。两侧口径不同 ⇒ 这一层归一，**判据一个字不改**。
type planRunSnapEntry struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Target string `json:"target"`
	Ref    string `json:"ref"`
	Expect string `json:"expect"`
}

// planRunSnapPath —— 落点的**可读路径**：`kind:名字` 取冒号后那段（与产侧 `planStepSnapPath`
// 同一口径；`core:core/x.go` ⇒ `core/x.go`，绝对路径原样）。
func planRunSnapPath(t string) string {
	t = strings.TrimSpace(t)
	if t == "" {
		return ""
	}
	if _, tail, ok := strings.Cut(t, ":"); ok && strings.TrimSpace(tail) != "" {
		return filepath.Clean(strings.TrimSpace(tail))
	}
	return filepath.Clean(t)
}

// planStale —— 归一成 `planStaleEntry` 的形：路径取 path > target > ref，摘要取 sha256 > expect。
// 两格都空 ⇒ 交回空值，让 `planStaleCheck` 自己判「缺 path / 缺 sha256」（fail-closed，✗ 在这层兜）。
func (e planRunSnapEntry) planStale() planStaleEntry {
	p := strings.TrimSpace(e.Path)
	if p == "" {
		p = planRunSnapPath(e.Target)
	}
	if p == "" {
		p = strings.TrimSpace(e.Ref)
	}
	sum := strings.TrimSpace(e.SHA256)
	if sum == "" {
		sum = strings.TrimSpace(e.Expect)
	}
	return planStaleEntry{Path: p, SHA256: sum}
}

// planRunStaleView —— 只为**收快照**的递归视图（✗ 判陈旧：那是 planStaleCheck 的事）。
type planRunStaleView struct {
	Snapshot      []planRunSnapEntry `json:"snapshot"`
	Items         []planRunStaleView `json:"items"`
	Steps         []planRunStaleView `json:"steps"`
	Preconditions json.RawMessage    `json:"preconditions"`
}

// planRunStalePreconditionSnaps —— `preconditions` **两形都收**：对象（`{"snapshot":[…]}`）
// 与数组（`[{"ref":…,"expect":…}]` · 产侧 `zerg plan` 写的就是后一形）。
// 旧视图把这一格钉成对象 ⇒ 产侧真件一到 ③ 就整件读不出（"cannot unmarshal array into …"），
// 四门永远过不去；这里只放宽读形，✗ 不改陈旧判据一个字（判据仍是 planStaleCheck）。
func planRunStalePreconditionSnaps(raw json.RawMessage) []planRunSnapEntry {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var one planRunStaleView
	if err := json.Unmarshal(raw, &one); err == nil {
		return one.Snapshot
	}
	var many []planRunStaleView
	if err := json.Unmarshal(raw, &many); err == nil {
		var out []planRunSnapEntry
		for _, v := range many {
			out = append(out, v.Snapshot...)
		}
		return out
	}
	return nil
}

// planRunStaleCollect —— 递归收快照条目（件级 ＋ 每步 preconditions）。原样去重（同路同摘要只留一条）。
func planRunStaleCollect(v planRunStaleView, out *[]planStaleEntry, seen map[string]bool) {
	add := func(es []planRunSnapEntry) {
		for _, raw := range es {
			e := raw.planStale()
			key := strings.TrimSpace(e.Path) + "\x00" + strings.ToLower(strings.TrimSpace(e.SHA256))
			if seen[key] {
				continue
			}
			seen[key] = true
			*out = append(*out, e)
		}
	}
	add(v.Snapshot)
	add(planRunStalePreconditionSnaps(v.Preconditions))
	for _, it := range v.Items {
		planRunStaleCollect(it, out, seen)
	}
	for _, st := range v.Steps {
		planRunStaleCollect(st, out, seen)
	}
}

// planRunSnapshotOf —— 从件字节里收出**全部**快照条目（空 ⇒ 空切片，交给 planStaleCheck 去拒）。
func planRunSnapshotOf(b []byte) ([]planStaleEntry, error) {
	trim := strings.TrimSpace(string(b))
	if strings.HasPrefix(trim, "[") {
		// 裸步数组：只有步内 preconditions 这一处来源。
		var steps []planRunStaleView
		if err := json.Unmarshal([]byte(trim), &steps); err != nil {
			return nil, err
		}
		out := make([]planStaleEntry, 0, 4)
		seen := map[string]bool{}
		for _, s := range steps {
			planRunStaleCollect(s, &out, seen)
		}
		return out, nil
	}
	var v planRunStaleView
	if err := json.Unmarshal([]byte(trim), &v); err != nil {
		return nil, err
	}
	out := make([]planStaleEntry, 0, 4)
	planRunStaleCollect(v, &out, map[string]bool{})
	return out, nil
}

// planRunApprovalMetaView —— 只读两格（批者 / 指纹）给一次性账当「手里的票据」指纹。
type planRunApprovalMetaView struct {
	Approval *struct {
		By  string `json:"by"`
		FPR string `json:"fpr"`
	} `json:"approval"`
	Items []struct {
		Approval *struct {
			By  string `json:"by"`
			FPR string `json:"fpr"`
		} `json:"approval"`
	} `json:"items"`
}

// planRunApprovalMeta —— 件里批块的两格（包封形状取 items[0]）；缺 ⇒ 空串（账上留空，✗ 现编）。
func planRunApprovalMeta(b []byte) (approver, fpr string) {
	var v planRunApprovalMetaView
	if json.Unmarshal(b, &v) != nil {
		return "", ""
	}
	blk := v.Approval
	if blk == nil && len(v.Items) > 0 {
		blk = v.Items[0].Approval
	}
	if blk == nil {
		return "", ""
	}
	return strings.TrimSpace(blk.By), strings.TrimSpace(blk.FPR)
}

// planRunFileSHA —— 一件的 sha256（给一次性账记 `sig_sha`：批件的字节指纹）。
func planRunFileSHA(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// planRunLedgerSeen —— 账上有没有这份计划（**只读**：✗ 取锁 —— 取锁会建 `.lock` 件，干跑就不零落件了）。
func planRunLedgerSeen(planID string) (bool, error) {
	path := planLedgerPath()
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	recs, err := planLedgerReadAll(path)
	if err != nil {
		return false, err
	}
	for _, r := range recs {
		if r.PlanID == planID {
			return true, nil
		}
	}
	return false, nil
}

// planRunStepID —— 回执里的步名：件里给了 `id` 就用它，否则 `S<步号>`（✗ 留空 —— 回执拒空 id）。
func planRunStepID(s planRunStep, n int) string {
	if v := strings.TrimSpace(s.ID); v != "" {
		return v
	}
	return "S" + strconv.Itoa(n)
}

// planRunExecShell —— 默认执行器：`/bin/sh -c <cmd>`，子进程的 stdout/stderr 直通调用方。
// 起不动（找不到 sh）⇒ `planRunExitShellUnavailable`(127)（不进 expect_rc 闭集 ⇒ 第 ⑤ 门当场判不符，✗ 落成「成功」）。
func planRunExecShell(cmd string, stdout, stderr io.Writer) int {
	return planRunExecShellTimeout(cmd, 0, stdout, stderr)
}

// planRunExecShellTimeout —— 同上，带单步墙钟（timeout<=0 ⇒ planRunDefaultStepTimeout）。
// 超时 ⇒ 杀进程组写一行说明、返 planRunExitTimeout(124)；这条退码不在 expect_rc 闭集 ⇒ 步当场判不符。
func planRunExecShellTimeout(cmd string, timeout time.Duration, stdout, stderr io.Writer) int {
	if timeout <= 0 {
		timeout = planRunDefaultStepTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	c := exec.CommandContext(ctx, "/bin/sh", "-c", cmd)
	c.Stdout = stdout
	c.Stderr = stderr
	// ★ 超时只杀 /bin/sh 不够：`sh -c` 的子进程（go test / sleep）会成孤儿继续跑。
	//   Setpgid + 杀整个进程组 ⇒ 「一步卡死」真能收干净。
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error {
		if c.Process == nil {
			return nil
		}
		return syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
	}
	err := c.Run()
	if err == nil {
		return exitOK
	}
	if ctx.Err() == context.DeadlineExceeded {
		fmt.Fprintf(stderr, "（超时 %s：%s）\n", timeout, truncateDisplay(cmd, 60))
		return planRunExitTimeout
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	fmt.Fprintf(stderr, "（起不动：%v）\n", err)
	return planRunExitShellUnavailable
}

// planRunReject —— 四门任一不过的**唯一**出口：点名是哪一门、为什么、以及「一步不跑」。
// 具名错（`approvalErr`）顺带印出机器读的 `detail` —— 人面读句，脚本读码，✗ 让人从散文里抠码。
func planRunReject(stderr io.Writer, gate string, err error) int {
	detail := ""
	var ae *approvalErr
	if errors.As(err, &ae) && strings.TrimSpace(ae.Detail) != "" {
		detail = "（detail=" + ae.Detail + "）"
	}
	fmt.Fprintf(stderr, "✗ %s：%v%s ⇒ 一步不跑（rc=2）\n", gate, err, detail)
	return exitUsage
}

// planRunAlreadyMsg —— 「已消费」那半句（一处措辞，两条出口共用：③ 只看账那处与 ④ 真记账那处）。
const planRunAlreadyMsg = "此计划已消费（同一枚批只能兑现一次 —— 要再跑请重出新计划重批）"

// planRunStaleOrConsumed —— ③ 陈旧不过时的出口：先**只读**看账，已消费就报「已消费」。
//
// 为什么已消费优先：同一枚批兑现过一遍之后再拿它来跑（此时件往往已被上一次动手改过），
// 症状既像「重复执行」又像「件陈了」；报「已陈旧」会把「已经跑过一遍」这件更要紧的事盖住。
// 只读 ⇒ 这一门照样零副作用（✗ 取锁、✗ 追行）。
func planRunStaleOrConsumed(stderr io.Writer, planID string, err error) int {
	seen, lerr := planRunLedgerSeen(planID)
	if lerr != nil {
		return planRunReject(stderr, "③ 陈旧", fmt.Errorf("%v（且一次性账读不出来，判不了是否已消费：%v）", err, lerr))
	}
	if seen {
		return planRunReject(stderr, "④ 消费", errors.New(planRunAlreadyMsg))
	}
	return planRunReject(stderr, "③ 陈旧", err)
}

// planRun —— 执行一份已批计划。返回退码（0 全绿 / 1 动手后不符 / 2 四门拦下）。
//
// 门序即上文六条（① 机检 → ② 验签 → ③ 陈旧 → ④ 消费 → ⑤ 逐步执行 → ⑥ 逐步自检 → ⑦ 回执）。
func planRun(planPath, sigPath string, opts planRunOpts) int {
	stdout, stderr := opts.Stdout, opts.Stderr
	if stdout == nil {
		stdout = os.Stdout
	}
	if stderr == nil {
		stderr = os.Stderr
	}
	verify := opts.Verify
	if verify == nil {
		verify = approvalVerifyPlan
	}
	consume := opts.Consume
	if consume == nil {
		consume = planLedgerConsume
	}
	execFn := opts.Exec
	if execFn == nil {
		execFn = planRunExecShell
	}

	// ① 机检：调 plan_check.go 的现成判据（✗ 在本件重写十九条）。
	raw, err := os.ReadFile(planPath)
	if err != nil {
		return planRunReject(stderr, "① 机检", fmt.Errorf("意图件 %q 读不出来：%v", planPath, err))
	}
	chkDoc, err := planCheckLoad(raw)
	if err != nil {
		return planRunReject(stderr, "① 机检", fmt.Errorf("意图件 %q 不是合法 JSON：%v", planPath, err))
	}
	if findings := planCheckFindings(chkDoc, planCommandRoots()); len(findings) > 0 {
		for _, f := range findings {
			fmt.Fprintf(stderr, "  %s\n", f.line())
		}
		return planRunReject(stderr, "① 机检", fmt.Errorf("%s条检查 %d 处判红（首处：%s）", planCheckCountText(len(planCheckRules)), len(findings), findings[0].line()))
	}
	doc, err := planRunLoad(raw)
	if err != nil {
		return planRunReject(stderr, "① 机检", fmt.Errorf("执行视图读不出来：%v", err))
	}
	planID := strings.TrimSpace(chkDoc.PlanID)
	if planID == "" {
		return planRunReject(stderr, "① 机检", errors.New("plan_id 为空（机检应已拦）"))
	}
	fmt.Fprintf(stdout, "件：%s · plan_id=%s · 步数 %d%s\n", planPath, planID, len(doc.Steps), planRunMode(opts.DryRun))

	// ② 签（可选）+ 审查（写面硬前置）—— 2026-11-10 人拍板：复合任务取消「人签」硬前置。
	//
	// 为什么取消：人签把「掰碎做」卡成「每个复合任务一次人签」，与「让系统自己工作」相悖。
	// 替代的不是拆门，而是一道**机器**闸：写面计划（任一步 effect=write）必须有 verdict=approve
	// 的审查件，且 input_digest 对得上喂料件（planReviewGate 内判）—— 模型审模型、不经人，也不是自证。
	// 签仍可给：给了就照旧验、照旧记 sig_sha / 批者，只是不再必经。
	revision := strings.TrimSpace(doc.SigRevision)
	if revision == "" {
		revision = strings.TrimSpace(doc.Revision)
	}
	hasWrite := false
	for _, s := range chkDoc.Steps {
		if strings.EqualFold(strings.TrimSpace(s.Effect), "write") {
			hasWrite = true
			break
		}
	}

	sigSHA := ""
	approver, fpr := planRunApprovalMeta(raw)
	if _, statErr := os.Stat(sigPath); statErr == nil {
		if verr := verify(planPath, sigPath); verr != nil {
			return planRunReject(stderr, "② 验签", verr)
		}
		s2, sErr := planRunFileSHA(sigPath)
		if sErr != nil {
			return planRunReject(stderr, "② 验签", fmt.Errorf("批件 %s 读不出来（算不出 sig_sha）：%v", sigPath, sErr))
		}
		sigSHA = s2
	}
	if approver == "" {
		approver = "—"
	}
	if fpr == "" {
		fpr = "—"
	}
	needReview := doc.RequireReview || hasWrite
	if why, _ := planReviewGate(planID, revision, needReview); why != "" {
		return planRunReject(stderr, "② 审查", errors.New(why))
	}
	sigText := "无批件（2026-11-10 起不再是硬前置）"
	if sigSHA != "" {
		sigText = fmt.Sprintf("过（批者 %s · fpr %s · sig_sha %s）", approver, fpr, planLedgerSHA16(sigSHA))
	}
	reviewText := "未要求（本件无写面步 · 未声明 require_review）"
	if needReview {
		reviewText = "过（approve 审查件齐 · 见 plan-reviews）"
	}
	fmt.Fprintf(stdout, "① 机检：%s条全过（0 处判红）\n② 验签：%s\n② 审查：%s\n",
		planCheckCountText(len(planCheckRules)), sigText, reviewText)

	// ③ 陈旧：逐件现算 sha256 —— 先判件还对不对，**再**谈账。不过 ⇒ 一步不跑，且账上一个字节都不写
	// （✗ 让一次陈旧吃掉那枚批：件修好就该还能跑）。
	snap, err := planRunSnapshotOf(raw)
	if err != nil {
		// 快照读不出来也算这一门不过 —— 同样先看账（已消费优先，见下）。
		return planRunStaleOrConsumed(stderr, planID, fmt.Errorf("快照读不出来：%v", err))
	}
	if len(snap) == 0 && !hasWrite {
		// ★ 2026-11-10 台账第 1 行（真实计划撞出来的）：只读计划没有落点、也就没有可核的快照。
		// 陈旧门的语义是「核落点有没有被人改过」—— 对只读步它**不适用**；
		// 拒跑只是把「范围未定义」当成了「不安全」。写面计划仍然 fail-closed（见下）。
		fmt.Fprintf(stdout, "③ 陈旧：不适用（无写面步 · 未声明快照 ⇒ 无落点可核）\n")
	} else {
		if err := planStaleCheck(snap); err != nil {
			return planRunStaleOrConsumed(stderr, planID, err)
		}
		fmt.Fprintf(stdout, "③ 陈旧：%d 件全相符（现算 sha256）\n", len(snap))
	}

	// ④ 消费：真跑 ⇒ 记账（首次 / 续跑两种）；干跑 ⇒ 只看账（✗ 不追加、✗ 不建锁件）。
	//
	// ★ T5a：键是 (plan_id, revision)；同键已消费时，只有「回执未收口」（还有 not_run/partial）
	// 才允许按 kind=resume 再记一行 —— 全 done 之后再跑就是重放，拒。
	// 版本位（T5）已在 ② 之前算好（审查闸也要用同一版）；此处只取续跑判定。
	resumable := planReceiptResumable(planID, revision)

	if opts.DryRun {
		seen, err := planRunLedgerSeen(planID)
		if err != nil {
			return planRunReject(stderr, "④ 消费", fmt.Errorf("一次性账读不出来：%v", err))
		}
		if seen && resumable {
			fmt.Fprintf(stdout, "④ 消费：账上已有此 plan，但回执未收口（还有 not_run/partial）⇒ 真跑会按**续跑**记账\n")
		} else if seen {
			fmt.Fprintf(stdout, "④ 消费：账上**已有**这份计划（真跑会在此拒：此计划已消费）\n")
			return planRunReject(stderr, "④ 消费", errors.New("此计划已消费（干跑只报不记；本次未追加任何行）"))
		} else {
			fmt.Fprintf(stdout, "④ 消费：账上未见此 plan（真跑会在此记一行；本次未消费）\n")
		}
	} else {
		already, err := consume(planID, revision, resumable, sigSHA, approver, fpr)
		if err != nil {
			return planRunReject(stderr, "④ 消费", fmt.Errorf("记账失败：%v", err))
		}
		if already {
			return planRunReject(stderr, "④ 消费", errors.New(planRunAlreadyMsg))
		}
		if resumable {
			fmt.Fprintf(stdout, "④ 消费：续跑（plan-ledger 已记 1 行 · kind=resume）\n")
		} else {
			fmt.Fprintf(stdout, "④ 消费：首次（plan-ledger 已记 1 行）\n")
		}
	}

	if opts.DryRun {
		return planRunDryVerdict(stdout, stderr, doc)
	}

	// ⑤⑥ 逐步执行：命令 → 期望码；自检 → 自检期望码。不等即停（本步 partial，其后 not_run）。
	//
	// ★ 2026-11-09 T1（过程账）：起稿就把**全部步登记为 not_run** 并立即落盘，此后每推进
	// 一步由 planRunReceiptAdd 再落一次 ⇒ 崩在任意一步，盘上的回执都是真实进度。
	// ★ 2026-11-09 T2（续跑）：先抢执行级锁，再读回旧回执 —— 有回执就接着跑，没回执才起稿。
	ids := make([]string, 0, len(doc.Steps))
	for i := range doc.Steps {
		n := i + 1
		if doc.Steps[i].Step != nil {
			n = *doc.Steps[i].Step
		}
		ids = append(ids, planRunStepID(doc.Steps[i], n))
	}

	// 执行级锁：同一 plan 同时只许一路真跑（回执锁只护落盘，挡不住两路同时执行）。
	runLock, lerr := planReceiptRunLock(planID, revision)
	if lerr != nil {
		return planRunReject(stderr, "⑤ 执行", lerr)
	}
	defer planLedgerUnlock(runLock)

	prevRcpt, perr := planReceiptLoad(planID, revision)
	if perr != nil {
		// 回执读不出来 ⇒ ✗ 当成「没跑过」（那会把已执行过的步再跑一遍）。
		return planRunReject(stderr, "⑤ 执行", fmt.Errorf("过程账读不出来：%v", perr))
	}
	rcpt := prevRcpt
	if rcpt != nil {
		if !planReceiptSameSteps(rcpt, ids) {
			return planRunReject(stderr, "⑤ 执行", errors.New("现有过程账与本次计划的步对不上（计划被改过 / 回执串了另一份）⇒ 拒绝续跑"))
		}
		if rcpt.Running != nil {
			crashID := rcpt.Running.ID
			rcpt.Running = nil
			if err := planReceiptMark(rcpt, crashID, planReceiptPartial,
				"上次运行崩在此步（结果未确认 · 副作用可能已发生）"); err != nil {
				return planRunReject(stderr, "⑤ 执行", err)
			}
			if _, serr := planReceiptSave(rcpt); serr != nil {
				fmt.Fprintf(stderr, "✗ 崩溃步落账失败：%v\n", serr)
				return exitFail
			}
			fmt.Fprintf(stdout, "⑤ 续跑：步 %q 上次崩在执行中 ⇒ 记 partial，停手待判（✗ 自动重跑）\n", crashID)
			fmt.Fprintf(stderr, "✗ 上次执行崩在步 %q：命令可能已生效，不自动重跑 —— 请人判后再续\n", crashID)
			return exitFail
		}
		fmt.Fprintf(stdout, "⑤ 续跑：读回过程账（done %d · partial %d · not_run %d）\n",
			len(rcpt.Done), len(rcpt.Partial), len(rcpt.NotRun))
	} else {
		var rerr error
		rcpt, rerr = planReceiptNewProgress(planID, revision, ids)
		if rerr != nil {
			return planRunReject(stderr, "⑤ 执行", rerr)
		}
		if _, serr := planReceiptSave(rcpt); serr != nil {
			fmt.Fprintf(stderr, "✗ 过程账起稿落盘失败：%v ⇒ 不跑（没有过程账就不开工）\n", serr)
			return exitFail
		}
	}
	stopped := -1
	for i := range doc.Steps {
		s := doc.Steps[i]
		n := i + 1
		if s.Step != nil {
			n = *s.Step
		}
		id := planRunStepID(s, n)
		// ★ T2 续跑：过程账里已 done 的步直接跳过；已 partial 的步停手待判（✗ 自动重跑，
		// 因为 V1 还没有 idempotent 位 —— 拿可能已生效的副作用再赌一次是错的）。
		if planReceiptHas(rcpt, planReceiptDone, id) {
			fmt.Fprintf(stdout, "第 %d 步 → 跳过（过程账已记 done）\n", n)
			continue
		}
		if planReceiptHas(rcpt, planReceiptPartial, id) {
			fmt.Fprintf(stdout, "第 %d 步 → 过程账记 partial（结果未确认）⇒ 停手待判（✗ 自动重跑）\n", n)
			stopped = i
			break
		}
		if s.ExpectRC == nil {
			return planRunReject(stderr, "⑤ 执行", fmt.Errorf("第 %d 步缺 expect_rc（机检应已拦）", n))
		}
		// 执行前把「此刻在跑谁」落到盘上：崩了才知道是哪一步没等到结果。
		rcpt.Running = &planReceiptRunning{ID: id, StartedAt: time.Now().UTC().Format(time.RFC3339)}
		if _, serr := planReceiptSave(rcpt); serr != nil {
			fmt.Fprintf(stderr, "✗ 过程账记「执行中」失败：%v ⇒ 不跑（崩了会查不出是谁）\n", serr)
			return exitFail
		}
		got := execFn(strings.TrimSpace(s.Cmd), stdout, stderr)
		fmt.Fprintf(stdout, "第 %d 步 → rc=%d（期望 %d）%s\n", n, got, *s.ExpectRC, planRunTick(got == *s.ExpectRC))
		if got != *s.ExpectRC {
			if !planRunReceiptAdd(stderr, rcpt, planReceiptPartial, id,
				fmt.Sprintf("rc=%d ≠ 期望 %d（命令已起，副作用可能已发生）", got, *s.ExpectRC)) {
				return exitUsage
			}
			stopped = i
			break
		}
		// ⑥ 自检（有才跑）：动作已落，验证另判 —— 不过 ⇒ 本步 partial（✗ 记 done）。
		if chk := strings.TrimSpace(s.CheckCmd); chk != "" {
			if s.CheckExpectRC == nil {
				return planRunReject(stderr, "⑥ 自检", fmt.Errorf("第 %d 步有 check_cmd 却缺 check_expect_rc（机检应已拦）", n))
			}
			crc := execFn(chk, stdout, stderr)
			fmt.Fprintf(stdout, "第 %d 步自检 → rc=%d（期望 %d）%s\n", n, crc, *s.CheckExpectRC, planRunTick(crc == *s.CheckExpectRC))
			if crc != *s.CheckExpectRC {
				if !planRunReceiptAdd(stderr, rcpt, planReceiptPartial, id,
					fmt.Sprintf("动作已落但自检 rc=%d ≠ 期望 %d", crc, *s.CheckExpectRC)) {
					return exitUsage
				}
				stopped = i
				break
			}
		}
		// ⑦' 产物闸（T4）：命令与自检都过了，还要验「声明的产物真的按契约落了盘」。
		//    位置很要紧：必须在记 done **之前** —— 否则回执记了 done，续跑跳过这一步，
		//    产物契约就再没人验（T4 只读勘察的原话：漏在这里）。
		if why := planRunVerifyOutputs(s.Outputs); why != "" {
			if !planRunReceiptAdd(stderr, rcpt, planReceiptPartial, id, why) {
				return exitUsage
			}
			stopped = i
			break
		}
		if !planRunReceiptAdd(stderr, rcpt, planReceiptDone, id, "") {
			return exitUsage
		}
	}

	// ⑦ 回执：停在第 stopped 步 ⇒ 其后一律 not_run（✗ 猜「大概也成了」）。
	if stopped >= 0 {
		for j := stopped + 1; j < len(doc.Steps); j++ {
			n := j + 1
			if doc.Steps[j].Step != nil {
				n = *doc.Steps[j].Step
			}
			note := fmt.Sprintf("第 %d 步停，未跑", stopped+1)
			if !planRunReceiptAdd(stderr, rcpt, planReceiptNotRun, planRunStepID(doc.Steps[j], n), note) {
				return exitUsage
			}
		}
	}
	receiptPath, err := planReceiptSave(rcpt)
	if err != nil {
		fmt.Fprintf(stderr, "✗ 回执落盘失败：%v ⇒ 本次**不**宣称「跑完了」（三段账没有，就等于没账）\n", err)
		return exitFail
	}
	fmt.Fprintf(stdout, "回执：done %d / partial %d / not_run %d ⇒ %s\n",
		len(rcpt.Done), len(rcpt.Partial), len(rcpt.NotRun), receiptPath)
	if stopped >= 0 {
		fmt.Fprintf(stderr, "✗ 第 %d 步与计划不符 ⇒ 停在原地（其后 %d 步未跑 · 回执已落盘）\n",
			stopped+1, len(rcpt.NotRun))
		return exitFail
	}
	fmt.Fprintf(stdout, "✓ 全部 %d 步照计划落（%d 步带自检）\n", len(rcpt.Done), planRunCheckedSteps(doc))
	return exitOK
}

// planRunVerifyOutputs —— T4 产物闸：本步声明的产物是否真的按契约落了盘。
//
// 返回空串 = 全过；否则回**一句人面原因**（✗ 只回 bool —— 出问题要说清是哪一个、差什么）。
// 校验次序按「便宜到贵」：存在 → 下界字节 → 内容谓词 → sha256。
func planRunVerifyOutputs(outs map[string]planCheckOutput) string {
	if len(outs) == 0 {
		return ""
	}
	names := make([]string, 0, len(outs))
	for n := range outs {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		o := outs[name]
		p := strings.TrimSpace(o.Path)
		if p == "" {
			return "产物 " + name + " 没有声明 path"
		}
		if why := planForbiddenOutputPath(p); why != "" {
			return "产物 " + name + " 的路径 " + p + " ⇒ " + why
		}
		b, err := os.ReadFile(p)
		if err != nil {
			if os.IsNotExist(err) {
				return "产物 " + name + " 不存在：" + p
			}
			return "产物 " + name + " 读不出来：" + err.Error()
		}
		if o.MinBytes != nil && len(b) < *o.MinBytes {
			return fmt.Sprintf("产物 %s 只有 %d 字节（契约要求 ≥ %d）", name, len(b), *o.MinBytes)
		}
		if tc := strings.TrimSpace(o.TextContains); tc != "" && !strings.Contains(string(b), tc) {
			return "产物 " + name + " 不含必备内容「" + tc + "」"
		}
		if want := strings.ToLower(strings.TrimSpace(o.ExpectSHA256)); want != "" {
			sum := sha256.Sum256(b)
			got := hex.EncodeToString(sum[:])
			if got != want {
				return fmt.Sprintf("产物 %s 的 sha256 不符（契约 %s · 实得 %s）",
					name, planLedgerSHA16(want), planLedgerSHA16(got))
			}
		}
	}
	return ""
}

// planForbiddenOutputPath —— 产物路径**不许**落在系统自动生成的地方（机检 ⑱ 与执行侧共用一件）。
//
// 为什么：日志、临时件、pid 文件天然非空、天天变 —— 拿它们当产物，等于「随便什么都算做完」；
// 这类产物永远绿，判据也就永远咬不住（v0.6 §D3+）。
func planForbiddenOutputPath(p string) string {
	clean := filepath.Clean(p)
	low := strings.ToLower(clean)
	base := filepath.Base(low)
	if strings.Contains(low, string(filepath.Separator)+"logs"+string(filepath.Separator)) ||
		strings.HasPrefix(low, "logs"+string(filepath.Separator)) {
		return "落在日志目录里（日志谁跑都有，不证明这一步做了什么）"
	}
	if strings.Contains(base, ".tmp-") {
		return "临时件命名（.tmp- · 写坏了的半截件）"
	}
	if base == "pid" || strings.HasSuffix(base, ".pid") || strings.HasPrefix(base, "pid.") {
		return "pid 形态（进程号文件，天然非空）"
	}
	return ""
}

// planRunReceiptAdd —— 记一格**并即时落盘**（过程账）。
//
// ★ 2026-11-09 T1：旧法只在收尾 save 一次 ⇒ 崩在半路就看不到进度。现在每推进一步就保存：
// 起稿时全部步已登记为 `not_run`（守恒恒成立）⇒ 任何时刻落盘都合法。
// 失败（空 id / 步未登记 —— 件的步 id 写坏了 / 落盘失败）⇒ 点名并交回 false（停手，✗ 假装跑过）。
func planRunReceiptAdd(stderr io.Writer, r *planReceipt, seg, id, note string) bool {
	// 任何终态迁移都意味着「这一步不再在飞」⇒ 顺手清掉 running 标记。
	r.Running = nil
	if err := planReceiptMark(r, id, seg, note); err != nil {
		fmt.Fprintf(stderr, "✗ 回执记账失败（%s · 步 %q）：%v ⇒ 内部错误，本次不落回执\n", seg, id, err)
		return false
	}
	if _, err := planReceiptSave(r); err != nil {
		fmt.Fprintf(stderr, "✗ 过程账落盘失败（步 %q）：%v ⇒ 停手（✗ 假装跑过）\n", id, err)
		return false
	}
	return true
}

// planRunMode —— 人面那半句（干跑要点名，✗ 让人把它当成真跑过）。
func planRunMode(dry bool) string {
	if dry {
		return " · 干跑（--dry-run：一步不跑、不消费签名、不落回执）"
	}
	return ""
}

func planRunTick(ok bool) string {
	if ok {
		return " ✓"
	}
	return " ✗"
}

// planRunCheckedSteps —— 带自检的步数（结语用：✗ 把「跑过」说成「验过」）。
func planRunCheckedSteps(doc planRunDoc) int {
	n := 0
	for _, s := range doc.Steps {
		if strings.TrimSpace(s.CheckCmd) != "" {
			n++
		}
	}
	return n
}

// planRunDryVerdict —— 干跑结语：只印「将要跑什么」＋ 结论；✗ 起进程、✗ 碰账、✗ 落回执。
func planRunDryVerdict(stdout, stderr io.Writer, doc planRunDoc) int {
	fmt.Fprintf(stdout, "将要跑（%d 步 · 四门已过，真跑会逐步执行）：\n", len(doc.Steps))
	for i, s := range doc.Steps {
		n := i + 1
		if s.Step != nil {
			n = *s.Step
		}
		expect := "（缺）"
		if s.ExpectRC != nil {
			expect = strconv.Itoa(*s.ExpectRC)
		}
		line := fmt.Sprintf("  %d. %s ⇒ 期望 rc=%s", n, strings.TrimSpace(s.Cmd), expect)
		if chk := strings.TrimSpace(s.CheckCmd); chk != "" {
			cexp := "（缺）"
			if s.CheckExpectRC != nil {
				cexp = strconv.Itoa(*s.CheckExpectRC)
			}
			line += fmt.Sprintf(" · 自检 %s ⇒ 期望 rc=%s", chk, cexp)
		}
		fmt.Fprintln(stdout, line)
	}
	fmt.Fprintf(stdout, "干跑结论：四门全过 ⇒ 真跑会逐步执行 %d 步；本次 rc=0（一个命令都没跑 · 签字未消费 · 无回执）\n", len(doc.Steps))
	return exitOK
}

// ── 命令面入口（`zerg plan run` · L1-T4b 的最后一段接线）──────────────────────────
//
// 本函数只做命令面必须自己做的三件事，七段流水线**一字不动**地交给上面的 `planRun`：
//
//	① 恰好一枚计划件（缺 / 多给 ⇒ 用法错 2 · 与 `approve plan` 同一读法）；
//	② 缺 `--sig` ⇒ 按 `plan_id` 推默认批件 `<状态目录>/approvals/<plan_id>.sig`
//	   （与产侧同名 —— 照 `approve verify-plan` 的同一条推断口径，✗ 另立一处落点）；
//	③ D2 授权门：`--dry-run` 之外缺 `--yes` ⇒ 退 2、一步不跑（`writeGuardYes` 一处判）。
//
// `--json <字段>`：逐步的人面输出收进 `output`，包封只报「哪份件 / 哪枚批 / 什么档 / 跑成什么」。
// `status` 三档 = `ok`（rc 0）/ `partial`（rc 1：跑起来了但没照计划落）/ `rejected`（四门不过 · 2）。
func cmdPlanRun(inv *invocation, stdout, stderr io.Writer) int {
	planPath, rc := approvalPlanArgOf(inv, stderr)
	if rc != exitOK {
		return rc
	}
	env, _, _, err := approvalLoadAny(planPath)
	if err != nil {
		return approvalReportErr(inv, stderr, err)
	}
	planID := strings.TrimSpace(env.Items[0].PlanID)
	sigPath := strings.TrimSpace(inv.flagVal("--sig"))
	if sigPath == "" {
		if planID == "" {
			return approvalReportErr(inv, stderr, approvalErrOf("usage", "plan_id_missing",
				"意图件缺 `plan_id` ⇒ 认不出默认批件；给 `--sig <批件>`"))
		}
		sigPath = approvalSigPathOf(planID)
	} else if p, e := filepath.Abs(sigPath); e == nil {
		sigPath = p
	}
	if rc := writeGuardYes(inv, stderr); rc != exitOK {
		return rc
	}
	opts := planRunOpts{DryRun: inv.dryRun, Stdout: stdout, Stderr: stderr}
	var trail bytes.Buffer
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		opts.Stdout = &trail
	}
	rc = planRun(planPath, sigPath, opts)
	if !inv.jsonGiven {
		return rc
	}
	status := "rejected"
	switch rc {
	case exitOK:
		status = "ok"
	case exitFail:
		status = "partial"
	}
	mode := "run"
	if inv.dryRun {
		mode = "dry_run"
	}
	if jrc := selectJSON(stdout, stderr, inv, inv.path, inv.fields, map[string]string{
		"plan_id": planID, "plan_path": planPath, "sig_path": sigPath,
		"mode": mode, "status": status, "rc": strconv.Itoa(rc),
		"output": strings.TrimRight(trail.String(), "\n"),
	}); jrc != exitOK {
		return jrc
	}
	return rc
}
