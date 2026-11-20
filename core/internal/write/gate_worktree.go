package write

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// hotfixApproval —— 一次性审批件（hotfix 主通道）。
//
// 为什么是文件而不是旗标：旗标太容易误触（脚本里一个变量就长期放开），
// 审批件可点名主体、限定范围、写明到期时间，且能被审计回查。
type hotfixApproval struct {
	Actor     string `json:"actor"`
	Scope     string `json:"scope"`      // 允许写入的路径前缀（绝对路径）
	ExpiresAt string `json:"expires_at"` // RFC3339；空 = 不限期（仍留审计）
	Reason    string `json:"reason"`
}

// gateCheckWorktree —— ⑦ 工作目录闸：写盘目标必须在任务工作树内。
//
// 口径：路径的任一祖先目录名为 `zerg-wt` ⇒ 视为在树内（与 worktreePathFor 的
// `<repo>/../zerg-wt/<branch>` 对齐）。主干仓根一律拒。
//
// 放行旁路（hotfix，且**必须**留审计行）：① 一次性审批件 ② ZERG_HOTFIX=1 兜底。
func gateCheckWorktree(p Plan, meta Meta) error {
	// ★ 默认关闭（ZERG_WORKTREE_GATE=1 才生效）：树还没建起来之前就拦，会把主干上
	// 每一条写盘都拒掉 = 工具当场不能写文件。等「一任务一树」落地后再默认开。
	if strings.TrimSpace(os.Getenv("ZERG_WORKTREE_GATE")) != "1" {
		return nil
	}
	if gateUnderWorktree(p.Abs) {
		return nil
	}
	if why := gateHotfixAllows(p.Abs); why != "" {
		gateAuditHotfix(p.Abs, meta, why)
		return nil
	}
	return NewSwitchToolErr(
		"gate_outside_worktree",
		"写盘被拒：目标不在任务工作树内（主干仓根不许改码）",
		map[string]string{
			"path":          p.Abs,
			"expected_root": "<repo>/../zerg-wt/<branch>",
		},
		[]string{
			"把工作目录切到任务工作树后重试",
			"确需改主干 ⇒ 走 hotfix：写一次性审批件，或置 ZERG_HOTFIX=1（两者都会留审计行）",
		},
	)
}

// gateUnderWorktree —— 祖先链里出现名为 zerg-wt 的目录 ⇒ 在树内。
func gateUnderWorktree(abs string) bool {
	dir := filepath.Dir(filepath.Clean(abs))
	for {
		if filepath.Base(dir) == "zerg-wt" {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

// gateHotfixAllows —— 返回放行来源（"approval-file" / "env"），未放行返回空串。
func gateHotfixAllows(abs string) string {
	if strings.TrimSpace(os.Getenv("ZERG_HOTFIX")) == "1" {
		return "env"
	}
	f, err := os.Open(gateHotfixApprovalPath())
	if err != nil {
		return ""
	}
	defer f.Close()
	var ap hotfixApproval
	if err := json.NewDecoder(f).Decode(&ap); err != nil {
		return ""
	}
	if ap.Scope != "" && !gatePathWithin(abs, ap.Scope) {
		return ""
	}
	if strings.TrimSpace(ap.ExpiresAt) != "" {
		if t, perr := time.Parse(time.RFC3339, ap.ExpiresAt); perr == nil && time.Now().After(t) {
			return ""
		}
	}
	return "approval-file"
}

// gatePathWithin —— abs 是否落在 prefix 之下（按路径分隔符边界，不做裸前缀匹配）。
func gatePathWithin(abs, prefix string) bool {
	a := filepath.Clean(abs)
	p := filepath.Clean(prefix)
	if a == p {
		return true
	}
	return strings.HasPrefix(a, p+string(filepath.Separator))
}

// gateHotfixApprovalPath —— 审批件位置：<state>/hotfix-approval.json。
func gateHotfixApprovalPath() string {
	return filepath.Join(gateStateDir(), "hotfix-approval.json")
}

// gateHotfixAuditPath —— 审计行位置：<state>/hotfix-audit.jsonl。
func gateHotfixAuditPath() string {
	return filepath.Join(gateStateDir(), "hotfix-audit.jsonl")
}

// gateAuditHotfix —— 放行也留痕：一行 JSONL（append，失败不阻断写盘但回落到 stderr 无必要）。
func gateAuditHotfix(abs string, meta Meta, why string) {
	row := map[string]string{
		"at":      time.Now().UTC().Format(time.RFC3339),
		"kind":    "hotfix",
		"source":  why,
		"path":    abs,
		"actor":   meta.Actor,
		"session": meta.Session,
	}
	b, err := json.Marshal(row)
	if err != nil {
		return
	}
	dir := gateStateDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(gateHotfixAuditPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}
