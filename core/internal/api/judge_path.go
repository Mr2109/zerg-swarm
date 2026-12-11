package api

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ArtifactPathAllowed 断言目标是否在允许范围：
//
//	① 仓内路径（相对仓根，不以 .. 开头，不是绝对路径指向仓外）
//	② 本任务工作目录 <taskWorkRoot>/<taskID>/
//
// 其它（/tmp、别任务目录、$HOME 任意位置）一律不许当证据。
func ArtifactPathAllowed(taskID, path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	// ★ 2026-11-21：**先判「本任务工作目录」再判临时目录**。
	//   原来临时目录判在前面，而任务目录本身可能就落在临时根下（测试把状态目录切到 t.TempDir() 时
	//   实测必红 4 条）——顺序错了会把合法产物当临时件拒掉。
	workDir := filepath.Join(taskWorkRoot(), taskID)
	if strings.HasPrefix(filepath.Clean(path), filepath.Clean(workDir)+string(os.PathSeparator)) {
		return true
	}
	if strings.HasPrefix(path, "/tmp/") || strings.HasPrefix(path, os.TempDir()) {
		return false
	}
	root := stepRepoRoot()
	if !filepath.IsAbs(path) {
		// 相对路径：不许往上跳
		clean := filepath.Clean(path)
		return !strings.HasPrefix(clean, "..")
	}
	return root != "" && strings.HasPrefix(filepath.Clean(path), filepath.Clean(root)+string(os.PathSeparator))
}

// ArtifactFresh 产物是否在本 attempt 之内产生（mtime 不早于 since）。
// 旧的产物不能拿来给新的 attempt 作证。
func ArtifactFresh(path string, since time.Time) bool {
	st, err := os.Stat(path)
	if err != nil {
		return false
	}
	return !st.ModTime().Before(since)
}
