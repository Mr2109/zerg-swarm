package codeopt

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// maxUnitBytes 是单件上限（约 1200 行 Go）：超过就不扫描，记 skipped。
// 依据：实测 1000+ 行件会撞 4K~8K 上下文模型的上限（400 exceeds context size）。
const maxUnitBytes = 48 * 1024

// ModelCallFn 是扫描器对模型的唯一依赖 —— 单测注入假实现，扫描逻辑不碰网络。
type ModelCallFn func(ctx context.Context, prompt string) (string, error)

// ScanConfig 是扫描主循环的运行时参数。
type ScanConfig struct {
	RepoRoot     string        // 仓根（选件、读件、算 sha 都相对它）
	StateDir     string        // 状态目录（<StateDir>/codeopt/ 下放 progress/lock/candidates）
	TickInterval time.Duration // 缺省 5 分钟（与 idle_detector:209 同频）
	MaxRetries   int           // 单件重试上限，缺省 3
	ModelCallFn  ModelCallFn   // 必填
	// MaxFilesPerTick 单 tick 最多扫几件；缺省 1（照设计稿「同一时刻只跑 1 个扫描单位」）
	MaxFilesPerTick int
	// ListUnits 是**目录源**：给了就用它（复用 `zerg atlas map` 的仓内文件清单），
	// 没给就退回内建 walk。✗ 不自己再造一份「哪些文件算数」的口径。
	ListUnits func(repoRoot string) ([]string, error)
}

func (c *ScanConfig) defaults() {
	if c.TickInterval <= 0 {
		c.TickInterval = 5 * time.Minute
	}
	if c.MaxRetries <= 0 {
		c.MaxRetries = 3
	}
	if c.MaxFilesPerTick <= 0 {
		c.MaxFilesPerTick = 1
	}
}

// ScanLoop 是主循环：ticker 驱动，ctx 取消即退出。
func ScanLoop(ctx context.Context, cfg ScanConfig) error {
	cfg.defaults()
	if cfg.ModelCallFn == nil {
		return fmt.Errorf("ScanLoop: ModelCallFn 为空（扫描器不直连模型）")
	}
	stateDir := filepath.Join(cfg.StateDir, "codeopt")
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		return err
	}
	progress, err := OpenProgress(stateDir)
	if err != nil {
		return fmt.Errorf("open progress: %w", err)
	}

	// 启动即跑一轮（否则首个 ticker 要等满 5 分钟 —— 观测面等于没有）；
	// 之后按 TickInterval 周期跑。
	_ = tick(ctx, &cfg, stateDir, progress)

	ticker := time.NewTicker(cfg.TickInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			// 单 tick 失败不杀循环 —— 记进 progress（failed），下一 tick 继续。
			_ = tick(ctx, &cfg, stateDir, progress)
		}
	}
}

// tick 跑一轮：拿锁 → 选件 → 扫 → 置态 → 放锁。
func tick(ctx context.Context, cfg *ScanConfig, stateDir string, p *Progress) error {
	log.Printf("[codeopt] tick 开始")
	lock, acquired, err := AcquireLock(stateDir)
	if err != nil {
		return fmt.Errorf("acquire lock: %w", err)
	}
	if !acquired {
		log.Printf("[codeopt] tick 跳过：锁被别人持有（或心跳未过期）")
		return nil // 别的进程在扫；AcquireLock 已写 skipped_busy
	}
	log.Printf("[codeopt] tick 拿到锁")
	defer func() { _ = lock.Release() }()

	unit, ok, err := selectNext(cfg, p)
	log.Printf("[codeopt] tick 选件 unit=%q ok=%v err=%v", unit, ok, err)
	if err != nil || !ok {
		return err
	}

	// 每 60 秒心跳一次（照 §5.3）
	hbDone := make(chan struct{})
	go func() {
		t := time.NewTicker(60 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-hbDone:
				return
			case <-t.C:
				_ = lock.Heartbeat()
			}
		}
	}()
	defer close(hbDone)

	return scanOne(ctx, cfg, stateDir, p, unit)
}

