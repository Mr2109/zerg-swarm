// family_gap_dedup.go —— `zerg gap idea dedup`：候选池去重（纯函数 + 离线子命令）。
//
// 本件不改任何既有判据（gapPoolApply / gapSuggestionFP / fp 算法均不动）。
// 只读池件 → 计算 Jaccard → 打印计划（dry-run）或写 map 文件 + 改池行 status（apply）。
//
// 口径：
//   - 默认 --dry-run：只打屏，不写盘。
//   - --apply --confirm=<本机名> --yes 才写：被并行 status="merged" + merged_into=<代表 cid>（保留原行，不删）。
//   - 每次 apply 落 <状态目录>/gap-dedup-map.jsonl（一行一次合并）。
//
// 判据：
//   - Jaccard ≥ 0.70 且 anchor 相同或都为空 ⇒ merge（[代表cid, 被并cid]）
//   - 0.50 ≤ J < 0.70 ⇒ review
//   - anchor 不同且都非空 ⇒ 一律不并（不同落点 = 不同事实）
//   - 分块处理：每 200 行一块，块内两两比；块间只比 anchor 相同的。

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

// ---- 纯函数 ----

// gapDedupKey —— 归一化取词（小写、去数字、去标点），按空白/标点切分，去掉长度 1 的片段。
func gapDedupKey(raw string) []string {
	// 按非字母字符切分（空白、标点、数字都当分隔符）。
	var words []string
	var cur strings.Builder
	for _, r := range strings.ToLower(raw) {
		if unicode.IsLetter(r) {
			cur.WriteRune(r)
		} else {
			if cur.Len() > 0 {
				w := cur.String()
				if len([]rune(w)) > 1 {
					words = append(words, w)
				}
				cur.Reset()
			}
		}
	}
	if cur.Len() > 0 {
		w := cur.String()
		if len([]rune(w)) > 1 {
			words = append(words, w)
		}
	}
	// ★ 去重保序（IDEA-4 判据 `TestGapDedupKeyNormalization` 钉死）：
	//   名字就叫「词集合」，重复出现不该让集合变大；否则 Jaccard 虽然内部转 map 不受影响，
	//   但任何按 len(key) 做的启发（块划分、短句过滤）都会算错。
	seen := make(map[string]struct{}, len(words))
	out := make([]string, 0, len(words))
	for _, w := range words {
		if _, ok := seen[w]; ok {
			continue
		}
		seen[w] = struct{}{}
		out = append(out, w)
	}
	return out
}

