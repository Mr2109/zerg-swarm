package prioqueue

// debtcap_events_test.go —— 只在**有上限的树**里存在：截断记录的**结构化**证据。
//
// 为什么单开一个文件：probe_debtcap_test.go 要能在没这套 API 的老树上编译
// （改前读数必须来自同一段探针），所以那边只用接口探测 + CapLine() 字符串。
// 这里直接吃 DebtCapEvent 结构体，钉三件事：账对不对、环形缓冲不涨、Reset 会清。

import (
	"strings"
	"testing"
	"time"
)

func TestDebtCapEventRecord(t *testing.T) {
	p := New(DefaultConfig())
	prefillMonopoly(p, ClassCocoon, 30)

	ev := p.CapEvents()
	if len(ev) == 0 {
		t.Fatalf("30 h 茧之后没有任何截断事件（%s）", p.CapLine())
	}
	if len(ev) > debtCapEventKeep {
		t.Fatalf("事件缓冲涨到 %d 条（上限 %d）—— 内存会随运行时长无界增长", len(ev), debtCapEventKeep)
	}
	last := ev[len(ev)-1]
	if last.Acct != "batch" {
		t.Fatalf("最近一条记录不是 batch 那本账：%s", last)
	}
	if last.Cap != p.debtCapBatch || last.Clipped <= 0 || last.Owed != last.Cap+last.Clipped {
		t.Fatalf("记录不自洽：%s（cap=%v clipped=%v owed=%v）", last, last.Cap, last.Clipped, last.Owed)
	}
	if !strings.Contains(last.String(), "正债截断") || !strings.Contains(last.String(), "batch") {
		t.Fatalf("记录不可读：%q", last.String())
	}
	t.Logf("最近一条：%s", last)

	// 累计量走另一条道（clip*），不会因环形缓冲覆盖而丢
	c1, c2, c3 := p.Truncated()
	t.Logf("累计截断 low=%v cocoon=%v batch=%v（%d 次）", c1, c2, c3, p.clipSeq)
	if c3 <= 0 {
		t.Fatalf("累计截断为 0，但事件存在 —— 两条道口径不一致")
	}

	// 再截断很多次：累计量必须继续涨（证明环形覆盖只影响"最近 N 条"，不影响总数）
	before := p.clipSeq
	for i := 0; i < 100; i++ {
		p.NoteDispatched(ClassInteractive, 0)
	}
	if p.clipSeq <= before {
		t.Fatalf("又派 100 件交互，截断次数没涨（%d → %d）", before, p.clipSeq)
	}
	if len(p.CapEvents()) > debtCapEventKeep {
		t.Fatalf("环形缓冲涨到 %d 条", len(p.CapEvents()))
	}
	t.Logf("100 件交互后：%s", p.CapLine())

	// Reset 清账也清留痕（否则重启后的读数把两次运行混在一起）
	p.Reset()
	if a, b, c := p.Truncated(); a != 0 || b != 0 || c != 0 {
		t.Fatalf("Reset 后累计截断没清：%v %v %v", a, b, c)
	}
	if len(p.CapEvents()) != 0 {
		t.Fatalf("Reset 后事件没清：%d 条", len(p.CapEvents()))
	}
}

// 负控用：PositiveCapRounds=-1 时必须回到"没有上限"的老行为（这就是消融的运行时形态）。
func TestDebtCapCanBeDisabledForAblation(t *testing.T) {
	cfg := DefaultConfig()
	cfg.PositiveCapRounds = -1
	if err := cfg.Check(); err != nil {
		t.Fatalf("消融配置竟然不过自检：%v", err)
	}
	p := New(cfg)
	if l, c, b := p.DebtCaps3(); l != 0 || c != 0 || b != 0 {
		t.Fatalf("关闭后仍报上限：%v %v %v", l, c, b)
	}
	prefillMonopoly(p, ClassCocoon, 30)
	if _, _, b := p.Debts3(); b != 27000*time.Second {
		t.Fatalf("关闭上限后 owedBatch 应为 7h30m，实为 %v", b)
	}
	t.Logf("关闭上限：债 = %v（这就是改前形态）", 27000*time.Second)
}
