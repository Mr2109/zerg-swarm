// ab.go —— 压缩开/关对拍（【压缩·17】评测接入 · 五格读数）。
//
// 病：`eval` 只会单臂跑批（M2/M3/M5 一堆数），**没有同一批任务在「压缩关」下的基线** ⇒
// 「MRR_rec = 1.0000」这句话读不出代价：不知道它换来了多少 token、也不知道不压是不是本来就满分。
// 本件补的就是那一臂：同一批 N 条样本跑两遍，一遍 identity（不压），一遍 compress.Apply，
// 五格并排出数。
//
// 边界（与 eval 包同规，逐条可证）：
//   - 只 import stdlib ＋ core/internal/compress；「开」臂**唯一入口仍是 eval.RunBatch**
//     （⇒ compress.Apply），本件不自己剪枝、不改引擎阈值、不另算一套 needle 命中；
//   - 不接模型、不读 env、不建 HTTP 客户端：「有没有模型端点」由调用方用 ABConfig.ModelAvailable
//     显式声明 ⇒ 缺引擎时那一格记 skip ＋ 写清理由，**绝不记 0、也不拿夹具代理冒充模型读数**；
//   - 不写仓内任何件：落点由调用方给（CLI 用仓外临时目录），`ABConfig.WorkDir` 必填。
//
// 五格（父任务口径 → 本件读数）：
//
//	① 完成率        —— 需模型真跑 ⇒ 无端点时 status=skip；同时给「夹具代理」分子分母
//	                    （guard 过 ∧ 窗口 needle 全中），显式标注它不等于模型完成率。
//	② 关键事实保持率 —— MRR_rec（窗口 ∪ raw_ptr 从盘上逐字取回，对全部 needle 生效）。
//	③ 约束保持率     —— 原文锚点在窗口 ∪ 输出段 Anchors 里仍可达的比例（另报 guard 失败数）。
//	④ 平均轮次/耗时  —— 轮次需模型 ⇒ skip；耗时只报 compress.Apply 的墙钟（不含模型推理）。
//	⑤ 压缩次数与释放 —— after<before 的行数（次数）＋ Σ(before−after)（释放 token）。
//
// 「关」臂的读数是**构造性**的（identity 不丢东西、也不省 token）：它在这里的作用是基线，
// 不是「跑了一次压缩」的证据 —— 报告里 Arm.Note 逐字写着这一条。
package eval

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/compress"
)

// 两臂的名字（JSON 里逐字出现，别改）。
const (
	ArmOff = "off" // 压缩关：identity，不调引擎
	ArmOn  = "on"  // 压缩开：eval.RunBatch ⇒ compress.Apply
)

// 一格读数的状态闭集。
const (
	ABMeasured = "measured" // 真跑出来的读数
	ABSkip     = "skip"     // 缺前提（无模型端点）⇒ 不编读数
)

// 默认样本数（父任务：小样本先行，N=10 起步）。
const ABDefaultN = 10

// ABCell —— 一格读数。
//
// Value 用指针：skip 时必须为 null，**不许写 0** —— 0 是「量出来是零」（例如释放 0 token），
// 与「没量」在机器面上必须可区分。
type ABCell struct {
	Key    string   `json:"key"`   // completion | facts | constraints | turns | savings
	Label  string   `json:"label"` // 人读名（中文）
	Value  *float64 `json:"value"`
	Unit   string   `json:"unit"`
	Num    int      `json:"num"`
	Den    int      `json:"den"`
	Status string   `json:"status"`
	Reason string   `json:"reason,omitempty"`
	Proxy  string   `json:"proxy,omitempty"`
}

// ABLatency —— ④ 的耗时面（只包 compress.Apply，不含模型推理与判分）。
type ABLatency struct {
	N      int     `json:"n"`
	MeanMS float64 `json:"mean_ms"`
	P50MS  float64 `json:"p50_ms"`
	P95MS  float64 `json:"p95_ms"`
	MaxMS  float64 `json:"max_ms"`
	Note   string  `json:"note"`
}

