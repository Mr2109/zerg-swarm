package api

import (
	"testing"
	"time"
)

// 判据：任务→机器是**短时租约**（Mr2109 2026-11-23 定：不是终身绑定，基于 kv 短时绑定）。
//  1. 租约内重派 ⇒ 沿用原机（一次运行不换机）
//  2. 租约过期 ⇒ 不再沿用，按空闲重挑
//  3. 终态释放 ⇒ 租约清掉
//  4. 全忙也要派人（不许因为忙就不派）
func TestPickChatMachineSticky(t *testing.T) {
	s := &MasterScheduler{}
	first := s.pickChatMachineForTask("task-A", "")
	if first == "" {
		t.Fatal("未绑定时应挑出机器")
	}
	// ① 租约内 ⇒ 沿用
	if got := s.pickChatMachineForTask("task-A", ""); got != first {
		t.Fatalf("租约内必须沿用: got=%s want=%s", got, first)
	}

	// ② 租约过期 ⇒ 重新择优（另一台空闲时应能换过去）
	s.machineMu.Lock()
	s.chatTaskMachineOf["task-A"] = machineLease{Machine: "edge-node", ExpireAt: time.Now().Add(-time.Second)}
	s.machineMu.Unlock()
	if got := s.pickChatMachineForTask("task-A", ""); got == "edge-node" {
		t.Fatalf("租约已过期，不应再沿用 edge-node（got=%s）", got)
	}

	// ③ 终态释放
	s.releaseChatMachine("task-A")
	s.machineMu.Lock()
	_, still := s.chatTaskMachineOf["task-A"]
	s.machineMu.Unlock()
	if still {
		t.Fatal("终态后租约应被清掉")
	}

	// ④ 全忙仍要派人
	_ = s.pickChatMachineForTask("b1", "")
	_ = s.pickChatMachineForTask("b2", "")
	if m := s.pickChatMachineForTask("b3", ""); m == "" {
		t.Fatal("全忙也要派人")
	}
}

// 判据：非终态收口 ⇒ 续租到满额（「这一轮还在跑」），不会因为一次 paused 就丢机。
func TestRenewChatMachineLease(t *testing.T) {
	s := &MasterScheduler{}
	m := s.pickChatMachineForTask("task-R", "")
	if m == "" {
		t.Fatal("应挑出机器")
	}
	s.machineMu.Lock()
	s.chatTaskMachineOf["task-R"] = machineLease{Machine: m, ExpireAt: time.Now().Add(time.Second)}
	s.machineMu.Unlock()
	s.renewChatMachineLease("task-R")
	s.machineMu.Lock()
	l := s.chatTaskMachineOf["task-R"]
	s.machineMu.Unlock()
	if time.Until(l.ExpireAt) < chatMachineLeaseTTL-time.Minute {
		t.Fatalf("续租后应接近满额: 剩 %s（TTL %s）", time.Until(l.ExpireAt), chatMachineLeaseTTL)
	}
}
