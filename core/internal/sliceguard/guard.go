// Package sliceguard 判「子对话的写入是否越出自己 slice」（中枢 J9）。
//
// 越界不许静默成功、也不许静默放过 —— 必须被回执标红（RedMark），
// 让主对话在变更集里一眼看见「这一步越界了」。
package sliceguard

import (
	"path"
	"strings"
)

// Scope —— 一个 slice 的写入范围：SliceID 用于回执定位，Paths 是
// 「目录前缀」或「精确文件」的仓内相对路径（如 core/internal/agent、
// core/cmd/zerg/x.go）。
type Scope struct {
	SliceID string
	Paths   []string
}

// Verdict —— 判定结果。Allowed=true 才可写；RedMark=true 表示越界须标红。
type Verdict struct {
	Allowed bool
	RedMark bool
	Reason  string
}

// normalize 把仓内相对路径规范化：去掉前导 ./、path.Clean。
func normalize(p string) string {
	p = strings.TrimSpace(p)
	p = strings.TrimPrefix(p, "./")
	return path.Clean(p)
}

// isOutOfBoundsPath —— 绝对路径或含 .. 的路径一律算越界（不走前缀匹配）。
func isOutOfBoundsPath(p string) bool {
	if strings.HasPrefix(p, "/") {
		return true
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

// Check 判一次写入：命中 slice 任一前缀/精确件 ⇒ 允许；否则标红。
func Check(s Scope, writePath string) Verdict {
	// ★ 先查原始串：path.Clean 会把 `a/../../b` 归一成 `../b` 甚至 `b`，
	//   归一后再查 `..` 就漏了 —— 必须在 Clean 之前判穿越。
	if raw := strings.TrimSpace(writePath); strings.HasPrefix(raw, "/") || strings.Contains(raw, "..") {
		return Verdict{Allowed: false, RedMark: true,
			Reason: "越界路径：" + writePath + "（绝对路径或含 .. ；slice " + s.SliceID + "）"}
	}
	want := normalize(writePath)

	if want == "" || want == "." {
		return Verdict{Allowed: false, RedMark: true,
			Reason: "越界路径：写入路径为空（slice " + s.SliceID + "）"}
	}
	if isOutOfBoundsPath(want) {
		return Verdict{Allowed: false, RedMark: true,
			Reason: "越界路径：" + writePath + "（绝对路径或含 .. ；slice " + s.SliceID + "）"}
	}

	for _, raw := range s.Paths {
		allow := normalize(raw)
		if allow == "" || allow == "." {
			continue
		}
		// 精确件
		if want == allow {
			return Verdict{Allowed: true}
		}
		// 目录前缀：allow 是目录 ⇒ want 在其下
		if strings.HasPrefix(want, allow+"/") {
			return Verdict{Allowed: true}
		}
	}

	return Verdict{Allowed: false, RedMark: true,
		Reason: "越界写入：" + want + " 不在 slice " + s.SliceID + " 的范围内"}
}
