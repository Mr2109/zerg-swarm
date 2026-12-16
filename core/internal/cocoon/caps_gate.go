// caps_gate.go —— open 的**后端能力前置门**：本次要的那张脸，后端有没有，在动盘之前一次说清。
//
// 病（§十四 实测）：lane 环境默认带 `ZERG_COCOON_STUB_SRC`，`cocoon open` 于是先建茧目录、
// 写 meta、生成替身（还打了「茧内替身就绪 …」），一路走到 StartWith 的挂载步才由 seatbelt
// 后端返回 ErrBackendUnsupported —— 而这条原因在编排层被包成「挂载失败（实例已销毁）」，
// 人看到的是「起服务失败」，看不到「这个后端根本没有挂载面」；盘上还剩下一个茧目录与一份
// failed meta。
//
// 判据：本次要不要某张脸，**在决定要不要的那一刻**就算得出来（一个环境变量 ＋ 契约里的
// ai/rootfs），不需要先 Provision。所以这道门放在「caps 取到之后、分配 id 之前」：
//
//	· 要的脸后端都有 ⇒ 放行，后续行为一字不变；
//	· 任一缺口   ⇒ **一次列全**（后端名 · 能力名 · 本次依据 · 后端自述 · 建议），零写入拒执。
//
// ★ 本件**没有降级路径**：不支持就现在报错，✗ 不许「悄悄少挂一条、茧照起」——静默降级是把
// 承诺偷偷换掉，比报错难查得多。也不是「按平台名猜」：只读后端自报的 Capabilities。
package cocoon

import (
	"fmt"
	"sort"
	"strings"
)

// FeatureName —— 一张「契约面」的名字（错误信息里点名的就是它）。
type FeatureName string

const (
	// FeatureStub —— 茧内替身：把宿主白名单二进制以**只读**方式挂进茧内 StubInnerPath。
	FeatureStub FeatureName = "stub"
	// FeatureROMount —— 只读绑定挂载面（替身 / AI 令牌占位符件 / ai.sock / 数据面都靠它）。
	FeatureROMount FeatureName = "ro-mount"
	// FeatureUDS —— 茧内到宿主 broker 的 unix socket 面（net=none 档唯一能到模型面的路）。
	FeatureUDS FeatureName = "uds"
	// FeatureFarm —— /data 数据面：硬链农场**一次**挂，或（农场不可用时）逐条只读挂。
	//
	// ★ 这一位问的是「/data 能不能落地」，不是「农场这个优化有没有」：两条路都要挂载面，
	//   所以没有挂载面的后端在两种做法下都落不了地 —— 这才是本条判据要拦的。
	FeatureFarm FeatureName = "farm"
)

// AllFeatures —— 固定顺序（错误、报告、测试、文档同一顺序，便于逐行比对）。
func AllFeatures() []FeatureName {
	return []FeatureName{FeatureStub, FeatureROMount, FeatureUDS, FeatureFarm}
}

// FeatureNeed —— 本次 open **为什么**要某张脸（Why 是事实依据，Fix 是人的下一步）。
type FeatureNeed struct {
	// Feature —— 要的那张脸。
	Feature FeatureName
	// Why —— 事实依据：哪个环境变量 / 契约哪一行（✗ 写「需要挂载」这种正确但没用的话）。
	Why string
	// Fix —— 建议：去掉什么，或换哪个后端（要能被照着做）。
	Fix string
}

// FeatureFace —— 某后端对某张脸的声明（能力矩阵的一行）。
type FeatureFace struct {
	Name      FeatureName
	Supported bool
	How       string
}

