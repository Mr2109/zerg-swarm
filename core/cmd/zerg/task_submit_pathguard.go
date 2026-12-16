package main

// task_submit_pathguard.go —— 提交面「第一条读步引用的件必须存在」的路径抽取（病1 治本）。
//
// 背景（2026-12-13 实测 474000）：任务描述把文件写成 `core/internal/api/rate_window.go`，
// 真实文件在 `core/internal/gateway/`。模型照描述干活 ⇒ 在错误目录新建了一份实现，
// 另在正确目录改了 8 行 ⇒ 双实现、包冲突。这条在提交面就该拦，而不是等收件时才发现。
//
// 口径：只抽**看起来是仓内相对路径**的 token（首段白名单目录 + 常见后缀），
// 不含通配/占位符；只校验**第一条读步**（新建件允许出现在后续步）。

import (
	"regexp"
	"strings"
)

var reRepoPath = regexp.MustCompile(`\b((?:core|agent|docs|scripts|gateway|ui|shared)/[A-Za-z0-9_./\-]+\.(?:go|rs|md|sh|json|py|yml|yaml|tmpl))\b`)

// repoPathsIn —— 从一条判据命令里抽出仓内路径（去重、保序）。
func repoPathsIn(cmd string) []string {
	matches := reRepoPath.FindAllString(cmd, -1)
	seen := map[string]bool{}
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		m = strings.TrimSpace(m)
		if m == "" || seen[m] {
			continue
		}
		// 通配/占位符不算"具体件"（如 core/**/*.go、core/x/<name>.go）
		if strings.ContainsAny(m, "*<>{}$") {
			continue
		}
		seen[m] = true
		out = append(out, m)
	}
	return out
}
