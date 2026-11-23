package api

import "testing"

// fakeStore —— 只为挑机判据造机器快照（真 store 要起网关，这里只要 Model/Healthy 两格）。
type fakeStore struct{ m map[string]*FleetSnapshotLite }

func (f *fakeStore) MachineSnapshot(machine string) *FleetSnapshotLite { return f.m[machine] }

// 判据：**谁驻留了模型就发给谁**（Mr2109 2026-11-23 定）。
//
// 实测病：两条任务都被钉到 Mr2109，而 Mr2109 上 llama-server 一个都没有（GPU 0%、94xx 空）
// ⇒ 全程没有一次真推理。根因是挑机只看「轮转+空闲」，不看驻留快照。
func TestPickChatMachinePrefersWarm(t *testing.T) {
	old := chatTaskMachines
	chatTaskMachines = []string{"edge-node", "Mr2109"}
	defer func() { chatTaskMachines = old }()

	s := &MasterScheduler{store: &fakeStore{m: map[string]*FleetSnapshotLite{
		"edge-node":   {Healthy: true, Model: "example-35b-v2"},
		"Mr2109": {Healthy: true, Model: "other-model"},
	}}}
	got := s.pickChatMachineForModel("t-warm", "example-35b-v2")
	if got != "edge-node" {
		t.Fatalf("应钉驻留该模型的 edge-node，得到 %s", got)
	}
}

// 判据：没有热机时仍要派人（冷启兜底），且不因为「都不热」就不派。
func TestPickChatMachineColdFallback(t *testing.T) {
	old := chatTaskMachines
	chatTaskMachines = []string{"edge-node", "Mr2109"}
	defer func() { chatTaskMachines = old }()

	s := &MasterScheduler{store: &fakeStore{m: map[string]*FleetSnapshotLite{
		"edge-node":   {Healthy: true, Model: ""},
		"Mr2109": {Healthy: true, Model: ""},
	}}}
	if got := s.pickChatMachineForModel("t-cold", "example-35b-v2"); got == "" {
		t.Fatal("两台都冷也要派人（冷启兜底）")
	}
}

// 判据：热机在忙时，**走空闲冷机并行冷启**（Mr2109 拍板的 A 方案），
// 而不是把第二条也压到同一台单槽引擎上排队。
func TestPickChatMachineWarmBusyFallsToIdleCold(t *testing.T) {
	old := chatTaskMachines
	chatTaskMachines = []string{"edge-node", "Mr2109"}
	defer func() { chatTaskMachines = old }()

	s := &MasterScheduler{store: &fakeStore{m: map[string]*FleetSnapshotLite{
		"edge-node":   {Healthy: true, Model: "example-35b-v2"},
		"Mr2109": {Healthy: true, Model: ""},
	}}}
	// 第一条：热机空闲 ⇒ edge-node
	if got := s.pickChatMachineForModel("t-busy-x3", "example-35b-v2"); got != "edge-node" {
		t.Fatalf("第一条应落热机 edge-node，得到 %s", got)
	}
	// 第二条同模型：热机忙 ⇒ 冷机（Mr2109）冷启并行，不挤同一台单槽引擎
	if got := s.pickChatMachineForModel("t-second", "example-35b-v2"); got != "Mr2109" {
		t.Fatalf("热机忙时应走空闲冷机（A 方案），得到 %s", got)
	}
}
