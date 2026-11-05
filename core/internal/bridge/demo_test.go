package bridge

// demo_test.go —— 走**真出口**（Config.Sink 缺省 ⇒ log.Printf）跑一遍断线与重连。
//
// 为什么单开一个文件：其余用例都把 Sink 接到内存里判逐字格式；
// 验收要贴的"真行"必须由**生产路径的日志出口**产生，不能是测试自己 fmt.Println 的仿制品。
// 跑法：go test ./internal/bridge -run TestDemo -v

import (
	"testing"
	"time"
)

// TestDemoOfflineThenReconnectLogs —— 真出口两行：🔌 断开 + ♻️ 重连对齐。
func TestDemoOfflineThenReconnectLogs(t *testing.T) {
	clk := newClock(t)
	b := New(Config{OfflineAfter: 30 * time.Second, Now: clk.Now}) // 缺省 Sink ⇒ log.Printf

	b.Reg.Enqueue("task-1793023596966692000")
	b.Reg.Enqueue("task-1793023596966692001")
	b.Heartbeat("edge-node")

	clk.Advance(30 * time.Second)
	b.Sweep() // 真行①：🔌 bridge 断开 edge-node 已 30s

	clk.Advance(12 * time.Second)
	al, err := b.Reconnect(Report{Machine: "edge-node", Running: []string{
		"task-1793023596966692000", "task-1793023596966692001",
	}})
	if err != nil {
		t.Fatal(err)
	}
	// 真行②：♻️ bridge 重连 edge-node 对齐：running=2 pending=0 纠偏=2
	if al.Corrected != 2 {
		t.Fatalf("演示用例的纠偏数应为 2，实得 %+v", al)
	}
	t.Logf("对齐结果：%s（adopted=%v）", al.Line(), al.Adopted)
}
