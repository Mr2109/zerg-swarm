package main

import (
	"strings"
	"testing"
)

func TestTaskStepNextNEmpty(t *testing.T) {
	d := taskStepsDoc{}
	if got := taskStepNextN(d); got != 1 {
		t.Fatalf("空步清单期望 N=1，收到 %d", got)
	}
}

func TestTaskStepNextNMax(t *testing.T) {
	d := taskStepsDoc{Steps: []taskStep{{N: 1}, {N: 3}}}
	if got := taskStepNextN(d); got != 4 {
		t.Fatalf("N=1,3 期望 N=4（按最大值+1，不补空洞），收到 %d", got)
	}
}

func TestTaskStepMarkDoneOK(t *testing.T) {
	d := taskStepsDoc{Steps: []taskStep{{N: 1}, {N: 2, Done: false}}}
	err := taskStepMarkDone(&d, 2, "cmd=x · rc=0 · reading=ok")
	if err != nil {
		t.Fatalf("标 N=2 done 不应出错：%v", err)
	}
	s, ok := taskStepFindN(d, 2)
	if !ok {
		t.Fatalf("N=2 未找到")
	}
	if !s.Done {
		t.Fatalf("N=2 Done 应为 true")
	}
	if s.Evidence != "cmd=x · rc=0 · reading=ok" {
		t.Fatalf("N=2 Evidence 应原样存入，收到 %q", s.Evidence)
	}
	if o, ok := taskStepFindN(d, 1); !ok || o.Done {
		t.Fatalf("N=1 不应被改动")
	}
}

func TestTaskStepMarkDoneMissing(t *testing.T) {
	d := taskStepsDoc{Steps: []taskStep{{N: 1}, {N: 2}}}
	err := taskStepMarkDone(&d, 9, "cmd=x · rc=0 · reading=ok")
	if err == nil {
		t.Fatalf("N=9 不存在应报错")
	}
	if got := err.Error(); len(got) == 0 || !strings.Contains(got, "9") {
		t.Fatalf("错误应点名步号 9，收到 %q", got)
	}
}

func TestTaskStepMarkDoneIdempotent(t *testing.T) {
	d := taskStepsDoc{Steps: []taskStep{{N: 1, Done: true}}}
	err := taskStepMarkDone(&d, 1, "cmd=y · rc=0 · reading=ok")
	if err != nil {
		t.Fatalf("已 done 再标应幂等（err==nil），收到：%v", err)
	}
	s, ok := taskStepFindN(d, 1)
	if !ok || !s.Done {
		t.Fatalf("N=1 应仍是 done")
	}
	if s.Evidence != "cmd=y · rc=0 · reading=ok" {
		t.Fatalf("幂等：evidence 应被本次覆盖为本次值")
	}
}

// TestStepCheckMachinesafeRejects — 按步驱动 P7：CLI 侧自写轻校验，拒自然语言 + 拒弱证据源。
func TestStepCheckMachinesafeRejects(t *testing.T) {
	// 拒自然语言。
	cases := map[string]bool{
		"自己看看产物对不对":            true,
		"自行检查是否成功":              true,
		"手动验证一下":                 true,
		"肉眼看看":                     true,
		"大概看一眼输出":                 true,
		"help 看用法":                  true,
		"--help":                      true,
		"gap show GAP-1":              true,
		"gap ls 看缺口":                 true,
		"ls":                          true,
		"ls -la /tmp":                 true,
		"看 status":                   true,
		"task status":                 true,
		"zerg core status":            true,
		// 放行：可机检命令（带过滤/输出/断言）。
		"zerg gap ls --json":          false,
		"go test ./...":               false,
		"ls -la && grep ok out.txt":   false,
		"cat out.txt | wc -l":         false,
		"zerg core restart":           false,
		"zerg core reload":            false,
	}
	for in, wantReject := range cases {
		gotReject, why := stepCheckMachinesafeRejects(in)
		if gotReject != wantReject {
			t.Fatalf("check=%q 期望 reject=%v，收到 reject=%v (why=%q)", in, wantReject, gotReject, why)
		}
	}
}

// TestStepCheckMachinesafeRejectsCaseInsensitive — 大小写不敏感（自然语言关键词）。
func TestStepCheckMachinesafeRejectsCaseInsensitive(t *testing.T) {
	if rejected, _ := stepCheckMachinesafeRejects("SELF 看看"); !rejected {
		t.Fatalf("自然语言应被拒，收到放行")
	}
}

