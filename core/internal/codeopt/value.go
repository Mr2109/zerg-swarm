package codeopt

import (
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// ChangeFreq counts non-merge commits touching file within N days.
// Returns (0, nil) if repoDir is not a git repo.
func ChangeFreq(repoDir, file string, days int) (int, error) {
	since := time.Now().Add(-time.Duration(days) * 24 * time.Hour).Format("2006-01-02")
	cmd := exec.Command("git", "log", "--since="+since, "--no-merges", "--oneline", "--", file)
	cmd.Dir = repoDir
	out, err := cmd.Output()
	if err != nil {
		// not a git repo or no commits
		return 0, nil
	}
	lines := strings.TrimSpace(string(out))
	if lines == "" {
		return 0, nil
	}
	return len(strings.Split(lines, "\n")), nil
}

// ComputeValueScore: 0.5f + 0.3r + 0.2c, each in 0..1, ×100 rounded.
func ComputeValueScore(f, r, c float64) int {
	// 三项按 §6.3 约定应为 0..1；调用方漏做归一化时钳位，避免算出 >100 的分（R2 审阅 #4）。
	clamp01 := func(x float64) float64 {
		if x < 0 {
			return 0
		}
		if x > 1 {
			return 1
		}
		return x
	}
	score := 0.5*clamp01(f) + 0.3*clamp01(r) + 0.2*clamp01(c)
	return int(math.Round(score * 100))
}

// Admit: score < 20 ⇒ false; freq == 0 && locDropRatio < 0.05 ⇒ false; else true.
func Admit(score int, freq int, locDropRatio float64) bool {
	if score < 20 {
		return false
	}
	if freq == 0 && locDropRatio < 0.05 {
		return false
	}
	return true
}

// helper for test: strconv import used indirectly via ChangeFreq logic
var _ = strconv.Itoa

// ChangeFreqBatch 一次性算出「30 天内每件改动次数」。
//
// 为什么必须批量：单件版 ChangeFreq 对**每个文件**各跑一次 git log ——
// 全仓 1500+ 个 .go 件就是上千次 git 进程（每次 50~100ms）⇒ 一轮选件跑十几分钟，
// 表现成「扫描器完全不动、连推理请求都发不出」。批量版只跑一次 git。
func ChangeFreqBatch(repoDir string, days int) (map[string]int, error) {
	since := time.Now().Add(-time.Duration(days) * 24 * time.Hour).Format("2006-01-02")
	cmd := exec.Command("git", "log", "--since="+since, "--no-merges", "--name-only", "--pretty=format:")
	cmd.Dir = repoDir
	out, err := cmd.Output()
	if err != nil {
		return map[string]int{}, nil // 非 git 仓 / 无提交：频次全 0
	}
	counts := make(map[string]int, 512)
	for _, line := range strings.Split(string(out), "\n") {
		p := strings.TrimSpace(line)
		if p == "" {
			continue
		}
		counts[p]++
	}
	return counts, nil
}
