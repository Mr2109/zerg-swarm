package selfjson

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
)

// StatusSrc 来自 agent /status。
type StatusSrc struct {
	Machine      string
	BackendState string
	Resident     []string
}

// RegistrySrc 来自注册表/名册：模型名 → 机器。
type RegistrySrc struct {
	Loaded map[string]string
}

// FleetSrc 来自 fleet.yaml 的 nodes。
type FleetSrc struct {
	Nodes []string
}

// Self 是三源合并后的自述。
type Self struct {
	Machine        string            `json:"machine"`
	BackendState   string            `json:"backend_state"`
	Resident       []string          `json:"resident"`
	RegistryLoaded map[string]string `json:"registry_loaded"`
	FleetNodes     []string          `json:"fleet_nodes"`
	Drift          []string          `json:"drift"`
	Digest         string            `json:"digest"`
}

// Build 将三源合并为 Self。纯函数：不碰网络、不读盘。
func Build(st StatusSrc, reg RegistrySrc, fl FleetSrc) Self {
	resident := dedupeSort(st.Resident)
	fleet := dedupeSort(fl.Nodes)

	drift := []string{}

	// 漂移判 1：注册表说某模型在本机，但 resident 里没有该模型。
	for model, machine := range reg.Loaded {
		if machine == st.Machine && !contains(resident, model) {
			drift = append(drift, "registry_says_loaded_but_not_resident:"+model)
		}
	}

	// 漂移判 2：resident 里有某模型，但注册表没有它（或映射到别的机器）。
	for _, model := range resident {
		if reg.Loaded[model] != st.Machine {
			drift = append(drift, "resident_not_in_registry:"+model)
		}
	}

	// 漂移判 3：本机不在 fleet nodes 里。
	if !contains(fleet, st.Machine) {
		drift = append(drift, "machine_not_in_fleet:"+st.Machine)
	}

	sort.Strings(drift)

	// Digest：Machine + BackendState + 排序后的 Resident 拼接，取 sha256 前 16 位。
	var s string
	s += st.Machine
	s += st.BackendState
	for _, r := range resident {
		s += r
	}
	sum := sha256.Sum256([]byte(s))
	digest := hex.EncodeToString(sum[:])[:16]

	return Self{
		Machine:        st.Machine,
		BackendState:   st.BackendState,
		Resident:       resident,
		RegistryLoaded: reg.Loaded,
		FleetNodes:     fleet,
		Drift:          drift,
		Digest:         digest,
	}
}

func dedupeSort(in []string) []string {
	out := make([]string, len(in))
	copy(out, in)
	sort.Strings(out)
	uniq := []string{}
	for i, v := range out {
		if i == 0 || v != out[i-1] {
			uniq = append(uniq, v)
		}
	}
	return uniq
}

func contains(in []string, v string) bool {
	for _, x := range in {
		if x == v {
			return true
		}
	}
	return false
}
