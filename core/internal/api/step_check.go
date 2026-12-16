package api

// step_check.go —— 「按步驱动」P2 新叶子（终稿 §4.3 / §9 落点 15/16/17）。
//
// 三个纯能力，都不改既有行为（只有被 runStepsLoop 调用才生效）：
//   runStepCheck   —— 真跑一条判据命令：deny-by-default 白名单 + 整组 SIGKILL + 超时归 budget
//   stepArtifactSHA—— 产物 sha256（空文件返回空串，供 D3「哈希不变则保留下游」）
//   stepKeyState   —— 幂等键三态（pending/done + 租约时间戳），供 D13 防重复副作用
//
// 纪律来源（终稿终审）：
//   - B-R1/R3：判据必须指向本步产物，不能只靠 rc；产物为空不得算通过 ⇒ SHA 空串即「没产物」。
//   - B-矛盾3：键必须能「接管」——pending 且租约过期时允许重跑，否则 reclaim 误杀会永久死锁。
//   - 调研6：超时后必须杀进程组，否则孤儿进程继续写盘、污染下一次判定。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// ErrStepCheckBudget —— 判据命令自身超时（不是模型失败 ⇒ 调用方必须归 FailKind=budget，不计踢数）。
var ErrStepCheckBudget = errors.New("step check 超时（归 budget，不计失败踢数）")

// stepCheckAllow —— 判据命令白名单（deny-by-default：不在表内一律拒）。
//
// 为什么这么窄：这条命令是**模型写进任务件**的文本，会被系统真执行。
// 只放「本仓自己的 CLI + 构建/测试/查看」四类只读或半只读入口。
// `cd ` 是为了 `cd core && go build ./...` 这种跨目录判据（2026-11-19 实测需要）。
// stepCheckAllow —— 判据命令白名单（**前缀**匹配）。
//
// ★ 2026-12-14（实测 idea-…-58 / idea-…-30 空转 80–110 次）：判据写成
//
//	`grep -Eq '^verdict: (holds|rejected|needs_decision)$' reports/xxx.md`
//	—— "grep" 不在白名单里 ⇒ 命令被拒（rc=-1）⇒ 步永不收口、模型反复重试到轮次打光。
//	判据本质就是"对产物做断言"，grep/rg/find 是这类断言最常用的写法，必须收。
var stepCheckAllow = []string{"zerg ", "go ", "git ", "stat ", "test ", "cd ", "grep ", "rg ", "find ", "diff ", "cmp ", "wc "}

// stepCheckVacuous —— 判据「恒真」（跑了必返回 0，永远测不出没做）⇒ 不算判据。
//
// ★ 2026-11-19 实测：tempdir 任务第 1 步判据是 `git diff -- <5 个件>`，
// 而 `git diff -- path` **没有改动也返回 0** ⇒ 空过、任务判 done，可盘上一行都没改。
// 规则：列举类命令（git diff/status/log、ls、zerg … show/ls/steps）必须带断言
// （grep -q / test -n "$(…)" / [ … ] / -eq / -z），否则视为无判据。
// stepCheckBadTarget —— 判据指向「没人会写的地方」⇒ 恒失败（如 /tmp/xxx-report.json）。
//
// ★ 2026-11-19 实测：压缩归属重构任务第 3 步判据 `test -s /tmp/compact-refactor-report.json`，
// 而系统只把成果写到 ~/.zerg/state/zerg-tasks/<id>/，没人会去 /tmp 造这个文件 ⇒ 3 次全败转人工。
func stepCheckBadTarget(cmd string) bool {
	c := strings.TrimSpace(cmd)
	// /tmp 下的具体文件：系统不往那儿写；只有 zerg 自己的临时件才可能出现（也不该当验收判据）
	return strings.Contains(c, "/tmp/")
}

