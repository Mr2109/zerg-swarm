package loopcore

// compress_plan_env_test.go — 压缩·06（ZERG_COMPACT_PLAN 规划开关）：默认开，三态判定。
//
// 要什么：线上新压缩出问题时，**不改代码、不重编**就能退回旧的整体压缩路径（不走按 token 规划）；
// 写成非法值时**拒启**（而不是默默按某个默认跑 —— 那会造出「以为关了、其实没关」）。
//
// 判据（与本任务验收逐条对应）：
//  ① 空串/on/1/true/yes ⇒ 开；off/0/false/no/legacy/old ⇒ 关；
//  ② 非法值 ⇒ ParseCompactPlan 报错；InitCompactPlan 拒启；
//  ③ 运行期 CompactPlanEnabled 非法值 ⇒ 保有默认（开），绝不静默切旧档。

import (
	"os"
	"testing"
)

// TestParseCompactPlanValues —— ParseCompactPlan 纯函数三态（对照 CompactPath 同范式）。
func TestParseCompactPlanValues(t *testing.T) {
	// 默认开集合。
	for _, on := range []string{"", "on", "1", "true", "yes", "ON", " On ", "YES"} {
		got, err := ParseCompactPlan(on)
		if err != nil {
			t.Fatalf("%q 应解析为开，却报错：%v", on, err)
		}
		if !got {
			t.Fatalf("%q 应解析为开（默认），实测 false", on)
		}
	}

	// 默认关集合。
	for _, off := range []string{"off", "0", "false", "no", "legacy", "old"} {
		got, err := ParseCompactPlan(off)
		if err != nil {
			t.Fatalf("%q 应解析为关，却报错：%v", off, err)
		}
		if got {
			t.Fatalf("%q 应解析为关，实测 true", off)
		}
	}

	// 非法值 ⇒ 报错。
	if _, err := ParseCompactPlan("bogus"); err == nil {
		t.Fatalf("\"bogus\" 应报错，实测 nil")
	} else {
		t.Logf("非法值报错：%v", err)
	}
}

// TestCompactPlanEnabledDefaultsOn —— CompactPlanEnabled 运行期取值：
// 未设/开 ⇒ true；off ⇒ false；非法值 ⇒ 保有默认（true）且不 panic。
func TestCompactPlanEnabledDefaultsOn(t *testing.T) {
	// 未设 ⇒ 开。
	_ = os.Unsetenv(CompactPlanEnv)
	if !CompactPlanEnabled() {
		t.Fatalf("未设 %s 时应默认开，实测 false", CompactPlanEnv)
	}

	// 显式 on ⇒ 开。
	t.Setenv(CompactPlanEnv, "on")
	if !CompactPlanEnabled() {
		t.Fatalf("%s=on 时应开，实测 false", CompactPlanEnv)
	}

	// off ⇒ 关。
	t.Setenv(CompactPlanEnv, "off")
	if CompactPlanEnabled() {
		t.Fatalf("%s=off 时应关，实测 true", CompactPlanEnv)
	}

	// 非法值 ⇒ 保有默认（开），绝不 panic。
	t.Setenv(CompactPlanEnv, "bogus")
	if !CompactPlanEnabled() {
		t.Fatalf("%s=非法值时应保有默认（开），实测 false", CompactPlanEnv)
	}
}