// gapDedupJaccard —— 词集合 Jaccard（交集/并集）。
func gapDedupJaccard(a, b []string) float64 {
	if len(a) == 0 && len(b) == 0 {
		return 0
	}
	setA := make(map[string]struct{}, len(a))
	for _, w := range a {
		setA[w] = struct{}{}
	}
	setB := make(map[string]struct{}, len(b))
	for _, w := range b {
		setB[w] = struct{}{}
	}
	// 交集
	inter := 0
	for w := range setA {
		if _, ok := setB[w]; ok {
			inter++
		}
	}
	// 并集 = |A| + |B| - |A∩B|
	union := len(setA) + len(setB) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

// gapDedupReviewMin —— review（人工看一眼）的下限。
//
// ★ 2026-12-10（实测调优）：原值 0.50 在真池（1353 条）上给出 **888 对 review** ——
//
//	中文短句 Jaccard 0.5–0.6 太容易踩到，888 对等于没有 review，噪声盖住信号。
//	抬到 0.60 后只留"确实很像但不是同一句"的那一档；merge 阈值（0.70）与 anchor 纪律不变。
const gapDedupReviewMin = 0.60

// gapDedupPlan —— 分块处理候选池，返回 merge 和 review 对。
// 每 200 行一块，块内两两比；块间只比 anchor 相同的。
// 代表件取 cid 最小的那条。
func gapDedupPlan(rows []gapCandidate) (merge [][2]string, review [][2]string) {
	if len(rows) < 2 {
		return nil, nil
	}

	// 只取 status=pending 的行参与去重。
	var pending []gapCandidate
	for _, r := range rows {
		if r.Status == "pending" {
			pending = append(pending, r)
		}
	}
	if len(pending) < 2 {
		return nil, nil
	}

	// 预计算每行的词集。
	wordSets := make([][]string, len(pending))
	for i, r := range pending {
		wordSets[i] = gapDedupKey(r.Raw)
	}

	// 分块：每 200 行一块。
	const chunkSize = 200
	chunks := make([][]int, 0, (len(pending)+chunkSize-1)/chunkSize)
	for i := 0; i < len(pending); i += chunkSize {
		end := i + chunkSize
		if end > len(pending) {
			end = len(pending)
		}
		idx := make([]int, end-i)
		for j := range idx {
			idx[j] = i + j
		}
		chunks = append(chunks, idx)
	}

	// 块内两两比。
	for _, chunk := range chunks {
		for i := 0; i < len(chunk); i++ {
			for j := i + 1; j < len(chunk); j++ {
				a, b := chunk[i], chunk[j]
				jacc := gapDedupJaccard(wordSets[a], wordSets[b])
				if jacc < gapDedupReviewMin {
					continue
				}
				// anchor 不同且都非空 ⇒ 不并。
				anchorA := pending[a].Anchor
				anchorB := pending[b].Anchor
				if anchorA != "" && anchorB != "" && anchorA != anchorB {
					continue
				}
				// 代表 = cid 最小。
				rep, other := pending[a].CID, pending[b].CID
				if rep > other {
					rep, other = other, rep
				}
				if jacc >= 0.70 {
					merge = append(merge, [2]string{rep, other})
				} else {
					review = append(review, [2]string{rep, other})
				}
			}
		}
	}

	// 块间只比 anchor 相同的。
	// 按 anchor 分组（空 anchor 归一组）。
	anchorGroups := make(map[string][]int)
	for i, r := range pending {
		key := r.Anchor
		if key == "" {
			key = "__empty__"
		}
		anchorGroups[key] = append(anchorGroups[key], i)
	}
	for _, group := range anchorGroups {
		if len(group) < 2 {
			continue
		}
		// 块内已比过，这里只比跨块的。
		// 用 chunk 归属判断是否跨块。
		chunkOf := make(map[int]int)
		for ci, chunk := range chunks {
			for _, idx := range chunk {
				chunkOf[idx] = ci
			}
		}
		for i := 0; i < len(group); i++ {
			for j := i + 1; j < len(group); j++ {
				a, b := group[i], group[j]
				if chunkOf[a] == chunkOf[b] {
					continue // 块内已比过
				}
				jacc := gapDedupJaccard(wordSets[a], wordSets[b])
				if jacc < gapDedupReviewMin {
					continue
				}
				rep, other := pending[a].CID, pending[b].CID
				if rep > other {
					rep, other = other, rep
				}
				if jacc >= 0.70 {
					merge = append(merge, [2]string{rep, other})
				} else {
					review = append(review, [2]string{rep, other})
				}
			}
		}
	}

	// 去重（同一对不重复出现）。
	merge = dedupPairs(merge)
	review = dedupPairs(review)

	sort.Slice(merge, func(i, j int) bool {
		if merge[i][0] != merge[j][0] {
			return merge[i][0] < merge[j][0]
		}
		return merge[i][1] < merge[j][1]
	})
	sort.Slice(review, func(i, j int) bool {
		if review[i][0] != review[j][0] {
			return review[i][0] < review[j][0]
		}
		return review[i][1] < review[j][1]
	})

	return merge, review
}

func dedupPairs(pairs [][2]string) [][2]string {
	seen := make(map[[2]string]struct{})
	out := make([][2]string, 0, len(pairs))
	for _, p := range pairs {
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	return out
}

// ---- 子命令 ----

var gapIdeaDedupFields = []string{"merge", "review", "dry_run", "apply", "confirm", "map_file"}

func cmdGapIdeaDedup(inv *invocation, stdout, stderr io.Writer) int {
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}

	pb, err := readGapPool()
	if err != nil {
		fmt.Fprintf(stderr, "%s: 读池件失败（退码 8）：%v\n", progName, err)
		return exitBlocked
	}

	merge, review := gapDedupPlan(pb.Cands)

	// dry-run（默认）：只打屏。
	if !inv.yes {
		fmt.Fprintf(stdout, "去重计划（dry-run · 不写盘）：\n")
		fmt.Fprintf(stdout, "  池件   : %s（%s）\n", gapPoolPath(), gapPoolCountText(pb))
		fmt.Fprintf(stdout, "  merge  : %d 对\n", len(merge))
		for _, p := range merge {
			fmt.Fprintf(stdout, "    %s → %s\n", p[1], p[0])
		}
		fmt.Fprintf(stdout, "  review : %d 对\n", len(review))
		for _, p := range review {
			fmt.Fprintf(stdout, "    %s ↔ %s\n", p[0], p[1])
		}
		if len(merge) == 0 && len(review) == 0 {
			fmt.Fprintf(stdout, "  （无命中）\n")
		}
		return exitOK
	}

	// --apply --confirm=<本机名> --yes：写盘。
	// ★ 2026-12-10 修：`--confirm` 是**全局确认档**，由 main.go 收进 `inv.confirm/inv.confirmGiven`，
	//   不走 `flagVal`（那里永远读不到 ⇒ 用户照 usage 敲也一律被拒「--apply 需要 --confirm」）。
	confirm := strings.TrimSpace(inv.confirm)
	if !inv.confirmGiven || confirm == "" {
		fmt.Fprintf(stderr, "%s: --apply 需要 --confirm=<本机名>\n", progName)
		inv.setErr("usage", "confirm_required", "缺 --confirm")
		return exitUsage
	}

	if len(merge) == 0 {
		fmt.Fprintf(stdout, "去重：无 merge 对可写（review %d 对仅报告）\n", len(review))
		return exitOK
	}

	// 写 gap-dedup-map.jsonl。
	mapPath := filepath.Join(stateDirOf(), "gap-dedup-map.jsonl")
	f, err := os.OpenFile(mapPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		fmt.Fprintf(stderr, "%s: map 件写不进（退码 8）：%v\n", progName, err)
		return exitBlocked
	}
	defer f.Close()

	// 改池行：被并行 status=merged + merged_into=代表 cid。
	// 读回池件逐行改（不删行）。
	poolPath := gapPoolPath()
	lines := pb.Lines
	if len(lines) == 0 {
		fmt.Fprintf(stderr, "%s: 池件为空，无法写\n", progName)
		return exitBlocked
	}

	// 建 cid→lineIndex 映射。
	cidLine := make(map[string]int)
	for i, l := range lines {
		var c gapCandidate
		if err := json.Unmarshal([]byte(l), &c); err != nil {
			continue
		}
		cidLine[c.CID] = i
	}

	ts := gapNow()
	written := 0
	for _, p := range merge {
		repCID, mergedCID := p[0], p[1]
		li, ok := cidLine[mergedCID]
		if !ok {
			continue
		}
		var c gapCandidate
		if err := json.Unmarshal([]byte(lines[li]), &c); err != nil {
			continue
		}
		c.Status = "merged"
		c.MergedInto = repCID
		newLine, err := json.Marshal(c)
		if err != nil {
			continue
		}
		lines[li] = string(newLine)

		// 写 map 行。
		mapEntry := map[string]interface{}{
			"from":  mergedCID,
			"to":    repCID,
			"score": gapDedupJaccard(gapDedupKey(c.Raw), gapDedupKey(pb.Cands[cidLine[repCID]].Raw)),
			"at":    ts,
		}
		b, _ := json.Marshal(mapEntry)
		fmt.Fprintf(f, "%s\n", b)
		written++
	}

	// 写回池件。
	out := strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(poolPath, []byte(out), 0o644); err != nil {
		fmt.Fprintf(stderr, "%s: 池件写回失败（退码 8）：%v\n", progName, err)
		return exitBlocked
	}

	inv.changed = boolPtr(written > 0)
	fmt.Fprintf(stdout, "去重已写：merge %d 对 · map 件 %s\n", written, mapPath)
	fmt.Fprintf(stdout, "  被并行 status=merged + merged_into（原行保留不删）\n")
	fmt.Fprintf(stdout, "  review %d 对（仅报告 · 未写）\n", len(review))
	return exitOK
}