func stepCheckVacuous(cmd string) bool {
	c := strings.TrimSpace(cmd)
	if c == "" {
		return true
	}
	// ★ 2026-12-13（实测事故 · T10 audit-rendered）：`grep -q report_rendered file.go` 被"加了字段声明"
	//   就满足了 —— 存在性判定挡不住空壳改动。更狠的是 `grep -q stuck family_task.go`：文件里本来就有
	//   `stall`/`stuck` 字样 ⇒ **天然恒真**。
	//   口径：`grep -q <模式>` **不带任何文件参数**（在全树/管道里搜）⇒ 一律按"无判据"处理。
	//   带文件的 grep 仍算断言（能定位到件，可人工核）。
	if grepQWithoutFile(c) {
		return true
	}
	// ★ 2026-12-14（实测 idea-…-58 / idea-…-30 空转 80–110 次）：判据写成
	//   `grep -Eq '^verdict: (holds|rejected|needs_decision)$' reports/xxx.md`
	//   —— 它**不在**下面那张断言白名单里（白名单只认 `grep -q` / `grep -c`），
	//   于是被判「无判据」⇒ 步永不收口 ⇒ 模型反复重试到轮次打光。
	//   口径：只要 grep 指向**具体件**（不是全树裸搜，上面那条已挡），就是可核断言，
	//   不论 -q / -E / -F / -n / -c 哪种写法。
	if strings.Contains(c, "grep ") {
		return false
	}
	// 有断言就不算恒真
	for _, assert := range []string{"grep -q", "grep -c", "test -n", "test -z", "test -s", "test -f",
		"[ ", "-eq", "-ne", "-gt", "-lt", "$(", "wc -l", "cmp "} {
		if strings.Contains(c, assert) {
			return false
		}
	}
	// 列举类开头 ⇒ 恒真
	for _, v := range []string{"git diff", "git status", "git log", "git show", "ls ", "ls$"} {
		if strings.HasPrefix(c, v) {
			return true
		}
	}
	// ★ 2026-12-15 治本（Mr2109 定）：删除旧 G14 静态误判（原：`go test -run X` 不带 -v+grep
	//   ⇒ 判「恒真/无判据」）。它把合法单测判据（cd core && go test ./internal/cocoon -run
	//   'Approval' -count=1）打成 degraded 步（cocoon-test-approval/rollback 两条 paused 的根因）。
	//   零用例假绿已由运行时 runStepCheckIn 的 noTestsRan() 单点兜住（输出 "no tests to run" ⇒ rc=1），
	//   静态面不再重复判一套（两套判据必打架）。
	if strings.HasPrefix(c, "zerg ") && (strings.Contains(c, " show") ||
		strings.Contains(c, " ls") || strings.Contains(c, " steps") || strings.Contains(c, " status") ||
		strings.Contains(c, " task diff") || strings.Contains(c, " task ls") ||
		strings.Contains(c, " task show") || strings.Contains(c, " task steps")) {
		return true
	}
	return false
}

// stepCheckAllowed —— 白名单判定（空命令也拒）。
func stepCheckAllowed(cmd string) (bool, string) {
	t := strings.TrimSpace(cmd)
	if t == "" {
		return false, "空判据命令"
	}
	for _, p := range stepCheckAllow {
		if strings.HasPrefix(t, p) {
			return true, ""
		}
	}
	return false, "不在白名单（只收 zerg/go/git/stat/test 开头）"
}

// runStepCheck 真跑一条判据命令，返回退出码与输出（截断到 2000 字节）。
//
// timeout<=0 时用 600s 默认。超时 ⇒ rc=-1 且返回 ErrStepCheckBudget。
func runStepCheck(cmd string, timeout time.Duration) (int, string, error) {
	return runStepCheckIn("", cmd, timeout)
}

