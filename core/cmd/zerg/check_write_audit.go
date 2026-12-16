// check_write_audit.go —— 门 `check-write-audit`：**仓内改动件必须有 edit_audit 记录**。
//
// 病（GAP-20261205-07，2026-12-09 定案）：`edit_audit.jsonl` 是「谁改了仓」的唯一账，而助手侧
// 直接用 Hermes 的 write_file/patch 改盘**不进这本账** ⇒ 仓与审计账可以不一致，且没人发现。
// 实测：一次会话 17 件直写、零审计记录；后来还发生了「任务把主仓未提交真件覆盖成 3 行」而无痕。
//
// 治：提交前把 `git status` 的仓内改动件与审计里的 `fs_path` 求差；差集非空 ⇒ 判红点名。
// 存量豁免走**棘轮基线**（core/internal/contract/write-audit-baseline.json · 只许下调）：
//
//	· 基线里列的件 = 已登记的历史遗留，放行但每次打印；
//	· 新增漏审计的件（不在基线）⇒ 红；
//	· 基线文件本身条目数只能减不能增（--emit-baseline 才写，且必须人落盘）。
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

const writeAuditBaselinePath = "core/internal/contract/write-audit-baseline.json"

type writeAuditBaseline struct {
	Schema string   `json:"schema"`
	Note   string   `json:"note"`
	Files  []string `json:"files"`
}

// checkWriteAuditGateMain —— `zerg gate check check-write-audit [--emit-baseline] [--list]`。
func checkWriteAuditGateMain(stdout, stderr io.Writer, argv []string) int {
	emit := false
	listAll := false
	for _, a := range argv {
		switch a {
		case "--emit-baseline":
			emit = true
		case "--list":
			listAll = true
		}
	}

	changed, repo, err := writeAuditChangedFiles()
	if err != nil {
		fmt.Fprintf(stderr, "✗ check-write-audit：取改动件失败：%v\n", err)
		return 1
	}
	audited, auditPath := writeAuditRecordedPaths()
	baseline := writeAuditLoadBaseline(repo)

	baselineSet := map[string]bool{}
	for _, f := range baseline.Files {
		baselineSet[f] = true
	}

	var missing, legacy []string
	for _, f := range changed {
		if audited[f] {
			continue
		}
		if baselineSet[f] {
			legacy = append(legacy, f)
			continue
		}
		missing = append(missing, f)
	}
	sort.Strings(missing)
	sort.Strings(legacy)

	if emit {
		out := writeAuditBaseline{
			Schema: "zerg-write-audit-baseline/1",
			Note:   "漏审计件的**棘轮基线**（GAP-20261205-07）。口径：仓内改动件 − edit_audit 记录 − 本表 = 红。本表只许下调：新增漏审计件必须走 `zerg dev edit` / `fs write` 正门，不许扩表。",
			Files:  append(missing, legacy...),
		}
		sort.Strings(out.Files)
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Fprintln(stdout, string(b))
		fmt.Fprintf(stderr, "（打印模式 · 未写盘；要落盘请走 dev edit --file %s）\n", writeAuditBaselinePath)
		return 0
	}

	fmt.Fprintf(stdout, "── 门 check-write-audit：仓内改动件 ↔ edit_audit 记录 ──\n")
	fmt.Fprintf(stdout, "改动件 %d · 审计账 %s（记到 %d 个路径）· 基线豁免 %d\n", len(changed), auditPath, len(audited), len(baseline.Files))
	if listAll {
		for _, f := range legacy {
			fmt.Fprintf(stdout, "  ~ [基线] %s\n", f)
		}
	}
	if len(missing) > 0 {
		fmt.Fprintf(stdout, "判红 %d 项（改了仓但 edit_audit 里查无此件 —— 必须走 `zerg dev edit` / `zerg fs write`）：\n", len(missing))
		for _, f := range missing {
			fmt.Fprintf(stdout, "  ✗ %s\n", f)
		}
		fmt.Fprintf(stdout, "修法：① 用 `zerg dev edit --file <件>` 或 `zerg fs write <件>` 重写一次（会落审计）；② 若确是历史遗留，登记进 %s（只许一次性收口）。\n", writeAuditBaselinePath)
		return 1
	}
	fmt.Fprintf(stdout, "⇒ 全绿（改动件全部有审计，或已在基线里）\n")
	return 0
}

// writeAuditChangedFiles —— 仓内改动件（相对仓根；不含删除件与仓外件）。
func writeAuditChangedFiles() ([]string, string, error) {
	out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return nil, "", fmt.Errorf("取仓根: %w", err)
	}
	repo := strings.TrimSpace(string(out))
	// ★ -uall：未跟踪的**目录**默认会被折叠成一条 `dir/`（实测把基线里的单文件路径对不上）
	raw, err := exec.Command("git", "-C", repo, "status", "--porcelain", "-uall").Output()
	if err != nil {
		return nil, repo, fmt.Errorf("git status: %w", err)
	}
	var files []string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == "" || len(line) < 4 {
			continue
		}
		st := line[:2]
		p := strings.TrimSpace(line[3:])
		if strings.HasPrefix(st, "D") || strings.Contains(st, "D") {
			continue // 删除件没有 fs write 记录属正常
		}
		if i := strings.Index(p, " -> "); i >= 0 {
			p = strings.TrimSpace(p[i+4:])
		}
		files = append(files, p)
	}
	return files, repo, nil
}

// writeAuditRecordedPaths —— 读审计账，收集 fs_path 集合（相对路径与绝对路径都收）。
func writeAuditRecordedPaths() (map[string]bool, string) {
	path := strings.TrimSpace(os.Getenv("ZERG_EDIT_AUDIT"))
	if path == "" {
		if st := strings.TrimSpace(os.Getenv("ZERG_STATE_DIR")); st != "" {
			path = filepath.Join(st, "edit_audit.jsonl")
		}
	}
	if path == "" {
		home, _ := os.UserHomeDir()
		path = filepath.Join(home, ".zerg", "state", "edit_audit.jsonl")
	}
	set := map[string]bool{}
	f, err := os.Open(path)
	if err != nil {
		return set, path
	}
	defer f.Close()
	// 只读尾部一段（账可能很大）：按行扫全件但只留 fs_path，成本可接受（实测 <10MB）。
	data, rerr := io.ReadAll(f)
	if rerr != nil {
		return set, path
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || !strings.Contains(line, `"fs_path"`) {
			continue
		}
		var ev struct {
			FSPath string `json:"fs_path"`
		}
		if json.Unmarshal([]byte(line), &ev) != nil || ev.FSPath == "" {
			continue
		}
		set[ev.FSPath] = true
		set[filepath.Base(ev.FSPath)] = true
	}
	return set, path
}

// writeAuditLoadBaseline —— 读棘轮基线（缺件 ⇒ 空表，不阻断）。
func writeAuditLoadBaseline(repo string) writeAuditBaseline {
	var b writeAuditBaseline
	raw, err := os.ReadFile(filepath.Join(repo, writeAuditBaselinePath))
	if err != nil {
		return b
	}
	_ = json.Unmarshal(raw, &b)
	return b
}
