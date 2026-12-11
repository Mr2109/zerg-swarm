package backend

// hatch_gpu_account_test.go —— GPU 账口径（2026-12-07 pc02 真机缺陷的回归钉子）。
//
// 缺陷形态：闸门只读全局 GTT。独显机器上权重落 VRAM（实测峰值 27.05 GiB），
// GTT 恒 ~0.05 GiB ⇒ 闸门对真实 GPU 占用全盲，还按一条与本机无关的账拒装
// （逐字「GTT 账不够：可用 30.9 < 需 31.6（缺 0.6 GB）」，而 VRAM 只用 84%）。
//
// 钉住的语义：
//   - 真显存 > GTT ⇒ 取真显存（独显机器的正形）；
//   - 真显存 < GTT ⇒ 取 GTT（APU/统一内存，真显存读数含折叠但可能更小）；
//   - 真显存读不到 ⇒ 回落 GTT（不许因为读不到就按 0 已用放行）；
//   - 两样都读不到 ⇒ acct=""（调用方 fail-closed）。

import (
	"testing"

	"github.com/Mr2109/zerg-swarm/agent/internal/monitor"
)

const gibBytes = uint64(1) << 30

func TestGpuUsedGbForGate(t *testing.T) {
	gttSmall := monitor.GttSample{UsedBytes: 55 * 1024 * 1024, TotalBytes: 32 * gibBytes, Ok: true} // 0.05 GiB（pc02 实测）
	gttBig := monitor.GttSample{UsedBytes: 26 * gibBytes, TotalBytes: 124 * gibBytes, Ok: true}     // APU 形态

	cases := []struct {
		name     string
		gtt      monitor.GttSample
		vramUsed float64
		vramOk   bool
		wantUsed float64
		wantAcct string
	}{
		// pc02 真机：VRAM 27.05 GiB 才是真占用，GTT 0.05 是噪声。
		{"独显取真显存", gttSmall, 27.1, true, 27.1, "真显存(VRAM+GTT)"},
		// APU：GTT 更大 ⇒ 取 GTT（保守，绝不少报）。
		{"统一内存取GTT", gttBig, 20.0, true, 26.0, "全局GTT"},
		// 读不到显存 ⇒ 回落 GTT（不是按 0 已用）。
		{"显存未知回落GTT", gttBig, 0, false, 26.0, "全局GTT"},
		// 两样都读不到 ⇒ 空口径，调用方 fail-closed。
		{"两账都读不到", monitor.GttSample{Ok: false}, 0, false, 0, ""},
		// 显存可读但 GTT 不可读（NVIDIA 无 amdgpu 账）⇒ 用真显存。
		{"仅显存可读", monitor.GttSample{Ok: false}, 7.5, true, 7.5, "真显存(VRAM+GTT)"},
	}

	for _, c := range cases {
		used, acct := gpuUsedGbForGate(c.gtt, c.vramUsed, c.vramOk)
		if acct != c.wantAcct {
			t.Fatalf("%s：口径应为 %q，实得 %q", c.name, c.wantAcct, acct)
		}
		if diff := used - c.wantUsed; diff > 1e-9 || diff < -1e-9 {
			t.Fatalf("%s：已用应为 %.2f GB，实得 %.2f GB", c.name, c.wantUsed, used)
		}
	}
}