// ABSavings —— ⑤ 的原始量（格子里的 rate 是 FreedTokens/BeforeTokens）。
type ABSavings struct {
	Compressions int `json:"compressions"`
	BeforeTokens int `json:"before_tokens"`
	FreedTokens  int `json:"freed_tokens"`
}

// ABArm —— 一臂的汇总。
type ABArm struct {
	Name        string    `json:"name"`
	Compression string    `json:"compression"` // off | free
	Engine      string    `json:"engine"`      // "" | free
	Budget      int       `json:"budget"`
	N           int       `json:"n"`
	Cells       []ABCell  `json:"cells"` // 五格，顺序固定（①②③④⑤）
	Latency     ABLatency `json:"latency"`
	Savings     ABSavings `json:"savings"`
	GuardFails  int       `json:"guard_fails"`
	AnchorsLost int       `json:"anchors_lost"`
	Anchors     int       `json:"anchors"`
	NeedleLost  int       `json:"window_needle_lost"`
	ProxyPass   int       `json:"completion_proxy_pass"` // 夹具代理的分子
	Note        string    `json:"note"`
}

// Cell —— 按 key 取一格（缺 ⇒ nil；调用方负责不拿 nil 当 0）。
func (a ABArm) Cell(key string) *ABCell {
	for i := range a.Cells {
		if a.Cells[i].Key == key {
			return &a.Cells[i]
		}
	}
	return nil
}

// ABRow —— 一条样本在两臂下的逐项读数（对拍要能逐条回看，不能只报一个率）。
type ABRow struct {
	SampleID     string  `json:"sample_id"`
	Class        string  `json:"class"`
	Lang         string  `json:"lang"`
	Before       int     `json:"before"`
	OffAfter     int     `json:"off_after"`
	OnAfter      int     `json:"on_after"`
	OnCompressed bool    `json:"on_compressed"`
	Freed        int     `json:"freed"`
	NeedlesTotal int     `json:"needles_total"`
	OffFactsHit  int     `json:"off_facts_hit"`
	OnFactsHit   int     `json:"on_facts_hit"`
	AnchorsTotal int     `json:"anchors_total"`
	OffAnchorHit int     `json:"off_anchor_hit"`
	OnAnchorHit  int     `json:"on_anchor_hit"`
	GuardOn      string  `json:"guard_on,omitempty"`
	OnLatencyMS  float64 `json:"on_latency_ms"`
	OffLatencyMS float64 `json:"off_latency_ms"`
}

// ABDelta —— 开−关（正数 = 开档更高；savings 只报绝对量）。
type ABDelta struct {
	Facts       float64 `json:"facts_delta"`
	Constraints float64 `json:"constraints_delta"`
	FreedTokens int     `json:"freed_tokens"`
	SavedRatio  float64 `json:"freed_ratio"`
}

// ABReport —— 一次对拍的产物（JSON 真源）。
type ABReport struct {
	Schema      string   `json:"schema"`
	Kind        string   `json:"kind"`
	RunID       string   `json:"run_id"`
	GeneratedAt string   `json:"generated_at"`
	Skipped     bool     `json:"skipped"`
	SkipReason  string   `json:"skip_reason,omitempty"`
	Engine      string   `json:"engine"`
	Budget      int      `json:"budget"`
	N           int      `json:"n"`
	Selection   string   `json:"selection"`
	SamplesSHA  string   `json:"samples_sha256"`
	Arms        []ABArm  `json:"arms"`
	Delta       ABDelta  `json:"delta"`
	Rows        []ABRow  `json:"rows"`
	FixtureOnly []string `json:"fixture_only"`
	NA          []string `json:"na"`
	Digest      string   `json:"deterministic_digest"`
}