// Face —— 查一张脸。
//
// supported 只认「true **且** How 写清」：写了 true 却没写怎么做，与「没说」同义，
// 按未声明处理（fail-closed）—— 不许拿一个没写机制的 true 冒充支持。
func (c Capabilities) Face(f FeatureName) (supported bool, how string) {
	var flag bool
	var mechanism string
	switch f {
	case FeatureStub:
		flag, mechanism = c.Stub, c.StubHow
	case FeatureROMount:
		flag, mechanism = c.ROMount, c.ROMountHow
	case FeatureUDS:
		flag, mechanism = c.UDS, c.UDSHow
	case FeatureFarm:
		flag, mechanism = c.Farm, c.FarmHow
	default:
		return false, fmt.Sprintf("未知契约面 %q（本件不认识这张脸）", string(f))
	}
	switch {
	case !flag && strings.TrimSpace(mechanism) == "":
		return false, "后端未声明这张脸（既没说支持，也没说为什么不支持）"
	case !flag:
		return false, mechanism
	case strings.TrimSpace(mechanism) == "":
		return false, "后端写了支持却没写怎么做（How 为空 ⇒ 按未声明处理，不冒充支持）"
	}
	return true, mechanism
}

// FeatureFaces —— 四张脸的完整声明（固定顺序）。报告与测试读它，✗ 各自再拼一张表。
func (c Capabilities) FeatureFaces() []FeatureFace {
	out := make([]FeatureFace, 0, len(AllFeatures()))
	for _, f := range AllFeatures() {
		ok, how := c.Face(f)
		out = append(out, FeatureFace{Name: f, Supported: ok, How: how})
	}
	return out
}

// ValidateFeatureFaces —— 矩阵自检：四张脸都得写清（true 写怎么做 / false 写为什么），
// 且依赖关系不能自相矛盾（stub、farm 都建在 ro-mount 上）。
//
// ★ 不并进 Capabilities.Validate：既有测试桩按旧口径构造 Capabilities，不该因为「没声明新面」
// 就在无关用例里红 —— 未声明只在该面**真的被本次 open 需要**时由 CheckFeatures 拒执。
func (c Capabilities) ValidateFeatureFaces() error {
	for _, row := range []FeatureFace{
		{Name: FeatureStub, Supported: c.Stub, How: c.StubHow},
		{Name: FeatureROMount, Supported: c.ROMount, How: c.ROMountHow},
		{Name: FeatureUDS, Supported: c.UDS, How: c.UDSHow},
		{Name: FeatureFarm, Supported: c.Farm, How: c.FarmHow},
	} {
		if strings.TrimSpace(row.How) == "" {
			return fmt.Errorf("cocoon: 后端能力（%s）的 %q 面没写机制/理由（true 要写怎么做，false 要写为什么 ⇒ 空值等于「没说」）",
				c.Platform, string(row.Name))
		}
	}
	if c.Stub && !c.ROMount {
		return fmt.Errorf("cocoon: 后端能力（%s）声明 stub=true 但 ro-mount=false（替身本身就靠一条只读挂载 ⇒ 自相矛盾）", c.Platform)
	}
	if c.Farm && !c.ROMount {
		return fmt.Errorf("cocoon: 后端能力（%s）声明 farm=true 但 ro-mount=false（农场/逐条都要挂载面 ⇒ 自相矛盾）", c.Platform)
	}
	return nil
}

// MissingFeature —— 一条缺口（一张脸一行：同一张脸的多条依据合成一行，不重复点名）。
type MissingFeature struct {
	// Backend —— 后端名（人面用的那个名字，不是类型名）。
	Backend string
	// Feature —— 缺的那张脸。
	Feature FeatureName
	// Whys —— 本次为什么需要它（全部依据，一条不漏）。
	Whys []string
	// How —— 后端自述（为什么不支持 / 未声明）。空字符串 = 后端什么都没说。
	How string
	// Fix —— 建议怎么办。
	Fix string
}

// MissingFeaturesError —— 一次列全的缺口集合（不是「第一条就返回」）。
type MissingFeaturesError struct {
	// Backend —— 后端名。
	Backend string
	// Missing —— 缺口（固定顺序：AllFeatures 的顺序）。
	Missing []MissingFeature
}

