package selfjson

import "testing"

// 稿 §16：三源自述漂移（registry / resident / fleet）。
func TestSelfJsonDrift(t *testing.T) {
	base := func() (StatusSrc, RegistrySrc, FleetSrc) {
		return StatusSrc{
				Machine:      "m1",
				BackendState: "ok",
				Resident:     []string{"m1-example-35b-v2"},
			}, RegistrySrc{
				Loaded: map[string]string{"m1-example-35b-v2": "m1"},
			}, FleetSrc{
				Nodes: []string{"m1"},
			}
	}

	// 三源一致 ⇒ Drift 为空。
	s, r, f := base()
	self := Build(s, r, f)
	if len(self.Drift) != 0 {
		t.Fatalf("三源一致应无漂移，得到 %+v", self.Drift)
	}

	// 只改动 registry ⇒ drift 含 registry_says_loaded_but_not_resident。
	s2, r2, f2 := base()
	r2.Loaded = map[string]string{"m1-example-35b-v2": "m1", "m1-extra": "m1"}
	self2 := Build(s2, r2, f2)
	if !hasDrift(self2.Drift, "registry_says_loaded_but_not_resident:m1-extra") {
		t.Fatalf("期望含 registry 漂移，得到 %+v", self2.Drift)
	}

	// 只改动 resident ⇒ drift 含 resident_not_in_registry。
	s3, r3, f3 := base()
	s3.Resident = []string{"m1-example-35b-v2", "m1-ghost"}
	self3 := Build(s3, r3, f3)
	if !hasDrift(self3.Drift, "resident_not_in_registry:m1-ghost") {
		t.Fatalf("期望含 resident 漂移，得到 %+v", self3.Drift)
	}

	// 只改动 fleet ⇒ drift 含 machine_not_in_fleet。
	s4, r4, f4 := base()
	f4.Nodes = []string{}
	self4 := Build(s4, r4, f4)
	if !hasDrift(self4.Drift, "machine_not_in_fleet:m1") {
		t.Fatalf("期望含 fleet 漂移，得到 %+v", self4.Drift)
	}
}

func hasDrift(in []string, v string) bool {
	for _, x := range in {
		if x == v {
			return true
		}
	}
	return false
}