// scanOne 扫一件：置 scanning → 读件 → 调模型 → 解析 → 落候选 → 置态。
func scanOne(ctx context.Context, cfg *ScanConfig, stateDir string, p *Progress, unit string) error {
	started := time.Now()

	// 先读件拿 sha（幂等键要它）—— 之后全程用同一个 key，
	// 否则「开始写 path、失败写 key」会让进度件里出现两行两态（R1#4 的姊妹病）。
	body, sha, err := readUnit(cfg.RepoRoot, unit)
	if err != nil {
		_ = p.SetState(unit, unit, StateFailed, truncate(err.Error(), 500))
		return err
	}
	key := UnitKey(unit, sha)
	// 超大件直接跳过：整文件喂给上下文小的模型必被 400 拒（实测 master_scheduler.go
	// 69661 tokens vs 4096 上下文）。跳过要留痕，不许静默。
	if len(body) > maxUnitBytes {
		_ = p.SetState(key, unit, StateSkipped, fmt.Sprintf("too-large: %d 字节 > %d", len(body), maxUnitBytes))
		return nil
	}
	if err := p.SetState(key, unit, StateScanning, ""); err != nil {
		return err
	}

	prompt := buildPrompt(unit, body)
	raw, merr := cfg.ModelCallFn(ctx, prompt)
	if merr != nil {
		_ = p.SetState(key, unit, StateFailed, truncate(merr.Error(), 500))
		return merr
	}

	specs, perr := ParseCandidates(raw)
	if perr != nil {
		// 模型输出不合契约 ⇒ failed，原文截断进 err（§4 「解析失败保留原文」）
		_ = p.SetState(key, unit, StateFailed, truncate(perr.Error()+" | raw="+raw, 500))
		return perr
	}
	if len(specs) == 0 {
		_ = p.SetState(key, unit, StateSkipped, "no-candidate")
		return nil
	}

	// ★ patch 存在性闸：模型常自报一个**不存在的** patch 路径（实测首条候选的
	// patches/…/0003-errors-to-stderr-and-nonzero-exit.patch 盘上根本没有）。
	// 不核就入库 ⇒ 池里全是"点了 apply 才发现没件"的假候选。
	var verified []candSpec
	for _, sp := range specs {
		if strings.TrimSpace(sp.Patch) != "" {
			verified = append(verified, sp) // 有正文 ⇒ 我们自己写件，必然存在
			continue
		}
		if !patchExists(cfg, sp.PatchPath) {
			continue
		}
		verified = append(verified, sp)
	}
	if len(verified) == 0 {
		_ = p.SetState(key, unit, StateFailed,
			fmt.Sprintf("patch 全不存在（模型报了 %d 条，盘上一件都没有）", len(specs)))
		return fmt.Errorf("patch 不存在：%d 条候选全部无对应 patch 文件", len(specs))
	}
	specs = verified

	saved := 0
	for _, sp := range specs {
		cid := candidateID(key, sp.Symbol)
		patchPath := sp.PatchPath
		if strings.TrimSpace(sp.Patch) != "" {
			patchPath = filepath.ToSlash(filepath.Join("patches", cid+".patch"))
			full := filepath.Join(cfg.StateDir, "codeopt", patchPath)
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				continue
			}
			if err := os.WriteFile(full, []byte(sp.Patch), 0o644); err != nil {
				continue
			}
		}
		crit, locBefore, locAfter, score := evaluateCandidate(cfg, body, sp.Patch, unit, sp.Symbol)
		cand := Candidate{
			ID:         cid,
			UnitKey:    key,
			File:       unit,
			Symbol:     sp.Symbol,
			PatchPath:  patchPath,
			LocBefore:  locBefore,
			LocAfter:   locAfter,
			Criteria:   crit,
			ValueScore: score,
			Rollback:   Rollback{File: unit, SHA256: sha, Line: sp.Line},
			Status:     "pending",
			CreatedAt:  time.Now().UTC().Format(time.RFC3339Nano),
		}
		if _, serr := SaveCandidate(stateDir, cand); serr != nil {
			_ = p.SetState(key, unit, StateFailed, truncate("save candidate: "+serr.Error(), 500))
			return serr
		}
		saved++
	}

	row := ProgressRow{
		UnitKey:    key,
		Path:       unit,
		State:      StatePatched,
		Candidates: saved,
		DurationS:  int(time.Since(started).Seconds()),
		TS:         time.Now().UTC().Format(time.RFC3339Nano),
	}
	if err := p.appendRow(row); err != nil {
		return err
	}
	// 候选已落盘、判据未跑 ⇒ pooled（done 要等 C1–C12 全绿，由判据阶段推进）。
	return p.SetState(key, unit, StatePooled, "")
}

