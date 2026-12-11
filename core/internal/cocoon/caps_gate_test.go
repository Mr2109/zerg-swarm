package cocoon

// caps_gate_test.go —— 后端能力前置门的判据（§十四 实测缺陷的回归面）。
//
// 五格：
//
//	① 矩阵自洽：三平台表 + 两个真后端（fake / seatbelt）的四张脸都写清，
//	   且 stub ⇒ ro-mount、farm ⇒ ro-mount（声明不许自相矛盾）。
//	② 一次列全：缺三张脸 ⇒ 三条都在同一条错误里（后端名 + 能力名 + 依据 + 自述 + 建议），
//	   支持的那张脸**不许**被点名（误报与漏报都要能看出来）。
//	③ 放行：要的脸都有 ⇒ nil（门不许把本来跑得通的 open 拦下来）。
//	④ true 但没写怎么做 = 未声明（fail-closed，不冒充支持）。
//	⑤ 声明与实测一致：seatbelt 声明 ro-mount=false ⇔ Mount 真返 ErrBackendUnsupported；
//	   fake 声明 stub=true ⇔ Mount 真收下并在挂载表里留一条 RO 记录。

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
)

// gateTestSeatbeltCaps —— seatbelt 形状的声明（darwin 上没有真后端时用它演同一份表）。
func gateTestSeatbeltCaps() Capabilities {
	return Capabilities{
		Platform:   PlatformDarwin,
		Isolation:  "seatbelt",
		Stub:       false,
		StubHow:    "无挂载面（macOS 无 bind/nullfs：mount -t nullfs 实测 errno 72）⇒ 替身挂不进茧",
		ROMount:    false,
		ROMountHow: "无挂载面（同上）⇒ 一条只读绑定都做不了",
		UDS:        true,
		UDSHow:     "SBPL 放行到 ai.sock 的出站 unix socket",
		Farm:       false,
		FarmHow:    "无挂载面：农场最后那一次 RO 挂载同样做不了 ⇒ /data 落不了地",
	}
}

func TestFeatureFacesDeclared(t *testing.T) {
	// ① 三平台表。
	for _, p := range Platforms() {
		c, ok := PlatformCapabilities(p)
		if !ok {
			t.Fatalf("平台 %q 没有能力声明", p)
		}
		if err := c.ValidateFeatureFaces(); err != nil {
			t.Fatalf("平台 %q 的四张脸声明不自洽：%v", p, err)
		}
	}
	// linux/nsjail 行：四张脸都在（挂载面是 nsjail 的本职）。
	lin := LinuxCapabilities()
	for _, f := range AllFeatures() {
		if ok, how := lin.Face(f); !ok {
			t.Fatalf("linux 行应支持 %q，得到 false（%s）", string(f), how)
		}
	}

	// ① 真后端：fake 恒有。
	fb, err := NewFakeBackend().Capabilities()
	if err != nil {
		t.Fatalf("fake Capabilities: %v", err)
	}
	if err := fb.ValidateFeatureFaces(); err != nil {
		t.Fatalf("fake 的四张脸声明不自洽：%v", err)
	}
	for _, f := range AllFeatures() {
		if ok, how := fb.Face(f); !ok {
			t.Fatalf("fake 应支持 %q（脚手架按记账口径支持），得到 false（%s）", string(f), how)
		}
	}

	// ① 真后端：seatbelt 只在 darwin 上有真实现（其它平台连 Capabilities 都拒）。
	if HostPlatform() == PlatformDarwin {
		sb, serr := NewSeatbeltBackend().Capabilities()
		if serr != nil {
			t.Fatalf("seatbelt Capabilities: %v", serr)
		}
		if verr := sb.ValidateFeatureFaces(); verr != nil {
			t.Fatalf("seatbelt 的四张脸声明不自洽：%v", verr)
		}
		if sb.Stub || sb.ROMount || sb.Farm {
			t.Fatalf("seatbelt 没有挂载面，却声明了靠挂载才成立的脸：%+v", sb)
		}
		if !sb.UDS {
			t.Fatalf("seatbelt 的 AI socket 面是 SBPL 放行的，不该声明为不支持：%+v", sb)
		}
		for _, f := range []FeatureName{FeatureStub, FeatureROMount, FeatureFarm} {
			ok, how := sb.Face(f)
			if ok || strings.TrimSpace(how) == "" {
				t.Fatalf("seatbelt 的 %q 该是「false + 写清为什么」，得到 ok=%v how=%q", string(f), ok, how)
			}
		}
	}
}

