package api

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
)

// chatWorkdirs —— 会话 ID → 该会话的工具工作目录（任务走工作树时非空）。
//
// 为什么要有它：对话工具的工作目录原先只有一个包级常量（chat.ChatToolsWorkDir），
// 所有会话共用仓根 ⇒「一任务一树」在默认路径（任务体=对话）上无路可走。
// 用 sync.Map 而不是改全局变量：并发 2 路时按任务切换全局变量会互相踩。
var chatWorkdirs sync.Map

// SetChatSessionWorkdir —— 登记某会话的工作目录（空串 = 注销，回落全局默认）。
func SetChatSessionWorkdir(sessionID, dir string) {
	if sessionID == "" {
		return
	}
	if dir == "" {
		chatWorkdirs.Delete(sessionID)
		return
	}
	chatWorkdirs.Store(sessionID, dir)
}

// RegisterChatWorkdir —— 外部（任务路）把会话的工作目录**预先钉到指定树**。
//
// ★ GAP-20261209-10（2026-12-09 实测）：任务级单树 —— 每步新会话必须复用任务那一棵，
// 否则第 2 步看不见第 1 步的改动，多步任务永远拼不起来。
// 只接受**已存在的目录**（fail-closed：钉到不存在的路径 ⇒ 写盘会飘回默认树）。
func RegisterChatWorkdir(sessionID, dir string) error {
	if strings.TrimSpace(sessionID) == "" {
		return fmt.Errorf("RegisterChatWorkdir: 会话 id 为空")
	}
	d := strings.TrimSpace(dir)
	if d == "" {
		return fmt.Errorf("RegisterChatWorkdir: 目录为空（%s）", sessionID)
	}
	st, err := os.Stat(d)
	if err != nil || !st.IsDir() {
		return fmt.Errorf("RegisterChatWorkdir: 目录不存在或不是目录：%s", d)
	}
	chatWorkdirs.Store(sessionID, d)
	return nil
}

// GetChatSessionWorkdir —— 取该会话的工作目录；未登记返回空串（调用方回落默认）。
func GetChatSessionWorkdir(sessionID string) string {
	if sessionID == "" {
		return ""
	}
	if v, ok := chatWorkdirs.Load(sessionID); ok {
		if s, ok2 := v.(string); ok2 {
			return s
		}
	}
	return ""
}

// chatWorktreeBranchFor —— 会话 → 工作树分支名（委托统一命名函数，前缀只在 `worktreeBranchName` 一处拼）。
func chatWorktreeBranchFor(sid string) string {
	return worktreeBranchName(worktreeKindChat, sid)
}

// isChatWriteTool —— 是否**写盘**工具（fs_read 不算）。
//
// ✗ 别拿 chat.ChatFsWriteToolNames 当判据：那份清单是「结构化文件工具」（注册/派发共用），
//
//	里面含 FsReadToolName —— 拿它判写盘会让只读会话也去建树（判据实测抓到的就是这个）。
func isChatWriteTool(name string) bool {
	switch name {
	case chat.WriteFileToolName, chat.PatchFileToolName, chat.FsWriteToolName, chat.FsPatchToolName:
		return true
	}
	return false
}

// ensureChatWorktree —— 片7：对话路**懒创建**。
//
// 为什么要懒：对话可能只读（调研/问问题），一进会话就建树会白造一堆空树；
// 而**要写盘时没有树**就等于直接改主干——今晚两路并行全靠人工配平改件，根因就在这里。
// 规则：第一次调用写盘工具时建树并登记会话工作目录；之后同一会话复用。
// 建树失败：只记日志、**不删分支、不回落主干**（回落＝回到撞文件老路），让写盘自己失败。
// ensureChatWorktreeOrErr —— **fail-closed** 版：建不出树就返错，✗ 不许静默回落主树。
//
// ★ 2026-11-25（实证事故）：主控 cwd 不在仓内 + ZERG_REPO 未设 ⇒ 取根失败 ⇒ 旧实现 return ""
//
//	而调用方把空串当成"没树也能写" ⇒ 写盘落到主树。当晚 4 路并行互相覆盖就是这个默认值造成的。
//	现在：有写意图且无树 ⇒ 直接拒（错误文本点名原因与出路），✗ 不再"悄悄写主树"。
//	逃生门：`ZERG_WORKTREE_OPTIONAL=1` 显式声明"这台机器就是直写主树"（仅供无仓环境），默认关。
func ensureChatWorktreeOrErr(sid string) (string, error) {
	if wt := ensureChatWorktree(sid); wt != "" {
		return wt, nil
	}
	if os.Getenv("ZERG_WORKTREE_OPTIONAL") == "1" {
		return "", nil // 显式放弃隔离（调用方继续用默认 workdir）
	}
	repo := worktreeRepoRoot()
	why := "取不到仓根（ZERG_REPO 未设 且 从可执行件上溯也没找到 .git）"
	if repo != "" {
		why = "建树失败（看服务端日志 `❌ 对话 … 懒建树失败`）或工作树已达上限"
	}
	return "", fmt.Errorf("rc=2 拒写[worktree_required]：本会话没有独立工作树 ⇒ **拒绝写盘**（%s）。"+
		"下一步：① 设 ZERG_REPO=<仓根> 后重启主控；② 或显式设 ZERG_WORKTREE_OPTIONAL=1 放弃隔离（会直写主树，✗ 并发时会互相覆盖）；③ 或走 zerg fs write（无需工作树）", why)
}

