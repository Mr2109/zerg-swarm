// handoff_brief.go — H1-1 · H 单生成器与落盘（任务 task-1797150675986083000 步 2/3）。
//
// 从任务与步账派生一张 ≤600 字的交接单（handoff brief），五格必留：
//
//	H1 改动面    —— 任务目录 work/diff.txt 里的 git diff --stat（缺 ⇒ 显式「无 diff 读数」）
//	H2 判据      —— 第 stepN 步的 check 命令；账里没记 rc ⇒ 显式「本条判据缺失」
//	H4 负结果    —— 第 stepN 步 Evidence（模型自述格；空 ⇒ 显式「模型未自述」）
//	H5 没做与风险 —— 步账缺口/降级/失败 + 任务级 FailReason
//	H9 NEXT 命令 —— zerg task step done --id <task> --n <stepN>
//
// 落盘：<任务工作根>/zerg-tasks/<task_id>/handoff-<n>.md（n 取现存 handoff-*.md 最大号+1，
// 无现存 ⇒ 1）。文件头两行固定：`ttl: 168h` 与 `digest: sha256:<hex>`；digest 只算正文
// （头部之后），内容变 ⇒ digest 变。正文（含头部）硬上限 600 字，超了从后往前截断。
package api

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// handoffBriefTTL —— 交接单头 ttl 缺省值（小时）。读端超期 ⇒ 交接单作废重生成。
const handoffBriefTTL = "168h"

// handoffBriefMax —— 交接单正文（含头部）字数硬上限（任务书：≤600 字）。
const handoffBriefMax = 600

// handoffBriefMissingCheck —— 第 stepN 步没记 check 命令时 H2 格的固定文案（任务书判据子例②）。
const handoffBriefMissingCheck = "本条判据缺失"

// RenderHandoffBrief —— 从任务与步账派生一张 ≤600 字的交接单正文（含头部）。
// task 为 nil ⇒ 报错；stepN 越界 ⇒ 报错（✗ 不拿 0 值冒充）。
func RenderHandoffBrief(task *Task, stepN int) (string, error) {
	if task == nil {
		return "", errors.New("handoff brief: task 为空")
	}
	if stepN < 1 || stepN > len(task.Steps) {
		return "", fmt.Errorf("handoff brief: stepN=%d 越界（任务 %s 共 %d 步）", stepN, task.ID, len(task.Steps))
	}
	st := &task.Steps[stepN-1]

	var b strings.Builder
	// —— 头部：ttl + digest 占位（digest 在正文定稿后回填）——
	b.WriteString("ttl: " + handoffBriefTTL + "\n")
	b.WriteString("digest: sha256:{{PENDING}}\n")

	// —— 五格（必留；每格缺料也写显式占位，✗ 不静默少格）——
	b.WriteString("\n## H1 改动面\n")
	b.WriteString(h1ChangeFace(task))
	b.WriteString("\n\n## H2 判据\n")
	b.WriteString(h2Criterion(st))
	b.WriteString("\n\n## H4 负结果\n")
	b.WriteString(h4Negative(st))
	b.WriteString("\n\n## H5 没做与风险\n")
	b.WriteString(h5Gap(task, stepN))
	b.WriteString("\n\n## H9 NEXT\n")
	fmt.Fprintf(&b, "zerg task step done --id %s --n %d\n", task.ID, stepN)

	body := b.String()

	// —— digest：只算正文（头部之后）；内容变 ⇒ digest 变 ——
	sum := sha256.Sum256([]byte(body))
	digest := hex.EncodeToString(sum[:])
	body = strings.Replace(body, "digest: sha256:{{PENDING}}", "digest: sha256:"+digest, 1)

	// —— ≤600 字硬上限：超了从末尾截断并留标记 ——
	if len([]rune(body)) > handoffBriefMax {
		runes := []rune(body)
		body = string(runes[:handoffBriefMax-1]) + "…"
	}
	return body, nil
}

