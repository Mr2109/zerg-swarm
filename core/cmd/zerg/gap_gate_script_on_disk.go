package main

// gap_gate_script_on_disk.go —— `gap add` 判据面：`gate check <名>` 的实体是否真在盘上。
//
// 缺口 `GAP-20261129-05`（2026-11-29）：`--verify-absent` 的前缀假阳性。
//
// 病：
//
//	`zerg gap add --verify-cmd 'zerg gate check check-agent-unit-tests' --verify-absent`
//	被判「已在命令树里」而拒收 —— 但 `scripts/gates/` 下根本没有这个件。
//
// 根因（在 `gapJudgeArgv`）：`resolve()` 对 3 段 `["gate","check","<名>"]` 找不到 3 段命令，
// 会退化到 2 段 `["gate","check"]`（这一步是对的 —— gate check 确实是「命令 + 参数」），
// 于是 `cmd != nil`、参数进了 `rest` ⇒ **任何名字都算「命令存在」**。
//
// 治：参数是实体名（不以 `-` 开头）时，额外验它真在盘上。
//
// ★ 口径不许另造：`family_gate_check.go` 的名录面是「`scripts/` 递归全子树 + `os.Stat` 取 mode」
// （见该件 `:71` 注释「由 `scripts/gates` 放宽到 `scripts` 并**递归全子树**」与 `gateRosterInterpOf`）。
// 本函数照同一套判，且**允许省略扩展名**（`check-agent-unit` 命中 `check-agent-unit.sh`）——
// 因为 `gate check` 自己就接受不带扩展名的短名。
//
// ★ fail-open：判不了（仓根解析不到 / 遍历出错）⇒ **返回 true（不拦）**。
// 理由：本函数只用来**加严** `--verify-absent`，判不了就退回旧行为，
// 绝不能让「环境问题」变成「莫名其妙拒收一笔合法缺口」。

import (
	"os"
	"path/filepath"
	"strings"
)

// gapGateScriptOnDisk —— `scripts/` 子树里有没有这个检查件（可省扩展名）。
func gapGateScriptOnDisk(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return true // 空名不属本档谱面 ⇒ 不拦，交给上面的空检查
	}
	root := repoRoot()
	if root == "" {
		return true // fail-open
	}
	scriptsDir := filepath.Join(root, "scripts")
	if st, err := os.Stat(scriptsDir); err != nil || !st.IsDir() {
		return true // fail-open
	}

	// ① 精确名（带扩展名，如 `check-agent-unit.sh`）
	if p := filepath.Join(scriptsDir, name); isRegularFile(p) {
		return true
	}
	// ② 常见解释器扩展名补全（与 gate check 接受短名同口径）
	for _, ext := range []string{".sh", ".py", ".bash", ".zsh"} {
		if p := filepath.Join(scriptsDir, name+ext); isRegularFile(p) {
			return true
		}
	}
	// ③ 递归子树里同名件（`scripts/` 下可能有子目录）
	found := false
	_ = filepath.WalkDir(scriptsDir, func(p string, d os.DirEntry, err error) error {
		if err != nil || found {
			return nil // 单个子树读不了不中断（fail-open 精神）
		}
		if d.IsDir() {
			return nil
		}
		base := d.Name()
		if base == name {
			found = true
			return filepath.SkipAll
		}
		ext := filepath.Ext(base)
		if ext != "" && strings.TrimSuffix(base, ext) == name {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

func isRegularFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}
