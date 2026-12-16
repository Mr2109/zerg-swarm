package main

// family_failures.go —— `zerg failures ls`（失败账本的**读取面** · 2026-12-07）
//
// 判据（设计稿 §0.5 / GAP「账本只写不读」）：
//   · 只读，绝不写账 / 不写审计；真源唯一 = `failures.Path()`（与写入同源）。
//   · 首行**无条件**给汇总：`账内 N 条 · 命中 M 条 · 显示前 K 条 · 坏行 B`
//     —— 没有这行，读方分不清「确实没有失败」与「筛掉了/读坏了」。
//   · 坏行跳过并计数，✗ 因一行坏掉整份账（与 chat_obs 读取面同口径）。
//   · 未知 kind **不拒执**：账里出现新 kind 是系统在长，读面要照实显示（判据归写面）。

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/failures"
)

const failuresDefaultLimit = 50

func cmdFailuresLs(inv *invocation, stdout, stderr io.Writer) int {
	recs, bad, dup, err := failures.Load()
	if err != nil {
		fmt.Fprintf(stderr, "%s: 账本读不动：%v\n", progName, err)
		fmt.Fprintf(stderr, "  path=%s\n", failures.Path())
		inv.setErr("blocked", "ledger_unreadable", "失败账本读不动")
		return exitBlocked
	}

	kinds := splitCSV(inv.flagVal("--kind"))
	subj := strings.TrimSpace(inv.flagVal("--subject"))

	var sinceT time.Time
	if v := strings.TrimSpace(inv.flagVal("--since")); v != "" {
		if t, e := time.Parse(time.RFC3339, v); e == nil {
			sinceT = t
		} else if d, e2 := time.ParseDuration(v); e2 == nil {
			sinceT = time.Now().Add(-d)
		} else {
			fmt.Fprintf(stderr, "%s: `--since` 认不得 %q —— 要么 RFC3339（2026-12-07T10:00:00+08:00），要么时长（24h / 90m）\n", progName, v)
			inv.setErr("usage", "bad_since", "--since 取值不合法")
			return exitUsage
		}
	}

	limit := failuresDefaultLimit
	if v := strings.TrimSpace(inv.flagVal("--limit")); v != "" {
		n, e := strconv.Atoi(v)
		if e != nil || n <= 0 {
			fmt.Fprintf(stderr, "%s: `--limit` 要正整数，实得 %q\n", progName, v)
			inv.setErr("usage", "bad_limit", "--limit 取值不合法")
			return exitUsage
		}
		limit = n
	}

	hit := make([]failures.Facts, 0, len(recs))
	for _, r := range recs {
		if len(kinds) > 0 && !containsStr(kinds, r.Kind) {
			continue
		}
		if subj != "" && !strings.Contains(r.Subject, subj) {
			continue
		}
		if !sinceT.IsZero() {
			t, e := time.Parse(time.RFC3339, r.At)
			if e != nil || t.Before(sinceT) {
				continue
			}
		}
		hit = append(hit, r)
	}
	// 新 → 旧（同一时刻保持文件顺序：稳定排序）
	sort.SliceStable(hit, func(i, j int) bool { return hit[i].At > hit[j].At })

	shown := hit
	if len(shown) > limit {
		shown = shown[:limit]
	}

	// ★ 2026-12-08：`--json <字段>`（H2 车道实测缺口：本命令原先没有字段表 ⇒ 退 2）。
	if len(inv.fields) > 0 {
		rows := make([]map[string]string, 0, len(shown))
		for _, r := range shown {
			rows = append(rows, map[string]string{
				"at": r.At, "dedupe_key": r.DedupeKey, "kind": r.Kind, "subject": r.Subject,
				"basis": r.Basis, "action": r.Action, "evidence": r.Evidence,
			})
		}
		return emitSelected(stdout, stderr, inv, inv.path, inv.fields, rows)
	}

	if inv.hasFlag("--count-only") {
		fmt.Fprintf(stdout, "账内 %d 条 · 命中 %d 条 · 坏行 %d · 去重 %d\n", len(recs), len(hit), bad, dup)
		return exitOK
	}

	fmt.Fprintf(stdout, "账内 %d 条 · 命中 %d 条 · 显示前 %d 条 · 坏行 %d · 去重 %d\n", len(recs), len(hit), len(shown), bad, dup)
	if len(shown) == 0 {
		fmt.Fprintf(stdout, "（无匹配事实）· 真源 %s\n", failures.Path())
		return exitOK
	}
	for _, r := range shown {
		ev := r.Evidence
		if len([]rune(ev)) > 120 {
			ev = string([]rune(ev)[:120]) + "…"
		}
		fmt.Fprintf(stdout, "%s  %-14s  %-24s  %s\n", r.At, r.Kind, r.Subject, r.Basis)
		if ev != "" {
			fmt.Fprintf(stdout, "    %s\n", ev)
		}
	}
	return exitOK
}

// splitCSV —— `--kind a,b,c` ⇒ ["a","b","c"]（空段丢弃；无值 ⇒ nil）。
func splitCSV(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
