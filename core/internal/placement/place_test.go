package placement

import "testing"

// byLane 把分配结果按车道名索引。
func byLane(assigns []Assign) map[string]string {
	m := make(map[string]string, len(assigns))
	for _, a := range assigns {
		m[a.Lane] = a.Machine
	}
	return m
}

func TestMainSubDifferentMachines(t *testing.T) {
	lanes := []Lane{
		{Name: "主", PreferHighTier: true},
		{Name: "子", PreferHighTier: false},
	}
	ms := []Machine{
		{Name: "edge-node", Tier: 0, Card: "A", Busy: false},
		{Name: "Mr2109", Tier: 2, Card: "B", Busy: false},
	}
	assigns, unassigned := Place(lanes, ms)
	if len(unassigned) != 0 {
		t.Fatalf("期望全部分配，未分配 = %v", unassigned)
	}
	got := byLane(assigns)
	if got["主"] != "edge-node" {
		t.Errorf("主对话期望落 edge-node，得到 %q", got["主"])
	}
	if got["子"] != "Mr2109" {
		t.Errorf("子对话期望落 Mr2109，得到 %q", got["子"])
	}
}

func TestSameCardForbidden(t *testing.T) {
	lanes := []Lane{
		{Name: "主", PreferHighTier: true},
		{Name: "子", PreferHighTier: false},
	}
	ms := []Machine{
		{Name: "edge-node", Tier: 0, Card: "A", Busy: false},
		{Name: "x1", Tier: 2, Card: "A", Busy: false},
	}
	assigns, unassigned := Place(lanes, ms)
	if len(assigns) != 1 {
		t.Fatalf("期望 1 条分配，得到 %d 条", len(assigns))
	}
	if len(unassigned) != 1 || unassigned[0] != "子" {
		t.Fatalf("期望「子」未分配，得到 %v", unassigned)
	}
}

func TestBusySkipped(t *testing.T) {
	lanes := []Lane{
		{Name: "主", PreferHighTier: true},
	}
	ms := []Machine{
		{Name: "edge-node", Tier: 0, Card: "A", Busy: true},
		{Name: "x1", Tier: 2, Card: "B", Busy: false},
	}
	assigns, unassigned := Place(lanes, ms)
	if len(unassigned) != 0 {
		t.Fatalf("期望全部分配，未分配 = %v", unassigned)
	}
	got := byLane(assigns)
	if got["主"] != "x1" {
		t.Errorf("最强机忙，主对话期望退而取 x1，得到 %q", got["主"])
	}
}

func TestNoMachineLeavesUnassigned(t *testing.T) {
	lanes := []Lane{
		{Name: "主", PreferHighTier: true},
		{Name: "子", PreferHighTier: false},
	}
	ms := []Machine{
		{Name: "edge-node", Tier: 0, Card: "A", Busy: false},
	}
	assigns, unassigned := Place(lanes, ms)
	if len(assigns) != 1 {
		t.Fatalf("期望 1 条分配，得到 %d 条", len(assigns))
	}
	if len(unassigned) != 1 || unassigned[0] != "子" {
		t.Fatalf("期望「子」进未分配清单，得到 %v", unassigned)
	}
}

func TestDeterministicTie(t *testing.T) {
	lanes := []Lane{
		{Name: "主", PreferHighTier: true},
	}
	ms := []Machine{
		{Name: "z1", Tier: 1, Card: "A", Busy: false},
		{Name: "a1", Tier: 1, Card: "B", Busy: false},
	}
	assigns, unassigned := Place(lanes, ms)
	if len(unassigned) != 0 {
		t.Fatalf("期望全部分配，未分配 = %v", unassigned)
	}
	got := byLane(assigns)
	if got["主"] != "a1" {
		t.Errorf("同 Tier 期望按字典序选 a1，得到 %q", got["主"])
	}
}
