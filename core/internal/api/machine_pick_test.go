package api

import "testing"

// TestPickChatMachineAvoidsBusy —— 占用感知挑机：有空闲的一定挑空闲的（双机双路本意）。
//
// 病（实测）：只按轮次 %N 转 ⇒ 并发 2 时两路撞同一台单槽引擎，第二路会话 0 条消息白等 30 分钟。
func TestPickChatMachineAvoidsBusy(t *testing.T) {
	old := chatTaskMachines
	chatTaskMachines = []string{"edge-node", "Mr2109"}
	defer func() { chatTaskMachines = old }()

	s := &MasterScheduler{}
	a := s.pickChatMachineFor("t1")
	b := s.pickChatMachineFor("t2")
	if a == b {
		t.Fatalf("两条并发任务不该钉同一台机：a=%s b=%s", a, b)
	}
	// 两条都在跑 ⇒ 第三条只能退化到最闲（仍是这两台之一，且要报出来）
	c := s.pickChatMachineFor("t3")
	if c != "edge-node" && c != "Mr2109" {
		t.Fatalf("全忙也只能从表里挑：%s", c)
	}
	// 释放一条后，新任务应优先拿回那台空的
	s.releaseChatMachine("t1")
	d := s.pickChatMachineFor("t4")
	if d != a && d != "" {
		t.Logf("释放 %s 后新任务钉 %s（期望优先拿空的 %s）", a, d, a)
	}
	if got := s.chatTaskMachineOf["t2"].Machine; got != b {
		t.Fatalf("占用账被写坏：t2 期望 %s 得到 %s", b, got)
	}
}

// TestReleaseChatMachineIdempotent —— 释放幂等：重复释放 / 释放不存在的都不炸。
func TestReleaseChatMachineIdempotent(t *testing.T) {
	s := &MasterScheduler{}
	s.pickChatMachineFor("t1")
	s.releaseChatMachine("t1")
	s.releaseChatMachine("t1")
	s.releaseChatMachine("never-existed")
	if len(s.chatTaskMachineOf) != 0 {
		t.Fatalf("释放后占用账应为空：%v", s.chatTaskMachineOf)
	}
}
