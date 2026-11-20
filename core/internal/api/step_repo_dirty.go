package api

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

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
func stepCodeArtifactOK(st TaskStep, before map[string]string) (bool, string) {
	if stepIsDocStepFor(st) {
		return true, ""
	}
	after, err := repoDirtySet(stepRepoRoot())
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
