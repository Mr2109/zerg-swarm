package main

import (
	"os"
	"testing"
)

// TestMain 本轮收尾：删除调查落到仓库根的两个临时文件，并清掉本临时包自身。
func TestMain(m *testing.M) {
	_ = os.Remove("/Volumes/AHZ/00 项目/模型类/Zerg/chat_resume_full.go")
	_ = os.Remove("/Volumes/AHZ/00 项目/模型类/Zerg/remove_tmp.go")
	if wd, err := os.Getwd(); err == nil {
		_ = os.RemoveAll(wd)
	}
	m.Run()
}

