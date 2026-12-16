package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// doctorTCCItem — macOS TCC permission check (read-only).
// Tries to list ~/Desktop, ~/Documents, ~/Downloads; failure = TCC not granted.
func doctorTCCItem() map[string]string {
	if runtime.GOOS != "darwin" {
		return map[string]string{
			"name": "TCC 权限", "verdict": "SKIP",
			"detail": "非 macOS（" + runtime.GOOS + "）",
			"advice": "",
		}
	}
	home := os.Getenv("HOME")
	if home == "" {
		return map[string]string{
			"name": "TCC 权限", "verdict": "SKIP",
			"detail": "HOME 未设",
			"advice": "",
		}
	}
	dirs := []string{"Desktop", "Documents", "Downloads"}
	var blocked []string
	for _, d := range dirs {
		p := filepath.Join(home, d)
		if _, err := os.ReadDir(p); err != nil {
			blocked = append(blocked, d)
		}
	}
	if len(blocked) > 0 {
		return map[string]string{
			"name": "TCC 权限", "verdict": "FAIL",
			"detail": "TCC 未授权: " + strings.Join(blocked, ", "),
			"advice": "系统设置 > 隐私与安全性 > 文件与文件夹 (或完全磁盘访问权限) > 勾选终端/虫族",
		}
	}
	return map[string]string{
		"name": "TCC 权限", "verdict": "PASS",
		"detail": "Desktop/Documents/Downloads 均可读",
		"advice": "",
	}
}
