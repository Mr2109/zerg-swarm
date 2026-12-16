package api

// master_scheduler_worktree_siblings.go —— 建树时把兄弟仓 path 依赖接上（试点 F · 池入队 516509000）。
//
// 病：`git worktree add` 只把**本仓**的检出放到 <repo>/../zerg-wt/<branch>，兄弟仓不在树里。
// 本仓若用 `[patch] path = "../Zerg-docs"` 这类相对路径依赖（cargo/go 都会），树内相对路径
// 指向的是 `<repo>/../Zerg-docs` ⇒ 从树里算就变成 `<repo>/../zerg-wt/Zerg-docs`，**必不存在**
// ⇒ 建树即编译失败，模型在树里怎么改都过不了。
//
// 口径（2026-11-21）：**不改依赖声明**（那是仓的语义），而是在树内**补符号链接**：
//   对 Cargo.toml / go.mod 里出现的 `path = "../x"`：原值相对**仓根**解析成绝对路径
//   （filepath.Abs + EvalSymlinks 归一），在树内同一相对位置建软链指回原目录。
//   树删了软链随之消失，兄弟仓一字未动 ⇒ 可逆。

import (
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// siblingPathDepRe 抓 `path = "../x"` / `path = "../../x"`（cargo 与 go 的 replace 同形）。
var siblingPathDepRe = regexp.MustCompile(`path\s*=\s*"(\.\.[^"]*)"`)

// linkSiblingPathDeps 在 wtDir 内为「指向仓外的相对 path 依赖」补符号链接。
// 返回补了几条；失败只记日志（建树不该因为兄弟仓缺失而整体失败）。
func linkSiblingPathDeps(repoDir, wtDir string) int {
	if repoDir == "" || wtDir == "" {
		return 0
	}
	seen := map[string]bool{}
	linked := 0
	// 只扫两层：仓根与一层子目录下的 Cargo.toml / go.mod（足够覆盖 workspace 常见布局）
	var manifests []string
	for _, name := range []string{"Cargo.toml", "go.mod"} {
		root := filepath.Join(repoDir, name)
		if _, err := os.Stat(root); err == nil {
			manifests = append(manifests, root)
		}
		ents, _ := os.ReadDir(repoDir)
		for _, e := range ents {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			p := filepath.Join(repoDir, e.Name(), name)
			if _, err := os.Stat(p); err == nil {
				manifests = append(manifests, p)
			}
		}
	}
	for _, m := range manifests {
		b, err := os.ReadFile(m)
		if err != nil {
			continue
		}
		for _, mm := range siblingPathDepRe.FindAllStringSubmatch(string(b), -1) {
			rel := mm[1]
			// 相对**仓根**解析（不是相对 manifest 所在目录 —— 依赖声明写的是仓根视角）
			abs := filepath.Clean(filepath.Join(repoDir, rel))
			// 归一成绝对路径：repoDir 可能是相对口径（ZERG_REPO 传相对值时），
			// 软链目标必须是绝对的，否则从树里解析会再叠一层相对。
			if a, err := filepath.Abs(abs); err == nil {
				abs = a
			}
			if real, err := filepath.EvalSymlinks(abs); err == nil {
				abs = real
			}
			if seen[rel] {
				continue
			}
			seen[rel] = true
			if _, err := os.Stat(abs); err != nil {
				continue // 兄弟仓本来就不在本机 ⇒ 不补（交给构建期报错，别造假目录）
			}
			linkAt := filepath.Join(wtDir, rel)
			if _, err := os.Lstat(linkAt); err == nil {
				continue // 已存在（或被检出覆盖）⇒ 不覆盖
			}
			if err := os.MkdirAll(filepath.Dir(linkAt), 0o755); err != nil {
				continue
			}
			if err := os.Symlink(abs, linkAt); err != nil {
				log.Printf("⚠️ scheduler: 树内兄弟仓软链失败 %s → %s：%v", linkAt, abs, err)
				continue
			}
			linked++
			log.Printf("🔗 scheduler: 树内补兄弟仓软链 %s → %s（原声明 %s）", linkAt, abs, rel)
		}
	}
	return linked
}
