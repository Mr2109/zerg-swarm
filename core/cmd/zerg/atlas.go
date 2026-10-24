package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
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
	idx, idxErr := BuildAtlasIndex(coreDir, []string{"./..."})
	if idxErr != nil {
		fmt.Fprintf(stderr, "zerg atlas map：%v\n", idxErr)
		return 2
	}
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if encErr := enc.Encode(idx); encErr != nil {
		fmt.Fprintf(stderr, "zerg atlas map：写出失败：%v\n", encErr)
		return 2
	}
	return 0
}