// Error —— 人面：后端名 + 每张缺的脸 + 本次依据 + 后端自述 + 建议。
func (e *MissingFeaturesError) Error() string {
	if e == nil || len(e.Missing) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "cocoon: 后端 %q 不支持本次 open 要用的 %d 项能力（前置门 · 零写入拒执："+
		"未分配 id / 未写 meta / 未 Provision）", e.Backend, len(e.Missing))
	for _, m := range e.Missing {
		fmt.Fprintf(&b, "\n  · 能力 %q", string(m.Feature))
		if len(m.Whys) > 0 {
			fmt.Fprintf(&b, "：本次依据 = %s", strings.Join(m.Whys, "；"))
		}
		if strings.TrimSpace(m.How) != "" {
			fmt.Fprintf(&b, "；后端自述 = %s", m.How)
		}
		if strings.TrimSpace(m.Fix) != "" {
			fmt.Fprintf(&b, "；建议 = %s", m.Fix)
		}
	}
	return b.String()
}

// Is —— 归到既有的 ErrBackendUnsupported 族：调用方仍可 errors.Is(err, ErrBackendUnsupported)
// 把「后端接不住」这一类统一处置（✗ 为新门另立一族错误）。
func (e *MissingFeaturesError) Is(target error) bool { return target == ErrBackendUnsupported }

// CheckFeatures —— 前置门本体：needs 里每一张脸都要后端真有；有缺口 ⇒ 一次列全返回（全部缺口）。
//
// 返回 nil 的充要条件：needs 为空，或每张被需要的脸都 supported。
func CheckFeatures(backend string, c Capabilities, needs []FeatureNeed) error {
	if len(needs) == 0 {
		return nil
	}
	rank := map[FeatureName]int{}
	for i, f := range AllFeatures() {
		rank[f] = i
	}
	agg := map[FeatureName]*MissingFeature{}
	var order []FeatureName
	for _, n := range needs {
		if n.Feature == "" {
			continue
		}
		supported, how := c.Face(n.Feature)
		if supported {
			continue
		}
		mf, ok := agg[n.Feature]
		if !ok {
			mf = &MissingFeature{Backend: backend, Feature: n.Feature, How: how, Fix: n.Fix}
			agg[n.Feature] = mf
			order = append(order, n.Feature)
		}
		if w := strings.TrimSpace(n.Why); w != "" && !containsString(mf.Whys, w) {
			mf.Whys = append(mf.Whys, w)
		}
		if strings.TrimSpace(mf.Fix) == "" {
			mf.Fix = n.Fix
		}
	}
	if len(order) == 0 {
		return nil
	}
	sort.SliceStable(order, func(i, j int) bool {
		ri, okI := rank[order[i]]
		rj, okJ := rank[order[j]]
		if okI && okJ && ri != rj {
			return ri < rj
		}
		if okI != okJ {
			return okI
		}
		return order[i] < order[j]
	})
	out := make([]MissingFeature, 0, len(order))
	for _, f := range order {
		mf := *agg[f]
		if strings.TrimSpace(mf.Fix) == "" {
			// 兜底建议也要可执行：说清「去掉触发它的那个参数」这条路。
			mf.Fix = "去掉触发这张脸的参数/环境变量（本次就不用它），或换一个声明支持它的后端"
		}
		out = append(out, mf)
	}
	return &MissingFeaturesError{Backend: backend, Missing: out}
}

// FarmCandidates —— /data 数据面判定（只看**茧内落点**，不看宿主路径）。
//
// ★ 为什么能不看宿主：农场与逐条挂用的是**同一条** Mount 面，判定「要不要挂载面」与宿主
// 路径无关 ⇒ 前置门在 id / 茧目录还没定的时候就能问出这一格（不必等 Provision）。
// 返回 n=0 时 skip 说明为什么这块不需要挂载面（调用方要能把它讲出来，✗ 静默）。
func FarmCandidates(inners []string) (n int, skip string) {
	ms := make([]OrchestrateMount, 0, len(inners))
	for _, in := range inners {
		if strings.TrimSpace(in) == "" {
			continue
		}
		ms = append(ms, OrchestrateMount{Inner: in, RO: true})
	}
	if len(ms) == 0 {
		return 0, "本次没有要挂的只读落点"
	}
	g := PlanFarm(ms)
	if len(g.Mounts) > 0 {
		return len(g.Mounts), ""
	}
	return 0, g.Skip
}

// containsString —— 小工具（避免为一处比较引 slices 依赖风格两套）。
func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
