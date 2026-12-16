package quota

import (
	"strings"
	"testing"
)

func TestFormatShow_judge1_used_with_limit(t *testing.T) {
	d := ShowData{
		Model: "qwen38", Machine: "x-8133d1a0", Tier: "P1-c",
		Window: "daily", WindowStart: 1767139200, WindowEnd: 1767225600,
		Zone: "Asia/Shanghai", Used: 600, Limit: 1000,
		UsedInMemory: 600, UsedInDB: 600, HitRule: "default",
	}
	out := FormatShow(d)
	if !strings.Contains(out, "已用: 600 / 1000（剩余 400）") {
		t.Fatalf("judge1 fail:\n%s", out)
	}
}

func TestFormatShow_judge2_diff_warning(t *testing.T) {
	d := ShowData{
		Model: "qwen38", Machine: "x-8133d1a0", Tier: "P1-c",
		Window: "daily", WindowStart: 1767139200, WindowEnd: 1767225600,
		Zone: "Asia/Shanghai", Used: 600, Limit: 1000,
		UsedInMemory: 600, UsedInDB: 590, HitRule: "default",
	}
	out := FormatShow(d)
	if !strings.Contains(out, "进程内/DB: 600 / 590（差 10） ⚠ 需对账") {
		t.Fatalf("judge2 fail:\n%s", out)
	}
}

func TestFormatShow_judge3_invalid_zone(t *testing.T) {
	d := ShowData{
		Model: "qwen38", Machine: "x-8133d1a0", Tier: "P1-c",
		Window: "daily", WindowStart: 1767139200, WindowEnd: 1767225600,
		Zone: "Nowhere/Bad", Used: 600, Limit: 1000,
		UsedInMemory: 600, UsedInDB: 600, HitRule: "default",
	}
	out := FormatShow(d)
	if !strings.Contains(out, "zone 无效，按 UTC") {
		t.Fatalf("judge3 fail:\n%s", out)
	}
}

func TestFormatShow_judge4_limit_zero(t *testing.T) {
	d := ShowData{
		Model: "qwen38", Machine: "x-8133d1a0", Tier: "P1-c",
		Window: "daily", WindowStart: 1767139200, WindowEnd: 1767225600,
		Zone: "Asia/Shanghai", Used: 600, Limit: 0,
		UsedInMemory: 600, UsedInDB: 600, HitRule: "default",
	}
	out := FormatShow(d)
	if !strings.Contains(out, "已用: 600 / 不限") {
		t.Fatalf("judge4 fail (missing 不限):\n%s", out)
	}
	if strings.Contains(out, "剩余") {
		t.Fatalf("judge4 fail (should not contain 剩余):\n%s", out)
	}
}
