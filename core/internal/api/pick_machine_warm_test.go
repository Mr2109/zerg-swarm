package api

import "testing"

// fakeStore —— 只为挑机判据造机器快照（真 store 要起网关，这里只要 Model/Healthy 两格）。
type fakeStore struct{ m map[string]*FleetSnapshotLite }

func (f *fakeStore) MachineSnapshot(machine string) *FleetSnapshotLite { return f.m[machine] }

// 判据：**谁驻留了模型就发给谁**（Mr2109 2026-11-23 定）。
//
// 实测病：两条任务都被钉到 ms01，而 ms01 上 llama-server 一个都没有（GPU 0%、94xx 空）
// ⇒ 全程没有一次真推理。根因是挑机只看「轮转+空闲」，不看驻留快照。
func TestPickChatMachinePrefersWarm(t *testing.T) {
	old := chatTaskMachines
	chatTaskMachines = []string{"x3", "ms01"}
	defer func() { chatTaskMachines = old }()

	s := &MasterScheduler{store: &fakeStore{m: map[string]*FleetSnapshotLite{
		"x3":   {Healthy: true, Model: "ornith-1.5-35b"},
		"ms01": {Healthy: true, Model: "other-model"},
	}}}
	got := s.pickChatMachineForModel("t-warm", "ornith-1.5-35b")
	if got != "x3" {
		t.Fatalf("应钉驻留该模型的 x3，得到 %s", got)
	}
}

// 判据：没有热机时仍要派人（冷启兜底），且不因为「都不热」就不派。
func TestPickChatMachineColdFallback(t *testing.T) {
	old := chatTaskMachines
	chatTaskMachines = []string{"x3", "ms01"}
	defer func() { chatTaskMachines = old }()

	s := &MasterScheduler{store: &fakeStore{m: map[string]*FleetSnapshotLite{
		"x3":   {Healthy: true, Model: ""},
		"ms01": {Healthy: true, Model: ""},
	}}}
	if got := s.pickChatMachineForModel("t-cold", "ornith-1.5-35b"); got == "" {
		t.Fatal("两台都冷也要派人（冷启兜底）")
	}
}

// 判据：热机在忙时，**走空闲冷机并行冷启**（Mr2109 拍板的 A 方案），
// 而不是把第二条也压到同一台单槽引擎上排队。
func TestPickChatMachineWarmBusyFallsToIdleCold(t *testing.T) {
	old := chatTaskMachines
	chatTaskMachines = []string{"x3", "ms01"}
	defer func() { chatTaskMachines = old }()

	s := &MasterScheduler{store: &fakeStore{m: map[string]*FleetSnapshotLite{
		"x3":   {Healthy: true, Model: "ornith-1.5-35b"},
		"ms01": {Healthy: true, Model: ""},
	}}}
	// 第一条：热机空闲 ⇒ x3
	if got := s.pickChatMachineForModel("t-busy-x3", "ornith-1.5-35b"); got != "x3" {
		t.Fatalf("第一条应落热机 x3，得到 %s", got)
	}
	// 第二条同模型：热机忙 ⇒ 冷机（ms01）冷启并行，不挤同一台单槽引擎
	if got := s.pickChatMachineForModel("t-second", "ornith-1.5-35b"); got != "ms01" {
		t.Fatalf("热机忙时应走空闲冷机（A 方案），得到 %s", got)
	}
}