// SummaryLine —— 一行人读摘要（✗ 不含会用时间漂移的量：耗时只出现 p95）。
func (r *ABReport) SummaryLine() string {
	if r.Skipped {
		return fmt.Sprintf("压缩开/关对拍 · N=%d · 预算 %d · **skip**：%s", r.N, r.Budget, r.SkipReason)
	}
	var off, on *ABArm
	for i := range r.Arms {
		switch r.Arms[i].Name {
		case ArmOff:
			off = &r.Arms[i]
		case ArmOn:
			on = &r.Arms[i]
		}
	}
	if off == nil || on == nil {
		return fmt.Sprintf("压缩开/关对拍 · N=%d · 两臂不全（不给结论）", r.N)
	}
	return fmt.Sprintf("压缩开/关对拍 · N=%d · 预算 %d · 关[事实 %s 约束 %s 释放 0tok] · 开[事实 %s 约束 %s 释放 %dtok/%d(%.1f%%) 压缩 %d/%d 次 引擎p95 %.3fms] · 完成率/轮次=skip(无模型端点)",
		r.N, r.Budget,
		pctStr(off.Cell("facts")), pctStr(off.Cell("constraints")),
		pctStr(on.Cell("facts")), pctStr(on.Cell("constraints")),
		on.Savings.FreedTokens, on.Savings.BeforeTokens, 100*rate(on.Savings.FreedTokens, on.Savings.BeforeTokens),
		on.Savings.Compressions, on.N, on.Latency.P95MS)
}

func pctStr(c *ABCell) string {
	if c == nil || c.Value == nil {
		return "n/a"
	}
	return fmt.Sprintf("%.2f%%", 100**c.Value)
}

// ABConfig —— 一次对拍的全部输入。
type ABConfig struct {
	Budget  int    // 目标窗口（缺省 8192）
	Engine  string // free（缺省）| summary
	N       int    // 样本数（缺省 10；上限 = AllSamples() 的 50）
	WorkDir string // unload/ 与 samples.json 落点（必填 · 只许仓外）
	RunID   string // 报告 id（缺省按引擎/预算/样本指纹生成）
	// Summarizer —— summary 引擎的注入面：nil ⇒ 整批 skip（不降级成 free 冒充 summary）。
	Summarizer compress.SummarizerFunc
	// ModelAvailable —— 调用方声明「真模型端点是否在」。false ⇒ ① 完成率与 ④ 轮次记 skip，
	// 并附夹具代理读数（显式标注 ≠ 模型完成率）。本包不读 env、不建连接。
	ModelAvailable bool
}

// SelectAB —— 确定性抽样：五类轮转，每轮从每类取一条，取满 n 为止。
//
// 例（n=10）：observation/trajectory/plan/memory/representation 各 2 条 —— 小样本也要盖满五类，
// 否则「完成率 100%」可能只是挑到了最容易的那一类。✗ 不用 map 迭代序、✗ 不用随机。
func SelectAB(n int) ([]Sample, string, error) {
	all := AllSamples()
	if n <= 0 {
		n = ABDefaultN
	}
	if n > len(all) {
		return nil, "", fmt.Errorf("eval: N=%d 超过样本面上限 %d（✗ 不许同一条样本重复计入分母）", n, len(all))
	}
	byClass := make([][]Sample, len(ClassNames))
	pos := map[string]int{}
	for i, c := range ClassNames {
		pos[c] = i
	}
	for _, s := range all {
		i, ok := pos[s.Class]
		if !ok {
			return nil, "", fmt.Errorf("eval: 样本 %s 的类 %q 不在 ClassNames 闭集里（抽样口径失效 ⇒ 拒跑）", s.ID, s.Class)
		}
		byClass[i] = append(byClass[i], s)
	}
	out := make([]Sample, 0, n)
	for round := 0; len(out) < n; round++ {
		progressed := false
		for ci := range byClass {
			if len(out) >= n {
				break
			}
			if round < len(byClass[ci]) {
				out = append(out, byClass[ci][round])
				progressed = true
			}
		}
		if !progressed {
			break
		}
	}
	return out, abSelectionLabel(out), nil
}

// abSelectionLabel —— 抽样口径的人读标签（SelectAB 与 RunAB 共用 ⇒ 两边不会各说一套）。
func abSelectionLabel(out []Sample) string {
	counts := map[string]int{}
	for _, s := range out {
		counts[s.Class]++
	}
	var parts []string
	for _, c := range ClassNames {
		if counts[c] > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", c, counts[c]))
		}
	}
	return fmt.Sprintf("五类轮转（%s）；共 %d 条：%s", strings.Join(parts, " / "), len(out), strings.Join(idsOf(out), " "))
}