// noTestsRan —— `go test ... -run <名>` 一个测试都没跑（go 会打 "no tests to run"）⇒ 判据恒真。
//
// GAP-20261213-01（2026-12-13 实测）：这种命令 **rc=0**，于是任务一行没改、测试文件根本不存在，
// 也能"验收通过"（三单全是这样，工作树 0 改动）。判据链在这里堵死：
// 凡是 go test + -run 却零测试 ⇒ 按**不通过**（rc=1）处理，并把原因写进输出（会进步证据）。
func noTestsRan(cmd, out string) bool {
	if !strings.Contains(cmd, "go test") || !strings.Contains(cmd, "-run") {
		return false
	}
	s := strings.ToLower(out)
	return strings.Contains(s, "no tests to run")
}

// runStepCheckIn —— 同上，但可指定工作目录（一任务一树时传 task.WorktreePath）。
// dir 为空 ⇒ 沿用当前进程 cwd（旧行为不变）。
// goCheckDir —— 判据执行目录归一（★ 2026-12-15 治本）。
//
//	· 命令不是 `go …` 开头（含 `cd core && go test …` 这种复合句）⇒ 原样 dir
//	· dir 本身有 go.mod ⇒ dir
//	· dir 无 go.mod，但直接子目录里恰好一个含 go.mod（本仓 core/）⇒ 用它
//	· 多个/没有 ⇒ 原样返回（让 go 自己报错，不猜）
func goCheckDir(dir, cmd string) string {
	c := strings.TrimSpace(cmd)
	if dir == "" || !strings.HasPrefix(c, "go ") {
		return dir
	}
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
		return dir
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return dir
	}
	var mods []string
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, e.Name(), "go.mod")); err == nil {
			mods = append(mods, filepath.Join(dir, e.Name()))
		}
	}
	if len(mods) == 0 {
		return dir
	}
	if len(mods) == 1 {
		return mods[0]
	}
	// 多模块（本仓 core/ agent/ shared/ 各一枚 go.mod）：按命令里的 ./包路径 归属挑模块根。
	// 例：`go test ./internal/cocoon` ⇒ 只有 core/ 下有 internal/cocoon。
	for _, f := range strings.Fields(c)[1:] {
		if !strings.HasPrefix(f, "./") && f != "." {
			continue
		}
		clean := strings.TrimSuffix(f, "/...")
		for _, m := range mods {
			if _, err := os.Stat(filepath.Join(m, clean)); err == nil {
				return m
			}
		}
	}
	// 兜底：本仓约定主模块是 core/
	for _, m := range mods {
		if filepath.Base(m) == "core" {
			return m
		}
	}
	return dir // 认不出 ⇒ 不猜（让 go 自己报错）
}

func runStepCheckIn(dir, cmd string, timeout time.Duration) (int, string, error) {
	if ok, why := stepCheckAllowed(cmd); !ok {
		return -1, "", fmt.Errorf("判据命令被拒：%s", why)
	}
	if timeout <= 0 {
		timeout = 600 * time.Second
	}
	c := exec.Command("/bin/sh", "-lc", cmd)
	if dir != "" {
		// ★ 片1b 最后一格：判据要在任务自己的树里跑，而不是仓根。
		// ★ 2026-12-15 治本（Mr2109 定）：裸 `go …` 命令而 dir 无 go.mod ⇒ 自动落到唯一的
		//   go.mod 子目录（本仓 core/）。否则任务树的 `go test ./internal/cocoon` 必报
		//   go.mod not found ⇒ 任务永久 paused（approval-gate-v3 实测）。
		c.Dir = goCheckDir(dir, cmd)
	}
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // 独立进程组 ⇒ 超时可整组杀
	var sb strings.Builder
	c.Stdout = &sb
	c.Stderr = &sb

	if err := c.Start(); err != nil {
		return -1, "", fmt.Errorf("判据命令起不来：%w", err)
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()

	select {
	case err := <-done:
		rc := 0
		if err != nil {
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				rc = ee.ExitCode()
			} else {
				return -1, sb.String(), err
			}
		}
		if noTestsRan(cmd, sb.String()) {
			return 1, stepCheckClip(sb.String() + "\n⇒ 判据无效：`go test -run` 一个测试都没跑（no tests to run）" +
				"—— 测试名写错或测试不存在，不算通过（GAP-20261213-01）"), nil
		}
		return rc, stepCheckClip(sb.String()), nil
	case <-time.After(timeout):
		// 整组杀：负 pid = 进程组
		_ = syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
		<-done
		return -1, stepCheckClip(sb.String()), ErrStepCheckBudget
	}
}

