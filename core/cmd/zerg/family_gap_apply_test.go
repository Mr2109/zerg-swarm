package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// TestGapEvidenceParse —— 证据三格格式判据：档闭集 / cmd 非空 / rc 整数 / reading ≥10 字。
func TestGapEvidenceParse(t *testing.T) {
	good := []string{
		"E1:core/cmd/zerg/family_gap.go:391:池行结构体就在这里定义",
		"E2:zerg fs run --help:0:白名单首词只放只读工具",
		"E3:go test ./internal/x -run T:1:沙箱复现出 panic 行",
	}
	for _, s := range good {
		if _, err := gapEvidenceParse(s); err != nil {
			t.Fatalf("应通过但被拒：%q err=%v", s, err)
		}
	}
	bad := []string{
		"",            // 空
		"E1:cmd:0:太短", // reading <10 字
		"E4:cmd:0:档位不在闭集里啊啊啊", // 档错
		"E1::0:命令为空不许通过啊",     // cmd 空
		"E1:cmd:abc:退出码不是整数啊", // rc 非整数
		"E1:cmd:0",            // 段数不足
	}
	for _, s := range bad {
		if _, err := gapEvidenceParse(s); err == nil {
			t.Fatalf("应拒绝但通过：%q", s)
		}
	}
}

// TestGapRetryAfterParse —— `+Nd` 与 RFC3339 都收；非法写法一律拒。
func TestGapRetryAfterParse(t *testing.T) {
	for _, s := range []string{"", "+7d", "+1d", "2026-12-01T00:00:00+08:00"} {
		if _, err := gapRetryAfterParse(s); err != nil {
			t.Fatalf("应通过但被拒：%q err=%v", s, err)
		}
	}
	for _, s := range []string{"+0d", "+xd", "7d", "明天", "2026-13-01T00:00:00Z"} {
		if _, err := gapRetryAfterParse(s); err == nil {
			t.Fatalf("应拒绝但通过：%q", s)
		}
	}
}

// TestGapIdeaApplyOtherRowsByteStable —— K5：`apply` 只改目标 cid 那一行，**其余行逐字节不变**。
// 这是「旧行不回写」的防回潮判据（实现：gapPoolApply 只替换目标行，其余行从原文件照抄）。
func TestGapIdeaApplyOtherRowsByteStable(t *testing.T) {
	p := triageTestPool(t, []string{
		triageTestCand("BS-1", "egg", "pending"),
		triageTestCand("BS-2", "egg", "pending"),
		triageTestCand("BS-3", "egg", "pending"),
	})
	before, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("读池件失败：%v", err)
	}
	beforeLines := strings.Split(strings.TrimRight(string(before), "\n"), "\n")

	inv := &invocation{kv: map[string][]string{
		"--verdict":  {"verified"},
		"--evidence": {"E2:gofmt -l core:0:输出为空即无未格式化件"},
	}, yes: true, args: []string{"BS-2"}, path: []string{"gap", "idea", "apply"}}
	var out, errb bytes.Buffer
	if rc := cmdGapIdeaApply(inv, &out, &errb); rc != exitOK {
		t.Fatalf("apply 应 rc=0，实际 %d；stderr=%s", rc, errb.String())
	}
	after, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("复查失败：%v", err)
	}
	afterLines := strings.Split(strings.TrimRight(string(after), "\n"), "\n")
	if len(afterLines) != len(beforeLines) {
		t.Fatalf("行数变了：%d → %d", len(beforeLines), len(afterLines))
	}
	changed := 0
	for i := range beforeLines {
		if beforeLines[i] != afterLines[i] {
			changed++
			if !strings.Contains(afterLines[i], `"verdict":"verified"`) {
				t.Fatalf("第 %d 行变了但不是核证写回：%s", i+1, afterLines[i])
			}
		}
	}
	if changed != 1 {
		t.Fatalf("应只改 1 行，实际改 %d 行", changed)
	}
}