// h1ChangeFace —— H1 改动面：读任务目录 work/diff.txt（git diff --stat 落盘件）。
// 缺件/读失败 ⇒ 显式「无 diff 读数」，✗ 不冒充。
func h1ChangeFace(task *Task) string {
	// ★ 2026-12-13（vivo 实测）：原来只读 <任务目录>/work/diff.txt —— 那个件从来没人写，
	//   于是每份交接单的「改动面」都是「无 diff 读数」，等于 H1 白给。改为**现算**：
	//   任务工作树 merge-base(HEAD, main)..HEAD 的 --stat（只算本任务自己的提交）。
	if wt := strings.TrimSpace(task.WorktreePath); wt != "" && dirExists(wt) {
		base := gitMergeBase(wt)
		if base != "" {
			out, err := exec.Command("git", "-C", wt, "diff", "--stat", base+"..HEAD").Output()
			if err == nil && strings.TrimSpace(string(out)) != "" {
				return strings.TrimSpace(string(out))
			}
		}
	}
	// 兜底：老路径（有就读）
	p := filepath.Join(taskWorkRoot(), task.ID, "work", "diff.txt")
	raw, err := os.ReadFile(p)
	if err != nil || len(strings.TrimSpace(string(raw))) == 0 {
		return "无 diff 读数（本任务工作树无自己的提交，且 work/diff.txt 缺或空）"
	}
	return strings.TrimSpace(string(raw))
}

// h2Criterion —— H2 判据：第 stepN 步的 check 命令；账里没记 ⇒「本条判据缺失」。
// ★ 任务书口径：账内没记 rc —— 步账 TaskStep 没有 rc 字段（core/internal/api/master_scheduler.go:268），
// 所以 rc 一律显式「未记」，✗ 不猜。
func h2Criterion(st *TaskStep) string {
	check := strings.TrimSpace(st.Check)
	if check == "" {
		check = strings.TrimSpace(st.Text) // 老件只有 text
	}
	if check == "" {
		return handoffBriefMissingCheck
	}
	rc := "未记"
	if strings.TrimSpace(st.Evidence) != "" {
		rc = "见 H4（Evidence）"
	}
	return fmt.Sprintf("命令：%s\nrc=%s", check, rc)
}

// h4Negative —— H4 负结果：模型自述格 = 第 stepN 步 Evidence。
// 空 ⇒ 显式「模型未自述」；自述里没带指针（件:行 / 命令）⇒ 提示补。
func h4Negative(st *TaskStep) string {
	ev := strings.TrimSpace(st.Evidence)
	if ev == "" {
		return "模型未自述（Evidence 空）"
	}
	if !strings.Contains(ev, ":") {
		return ev + "\n（提示：自述缺指针 件:行 或命令）"
	}
	return ev
}

// h5Gap —— H5 没做与风险：步账缺口（未完成步）+ 降级 + 致命失败 + 任务级 FailReason。
func h5Gap(task *Task, stepN int) string {
	var lines []string
	for _, st := range task.Steps {
		n := st.N
		if n == 0 {
			n = 1 // 老件未归一化的兜底号
		}
		if !st.Done && n != stepN {
			lines = append(lines, fmt.Sprintf("步 %d 未完成", n))
		}
		if st.Degraded {
			lines = append(lines, fmt.Sprintf("步 %d 降级（partial）", n))
		}
		if st.Fatal {
			lines = append(lines, fmt.Sprintf("步 %d 致命失败（fail_kind=%s）", n, st.FailKind))
		}
	}
	if fr := strings.TrimSpace(task.FailReason); fr != "" {
		lines = append(lines, "任务级失败原因："+fr)
	}
	if len(lines) == 0 {
		return "无缺口登记"
	}
	return strings.Join(lines, "；")
}

// WriteHandoffBrief —— 渲染并落盘交接单到
// <任务工作根>/zerg-tasks/<task_id>/handoff-<n>.md，返回落盘绝对路径。
// n = 现存 handoff-*.md 最大号 + 1（无现存 ⇒ 1）。目录自动建。
func WriteHandoffBrief(task *Task, stepN int) (string, error) {
	body, err := RenderHandoffBrief(task, stepN)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(taskWorkRoot(), task.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("handoff brief: 建目录 %s: %w", dir, err)
	}
	n, err := nextHandoffNo(dir)
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, fmt.Sprintf("handoff-%d.md", n))
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		return "", fmt.Errorf("handoff brief: 写 %s: %w", path, err)
	}
	return path, nil
}

// nextHandoffNo —— 目录内现存 handoff-<n>.md 的最大号 + 1（无匹配 ⇒ 1）。
func nextHandoffNo(dir string) (int, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return 1, nil
		}
		return 0, fmt.Errorf("handoff brief: 读目录 %s: %w", dir, err)
	}
	maxN := 0
	for _, e := range ents {
		name := e.Name()
		if !strings.HasPrefix(name, "handoff-") || !strings.HasSuffix(name, ".md") {
			continue
		}
		mid := strings.TrimSuffix(strings.TrimPrefix(name, "handoff-"), ".md")
		n, err := strconv.Atoi(mid)
		if err != nil {
			continue // 非数字号的怪件不参与编号
		}
		if n > maxN {
			maxN = n
		}
	}
	return maxN + 1, nil
}