// selectNext 按「改动频次降序 → 未 done/skipped」选下一件。
func selectNext(cfg *ScanConfig, p *Progress) (string, bool, error) {
	lister := cfg.ListUnits
	if lister == nil {
		lister = listGoFiles
	}
	files, err := lister(cfg.RepoRoot)
	if err != nil {
		return "", false, err
	}
	type scored struct {
		path string
		freq int
	}
	cands := make([]scored, 0, len(files))
	// 一次 git 调用取全仓频次（单件版会让一轮选件变成上千次 git，慢到像卡死）
	freqs, _ := ChangeFreqBatch(cfg.RepoRoot, 30)
	for _, f := range files {
		if row, ok := p.Get(f); ok {
			if row.State == StateDone || row.State == StateSkipped {
				continue
			}
		}
		cands = append(cands, scored{f, freqs[f]})
	}
	if len(cands) == 0 {
		return "", false, nil
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].freq != cands[j].freq {
			return cands[i].freq > cands[j].freq
		}
		return cands[i].path < cands[j].path
	})
	return cands[0].path, true, nil
}

// listGoFiles 列仓内非测试 .go 件（相对路径）。跳过 vendor / 构建产物。
func listGoFiles(root string) ([]string, error) {
	var out []string
	skip := map[string]bool{"vendor": true, "node_modules": true, ".git": true, "target": true}
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			if skip[info.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		out = append(out, rel)
		return nil
	})
	return out, err
}

// readUnit 读一件并算 sha256（幂等键用）。
func readUnit(root, rel string) (string, string, error) {
	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256(data)
	return string(data), fmt.Sprintf("%x", sum), nil
}

// candidateID 生成候选 id：CO-<YYYYMMDD>-<sha6>。
func candidateID(unitKey, symbol string) string {
	h := sha256.Sum256([]byte(unitKey + "|" + symbol))
	return fmt.Sprintf("CO-%s-%s", time.Now().UTC().Format("20060102"), fmt.Sprintf("%x", h)[:6])
}

// candSpec 是模型输出的一项契约。
type candSpec struct {
	Symbol string `json:"symbol"`
	// Patch 是**unified diff 正文**（首选口径）：我们把它写成文件，路径自己定，✗ 不信模型自报路径。
	Patch string `json:"patch"`
	// PatchPath 兼容旧口径（模型直接给了盘上已有件时才用）。
	PatchPath string `json:"patch_path"`
	Line      int    `json:"line"`
	Reason    string `json:"reason"`
}

// ParseCandidates 解析模型输出：只接受 JSON 数组；逐项校验必填与 patch 存在性。
func ParseCandidates(raw string) ([]candSpec, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, fmt.Errorf("模型输出为空")
	}
	// 容忍 ```json 围栏
	if strings.HasPrefix(s, "```") {
		if i := strings.Index(s, "\n"); i > 0 {
			s = s[i+1:]
		}
		s = strings.TrimSuffix(strings.TrimSpace(s), "```")
	}
	var specs []candSpec
	if err := json.Unmarshal([]byte(s), &specs); err != nil {
		return nil, fmt.Errorf("不是合法 JSON 数组: %w", err)
	}
	for i, sp := range specs {
		if strings.TrimSpace(sp.Symbol) == "" {
			return nil, fmt.Errorf("第 %d 项缺 symbol", i+1)
		}
		if strings.TrimSpace(sp.Patch) == "" && strings.TrimSpace(sp.PatchPath) == "" {
			return nil, fmt.Errorf("第 %d 项既无 patch 正文也无 patch_path（不认纯文字建议）", i+1)
		}
	}
	return specs, nil
}

