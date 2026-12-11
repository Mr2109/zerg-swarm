package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// negCtlOverlayArgs 读环境变量 ZERG_NEG_FILE / ZERG_NEG_FIND / ZERG_NEG_REPLACE：
//
//	三者都设了 ⇒ 生成「改坏后的副本」+ overlay JSON，返回 []string{"-overlay", <overlay路径>}；
//	都没设 ⇒ 返回 nil, nil（正常路径不受影响）；
//	只设了部分 ⇒ 返回错误（不许半生效）。
//
// ★ 零写盘：副本与 overlay 都落在 os.MkdirTemp 出来的临时目录里，仓库一个字节不动。
func negCtlOverlayArgs() ([]string, error) {
	file := strings.TrimSpace(os.Getenv("ZERG_NEG_FILE"))
	find := os.Getenv("ZERG_NEG_FIND")
	repl := os.Getenv("ZERG_NEG_REPLACE")
	if file == "" && find == "" && repl == "" {
		return nil, nil
	}
	if file == "" || find == "" || repl == "" {
		return nil, fmt.Errorf("ZERG_NEG_FILE/FIND/REPLACE 必须同时给（只能给 2 个 ⇒ 不许半生效）")
	}
	absOrig, err := filepath.Abs(file)
	if err != nil {
		return nil, err
	}
	src, err := os.ReadFile(absOrig)
	if err != nil {
		return nil, err
	}
	out, err := negCtlApplyReplace(string(src), find, repl)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "zerg-neg-ctl-")
	if err != nil {
		return nil, err
	}
	copyPath := filepath.Join(dir, filepath.Base(absOrig))
	if err := os.WriteFile(copyPath, []byte(out), 0o644); err != nil {
		return nil, err
	}
	ovPath := filepath.Join(dir, "overlay.json")
	if err := os.WriteFile(ovPath, []byte(negCtlOverlayJSON(absOrig, copyPath)), 0o644); err != nil {
		return nil, err
	}
	return []string{"-overlay", ovPath}, nil
}