// stepCheckClip —— 输出截断到 2000 rune（复用 task_prefetch.go 的 truncateRunes，补省略号）。
func stepCheckClip(s string) string {
	out := truncateRunes(s, 2000)
	if len(out) < len(s) {
		return out + "…（截断）"
	}
	return out
}

// stepArtifactSHA —— 产物文件的 sha256（十六进制）。
//
// 三条语义（D16）：
//   - 文件不存在 ⇒ 返回 ""、err=nil（调用方据此判「没产物」）
//   - 空文件     ⇒ 返回 ""（**空产物不得算通过**，防 B-R3 哈希伪造）
//   - 正常文件   ⇒ 64 位十六进制
func stepArtifactSHA(path string) (string, error) {
	fi, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	if fi.IsDir() {
		return "", fmt.Errorf("产物路径是目录：%s", path)
	}
	if fi.Size() == 0 {
		return "", nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// ── 幂等键（D13）──

// StepKeyState —— 键的三态。空串 = 从未见过。
const (
	StepKeyNone    = ""
	StepKeyPending = "pending" // 已开始、未必完成（进程若死在这里 ⇒ 允许接管）
	StepKeyDone    = "done"    // 已完成（重跑必须拒）
)

// stepKeyLease —— 租约时长：pending 超过这个时间被视为「持有者已死」，允许接管。
const stepKeyLease = 15 * time.Minute

type stepKeyRecord struct {
	State string    `json:"state"`
	At    time.Time `json:"at"`
}

// stepKeyPath —— 键文件路径（键名做最小转义，防路径穿越）。
func stepKeyPath(root, key string) string {
	safe := strings.NewReplacer("/", "_", "\\", "_", "..", "_").Replace(key)
	return filepath.Join(root, ".stepkeys", safe+".json")
}

// stepKeyState 读取键状态；不存在 ⇒ StepKeyNone。
func stepKeyState(root, key string) (string, time.Time, error) {
	raw, err := os.ReadFile(stepKeyPath(root, key))
	if err != nil {
		if os.IsNotExist(err) {
			return StepKeyNone, time.Time{}, nil
		}
		return "", time.Time{}, err
	}
	var rec stepKeyRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		// 半截文件：当作没见过（宁可重跑一次，也不要永久卡死）
		return StepKeyNone, time.Time{}, nil
	}
	return rec.State, rec.At, nil
}

// stepKeyWrite 落键（pending 起跑写、done 完成写）。写失败即报错，绝不静默。
func stepKeyWrite(root, key, state string) error {
	p := stepKeyPath(root, key)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	raw, err := json.Marshal(stepKeyRecord{State: state, At: time.Now().UTC()})
	if err != nil {
		return err
	}
	return os.WriteFile(p, raw, 0o644)
}

// stepKeyBegin —— 首跑/重跑前的闸（D13 + 终审 B-矛盾3）。
//
// 返回值 take bool = 是否允许执行：
//   - 没见过            ⇒ 允许，并写 pending（**首跑也写**，防 B-R4 首跑重复副作用）
//   - pending 且已过期  ⇒ 允许接管（上一个持有者死了，不清键）
//   - pending 未过期    ⇒ 拒（可能正在执行）
//   - done              ⇒ 拒（已完成，重跑会重复副作用）
func stepKeyBegin(root, key string, now time.Time) (take bool, state string, err error) {
	st, at, err := stepKeyState(root, key)
	if err != nil {
		return false, "", err
	}
	switch st {
	case StepKeyDone:
		return false, st, nil
	case StepKeyPending:
		if now.Sub(at) < stepKeyLease {
			return false, st, nil
		}
		// ★ 2026-12-13（GAP-07）：接管时**保留原计时起点**（✗ 用 stepKeyWrite 刷新 At）——
		//   否则每轮都把键龄清零，"无进展超预算"永远判不出来（实测：30–35s 一轮，45s 预算永不触发）。
		if err := stepKeyWriteAt(root, key, StepKeyPending, at); err != nil {
			return false, st, err
		}
		return true, StepKeyPending, nil
	default:
		if err := stepKeyWrite(root, key, StepKeyPending); err != nil {
			return false, st, err
		}
		return true, StepKeyPending, nil
	}
}

// stepKeyFinish —— 步成功收口：pending ⇒ done。
func stepKeyFinish(root, key string) error {
	return stepKeyWrite(root, key, StepKeyDone)
}

// stepKeyWriteAt —— 落键但**保留给定计时起点**（接管 pending 时用；滞留判定靠 At 累计）。
func stepKeyWriteAt(root, key, state string, at time.Time) error {
	p := stepKeyPath(root, key)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	raw, err := json.Marshal(stepKeyRecord{State: state, At: at.UTC()})
	if err != nil {
		return err
	}
	return os.WriteFile(p, raw, 0o644)
}

// acceptGate —— 逐条真跑任务声明的验收判据（acceptance）。
//
// 判据可以是两类：
//   - shell 命令（白名单：zerg/go/git/stat/test/cd 开头）⇒ 直接跑（复用 runStepCheck 白名单+超时+budget）
//   - 自然语言『<路径> 存在 / 不存在』⇒ 归一为 test 命令后跑（normalizeAcceptance）
//
// 全部通过 ⇒ (true,「N 条全绿」)；任一条不过 / 不可机检 / 全空 ⇒ (false, 第一条失败原因)。
// 无 acceptance ⇒ (true,「无验收判据」)（存量行为：不拦）。
//
// ★ 落点 GAP-20261201-02：任务件声明的 acceptance 过去只在 ZERG_JUDGE 灰度时跑，
//
//	默认 off ⇒ 验收判据从不执行 ⇒ 假完成照样 done。现在**无条件**执行。
//
// taskTreeDir —— 任务工作树目录（存在才返回；否则 "" ⇒ 退回旧行为=进程 cwd）。
func taskTreeDir(task *Task) string {
	if task == nil {
		return ""
	}
	d := strings.TrimSpace(task.WorktreePath)
	if d == "" {
		return ""
	}
	if fi, err := os.Stat(d); err != nil || !fi.IsDir() {
		return ""
	}
	return d
}

// taskOracleDir —— 任务契约测试件（oracle · 系统写、模型不许改）存放处：<状态>/oracles/<taskID>/。
// ★ 2026-12-16 治本②（Mr2109 定 · 先红契约验收）：验收者≠被验者。
//
//	模型自写的同名测试（stub 也能绿）不作数；机器判据由系统预写的契约测试承担。
func taskOracleDir(taskID string) string {
	return filepath.Join(statepath.Dir(), "oracles", taskID)
}

// injectTaskOracles —— 把 <状态>/oracles/<taskID>/ 下的契约测试件覆盖进任务树。
// 每次进步循环前与每次验收前调用 ⇒ 模型即使改过/删过 oracle 测试也会被原样盖回。
// 返回覆盖件数（0 = 该任务没有 oracle，no-op）。
func injectTaskOracles(task *Task) int {
	if task == nil {
		return 0
	}
	dir := taskTreeDir(task)
	if dir == "" {
		return 0
	}
	root := taskOracleDir(task.ID)
	if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
		return 0
	}
	n := 0
	_ = filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		dst := filepath.Join(dir, rel)
		if werr := os.MkdirAll(filepath.Dir(dst), 0o755); werr != nil {
			return nil
		}
		if b, rerr := os.ReadFile(p); rerr == nil {
			if os.WriteFile(dst, b, 0o644) == nil {
				n++
			}
		}
		return nil
	})
	return n
}

