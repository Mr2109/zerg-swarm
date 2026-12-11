// Package sliceguard 判定一次写入是否落在给定 slice 的允许范围内。
//
// 设计稿规则 34（R9）：子对话只能改自己 slice 范围内的件；
// 越界写入必须被回执标红——不是静默放过，也不是悄悄成功。
package sliceguard

import (
	"path"
	"strings"
)

// Scope 描述一个 slice 允许写入的范围。
type Scope struct {
	SliceID string   // slice 标识（用于回执）
	Paths   []string // 允许的路径：目录前缀或精确文件，均为仓内相对路径，如 core/internal/agent、core/cmd/zerg/x.go
}

// Verdict 是 Check 的结论。
type Verdict struct {
	Allowed bool // 允许写入
	RedMark bool // 越界，需回执标红
	Reason  string
}

// Check 判断 writePath 是否落在 s 允许的范围内。
//
// 规则：
//   - 绝对路径或含 '..' 的写入路径 → 直接标红（Reason 含「越界路径」）
//   - 命中任一前缀（目录前缀按 <prefix>/ 比；精确件按全等比）→ 允许
//   - 未命中 → 标红，Reason 同时含 slice id 与写入路径
func Check(s Scope, writePath string) Verdict {
	// 越界路径：绝对路径或含 ..——先于归一化检查，避免 path.Clean 把 .. 吃掉
	if strings.HasPrefix(writePath, "/") || strings.Contains(writePath, "..") {
		return Verdict{
			Allowed: false,
			RedMark: true,
			Reason:  "越界路径: slice=" + s.SliceID + " 写入=" + writePath,
		}
	}

	wp := normalize(writePath)
	for _, p := range s.Paths {
		np := normalize(p)
		// 目录前缀：<prefix>/ 为前缀
		if strings.HasPrefix(wp, np+"/") {
			return Verdict{Allowed: true, RedMark: false}
		}
		// 精确文件：全等
		if wp == np {
			return Verdict{Allowed: true, RedMark: false}
		}
	}

	return Verdict{
		Allowed: false,
		RedMark: true,
		Reason:  "越界写入: slice=" + s.SliceID + " 写入=" + wp,
	}
}

// normalize 去掉前导 ./ 并 path.Clean。
func normalize(p string) string {
	if strings.HasPrefix(p, "./") {
		p = p[2:]
	}
	return path.Clean(p)
}
