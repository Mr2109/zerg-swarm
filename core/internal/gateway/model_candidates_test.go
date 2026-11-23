package gateway

import (
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/config"
)

// 判据（P0-10）：模型不可用时，提名「此刻真驻留的 ≤2 个别的模型」。
//  1. 只认驻留（residentOf 给的当前加载模型），不认声明清单；
//  2. 排除请求的那个模型；
//  3. 至多 2 个，按名排序（可重现）。
func TestPickModelCandidates(t *testing.T) {
	cfg := &config.FleetConfig{Models: map[string][]config.ModelCandidate{
		"example-35b-v2": {{Name: "example-35b-v2", Host: "edge-node"}},
		"qwen3.6-35b":    {{Name: "qwen3.6-35b", Host: "Mr2109"}},
		"gemma-4-26B":    {{Name: "gemma-4-26B", Host: "edge-node"}},
		"never-loaded":   {{Name: "never-loaded", Host: "edge-node"}},
	}}
	resident := map[string]string{"edge-node": "example-35b-v2", "Mr2109": "qwen3.6-35b"}
	got := pickModelCandidates(cfg, func(h string) string { return resident[h] }, "gpt-5", 2)
	if len(got) != 2 {
		t.Fatalf("应提名 2 个，得到 %v", got)
	}
	// 驻留的两个（example-35b-v2 / qwen3.6）按名字排序；gemma、never-loaded 未驻留 ⇒ 不进候选
	want := []string{"example-35b-v2", "qwen3.6-35b"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("候选不对: got=%v want=%v", got, want)
		}
	}

	// 排除自己：请求的就是 example-35b-v2 ⇒ 候选里不得再出现它
	got2 := pickModelCandidates(cfg, func(h string) string { return resident[h] }, "example-35b-v2", 2)
	for _, n := range got2 {
		if n == "example-35b-v2" {
			t.Fatalf("候选不该包含被请求的模型: %v", got2)
		}
	}

	// 全冷 ⇒ 空（不编造候选）
	got3 := pickModelCandidates(cfg, func(string) string { return "" }, "example-35b-v2", 2)
	if len(got3) != 0 {
		t.Fatalf("没有驻留模型时应返回空，得到 %v", got3)
	}
}
