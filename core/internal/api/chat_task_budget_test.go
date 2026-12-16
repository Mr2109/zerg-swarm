package api

import "testing"

// 判据：任务路径的压缩预算 = 可用窗口的一半（并受 32000 下限与可用窗口上限约束），
// env 覆盖优先；窗口读不到 ⇒ 0（交回 loopcore 缺省，✗ 不猜）。
//
// 为什么必须有这条：任务路径此前不传 CompactBudget ⇒ 落 32000，262K 模型只用 12%，
// 11 轮就 compression_exhausted（实测）。这条用例把“按窗口算”钉住，防回退。
func TestTaskCompactBudget(t *testing.T) {
	// 用 env 给一个已知 ctx，避开对具体模型档案的依赖
	t.Setenv("ZERG_CHAT_CTX_TOKENS", "200000")
	t.Setenv(EnvTaskCompactBudget, "")

	budget, avail := taskCompactBudget("TestModel-无档案", "sys", func(k string) string { return "" })
	if avail <= 0 {
		t.Skipf("可用窗口读不到（avail=%d）⇒ 本机口径不适用，跳过", avail)
	}
	want := avail / 2
	if want < 32000 {
		want = 32000
	}
	if want > avail {
		want = avail
	}
	if budget != want {
		t.Fatalf("半窗预算不符: got=%d want=%d（avail=%d）", budget, want, avail)
	}

	// env 覆盖优先（但要夹在 [32000, avail]）
	got, _ := taskCompactBudget("TestModel-无档案", "sys", func(k string) string {
		if k == EnvTaskCompactBudget {
			return "40000"
		}
		return ""
	})
	if got != 40000 {
		t.Fatalf("env 覆盖未生效: got=%d want=40000", got)
	}

	// 超窗口的覆盖 ⇒ 夹到可用窗口
	got2, avail2 := taskCompactBudget("TestModel-无档案", "sys", func(k string) string {
		if k == EnvTaskCompactBudget {
			return "999999999"
		}
		return ""
	})
	if got2 != avail2 {
		t.Fatalf("超窗覆盖应夹到 avail: got=%d avail=%d", got2, avail2)
	}
}
