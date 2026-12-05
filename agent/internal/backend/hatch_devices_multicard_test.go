package backend

import (
	"reflect"
	"testing"

	"github.com/Mr2109/zerg-swarm/agent/internal/registry"
)

// TestHatchDevices_CmdMultiCard 钉死多卡绑定口径（2026-12-03 · pc02 双 Radeon VII 实测）。
//
// 真实失败：沙箱里只绑 renderD128 ⇒
//
//	ggml_cuda_init: failed to initialize ROCm: no ROCm-capable device is detected
//
// 绑 128+129 ⇒ ROCm0 + ROCm1 都在。所以 cmd 里声明了几张卡，就必须绑几个 render 节点。
func TestHatchDevices_CmdMultiCard(t *testing.T) {
	cases := []struct {
		name string
		cmd  string
		want []string
	}{
		{
			name: "双卡 ROCm0,ROCm1",
			cmd:  "/engine/bin/llama-server -m {file} --device ROCm0,ROCm1",
			want: []string{"/dev/kfd", "/dev/dri/renderD128", "/dev/dri/renderD129"},
		},
		{
			name: "三卡",
			cmd:  "llama-server --device ROCm0,ROCm1,ROCm2",
			want: []string{"/dev/kfd", "/dev/dri/renderD128", "/dev/dri/renderD129", "/dev/dri/renderD130"},
		},
		{
			name: "等号连写",
			cmd:  "llama-server --device=ROCm0,ROCm1",
			want: []string{"/dev/kfd", "/dev/dri/renderD128", "/dev/dri/renderD129"},
		},
		{
			name: "裸数字",
			cmd:  "llama-server -dev 0,1",
			want: []string{"/dev/kfd", "/dev/dri/renderD128", "/dev/dri/renderD129"},
		},
		{
			name: "只有卡 1",
			cmd:  "llama-server --device ROCm1",
			want: []string{"/dev/kfd", "/dev/dri/renderD129"},
		},
		{
			name: "重复卡号去重保序",
			cmd:  "llama-server --device ROCm1,ROCm0,ROCm1",
			want: []string{"/dev/kfd", "/dev/dri/renderD129", "/dev/dri/renderD128"},
		},
		{
			name: "畸形值 ⇒ 回落单卡",
			cmd:  "llama-server --device abc",
			want: []string{"/dev/kfd", "/dev/dri/renderD128"},
		},
		{
			name: "没有 --device ⇒ 回落单卡",
			cmd:  "llama-server -m {file} -c 4096",
			want: []string{"/dev/kfd", "/dev/dri/renderD128"},
		},
		{
			name: "空 cmd ⇒ 回落单卡",
			cmd:  "",
			want: []string{"/dev/kfd", "/dev/dri/renderD128"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := &registry.ModelEntry{Cmd: registry.CmdString(c.cmd)}
			got := hatchDevices(e, 0, true)
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("hatchDevices(%q) = %v，要的是 %v", c.cmd, got, c.want)
			}
		})
	}
}

// TestHatchDevices_ZeroRegression 负控：没有 cmd 卡号声明时，单卡行为必须逐字不变。
func TestHatchDevices_ZeroRegression(t *testing.T) {
	cases := []struct {
		name      string
		cmd       string
		cardIdx   int
		cardKnown bool
		want      []string
	}{
		{"零号册·无声明·卡未知 ⇒ nil", "", 0, false, nil},
		{"零号册·无声明·卡已知 ⇒ 单张 renderD128", "", 0, true, []string{"/dev/kfd", "/dev/dri/renderD128"}},
		{"卡 1 已知 ⇒ renderD129", "", 1, true, []string{"/dev/kfd", "/dev/dri/renderD129"}},
		{"有 cmd 但无 device 旗标 ⇒ 仍走单卡", "-m {file} -c 16384", 1, true, []string{"/dev/kfd", "/dev/dri/renderD129"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := &registry.ModelEntry{Cmd: registry.CmdString(c.cmd)}
			got := hatchDevices(e, c.cardIdx, c.cardKnown)
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("hatchDevices(%q, %d, %v) = %v，要的是 %v", c.cmd, c.cardIdx, c.cardKnown, got, c.want)
			}
		})
	}
}

// TestCardIdxFromROCm 边界：解不出卡号一律 -1（绝不返回负数索引去算 renderNode）。
func TestCardIdxFromROCm(t *testing.T) {
	cases := map[string]int{
		"ROCm0": 0, "ROCm1": 1, "ROCm7": 7,
		"0": 0, " 1 ": 1,
		"ROCm": -1, "abc": -1, "-1": -1, "ROCm-1": -1, "": -1,
	}
	for in, want := range cases {
		if got := cardIdxFromROCm(in); got != want {
			t.Fatalf("cardIdxFromROCm(%q) = %d，要的是 %d", in, got, want)
		}
	}
}