func acceptGate(task *Task) (bool, string) {
	if task == nil || task.Acceptance == nil || len(*task.Acceptance) == 0 {
		return true, "无验收判据"
	}
	_ = injectTaskOracles(task) // ★ 治本②：验收前把契约测试件原样盖回（模型改测试不放行）
	// ★ 2026-12-14（Mr2109 实测 · 缺口①）：验收判据过去跑在进程 cwd（=主树）⇒ 任务树里的产物
	//   主树看不到 ⇒ 验收恒 rc=1（idea-270 三次白跑：报告在 worktree 有、主树没有）。
	//   口径：一任务一树 ⇒ 判据在**任务自己的树**里跑（runStepCheckIn 早支持 dir，只是没传）。
	dir := taskTreeDir(task)
	checked := 0
	for _, raw := range *task.Acceptance {
		ck := strings.TrimSpace(raw)
		if ck == "" {
			continue
		}
		cmd, why := normalizeAcceptance(ck)
		if why != "" {
			return false, fmt.Sprintf("判据不可机检（%s）：%s", why, truncateRunes(ck, 50))
		}
		rc, out, err := runStepCheckIn(dir, cmd, 60*time.Second)
		checked++
		if err != nil || rc != 0 {
			return false, fmt.Sprintf("判据未过 rc=%d（%s）%s", rc, truncateRunes(cmd, 60), truncateRunes(strings.TrimSpace(out), 80))
		}
	}
	if checked == 0 {
		return false, "验收判据全为空"
	}
	return true, fmt.Sprintf("%d 条全绿", checked)
}