func ensureChatWorktree(sid string) string {
	if strings.TrimSpace(sid) == "" {
		return ""
	}
	if wd := GetChatSessionWorkdir(sid); wd != "" {
		// ★ 2026-12-08（Q2′ 随机红根因）：`chatWorkdirs` 是进程级映射，而树在临时/被清理的目录里
		//   会被删掉 ⇒ 第二轮（或重启后换了根）拿到的是**指向不存在目录**的陈旧映射，
		//   调用方 stat 立刻失败（实测：`go test -count=2` 不加 shuffle 就红 6 条）。
		//   判据：映射存在但树不在盘 ⇒ 作废映射，走下面的「认领/重建」。
		if st, err := os.Stat(wd); err == nil && st.IsDir() {
			return wd
		}
		SetChatSessionWorkdir(sid, "")
		log.Printf("♻️ 对话 %s 的工作树映射已失效（树不在盘）：%s ⇒ 重建", sid, wd)
	}
	repo := worktreeRepoRoot()
	if repo == "" {
		return ""
	}
	branch := chatWorktreeBranchFor(sid)
	// ★ 2026-11-26（重启后认领）：`chatWorkdirs` 是**内存** sync.Map ⇒ 主控一重启就空了，
	//   而树还在盘上。此时若直接 createWorktree，`git worktree add -b <branch>` 会因**分支已存在**失败
	//   ⇒ 我加的 fail-closed 会把旧会话全部拒写（今晚重启后所有既有会话都中招）。
	//   正解：先认领既有树（不重建、不删分支），认领不了才建新树。
	if dir := worktreePathFor(repo, branch); isValidWorktreeDir(dir) {
		SetChatSessionWorkdir(sid, dir)
		log.Printf("🌿 对话 %s 认领既有工作树（重启后不重建）：%s", sid, dir)
		return dir
	}
	wt, err := createWorktree(repo, branch)
	if err != nil {
		log.Printf("❌ 对话 %s 懒建树失败（不删分支/不回落主干）: %v", sid, err)
		return ""
	}
	_ = recordTreeBuild(wt, sid, branch, nil, true)
	SetChatSessionWorkdir(sid, wt)
	log.Printf("🌿 对话 %s 懒建树（首次写盘）：%s", sid, wt)
	return wt
}

// ── 合流人签 · 只读摘要（2026-11-24 · 设计-主对话树 v0.6 §六）───────────────
//
// ★ 本系统**不做自动合流**：合流是不可逆动作（Mr2109 口径属「重大事件」），
//   由人执行 git merge。系统只负责把「看清楚」的成本降到最低：
//   分支名 + 改了哪些件 + 增删行数 + 领先主干几笔提交。
//
// 为什么不做"小改动自动合"：判断"什么算小"本身靠猜，猜错就等于静默把坏东西放进主干。

