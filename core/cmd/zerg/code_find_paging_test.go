package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// readFamilyCode 读同目录的真实实现件 family_code.go。
// 缺口 09-03 回归：钉住「code find 有全量出口」口径。
// 只读任务点名的这一个件，不越权扫仓。
func readFamilyCode(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller 失败")
	}
	src := filepath.Join(filepath.Dir(thisFile), "family_code.go")
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("读 family_code.go 失败: %v", err)
	}
	return string(b)
}

// TestCodeFindPagingFlags 断言 1：code find 翻页旗标 --limit 与 --offset
// 同时存在于真实实现件 family_code.go 的旗标字面量里。
func TestCodeFindPagingFlags(t *testing.T) {
	src := readFamilyCode(t)
	if !strings.Contains(src, "--limit") {
		t.Error("family_code.go 缺 --limit（code find 翻页旗标）")
	}
	if !strings.Contains(src, "--offset") {
		t.Error("family_code.go 缺 --offset（code find 翻页旗标）")
	}
}

// TestCodeShowFullFlag 断言 2：code show 的 --full 全读出口
// 存在于真实实现件 family_code.go（code show 用法串 / 旗标字面量）。
func TestCodeShowFullFlag(t *testing.T) {
	src := readFamilyCode(t)
	if !strings.Contains(src, "--full") {
		t.Error("family_code.go 缺 --full（code show 全读出口）")
	}
}

// TestCodeFindJSONTruncatedField 断言 3：--json 字段清单含 truncated
// （真实实现件 family_code.go 的 allowed 字段表里的 "truncated" 字面量）。
func TestCodeFindJSONTruncatedField(t *testing.T) {
	src := readFamilyCode(t)
	if !strings.Contains(src, "truncated") {
		t.Error("family_code.go 缺 truncated（--json 字段清单）")
	}
}
