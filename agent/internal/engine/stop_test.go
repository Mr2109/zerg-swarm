package engine

import (
	"syscall"
	"testing"
	"time"
)

// 信号名映射：认识的按名给，不认识的一律回落 TERM（发错信号比发 TERM 更危险）。
func TestSignalByName(t *testing.T) {
	cases := map[string]syscall.Signal{
		"TERM": syscall.SIGTERM,
		"term": syscall.SIGTERM,
		"INT":  syscall.SIGINT,
		"KILL": syscall.SIGKILL,
		"HUP":  syscall.SIGHUP,
		"QUIT": syscall.SIGQUIT,
		"":     syscall.SIGTERM,
		"WAT":  syscall.SIGTERM,
	}
	for in, want := range cases {
		if got := SignalByName(in); got != want {
			t.Fatalf("SignalByName(%q)=%v，期望 %v", in, got, want)
		}
	}
}

// 没声明 stop ⇒ TERM + 默认优雅期。
func TestStopPlanDefaults(t *testing.T) {
	p := StopPlanOf(&EngineSpec{ID: "x"})
	if p.Signal != syscall.SIGTERM || p.Grace != DefaultGrace || len(p.Cmd) != 0 {
		t.Fatalf("默认停机计划不对：%+v", p)
	}
}

// 声明了 grace/signal ⇒ 按声明走。
func TestStopPlanFromSpec(t *testing.T) {
	p := StopPlanOf(&EngineSpec{ID: "x", Stop: StopSpec{Kind: StopSignal, Signal: "INT", GraceS: 3}})
	if p.Signal != syscall.SIGINT {
		t.Fatalf("信号没取到：%v", p.Signal)
	}
	if p.Grace != 3*time.Second {
		t.Fatalf("优雅期没取到：%v", p.Grace)
	}
}

// kind=cmd + cmd 非空 ⇒ 计划里带停机命令（signal 仍作兜底）。
func TestStopPlanCmdKind(t *testing.T) {
	p := StopPlanOf(&EngineSpec{ID: "x", Stop: StopSpec{Kind: StopCmd, Cmd: []string{"rec", "stop"}, GraceS: 5}})
	if len(p.Cmd) != 2 || p.Cmd[0] != "rec" {
		t.Fatalf("停机命令没取到：%v", p.Cmd)
	}
	if p.Signal != syscall.SIGTERM {
		t.Fatalf("signal 兜底应仍是 TERM：%v", p.Signal)
	}
}

// kind=cmd 但没写 cmd ⇒ 不产生停机命令（否则会 exec 空命令）。
func TestStopPlanCmdWithoutCmd(t *testing.T) {
	p := StopPlanOf(&EngineSpec{ID: "x", Stop: StopSpec{Kind: StopCmd}})
	if len(p.Cmd) != 0 {
		t.Fatalf("空 cmd 不该进计划：%v", p.Cmd)
	}
}

// nil 定义也要给一个可用计划，不 panic。
func TestStopPlanNil(t *testing.T) {
	p := StopPlanOf(nil)
	if p.Signal != syscall.SIGTERM || p.Grace != DefaultGrace {
		t.Fatalf("nil 定义的兜底不对：%+v", p)
	}
}