func TestCheckFeaturesListsAllGapsOnce(t *testing.T) {
	caps := gateTestSeatbeltCaps()
	needs := []FeatureNeed{
		{Feature: FeatureStub, Why: "环境变量 ZERG_COCOON_STUB_SRC=/tmp/zerg（替身要只读挂进 /usr/local/bin/zerg）",
			Fix: "去掉环境变量 ZERG_COCOON_STUB_SRC，或换 ZERG_COCOON_BACKEND=nsjail（仅 linux）"},
		{Feature: FeatureROMount, Why: "契约 [茧.ai].enabled = true 且 [茧].rootfs 换了根", Fix: "去掉 [茧].rootfs，或换后端"},
		{Feature: FeatureUDS, Why: "契约 [茧.ai].enabled = true 且 socket 落点算得出来", Fix: "去掉 [茧.ai]"},
		{Feature: FeatureFarm, Why: "本次有 2 条 /data 下的只读依赖", Fix: "换一个有挂载面的后端"},
	}
	err := CheckFeatures("seatbelt", caps, needs)
	if err == nil {
		t.Fatal("缺 stub/ro-mount/farm 三张脸时，门必须拒执")
	}

	// ② 一次列全：三条缺口都在，且顺序 = AllFeatures 的顺序（报告/文档同一顺序）。
	msg := err.Error()
	for _, want := range []string{`后端 "seatbelt"`, `"stub"`, `"ro-mount"`, `"farm"`,
		"ZERG_COCOON_STUB_SRC=/tmp/zerg", "本次依据", "后端自述", "建议", "零写入"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("错误里少了 %q：\n%s", want, msg)
		}
	}
	// 支持的那张脸（uds）不许被点名 —— 误报与漏报是两类不同的病。
	if strings.Contains(msg, `"uds"`) {
		t.Fatalf("uds 已支持，不该出现在缺口里：\n%s", msg)
	}
	// 「一次列全」不是「只报第一条」：三张缺脸都得点名。
	if n := strings.Count(msg, "\n  · 能力 "); n != 3 {
		t.Fatalf("应有 3 条缺口行，得到 %d：\n%s", n, msg)
	}
	// 顺序：stub → ro-mount → farm。
	iStub := strings.Index(msg, `"stub"`)
	iRO := strings.Index(msg, `"ro-mount"`)
	iFarm := strings.Index(msg, `"farm"`)
	if !(iStub < iRO && iRO < iFarm) {
		t.Fatalf("缺口顺序该是 stub → ro-mount → farm，得到 %d/%d/%d：\n%s", iStub, iRO, iFarm, msg)
	}
	// 归到既有的 ErrBackendUnsupported 族（✗ 另立一族）。
	if !errors.Is(err, ErrBackendUnsupported) {
		t.Fatalf("MissingFeaturesError 应 errors.Is 到 ErrBackendUnsupported：%v", err)
	}
	var mfe *MissingFeaturesError
	if !errors.As(err, &mfe) || mfe.Backend != "seatbelt" || len(mfe.Missing) != 3 {
		t.Fatalf("错误形状不对：%+v", err)
	}
}

