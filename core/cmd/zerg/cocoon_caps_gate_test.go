package main

// cocoon_caps_gate_test.go —— 「本次 open 要哪几张后端契约面」的判定面（不动盘、不起进程）。
//
// 判据只有一条：**依据必须已经成立**（环境变量设了 / 契约开了 AI / 换了根 / 真有 /data 依赖），
// 不许按「平台像是支持」或「以后可能会用」多要一张脸 —— 误报会把本来跑得通的 open 拦下来。

import (
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/cocoon"
)

// gateTestSpec —— 最小契约（只填门要读的那几格）。
func gateTestSpec(ai bool, rootfs string) *cocoon.Spec {
	s := &cocoon.Spec{}
	s.Cocoon.Name = "caps-gate"
	s.Cocoon.Net = cocoon.NetNone
	s.Cocoon.Rootfs = rootfs
	s.Cocoon.AI.Enabled = ai
	return s
}

// gateNeedOf —— 取某张脸的需求（没有就返回 ok=false）。
func gateNeedOf(needs []cocoon.FeatureNeed, f cocoon.FeatureName) (cocoon.FeatureNeed, bool) {
	for _, n := range needs {
		if n.Feature == f {
			return n, true
		}
	}
	return cocoon.FeatureNeed{}, false
}

func TestOpenFeatureNeedsEmptyByDefault(t *testing.T) {
	t.Setenv(cocoonStubSrcEnv, "")
	needs := cocoonOpenFeatureNeeds(gateTestSpec(false, ""))
	if len(needs) != 0 {
		t.Fatalf("没开替身、没开 AI、没换根 ⇒ 一张脸都不该要，得到 %+v", needs)
	}
	// 门对空需求必须放行（哪怕后端什么都没声明）。
	if err := cocoon.CheckFeatures("seatbelt", cocoon.Capabilities{}, needs); err != nil {
		t.Fatalf("没有需求时门不该拦：%v", err)
	}
}

func TestOpenFeatureNeedsStubFromEnv(t *testing.T) {
	t.Setenv(cocoonStubSrcEnv, "/tmp/zerg-stub")
	needs := cocoonOpenFeatureNeeds(gateTestSpec(false, ""))
	n, ok := gateNeedOf(needs, cocoon.FeatureStub)
	if !ok {
		t.Fatalf("设了 %s ⇒ 该要 stub 那张脸，得到 %+v", cocoonStubSrcEnv, needs)
	}
	// 依据要点名那个环境变量（否则人不知道该去掉什么）。
	if !strings.Contains(n.Why, cocoonStubSrcEnv) || !strings.Contains(n.Why, "/tmp/zerg-stub") {
		t.Fatalf("stub 的依据没点名环境变量与取值：%q", n.Why)
	}
	// 建议要可执行：去掉变量 / 换哪个后端（点名具体后端名）。
	if !strings.Contains(n.Fix, cocoonStubSrcEnv) || !strings.Contains(n.Fix, cocoonBackendNsjail) {
		t.Fatalf("stub 的建议没说清「去掉哪个 / 换哪个后端」：%q", n.Fix)
	}
	// 不设替身时这张脸不该冒出来（负控）。
	t.Setenv(cocoonStubSrcEnv, "")
	if _, ok := gateNeedOf(cocoonOpenFeatureNeeds(gateTestSpec(false, "")), cocoon.FeatureStub); ok {
		t.Fatal("没设替身旋钮时不该要 stub")
	}
}

