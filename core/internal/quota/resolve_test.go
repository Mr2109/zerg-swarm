package quota

import "testing"

func TestResolveNilConfig(t *testing.T) {
	r, err := ResolveLimit(nil, "m1", "pc01", "daily")
	if err != nil || r.Known {
		t.Fatalf("nil 配置应放行：%+v err=%v", r, err)
	}
}

func TestResolveDailyLimit(t *testing.T) {
	c := &Config{Tiers: map[string]TierConfig{"expensive": {Daily: 1000}},
		Models: map[string]string{"m1": "expensive"}}
	r, err := ResolveLimit(c, "m1", "pc01", "daily")
	if err != nil {
		t.Fatal(err)
	}
	if !r.Known || r.Limit != 1000 || r.Tier != "expensive" {
		t.Fatalf("解析错：%+v", r)
	}
}

func TestResolveUnsetWindowMeansUnlimited(t *testing.T) {
	c := &Config{Tiers: map[string]TierConfig{"expensive": {Daily: 1000}},
		Models: map[string]string{"m1": "expensive"}}
	r, err := ResolveLimit(c, "m1", "pc01", "weekly")
	if err != nil {
		t.Fatal(err)
	}
	if !r.Known || r.Limit != 0 {
		t.Fatalf("未设窗口应 = 不限且 Known：%+v", r)
	}
}

func TestResolveBadWindowErrors(t *testing.T) {
	c := &Config{Tiers: map[string]TierConfig{"expensive": {Daily: 1000}}}
	if _, err := ResolveLimit(c, "m1", "pc01", "yearly"); err == nil {
		t.Fatal("非法窗口应报错")
	}
}
