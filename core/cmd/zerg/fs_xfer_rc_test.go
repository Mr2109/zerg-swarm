// family_fs_xfer_rc_test.go —— `fs push/pull` 退码扩档验证（T5a）。
//
// 落点 `package main`（内部测试）：直验退码常量表自洽。
//
// 既有三态 0/1/2 语义不变，3–7 仅 `fs push/pull` 使用：
// 3 白名单越界 · 4 校验失败 · 5 磁盘满 · 6 鉴权失败 · 7 目标被占。
package main

import "testing"

// TestFSXferExitCodesDistinct —— 断言 0..7 七档互不相同，且 3..7 与退码表一致。
func TestFSXferExitCodesDistinct(t *testing.T) {
	got := map[string]int{
		"exitOK":           exitOK,
		"exitFail":         exitFail,
		"exitUsage":        exitUsage,
		"exitWhitelist":    exitWhitelist,
		"exitVerifyFailed": exitVerifyFailed,
		"exitDiskFull":     exitDiskFull,
		"exitAuthFailed":   exitAuthFailed,
		"exitOccupied":     exitOccupied,
	}

	want := map[string]int{
		"exitOK":           0,
		"exitFail":         1,
		"exitUsage":        2,
		"exitWhitelist":    3,
		"exitVerifyFailed": 4,
		"exitDiskFull":     5,
		"exitAuthFailed":   6,
		"exitOccupied":     7,
	}

	// 1) 与退码表逐字一致。
	for name, code := range want {
		gotCode, ok := got[name]
		if !ok {
			t.Fatalf("缺常量 %s", name)
		}
		if gotCode != code {
			t.Fatalf("%s = %d，want %d", name, gotCode, code)
		}
	}

	// 2) 0..7 七档互不相同。
	for _, code := range got {
		count := 0
		for _, other := range got {
			if other == code {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("退码 %d 出现 %d 次，要求互不相同", code, count)
		}
	}
}