func idsOf(ss []Sample) []string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = s.ID
	}
	return out
}

// RunAB —— 真跑一遍：同一批样本，压缩关（identity）⟷ 压缩开（RunBatch ⇒ Apply）。
func RunAB(ctx context.Context, samples []Sample, cfg ABConfig) (*ABReport, error) {
	if cfg.Budget <= 0 {
		cfg.Budget = 8192
	}
	if cfg.Engine == "" {
		cfg.Engine = "free"
	}
	if cfg.WorkDir == "" {
		return nil, fmt.Errorf("eval: ABConfig.WorkDir 必填（unload 原件落点 · 只许仓外）")
	}
	if len(samples) == 0 {
		return nil, fmt.Errorf("eval: 样本为空 ⇒ 不给结论")
	}
	digest, err := samplesDigest(samples)
	if err != nil {
		return nil, err
	}
	if cfg.RunID == "" {
		cfg.RunID = fmt.Sprintf("ab-%s-b%d-n%d-%s", cfg.Engine, cfg.Budget, len(samples), digest[:8])
	}
	rep := &ABReport{
		Schema: "zerg/v1", Kind: "CompressAB", RunID: cfg.RunID,
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Engine:      cfg.Engine, Budget: cfg.Budget, N: len(samples),
		Selection:  abSelectionLabel(samples),
		SamplesSHA: digest,
		FixtureOnly: []string{
			"②③⑤ 两臂都是**夹具读数**：样本来自 eval.AllSamples() 的代码生成模板（非真会话回放），只证明引擎对这批构造面做了什么，不等于线上对话的保留率。",
			"① 完成率 / ④ 平均轮次 需真模型跑：本次无模型端点 ⇒ status=skip；① 另给「夹具代理」（guard 过 ∧ 窗口 needle 全中），它只是可判定的接受面，**不是模型完成率**。",
			"④ 耗时只包 compress.Apply（+ 落盘取回判分不计），不是端到端回合耗时。",
		},
	}

	// summary 引擎：没有注入摘要器就整批 skip —— 不降级成 free 再贴 summary 的名。
	if cfg.Engine == "summary" && cfg.Summarizer == nil {
		rep.Skipped = true
		rep.SkipReason = "engine=summary 需注入摘要器（模型端点）而本次未提供 ⇒ skip（不降级成 free 冒充 summary）"
		rep.NA = []string{"① 完成率", "② 关键事实保持率", "③ 约束保持率", "④ 轮次/耗时", "⑤ 压缩次数与释放"}
		return rep, nil
	}
	if cfg.Engine != "free" && cfg.Engine != "summary" {
		return nil, fmt.Errorf("eval: 只接 free / summary 引擎（要 %q：拒绝编读数）", cfg.Engine)
	}

	// ---- 开臂：复用 RunBatch（唯一入口 Evaluate ⇒ compress.Apply），不另写判分
	onRep, err := RunBatch(ctx, samples, Config{
		Budget: cfg.Budget, Engine: cfg.Engine, WorkDir: cfg.WorkDir,
		RunID: cfg.RunID + "-on", Summarizer: cfg.Summarizer,
	})
	if err != nil {
		return nil, fmt.Errorf("eval: 开臂跑批起不来：%w", err)
	}

	// ---- 关臂：identity（不调引擎）。读数按构造就是满分、释放 0 —— 它是基线不是证据。
	// 开臂逐行读数按 SampleID 对齐（✗ 按下标配对：RunBatch 的行序是契约之外的事）。
	byID := make(map[string]RunRow, len(onRep.Rows))
	for _, r := range onRep.Rows {
		byID[r.SampleID] = r
	}
	rows := make([]ABRow, 0, len(samples))
	offFactsHit, offAnchors, offBefore := 0, 0, 0
	onFreed, onComp := 0, 0
	onBefore := 0
	var lat []float64
	for _, s := range samples {
		on, ok := byID[s.ID]
		if !ok {
			return nil, fmt.Errorf("eval: 开臂缺样本 %s 的行（行序/样本面对不上 ⇒ 不给结论）", s.ID)
		}
		before := on.Before
		offFactsHit += on.NeedlesTotal
		offBefore += before
		for _, sg := range s.Segments {
			for _, a := range sg.Anchors {
				if a != "" {
					offAnchors++
				}
			}
		}
		onBefore += on.Before
		freed := on.Before - on.After
		if freed < 0 {
			freed = 0
		}
		onFreed += freed
		if on.After < on.Before {
			onComp++
		}
		lat = append(lat, on.LatencyMS)
		rows = append(rows, ABRow{
			SampleID: s.ID, Class: s.Class, Lang: s.Lang,
			Before: on.Before, OffAfter: before, OnAfter: on.After,
			OnCompressed: on.After < on.Before, Freed: freed,
			NeedlesTotal: on.NeedlesTotal,
			OffFactsHit:  on.NeedlesTotal, OnFactsHit: on.MRAnyWinHit + on.MRDiskHit,
			AnchorsTotal: on.AnchorsTotal,
			OffAnchorHit: on.AnchorsTotal, OnAnchorHit: on.AnchorsTotal - on.AnchorsLost,
			GuardOn: on.GuardErr, OnLatencyMS: on.LatencyMS, OffLatencyMS: 0,
		})
	}

	offArm := ABArm{
		Name: ArmOff, Compression: "off", Budget: cfg.Budget, N: len(samples),
		Anchors: offAnchors, Savings: ABSavings{Compressions: 0, BeforeTokens: offBefore, FreedTokens: 0},
		ProxyPass: len(samples),
		Note:      "identity：不调引擎、窗口=原文 ⇒ 满分与 0 释放都是**构造性**结果（基线，不是「压缩跑出了满分」）。",
		Latency:   ABLatency{N: 0, Note: "关档不调引擎 ⇒ 无 Apply 耗时；写 0 表示「没调用」，不是「量得很快」。"},
	}
	offArm.Cells = abCells(offArm, offFactsHit, offFactsHit, offAnchors, offAnchors, len(samples), 0, cfg.ModelAvailable, true)

	onArm := ABArm{
		Name: ArmOn, Compression: cfg.Engine, Engine: cfg.Engine, Budget: cfg.Budget, N: len(samples),
		Anchors: onRep.M5.AnchorTotal, AnchorsLost: onRep.M5.AnchorLost,
		NeedleLost: onRep.M5.MRRWinDenom - onRep.M5.MRRWinHits,
		GuardFails: onRep.GuardFails, ProxyPass: 0,
		Savings: ABSavings{Compressions: onComp, BeforeTokens: onBefore, FreedTokens: onFreed},
		Latency: ABLatency{
			N: len(lat), MeanMS: round3(avg(lat)),
			P50MS: round3(pctNearestRank(lat, 0.50)), P95MS: round3(pctNearestRank(lat, 0.95)),
			MaxMS: round3(pctNearestRank(lat, 1.0)),
			Note:  "只包 compress.Apply（不含样本加载/落盘/判分，不含模型推理）—— 与 M3 同口径。",
		},
		Note: "compress.Apply（engine=" + cfg.Engine + "）：事实率走 MRR_rec（窗口 ∪ raw_ptr 从盘上逐字取回）。",
	}
	for _, r := range onRep.Rows {
		if r.GuardOK && len(r.WindowLostIDs) == 0 {
			onArm.ProxyPass++
		}
	}
	onArm.Cells = abCells(onArm, onRep.M5.MRRRecHits, onRep.M5.MRRRecDenom, onRep.M5.AnchorTotal-onRep.M5.AnchorLost, onRep.M5.AnchorTotal, len(samples), onFreed, cfg.ModelAvailable, false)

	rep.Arms = []ABArm{offArm, onArm}
	rep.Rows = rows
	rep.Delta = ABDelta{
		Facts:       round4(valOf(onArm.Cell("facts")) - valOf(offArm.Cell("facts"))),
		Constraints: round4(valOf(onArm.Cell("constraints")) - valOf(offArm.Cell("constraints"))),
		FreedTokens: onFreed,
		SavedRatio:  rate(onFreed, onBefore),
	}
	rep.NA = []string{
		"① 完成率：无模型端点 ⇒ N/A（夹具代理另列，不冒充）",
		"④ 平均轮次：无模型端点 ⇒ N/A（耗时只报引擎段）",
		"真会话接入（如 chat_20261101_035412_103d8b）：本笔样本面仍是 eval.AllSamples() 的构造面 ⇒ 未接，见 FixtureOnly",
	}
	rep.Digest = abDigest(rep)
	return rep, nil
}

