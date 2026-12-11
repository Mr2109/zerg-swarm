package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// atlasShowResult — `atlas show` 的机读面（字段表 = 命令树 fields：def/refs/callers/callees）。
//
// ★ v1 能力边界（如实写在这里，别让下游误读）：
//   - refs：来自索引里的「文件 → 符号 (kind=uses)」边 ⇒ 能回答「哪些文件用了它、各用了多少处」，
//     但**给不出引用处的具体行号**（索引当前不记 use 位置）。
//   - callers / callees：v1 **不建调用边**（那需要在 uses 里再做一遍「所在函数」归属分析），
//     恒返回空数组，不是「没有调用者」的意思 —— 调用方须看 refs。
type atlasShowResult struct {
	Def     AtlasNode   `json:"def"`
	Refs    []atlasRef  `json:"refs"`
	Callers []AtlasNode `json:"callers"`
	Callees []AtlasNode `json:"callees"`
}

// atlasRef — 一处引用面：哪个文件用了这次查询的符号多少次。
type atlasRef struct {
	File string `json:"file"`
	Uses int    `json:"uses"`
}

// atlasFindNode — 按「符号名 / 完整 ID / 件:行」三种形态查一个节点。
func atlasFindNode(idx *AtlasIndex, arg string) (AtlasNode, error) {
	// ① 件:行
	if i := strings.LastIndex(arg, ":"); i > 0 {
		if line, err := strconv.Atoi(arg[i+1:]); err == nil {
			file := arg[:i]
			var best AtlasNode
			found := false
			for _, n := range idx.Nodes {
				if n.File != file || n.Line == 0 || n.Line > line {
					continue
				}
				if !found || n.Line > best.Line {
					best, found = n, true
				}
			}
			if found {
				return best, nil
			}
			return AtlasNode{}, fmt.Errorf("件 %s 里没有 ≤%d 行的符号", file, line)
		}
	}
	// ② 完整 ID
	for _, n := range idx.Nodes {
		if n.ID == arg {
			return n, nil
		}
	}
	// ③ 裸名：取 ID 末段（`…|recv|name` 的最后一段）相等的唯一命中
	var hits []AtlasNode
	for _, n := range idx.Nodes {
		id := n.ID
		if j := strings.LastIndex(id, "|"); j >= 0 {
			id = id[j+1:]
		}
		if id == arg {
			hits = append(hits, n)
		}
	}
	switch len(hits) {
	case 1:
		return hits[0], nil
	case 0:
		return AtlasNode{}, fmt.Errorf("没有叫 %q 的符号（可用 `zerg atlas map` 看全图）", arg)
	default:
		return AtlasNode{}, fmt.Errorf("%q 有 %d 个同名符号，请给完整 ID 或 件:行", arg, len(hits))
	}
}

// cmdAtlasShow — 实现 `zerg atlas show <符号|件:行>`。
func cmdAtlasShow(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) != 1 {
		fmt.Fprintln(stderr, "用法：zerg atlas show <符号|件:行>")
		return 2
	}
	root, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "zerg atlas show：取当前目录失败：%v\n", err)
		return 2
	}
	coreDir := filepath.Join(root, "core")
	if _, statErr := os.Stat(filepath.Join(coreDir, "go.mod")); statErr != nil {
		coreDir = root
	}
	head := atlasGitHead(root)
	idx, hit := atlasLoadCache(coreDir, head)
	if !hit {
		var idxErr error
		idx, idxErr = BuildAtlasIndex(coreDir, []string{"./..."})
		if idxErr != nil {
			fmt.Fprintf(stderr, "zerg atlas show：%v\n", idxErr)
			return 2
		}
		if saveErr := atlasSaveCache(coreDir, head, idx); saveErr != nil {
			fmt.Fprintf(stderr, "zerg atlas show：缓存写入失败（不影响本次输出）：%v\n", saveErr)
		}
	}
	def, ferr := atlasFindNode(idx, inv.args[0])
	if ferr != nil {
		fmt.Fprintf(stderr, "zerg atlas show：%v\n", ferr)
		return 2
	}
	counts := map[string]int{}
	for _, e := range idx.Edges {
		if e.To == def.ID && e.Kind == "uses" {
			counts[e.From]++
		}
	}
	out := atlasShowResult{Def: def, Refs: []atlasRef{}, Callers: []AtlasNode{}, Callees: []AtlasNode{}}
	for f, n := range counts {
		out.Refs = append(out.Refs, atlasRef{File: f, Uses: n})
	}
	// 定序：引用面按文件字典序（两跑逐字节同）
	for i := 1; i < len(out.Refs); i++ {
		for j := i; j > 0 && out.Refs[j].File < out.Refs[j-1].File; j-- {
			out.Refs[j], out.Refs[j-1] = out.Refs[j-1], out.Refs[j]
		}
	}
	fields := []string{"def", "refs", "callers", "callees"}
	picked, msg := atlasJSONPick(inv, fields)
	if msg != "" {
		fmt.Fprintf(stderr, "zerg atlas show：%s\n", msg)
		return 2
	}
	payload := map[string]any{"def": out.Def, "refs": out.Refs, "callers": out.Callers, "callees": out.Callees}
	if len(picked) == 0 {
		picked = fields
	}
	if encErr := atlasEmitJSON(stdout, payload, picked); encErr != nil {
		fmt.Fprintf(stderr, "zerg atlas show：写出失败：%v\n", encErr)
		return 2
	}
	return 0
}