// WtFile 一件改动。
type WtFile struct {
	Path    string `json:"path"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Binary  bool   `json:"binary,omitempty"`
}

// WtSummary 会话工作树相对主干的只读摘要。
type WtSummary struct {
	HasTree      bool     `json:"has_tree"`
	Branch       string   `json:"branch"`
	Base         string   `json:"base"`          // 主干分支名
	AheadCommits int      `json:"ahead_commits"` // 领先主干几笔提交
	Files        []WtFile `json:"files"`
	TotalAdded   int      `json:"total_added"`
	TotalRemoved int      `json:"total_removed"`
}

// parseNumstat 解析 `git diff --numstat` 输出。
// 格式：`<added>	<removed>	<path>`；二进制件是 `-	-	<path>`。
// 解析不了的行走空件（不猜），保证"数不出来就不显示"而不是瞎报。
func parseNumstat(out string) []WtFile {
	var files []WtFile
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) != 3 {
			continue
		}
		f := WtFile{Path: parts[2]}
		if parts[0] == "-" || parts[1] == "-" {
			f.Binary = true
			files = append(files, f)
			continue
		}
		a, errA := strconv.Atoi(parts[0])
		r, errR := strconv.Atoi(parts[1])
		if errA != nil || errR != nil {
			continue
		}
		f.Added, f.Removed = a, r
		files = append(files, f)
	}
	return files
}

// WorktreeSummary 取某会话工作树的只读摘要（无树 ⇒ HasTree=false，不报错）。
func WorktreeSummary(sid string) WtSummary {
	wd := GetChatSessionWorkdir(sid)
	if wd == "" {
		return WtSummary{}
	}
	out := WtSummary{HasTree: true}
	if b, err := gitOut(wd, "rev-parse", "--abbrev-ref", "HEAD"); err == nil {
		out.Branch = strings.TrimSpace(b)
	}
	if b, err := gitOut(wd, "symbolic-ref", "--short", "HEAD"); err == nil {
		_ = b // 分支名上面已取；此处保留避免未来换实现时漏取
	}
	// 主干分支名：从仓根取
	if repo := worktreeRepoRoot(); repo != "" {
		if b, err := gitOut(repo, "symbolic-ref", "--short", "HEAD"); err == nil {
			out.Base = strings.TrimSpace(b)
		}
	}
	// 未提交改动
	if ns, err := gitOut(wd, "diff", "--numstat", "HEAD"); err == nil {
		out.Files = parseNumstat(ns)
		for _, f := range out.Files {
			out.TotalAdded += f.Added
			out.TotalRemoved += f.Removed
		}
	}
	// 领先主干几笔提交
	if out.Base != "" {
		if c, err := gitOut(wd, "rev-list", "--count", out.Base+"..HEAD"); err == nil {
			if n, err2 := strconv.Atoi(strings.TrimSpace(c)); err2 == nil {
				out.AheadCommits = n
			}
		}
	}
	return out
}

// isValidWorktreeDir —— 该目录是不是一棵**可用的**工作树（有 .git 指针件）。
//
// 为什么只判 `.git`：`git worktree add` 建出来的目录里，`.git` 是一个**文件**（指向主仓的
// worktrees/<name>），与普通仓库的 `.git` 目录不同；本函数两种都认（目录也算），
// 因为主仓本身也可能被当成"既有树"来认领。
func isValidWorktreeDir(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	st, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil && st != nil
}

// ── GAP-20261211-13 / -10（2026-12-12 · 治本）─────────────────────────────
// 隔离闸的**边界**：它防的是「多路并行各写主树同一批仓内文件 ⇒ 互相覆盖」。
// 仓外交付件（`~/.zerg/state/design/*.md`、日志、临时件）多路各写各的，
// 不存在覆盖风险；旧实现无差别拒写 ⇒ 四路 lane 的交付件全丢（实测 Z04 rc=9、
// `fs_write` 两次 rc=2 worktree_required）。
// ⇒ 先在**目标路径**上判：目标在仓外且是绝对路径 ⇒ 不建树、直接写。
//   ✗ 相对路径一律按"仓内"算（保守：相对路径的落点取决于 CWD，不可靠）。

// toolTargetPaths 取写类工具的目标路径（patch_file / fs write / write 常用键）。
func toolTargetPaths(targs map[string]any) []string {
	var out []string
	for _, k := range []string{"path", "file", "file_path", "target", "dest"} {
		if v, ok := targs[k].(string); ok && strings.TrimSpace(v) != "" {
			out = append(out, strings.TrimSpace(v))
		}
	}
	return out
}

// targetOutsideRepo 判「全部目标都在仓外」。无目标 / 有相对路径 / 取不到仓根 ⇒ false（按仓内算）。
func targetOutsideRepo(targs map[string]any) bool {
	paths := toolTargetPaths(targs)
	if len(paths) == 0 {
		return false
	}
	repo := worktreeRepoRoot()
	if repo == "" {
		return false
	}
	repo = filepath.Clean(repo)
	for _, p := range paths {
		if !filepath.IsAbs(p) {
			return false
		}
		rel, err := filepath.Rel(repo, filepath.Clean(p))
		if err != nil {
			return false
		}
		if rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return false // 有一个落在仓内 ⇒ 仍要建树
		}
	}
	return true
}
