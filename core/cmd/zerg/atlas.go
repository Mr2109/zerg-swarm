package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// atlas 族实现（B1）：map 已接索引器；show 仍占位（T5）。
// ★ 签名照 main.go:864 的 run 字段：func(*invocation, io.Writer, io.Writer) int。
func cmdAtlasMap(inv *invocation, stdout, stderr io.Writer) int {
	root, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "zerg atlas map：取当前目录失败：%v\n", err)
		return 2
	}
	// v1 只覆盖 core module（仓库根没有 go.mod；多 module 汇总见设计稿 M1，B1 不做）。
	coreDir := filepath.Join(root, "core")
	if _, statErr := os.Stat(filepath.Join(coreDir, "go.mod")); statErr != nil {
		// 允许在 core/ 里直接跑
		coreDir = root
	}
	head := atlasGitHead(root)
	idx, hit := atlasLoadCache(coreDir, head)
	if !hit {
		var idxErr error
		idx, idxErr = BuildAtlasIndex(coreDir, []string{"./..."})
		if idxErr != nil {
			fmt.Fprintf(stderr, "zerg atlas map：%v\n", idxErr)
			return 2
		}
		// 缓存写失败只告警、不改退码：图谱本身已经算出来了，别让写盘问题把只读命令判红。
		if saveErr := atlasSaveCache(coreDir, head, idx); saveErr != nil {
			fmt.Fprintf(stderr, "zerg atlas map：缓存写入失败（不影响本次输出）：%v\n", saveErr)
		}
	}
	fields := []string{"schema", "root", "commit", "generated_at", "nodes", "edges", "stats"}
	picked, msg := atlasJSONPick(inv, fields)
	if msg != "" {
		fmt.Fprintf(stderr, "zerg atlas map：%s\n", msg)
		return 2
	}
	fileSet := map[string]bool{}
	for _, n := range idx.Nodes {
		if n.File != "" {
			fileSet[n.File] = true
		}
	}
	payload := map[string]any{
		"schema":       "zerg/atlas-map/v1",
		"root":         coreDir,
		"commit":       head,
		"generated_at": time.Now().UTC().Format(time.RFC3339),
		"nodes":        idx.Nodes,
		"edges":        idx.Edges,
		"stats": map[string]any{
			"packages": len(pkgsSeen(idx)),
			"files":    len(fileSet),
			"nodes":    len(idx.Nodes),
			"edges":    len(idx.Edges),
		},
	}
	// ★ 默认输出**不含 generated_at**：它会让同一棵树的两跑不一致，而 B1 的判据正是「两跑逐字节同」。
	//   显式 `--json generated_at` 时照给（要时间戳的人自己承担不可比）。
	if len(picked) == 0 {
		picked = []string{"schema", "root", "commit", "nodes", "edges", "stats"}
	}
	if encErr := atlasEmitJSON(stdout, payload, picked); encErr != nil {
		fmt.Fprintf(stderr, "zerg atlas map：写出失败：%v\n", encErr)
		return 2
	}
	return 0
}

// atlasGitHead — 取当前仓库 HEAD（取不到就空串：✗ 不编造提交号）。
func atlasGitHead(dir string) string {
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// pkgsSeen — 索引里出现过的包路径集合（只用来报 stats.packages）。
func pkgsSeen(idx *AtlasIndex) map[string]bool {
	m := map[string]bool{}
	for _, n := range idx.Nodes {
		if n.Kind == "pkg" {
			m[n.ID] = true
		}
	}
	return m
}
