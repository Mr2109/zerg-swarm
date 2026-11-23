package selfjson

import "testing"

func containsStr(in []string, v string) bool {
	for _, x := range in {
		if x == v {
			return true
		}
	}
	return false
}

func TestBuildNoDrift(t *testing.T) {
	st := StatusSrc{Machine: "Mr2109", BackendState: "ready", Resident: []string{"b", "a"}}
	reg := RegistrySrc{Loaded: map[string]string{"a": "Mr2109", "b": "Mr2109"}}
	fl := FleetSrc{Nodes: []string{"Mr2109"}}

	got := Build(st, reg, fl)

	if len(got.Drift) != 0 {
		t.Fatalf("期望无漂移，实际 %v", got.Drift)
	}
	if got.Resident[0] != "a" || got.Resident[1] != "b" {
		t.Fatalf("resident 未排序去重：%v", got.Resident)
	}
}

func TestDriftRegistrySaysLoaded(t *testing.T) {
	st := StatusSrc{Machine: "Mr2109", BackendState: "ready", Resident: []string{}}
	reg := RegistrySrc{Loaded: map[string]string{"a": "Mr2109"}}
	fl := FleetSrc{Nodes: []string{"Mr2109"}}

	got := Build(st, reg, fl)

	want := "registry_says_loaded_but_not_resident:a"
	if !containsStr(got.Drift, want) {
		t.Fatalf("缺少漂移 %q，实际 %v", want, got.Drift)
	}
}

func TestDriftResidentNotInRegistry(t *testing.T) {
	st := StatusSrc{Machine: "Mr2109", BackendState: "ready", Resident: []string{"b"}}
	reg := RegistrySrc{Loaded: map[string]string{}}
	fl := FleetSrc{Nodes: []string{"Mr2109"}}

	got := Build(st, reg, fl)

	want := "resident_not_in_registry:b"
	if !containsStr(got.Drift, want) {
		t.Fatalf("缺少漂移 %q，实际 %v", want, got.Drift)
	}
}

func TestDriftMachineNotInFleet(t *testing.T) {
	st := StatusSrc{Machine: "Mr2109", BackendState: "ready", Resident: []string{"a"}}
	reg := RegistrySrc{Loaded: map[string]string{"a": "Mr2109"}}
	fl := FleetSrc{Nodes: []string{"edge-node"}}

	got := Build(st, reg, fl)

	want := "machine_not_in_fleet:Mr2109"
	if !containsStr(got.Drift, want) {
		t.Fatalf("缺少漂移 %q，实际 %v", want, got.Drift)
	}
}

func TestDigestStableAndSingleSourceChange(t *testing.T) {
	base := func(backend string) Self {
		st := StatusSrc{Machine: "Mr2109", BackendState: backend, Resident: []string{"a"}}
		reg := RegistrySrc{Loaded: map[string]string{"a": "Mr2109"}}
		fl := FleetSrc{Nodes: []string{"Mr2109"}}
		return Build(st, reg, fl)
	}

	a := base("ready")
	b := base("ready")
	if a.Digest != b.Digest {
		t.Fatalf("digest 应稳定：%q vs %q", a.Digest, b.Digest)
	}

	c := base("idle")
	if c.Digest == a.Digest {
		t.Fatalf("backend_state 由 ready 改 idle 后 digest 应变化")
	}
}