// normalizeAcceptance —— 把『<路径> 存在 / 不存在』归一为 test 命令（白名单可跑）。
// 其余非白名单文本一律返回（「，为何不可机检）⇒ acceptGate 据此判未过。
//
// 为什么做这一步：验收判据常写自然语言（『/tmp/f2slow.txt 存在』），而 runStepCheck 是
// deny-by-default 白名单（只收命令）。不归一就一律「不可机检」拒收，等于变相把 acceptance 作废。
func normalizeAcceptance(ck string) (string, string) {
	t := strings.TrimSpace(ck)
	// ★ 2026-12-15（系统缺口）：验收判据写成「人话多句」（例：`go build ./... 无错；Deliverable 单测真实通过；task submit --app 已接线`）
	//   以前只按首词 `go ` 进白名单 ⇒ 整句当 shell 命令真跑（rc=1 垃圾命令），再被「交付件在盘」翻成 done。
	//   口径：分号/描述词 ⇒ 判「像自然语言、非单条可机检命令」⇒ 不可机检（fail-closed）。
	if strings.ContainsAny(t, "；;") || strings.Contains(t, "无错") || strings.Contains(t, "已接线") ||
		strings.Contains(t, "真实通过") || strings.Contains(t, "单测绿") || strings.Contains(t, "真实用例通过") {
		return "", "像自然语言（多句/描述词），应写成单条可机检命令"
	}
	// 白命令可直接跑（不进 shell 拼接注入，原样透传）。
	for _, p := range stepCheckAllow {
		if strings.HasPrefix(t, p) {
			return t, ""
		}
	}
	// 『…存在 / 不存在』⇒ test -e / test ! -e。先匹配更长的『不存在』，否则『不存在』会被『存在』抢先命中。
	for _, suf := range []string{"不存在", "存在"} {
		if strings.HasSuffix(t, suf) {
			path := strings.TrimSuffix(t, suf)
			path = strings.TrimSpace(path)
			if path == "" {
				return "", "路径空"
			}
			if suf == "存在" {
				return "test -e " + path, ""
			}
			return "test ! -e " + path, ""
		}
	}
	return "", "非白命令且非『…存在』句式"
}