func TestCheckFeaturesPassesWhenAllFacesPresent(t *testing.T) {
	// ③ 放行：linux 行四张脸都在 ⇒ nil（不许把能跑的 open 拦下来）。
	if err := CheckFeatures("nsjail", LinuxCapabilities(), []FeatureNeed{
		{Feature: FeatureStub, Why: "stub 开了"},
		{Feature: FeatureROMount, Why: "AI 换根"},
		{Feature: FeatureUDS, Why: "AI"},
		{Feature: FeatureFarm, Why: "2 条 /data"},
	}); err != nil {
		t.Fatalf("四张脸都支持时门应放行，得到 %v", err)
	}
	// 没有需求 ⇒ 放行（空手不许报错）。
	if err := CheckFeatures("nsjail", Capabilities{}, nil); err != nil {
		t.Fatalf("没有要用的脸时门应放行，得到 %v", err)
	}
	// 同一张脸两条依据 ⇒ 合成一行（不重复点名）。
	err := CheckFeatures("seatbelt", gateTestSeatbeltCaps(), []FeatureNeed{
		{Feature: FeatureStub, Why: "依据一", Fix: "建议一"},
		{Feature: FeatureStub, Why: "依据二"},
	})
	if err == nil || strings.Count(err.Error(), "\n  · 能力 ") != 1 {
		t.Fatalf("同一张脸两条依据该合成一行，得到 %v", err)
	}
	if !strings.Contains(err.Error(), "依据一") || !strings.Contains(err.Error(), "依据二") {
		t.Fatalf("合成行不许丢依据：%v", err)
	}
}

func TestFaceTrueWithoutHowIsUnsupported(t *testing.T) {
	// ④ 写了 true 却没写怎么做 = 没说 ⇒ 按未声明处理（fail-closed）。
	c := Capabilities{Platform: PlatformLinux, Stub: true}
	ok, how := c.Face(FeatureStub)
	if ok {
		t.Fatalf("true + 空 How 不许算支持：%v", c)
	}
	if !strings.Contains(how, "没写怎么做") {
		t.Fatalf("该点名「没写怎么做」，得到 %q", how)
	}
	err := CheckFeatures("x", c, []FeatureNeed{{Feature: FeatureStub, Why: "开了 stub"}})
	if err == nil || !strings.Contains(err.Error(), "没写怎么做") {
		t.Fatalf("空 How 的 true 必须拒执并点名，得到 %v", err)
	}
	// 未知的脸 ⇒ 拒，并点名「不认识」。
	if ok, how := c.Face(FeatureName("cgroup-v2")); ok || !strings.Contains(how, "不认识") {
		t.Fatalf("未知契约面该拒并点名，得到 ok=%v how=%q", ok, how)
	}
	// ValidateFeatureFaces：false 但没写为什么 ⇒ 红（「不支持」与「忘了写」要分得开）。
	var bad Capabilities
	bad.Platform = PlatformLinux
	bad.UDS = false
	bad.UDSHow = ""
	if err := bad.ValidateFeatureFaces(); err == nil {
		t.Fatal("false + 空理由 应被 ValidateFeatureFaces 拒")
	}
}

func TestFarmCandidates(t *testing.T) {
	// 两条 /data 只读落点 ⇒ 数据面要挂载面（农场一次挂 / 退化为逐条挂，都要）。
	if n, skip := FarmCandidates([]string{"/data/a/x", "/data/b/y"}); n != 2 || skip != "" {
		t.Fatalf("两条 /data 依赖应 n=2，得到 n=%d skip=%q", n, skip)
	}
	// 只有一条 ⇒ 逐条挂（农场无收益），不算数据面需求 —— 但也要给出理由。
	if n, skip := FarmCandidates([]string{"/data/a/x"}); n != 0 || !strings.Contains(skip, "<2") {
		t.Fatalf("一条依赖应 n=0 且点名 <2，得到 n=%d skip=%q", n, skip)
	}
	// 都不是 /data ⇒ 0，且理由点名「没有 /data 下的依赖」。
	if n, skip := FarmCandidates([]string{"/usr/local/bin/zerg", "/tmp/zerg-ai.token"}); n != 0 ||
		!strings.Contains(skip, "没有 /data") {
		t.Fatalf("非 /data 落点应 n=0 且点名没有 /data 依赖，得到 n=%d skip=%q", n, skip)
	}
}