// abCells —— 五格（顺序固定）。off 臂没有 savings 分母（0 释放是构造性基线）。
func abCells(a ABArm, factsHit, factsDen, anchorHit, anchorDen, n, freed int, model bool, off bool) []ABCell {
	completion := ABCell{
		Key: "completion", Label: "完成率", Unit: "rate",
		Num: a.ProxyPass, Den: n, Status: ABSkip,
		Reason: "无模型端点 ⇒ 未跑真任务（缺引擎 ⇒ skip，不记 0）",
		Proxy:  fmt.Sprintf("夹具代理：guard 过 ∧ 窗口 needle 全中 %d/%d —— 只证明可判定的接受面没被破坏，≠ 模型完成率", a.ProxyPass, n),
	}
	if model {
		completion.Status = ABMeasured
		completion.Value = fp(rate(a.ProxyPass, n))
		completion.Proxy = "模型端点就位，但本版尚未接任务执行器 ⇒ 此格仍是代理口径（见 NA）"
	}
	facts := ABCell{
		Key: "facts", Label: "关键事实保持率", Unit: "rate",
		Num: factsHit, Den: factsDen, Status: ABMeasured, Value: fp(rate(factsHit, factsDen)),
		Reason: "needle 命中（窗口 ∪ 盘上逐字取回），抽取式断言，口径同 M5 MRR_rec",
	}
	constraints := ABCell{
		Key: "constraints", Label: "约束保持率", Unit: "rate",
		Num: anchorHit, Den: anchorDen, Status: ABMeasured, Value: fp(rate(anchorHit, anchorDen)),
		Reason: fmt.Sprintf("原文锚点仍可达（窗口 ∪ 输出段 Anchors）；另 guard 失败 %d/%d", a.GuardFails, n),
	}
	turns := ABCell{
		Key: "turns", Label: "平均轮次", Unit: "turns",
		Status: ABSkip, Reason: "需真模型跑回合 ⇒ 无端点时 skip；耗时见 latency（只含引擎段）",
	}
	savings := ABCell{
		Key: "savings", Label: "释放 token（压缩次数见 savings 块）", Unit: "rate",
		Num: freed, Den: a.Savings.BeforeTokens, Status: ABMeasured,
		Value:  fp(rate(freed, a.Savings.BeforeTokens)),
		Reason: fmt.Sprintf("压缩 %d/%d 次（after<before）；释放 %d tok", a.Savings.Compressions, n, freed),
	}
	if off {
		savings.Reason = "identity：0 次压缩、0 释放（构造性基线）"
	}
	return []ABCell{completion, facts, constraints, turns, savings}
}

func valOf(c *ABCell) float64 {
	if c == nil || c.Value == nil {
		return 0
	}
	return *c.Value
}

func fp(v float64) *float64 { return &v }

// abDigest —— 跨次确定性指纹（剔除时间与耗时，只留引擎行为与判定结果）。
func abDigest(r *ABReport) string {
	type det struct {
		SampleID            string
		Before, OffAfter    int
		OnAfter             int
		OffFacts, OnFacts   int
		OffAnchor, OnAnchor int
		Guard               string
	}
	ds := make([]det, 0, len(r.Rows))
	for _, row := range r.Rows {
		ds = append(ds, det{
			SampleID: row.SampleID, Before: row.Before, OffAfter: row.OffAfter,
			OnAfter: row.OnAfter, OffFacts: row.OffFactsHit, OnFacts: row.OnFactsHit,
			OffAnchor: row.OffAnchorHit, OnAnchor: row.OnAnchorHit, Guard: row.GuardOn,
		})
	}
	b, _ := json.Marshal(ds)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:16]
}