func TestOpenFeatureNeedsAIFaces(t *testing.T) {
	t.Setenv(cocoonStubSrcEnv, "")

	// AI 面 + 换根 ⇒ 只读挂载面（令牌件 / ai.sock 要各挂一条）与 uds 面都要。
	needs := cocoonOpenFeatureNeeds(gateTestSpec(true, "/opt/rootfs"))
	ro, ok := gateNeedOf(needs, cocoon.FeatureROMount)
	if !ok {
		t.Fatalf("AI + 换根 ⇒ 该要 ro-mount，得到 %+v", needs)
	}
	if !strings.Contains(ro.Why, "rootfs") {
		t.Fatalf("ro-mount 的依据要点名 rootfs：%q", ro.Why)
	}
	if !strings.Contains(ro.Fix, "rootfs") {
		t.Fatalf("ro-mount 的建议要指出「去掉 rootfs」这条路：%q", ro.Fix)
	}
	if _, ok := gateNeedOf(needs, cocoon.FeatureUDS); !ok {
		t.Fatalf("AI 面开着（socket 落点算得出来）⇒ 该要 uds，得到 %+v", needs)
	}

	// AI 面但不换根 ⇒ 宿主路径在茧内本来就可见，**不要** ro-mount（误报会白拦）。
	needs = cocoonOpenFeatureNeeds(gateTestSpec(true, ""))
	if _, ok := gateNeedOf(needs, cocoon.FeatureROMount); ok {
		t.Fatalf("没换根就不该要 ro-mount，得到 %+v", needs)
	}
	if _, ok := gateNeedOf(needs, cocoon.FeatureUDS); !ok {
		t.Fatalf("AI 面开着 ⇒ uds 仍要，得到 %+v", needs)
	}

	// 没开 AI ⇒ 这两张脸都不要。
	needs = cocoonOpenFeatureNeeds(gateTestSpec(false, "/opt/rootfs"))
	for _, f := range []cocoon.FeatureName{cocoon.FeatureROMount, cocoon.FeatureUDS} {
		if _, ok := gateNeedOf(needs, f); ok {
			t.Fatalf("没开 AI 就不该要 %q，得到 %+v", string(f), needs)
		}
	}
}

func TestOpenFeatureNeedsFarmOnlyWhenDataPlane(t *testing.T) {
	t.Setenv(cocoonStubSrcEnv, "/tmp/zerg-stub")
	// 本次要挂的都是 /usr/local/bin、/tmp 下的落点 ⇒ 没有 /data 数据面 ⇒ 不该要 farm。
	needs := cocoonOpenFeatureNeeds(gateTestSpec(true, "/opt/rootfs"))
	if _, ok := gateNeedOf(needs, cocoon.FeatureFarm); ok {
		t.Fatalf("没有 /data 依赖时不该要 farm，得到 %+v", needs)
	}
	inners := cocoonOpenFeatureInners(gateTestSpec(true, "/opt/rootfs"))
	for _, in := range inners {
		if strings.HasPrefix(in, cocoon.DataMountInnerPrefix) {
			t.Fatalf("本单 open 不该产出 /data 落点：%v", inners)
		}
	}
	// 正控：真有两条 /data 只读落点 ⇒ farm 那一格被要上（门对数据面的判据没死）。
	if n, _ := cocoon.FarmCandidates([]string{"/data/a/x", "/data/b/y"}); n != 2 {
		t.Fatalf("两条 /data 依赖该判成 n=2，得到 %d", n)
	}
}

func TestGateKeepsScaffoldingPathGreen(t *testing.T) {
	// 反证：脚手架后端声明四张脸都在 ⇒ 带 stub 旋钮的 open **不该**被门拦住
	// （本单只拦「真后端接不住」，不许顺手把既有脚手架路径改红）。
	t.Setenv(cocoonStubSrcEnv, "/tmp/zerg-stub")
	caps, err := cocoon.NewFakeBackend().Capabilities()
	if err != nil {
		t.Fatalf("fake Capabilities: %v", err)
	}
	if err := cocoon.CheckFeatures(cocoonBackendFake, caps, cocoonOpenFeatureNeeds(gateTestSpec(true, "/opt/rootfs"))); err != nil {
		t.Fatalf("脚手架后端四张脸都在，门却拦了：%v", err)
	}
}