func TestFacesMatchBackendReality(t *testing.T) {
	ctx := context.Background()

	// ⑤ fake：声明 stub=true ⇒ Mount 真收下，并在挂载表里留一条 RO 记录。
	fb := NewFakeBackend()
	fi, err := fb.Provision(ctx, &Spec{Cocoon: CocoonSpec{Name: "gate-fake", Net: NetNone}})
	if err != nil {
		t.Fatalf("fake Provision: %v", err)
	}
	if err := fb.Mount(ctx, fi, "/tmp/gate-fake-stub", StubInnerPath, true); err != nil {
		t.Fatalf("fake 声明 stub=true，Mount 却拒了：%v", err)
	}
	var found bool
	for _, m := range fb.Mounts(fi) {
		if m.Inner == StubInnerPath && m.RO && m.Host == "/tmp/gate-fake-stub" {
			found = true
		}
	}
	if !found {
		t.Fatalf("fake 声明 stub=true，但挂载表里没有那条 RO 记录：%+v", fb.Mounts(fi))
	}

	// ⑤ seatbelt：声明 ro-mount=false ⇒ Mount 必须真拒（✗ 声明 false、实际能挂）。
	if HostPlatform() != PlatformDarwin {
		t.Skip("seatbelt 真后端只在 darwin 上")
	}
	sb := NewSeatbeltBackend()
	si, err := sb.Provision(ctx, &Spec{Cocoon: CocoonSpec{Name: "gate-seatbelt", Net: NetNone}})
	if err != nil {
		t.Fatalf("seatbelt Provision: %v", err)
	}
	defer func() { _ = sb.Destroy(ctx, si) }()
	if err := sb.Mount(ctx, si, "/tmp", "/mnt/gate-seatbelt", true); !errors.Is(err, ErrBackendUnsupported) {
		t.Fatalf("seatbelt 声明 ro-mount=false，Mount 却没按 ErrBackendUnsupported 拒：%v", err)
	}
}

// TestSeatbeltUDSFaceIsReal —— seatbelt 声明 uds=true 的落地面：profile 里必须真有一条
// 到那个 ai.sock 的出站放行；没给 socket 时**不许**出现任何 unix-socket 放行
// （整类放行就等于把「只能连 broker 一个 socket」这条删掉 —— 那不是支持，是漏）。
func TestSeatbeltUDSFaceIsReal(t *testing.T) {
	const sock = "/Users/x/state/broker/ai.sock"
	base := seatbeltProfileOptions{
		ExecDirs:     seatbeltDefaultExecDirs,
		WritableDirs: []string{"/tmp/gate-uds"},
	}

	on := base
	on.AISockets = []string{sock}
	prof, err := seatbeltProfile(on)
	if err != nil {
		t.Fatalf("拼 profile（带 socket）失败：%v", err)
	}
	want := `(allow network-outbound (remote unix-socket (path ` + strconv.Quote(sock) + `)))`
	if !strings.Contains(prof, want) {
		t.Fatalf("声明 uds=true，但 profile 里没有那条出站放行（%s）：\n%s", want, prof)
	}
	// 顺序有意义：窄口子必须在 (deny network*) 之后，否则会被前者覆盖。
	if strings.Index(prof, "(deny network*)") > strings.Index(prof, want) {
		t.Fatalf("出站放行写在 (deny network*) 之前 ⇒ 实际仍被拒：\n%s", prof)
	}

	off, err := seatbeltProfile(base)
	if err != nil {
		t.Fatalf("拼 profile（无 socket）失败：%v", err)
	}
	if strings.Contains(off, "unix-socket") {
		t.Fatalf("没给 socket 时不该有任何 unix-socket 放行（整类放行 = 漏）：\n%s", off)
	}
}
