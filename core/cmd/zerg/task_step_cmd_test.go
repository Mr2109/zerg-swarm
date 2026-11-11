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
