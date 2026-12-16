package gateway

// rate_window_totals_test.go —— 累计 token 计数（2026-12-09 Mr2109 定「速率与累计计数都要」）。
//
// 与速率的区别：速率是近 60s 窗口（环形桶、会被覆盖）；累计是**进程启动以来的单调量**。
// 本件钉三件事：① 累加正确 ② 桶被覆盖后累计不变（这正是环形桶做不到的）③ 无样本时 ok=false。

import (
	"testing"
	"time"
)

func TestRateWindowTotalsAccumulateAndSurviveBucketRotation(t *testing.T) {
	w := &RateWindow{}
	w.AddSplit("h1", 100, time.Second, 50, time.Second)
	w.AddSplit("h1", 200, time.Second, 70, time.Second)

	in, out, ok := w.TotalsSplit("h1")
	if !ok {
		t.Fatal("有样本时 ok 必须为 true")
	}
	if in != 300 || out != 120 {
		t.Fatalf("累计应为 in=300 out=120，实得 in=%d out=%d", in, out)
	}

	// 另一个主机互不串账
	if _, _, ok := w.TotalsSplit("h2"); ok {
		t.Fatal("没记账的主机 ok 必须为 false（不返回假的 0 值）")
	}

	// 直接把环形桶全部重置（模拟时间推进 5 分钟以上）⇒ 速率归零，但累计**不得**归零
	for i := range w.hosts["h1"].buckets {
		w.hosts["h1"].buckets[i] = rateBucket{}
	}
	if r, _ := w.Sample("h1", time.Minute); r != 0 {
		t.Fatalf("桶清空后速率应为 0，实得 %v", r)
	}
	in2, out2, _ := w.TotalsSplit("h1")
	if in2 != 300 || out2 != 120 {
		t.Fatalf("桶滚出后累计必须保持（in=300 out=120），实得 in=%d out=%d", in2, out2)
	}

	// 只给输入不含耗时也应当记输入（计数不需要耗时；速率那条仍不记）
	w.AddSplit("h1", 10, 0, 0, 0)
	if in3, _, _ := w.TotalsSplit("h1"); in3 != 310 {
		t.Fatalf("只看 token 数的累计应吃到这 10 个输入 token，实得 %d", in3)
	}
}