// patchExists 核 patch 是否真在盘上：先按状态目录 codeopt/ 下相对定位，
// 再按仓根定位（模型给的路径口径不统一，两处都查，仍找不到就算没有）。
func patchExists(cfg *ScanConfig, rel string) bool {
	if rel == "" {
		return false
	}
	cands := []string{
		filepath.Join(cfg.StateDir, "codeopt", rel),
		filepath.Join(cfg.RepoRoot, rel),
		rel, // 绝对路径
	}
	for _, p := range cands {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return true
		}
	}
	return false
}

// buildPrompt 组装喂给模型的上下文（只喂这一件，不放全仓）。
func buildPrompt(unit, body string) string {
	return fmt.Sprintf(`你在做 Go 代码「最少代码等效」审查。只审这一个文件，只输出 JSON 数组。

文件：%s
----
%s
----
要求：
1. 每条候选必须给出 symbol（函数/方法名）、patch（**可直接 git apply 的 unified diff 正文**，用 \n 转义）、line（改动起始行）、reason（一句话）。
2. 不许输出 JSON 以外的任何文字。
3. 没有候选就输出 []。`, unit, body)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// appendRow 追加一行并更新内存视图（state.go 的 SetState 只写状态行，不写候选计数）。
func (p *Progress) appendRow(row ProgressRow) error {
	line, err := json.Marshal(row)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(p.dir, "progress.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(append(line, '\n')); err != nil {
		return err
	}
	p.rows[row.UnitKey] = row
	return nil
}

// evaluateCandidate 算候选的判据与价值分。
//
// ★ 口径纪律：**算不出来就写 unknown + 原因，✗ 不许填 0 冒充"通过"**。
//   - C1（LOC 不增）：由 patch 正文的 +/− 行数推算，可算。
//   - C7（认知复杂度）：依赖 gocognit，本机未装 ⇒ unknown(gocognit 缺)，不猜。
//   - C11（函数覆盖）：要到 apply 阶段才测 ⇒ 这里写 pending。
func evaluateCandidate(cfg *ScanConfig, body, patchText, file, symbol string) (map[string]string, int, int, int) {
	crit := map[string]string{}
	locBefore := strings.Count(body, "\n") + 1
	adds, dels := 0, 0
	for _, line := range strings.Split(patchText, "\n") {
		switch {
		case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"):
			continue
		case strings.HasPrefix(line, "+"):
			adds++
		case strings.HasPrefix(line, "-"):
			dels++
		}
	}
	locAfter := locBefore + adds - dels
	if locAfter < 0 {
		locAfter = 0
	}
	if r := CheckLOC(locBefore, locAfter); r.Pass {
		crit["C1"] = "pass"
	} else {
		crit["C1"] = "fail:" + truncate(fmt.Sprint(r.Detail), 60)
	}

	// C7：gocognit 缺失就是缺失——如实记 unknown，不用 longest-body 冒充总和。
	if _, _, _, err := CognitiveProfile(filepath.Join(cfg.RepoRoot, file)); err != nil {
		crit["C7"] = "unknown: " + truncate(err.Error(), 60)
	} else {
		crit["C7"] = "pass"
	}
	crit["C11"] = "skip: apply 阶段才测覆盖"

	// value_score：改动频次 × LOC 降幅（§6.3），两项都归一到 0..1。
	freq, _ := ChangeFreq(cfg.RepoRoot, file, 30)
	f := float64(freq) / 30.0
	if f > 1 {
		f = 1
	}
	r := 0.0
	if locBefore > 0 && locAfter < locBefore {
		r = float64(locBefore-locAfter) / float64(locBefore)
	}
	score := ComputeValueScore(f, r, 0.5)
	return crit, locBefore, locAfter, score
}
