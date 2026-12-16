package api

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// repoRootForStep 仓根（测试可注入；空 ⇒ 运行时解析）。
//
// 为什么留可注入变量：步产物判定要跑 `git status`，单测必须在临时仓库里跑，
// 不能去污染真仓的判据。
var repoRootForStep string

// stepRepoRoot 解析仓根（注入值优先）。
func stepRepoRoot() string {
	if repoRootForStep != "" {
		return repoRootForStep
	}
	if out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output(); err == nil {
		if r := strings.TrimSpace(string(out)); r != "" {
			return r
		}
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return "."
}

// repoDirtySet 取仓内未提交改动集合（path → 状态行）。
//
// 这是「改码步有没有产物」的唯一判据：不看模型写了什么正文，看仓库里有没有多出/变了文件。
// 排除任务工作根（step-N.md 就落在那儿）与状态目录，避免产物 md 自己把自己算成代码改动。
func repoDirtySet(root string) (map[string]string, error) {
	// ★ G18：`--ignored=matching` 让 **.gitignore 忽略区**也进快照。
	// 不加它，改到忽略目录里的步会被判「无改动」⇒ 永远完不成（实测病灶）。
	// 忽略区没有 git 状态可读 ⇒ 用 mtime+大小当值（改内容 ⇒ 值变）。
	cmd := exec.Command("git", "-C", root, "status", "--porcelain=v1", "--ignored=matching")
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	workRoot := taskWorkRoot()
	stateRoot := statepath.Dir()
	set := make(map[string]string, 16)
	for _, line := range strings.Split(string(out), "\n") {
		if strings.TrimSpace(line) == "" || len(line) < 4 {
			continue
		}
		p := strings.TrimSpace(line[3:])
		if i := strings.Index(p, " -> "); i >= 0 { // 改名：取新名
			p = strings.TrimSpace(p[i+4:])
		}
		if workRoot != "" && strings.HasPrefix(p, workRoot) {
			continue
		}
		if stateRoot != "" && strings.HasPrefix(p, stateRoot) {
			continue
		}
		if strings.HasPrefix(line, "!! ") {
			// 忽略区目录级条目交给下面的 ls-files 逐文件补（目录 mtime 不随内部文件改动）
			continue
		}
		set[p] = strings.TrimSpace(line[:2])
	}
	// ★ G18：忽略区**逐文件**进快照（git status 只给目录 ⇒ 看不��目录内的改动）。
	// 用 ls-files -o -i（未跟踪且被忽略），取 mtime+大小当值：内容改了就变。
	if ign, ierr := exec.Command("git", "-C", root, "ls-files", "-o", "-i", "--exclude-standard").Output(); ierr == nil {
		for _, rel := range strings.Split(string(ign), "\n") {
			rel = strings.TrimSpace(rel)
			if rel == "" || len(set) >= 2000 {
				continue
			}
			if fi, serr := os.Stat(filepath.Join(root, rel)); serr == nil && !fi.IsDir() {
				set[rel] = fmt.Sprintf("ignored|%d|%d", fi.ModTime().UnixNano(), fi.Size())
			}
		}
	}
	return set, nil
}

// stepIsDocStep 文档步：交付物是 md/报告，不是代码改动。
func stepIsDocStep(do string) bool {
	d := strings.ToLower(do)
	// ★ 2026-12-13：**只读步**不该被要求有仓库改动（实测 H1-2 第 1 步「读 stepPrompt 现状」
	//   被判改码步 ⇒ 无改动 ⇒ 无产物 ⇒ 整单废掉）。以「读/查看/取证/检查/现状」开头的步按文档步。
	for _, pfx := range []string{"读", "查看", "取证", "检查", "核对", "调研"} {
		if strings.HasPrefix(strings.TrimSpace(d), pfx) {
			return true
		}
	}
	for _, k := range []string{"报告", "文档", "调研", "说明", "readme", ".md", "核对", "验收", "审查"} {
		if strings.Contains(d, k) {
			return true
		}
	}
	return false
}

// stepIsDocStepFor 文档步判定：**声明优先**，关键词只在未声明时兜底。
//
// 顺序不能反：B 路把「核对/验收/审查」加进关键词表后，若先按词判，
// 一条显式声明为 code 的核对步会被词表覆盖成文档步 ⇒ 无 diff 也算交付（放空）。
// 声明 code ⇒ 一律按改码步；声明 doc ⇒ 一律按文档步；空 ⇒ 才看 do 文本。
func stepIsDocStepFor(st TaskStep) bool {
	if st.Doc {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(st.OutputKind)) {
	case "doc", "check": // check=只读验证步：交付物是判据读数，不是仓库改动
		return true
	case "code":
		return false
	}
	return stepIsDocStep(st.Do)
}

// stepCodeArtifactOK 改码步是否真有产物：仓库改动集相对步开始前有新增或内容变化。
//
// 文档步恒 true（保持原口径：认 step-N.md）。
// 取不到 git 状态时返回 true（宁可放行也不误杀——真正的拦截交给判据）。
// 返回值第二个是**降级原因**（G17）：取不到 git 状态时仍放行（宁可放行不误杀），
// 但必须把原因交出去让调用方记账 —— ✗ 不许静默 return true（那样仓不可读时所有步都"有产物"）。
// dirIsDir —— 路径存在且是目录（任务树复用前的 fail-closed 检查）。
func dirIsDir(p string) bool {
	if strings.TrimSpace(p) == "" {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// stepRepoRootForSession —— 产物判定的仓根：**优先会话工作树**（写盘落在树里），否则回落主仓。
//
// ★ GAP-20261209-06（2026-12-09 实测）：对话路写盘会懒建工作树（`chat_workdir.go` ensureChatWorktree），
// 改动全在 `~/zerg-wt/chat-…/` 里；而产物判定只看 `stepRepoRoot()`（主仓）⇒ 一律判「改码步无改动」，
// 任务 3 次后 paused。实测证据：审计记 fs_file_written(ebd923…)，主仓 git status 为空，工作树内 sha 命中。
func stepRepoRootForSession(sid string) string {
	// 单测（stepRequireWorktree=false）不认会话树：测试用 repoRootForStep 注入临时仓，
	// 若这里还去查进程级 chatWorkdirs，会读到别的用例留下的陈旧映射 ⇒ 判据飘。
	if !stepRequireWorktree {
		return stepRepoRoot()
	}
	if wt := GetChatSessionWorkdir(sid); wt != "" {
		return wt
	}
	return stepRepoRoot()
}

// acceptanceSatisfied —— 任务验收判据是否**全部**已满足（早收工判据）。
//
// ★ 2026-12-13 实测（真任务5 outbox-fileline）：验收判据在步 3 就过了，系统仍继续跑步 4/5，
// 空转 100+ 次工具调用 40 分钟。判据过了就是做完了 —— 末几步该直接结账。
// 口径：没有验收判据 ⇒ false（不猜）；任一条取不到结果/非 0 ⇒ false（宁可多跑，不放空）。
func acceptanceSatisfied(task *Task) bool {
	if task == nil || task.Acceptance == nil {
		return false
	}
	cmds := make([]string, 0, len(*task.Acceptance))
	for _, c := range *task.Acceptance {
		if strings.TrimSpace(c) != "" {
			cmds = append(cmds, c)
		}
	}
	if len(cmds) == 0 {
		return false
	}
	root := task.WorktreePath
	if strings.TrimSpace(root) == "" {
		root = stepRepoRoot() // 没有任务树 ⇒ 回落主仓（与产物判定同一口径）
	}
	for _, c := range cmds {
		rc, _, err := runStepCheckIn(root, c, 90*time.Second)
		if err != nil || rc != 0 {
			return false
		}
	}
	return true
}

// grepQWithoutFile —— `grep -q <模式>` 是否**没有给任何文件参数**（⇒ 恒真风险）。
//
// 只认显式文件参数：`grep -q foo a.go` ⇒ 有文件（false）；`grep -q foo` / `x | grep -q foo` ⇒ true。
// 保守：解析不出就当"有文件"（false），宁可少拦也不误伤正当判据。
func grepQWithoutFile(c string) bool {
	fields := strings.Fields(c)
	for i, f := range fields {
		if f != "grep" && !strings.HasSuffix(f, "/grep") {
			continue
		}
		// ★ 2026-12-13：管道喂入（`git diff x | grep -q '^+'`）有确定输入源，能真判，
		//   不算"无文件参数"。原实现把这类也判恒真，实测把一条真断言误杀（单测抓到）。
		if i > 0 && fields[i-1] == "|" {
			continue
		}
		j := i + 1
		hasQ := false
		for j < len(fields) && strings.HasPrefix(fields[j], "-") {
			if strings.Contains(fields[j], "q") {
				hasQ = true
			}
			j++
		}
		if !hasQ || j >= len(fields) {
			return false
		}
		// fields[j] = 模式；其后若没有任何非旗标、非重定向的 token ⇒ 没给文件
		for _, r := range fields[j+1:] {
			if r == "|" || strings.HasPrefix(r, ">") || strings.HasPrefix(r, "2>") || strings.HasPrefix(r, "<") {
				break
			}
			if !strings.HasPrefix(r, "-") {
				return false // 有文件/目标参数
			}
		}
		return true
	}
	return false
}

// stepsAllPassed —— 所有步都结账且无失败（降级步不算过）。收尾交付判据用。
func stepsAllPassed(task *Task) bool {
	if task == nil || len(task.Steps) == 0 {
		return false
	}
	for _, st := range task.Steps {
		if !st.Done || st.Degraded || strings.TrimSpace(st.FailKind) != "" {
			return false
		}
	}
	return true
}

// missingDeliverables —— 期望交付件里**缺失或没有任何提交**的（空壳判定）。
//
// ★ 2026-12-13 实测（T9/T10）：模型只加一行字段声明/删一行重复代码就收工，
//
//	而 `grep -q <词>` 类判据照样过。⇒ 任务声明 `--deliver <件>` 后，件必须有真实提交，
//	否则不算交付（partial）。没有声明 ⇒ 不适用（返回 nil，不猜）。
func missingDeliverables(task *Task) []string {
	if task == nil || len(task.ExpectedFiles) == 0 {
		return nil
	}
	root := task.WorktreePath
	if strings.TrimSpace(root) == "" {
		root = stepRepoRoot()
	}
	if strings.TrimSpace(root) == "" {
		return nil // 连仓根都取不到 ⇒ 不判（交给判据面）
	}
	var miss []string
	for _, f := range task.ExpectedFiles {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, f)); err != nil {
			miss = append(miss, f+"（件不存在）")
			continue
		}
		out, err := exec.Command("git", "-C", root, "log", "-1", "--format=%h", "--", f).Output()
		if err != nil || strings.TrimSpace(string(out)) == "" {
			miss = append(miss, f+"（无提交）")
		}
	}
	return miss
}

// lastAcceptanceCheck —— 任务的验收判据里最后一条非空（末步继承用）。
func lastAcceptanceCheck(task *Task) string {
	if task == nil || task.Acceptance == nil {
		return ""
	}
	for i := len(*task.Acceptance) - 1; i >= 0; i-- {
		if c := strings.TrimSpace((*task.Acceptance)[i]); c != "" {
			return c
		}
	}
	return ""
}

// repoHead —— 取仓当前 HEAD sha（取不到返回空串，不报错）。
func repoHead(root string) string {
	if strings.TrimSpace(root) == "" {
		return ""
	}
	cmd := exec.Command("git", "-C", root, "rev-parse", "HEAD")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// stepCodeArtifactOKHead —— 改码步是否真有产物，**含「已提交」这一态**。
//
// ★ 2026-12-13 实测事故（真任务 6/7 双双判「无产物」而工作树里明明有 +22/−1、+10/−4 的提交）：
//
//	step_loop 在步末**自己**调 CommitTaskWorktree 提交一次（GAP-20261209-10 那处），
//	而产物判定用的是「步开始前 vs 步结束后」的**脏文件集**对比 —— 提交完工作树又干净了，
//	两个快照相同 ⇒ 一律判「仓库无改动 ⇒ 无产物」⇒ 真干过的改码步全部被判死。
//	治本：把 HEAD 也纳入两态 —— HEAD 变了（有提交）就算产物。
func stepCodeArtifactOKHead(st TaskStep, before map[string]string, headBefore, root string) (bool, string) {
	if stepIsDocStepFor(st) {
		return true, ""
	}
	if strings.TrimSpace(headBefore) != "" {
		if after := repoHead(root); after != "" && after != headBefore {
			return true, ""
		}
	}
	after, err := repoDirtySet(root)
	if err != nil {
		return true, "取不到 git 状态 ⇒ 产物判定降级放行：" + err.Error()
	}
	if len(after) == 0 {
		return false, ""
	}
	for p, s := range after {
		if old, ok := before[p]; !ok || old != s {
			return true, ""
		}
	}
	return false, ""
}

func stepCodeArtifactOKAt(st TaskStep, before map[string]string, root string) (bool, string) {
	if stepIsDocStepFor(st) {
		return true, ""
	}
	after, err := repoDirtySet(root)
	if err != nil {
		return true, "取不到 git 状态 ⇒ 产物判定降级放行：" + err.Error()
	}
	if len(after) == 0 {
		return false, ""
	}
	for p, s := range after {
		if old, ok := before[p]; !ok || old != s {
			return true, ""
		}
	}
	return false, ""
}

func stepCodeArtifactOK(st TaskStep, before map[string]string) (bool, string) {
	return stepCodeArtifactOKAt(st, before, stepRepoRoot())
}
