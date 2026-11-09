package main

// plan_receipt.go —— 计划件**回执**的三段结构与落盘（L1-T4a 基础能力）。
//
// 病：一份计划跑完，只有一句「做完了」。哪些步真落了、哪些半途、哪些压根没跑，
// 事后只能靠人回忆。回执要把**每一类的步数**记下来，且必须**对得上总步数** ——
// 三段加起来少一步、多一步，就是账错了，不许当成「跑完了」交出去。
//
// 形状（落 `<状态目录>/plan-receipts/<plan_id>.json`）：
//
//	{"plan_id":…, "total":N, "done":[…], "partial":[…], "not_run":[…]}
//
// 守恒：len(done)+len(partial)+len(not_run) == total ⇒ 通过；不等 ⇒ **内部错误**
// （不是「计划跑得不好」—— 计划跑得不好该落在 partial / not_run 里，步数本身从不变）。
// 另两条：步 id 不得为空、不得跨段重复（同一 id 记两次说明记账侧写坏了）。

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// 三段的名字（闭集 · ✗ 不发明第四段）。
const (
	planReceiptDone    = "done"
	planReceiptPartial = "partial"
	planReceiptNotRun  = "not_run"
)

// planReceiptStep —— 一段里的一步。`id` 指计划里的步 id（原样），`note` 可空。
type planReceiptStep struct {
	ID   string `json:"id"`
	Note string `json:"note,omitempty"`
}

// planReceiptRunning —— **正在执行的那一步**（T2 崩溃判据的唯一来源）。
//
// 为什么要它：进程被 kill 时，那一步既没写 done 也没写 partial，回执里它仍是 not_run ——
// 续跑就会把它当「没跑过」再跑一遍，而它的命令其实可能已经改过盘了。
// 执行前把 id 写进 running，任何终态迁移（done/partial）都清掉它；读回时 Running 非空
// ⇒ 上次崩在飞 ⇒ 那一步记 partial 停手（✗ 自动重跑）。
type planReceiptRunning struct {
	ID        string `json:"id"`
	StartedAt string `json:"started_at"`
}

// planReceipt —— 回执本体。三段一律初始化成空数组（空回执落盘也是 `[]`，不是 `null`）。
type planReceipt struct {
	PlanID  string            `json:"plan_id"`
	Total   int               `json:"total"`
	Done    []planReceiptStep `json:"done"`
	Partial []planReceiptStep `json:"partial"`
	NotRun  []planReceiptStep `json:"not_run"`
	// Running 不参与守恒（它不是第三段之外的新段，只是「此刻谁在跑」的一个标记）。
	Running *planReceiptRunning `json:"running,omitempty"`
	// Revision —— 这份回执属于哪一版（T5）：落盘路径也按它分文件，✗ 两版互相覆盖。
	Revision string `json:"revision,omitempty"`
}

// planReceiptNew —— 起一份空回执（总步数在此定死 ⇒ 后续只能往三段里填，不能改 total）。
func planReceiptNew(planID string, total int) *planReceipt {
	return &planReceipt{
		PlanID:  strings.TrimSpace(planID),
		Total:   total,
		Done:    []planReceiptStep{},
		Partial: []planReceiptStep{},
		NotRun:  []planReceiptStep{},
	}
}

// planReceiptAdd —— 往某一段加一步。段名不在闭集 / id 为空 / id 已登记过 ⇒ 交回错误。
func planReceiptAdd(r *planReceipt, seg, id, note string) error {
	if r == nil {
		return errors.New("receipt 为空指针 —— 没有可写的回执")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("步 id 为空 —— 拒绝登记")
	}
	for _, s := range r.planReceiptAllSteps() {
		if s.ID == id {
			return fmt.Errorf("步 %q 已在回执里（重复登记）", id)
		}
	}
	step := planReceiptStep{ID: id, Note: strings.TrimSpace(note)}
	switch strings.TrimSpace(seg) {
	case planReceiptDone:
		r.Done = append(r.Done, step)
	case planReceiptPartial:
		r.Partial = append(r.Partial, step)
	case planReceiptNotRun:
		r.NotRun = append(r.NotRun, step)
	default:
		return fmt.Errorf("未知回执段 %q（只收 %s / %s / %s）", seg, planReceiptDone, planReceiptPartial, planReceiptNotRun)
	}
	return nil
}

// planReceiptAllSteps —— 三段的并集（按段序），给重复判与守恒判共用。
func (r *planReceipt) planReceiptAllSteps() []planReceiptStep {
	if r == nil {
		return nil
	}
	all := make([]planReceiptStep, 0, len(r.Done)+len(r.Partial)+len(r.NotRun))
	all = append(all, r.Done...)
	all = append(all, r.Partial...)
	all = append(all, r.NotRun...)
	return all
}

// planReceiptConserve —— 守恒校验：三段条数之和必须等于总步数，步 id 不得为空、不得重复。
// 不符 ⇒ 内部错误（该由记账侧修，✗ 不许把 total 改大来凑）。
func planReceiptConserve(r *planReceipt) error {
	if r == nil {
		return errors.New("receipt 为空指针 —— 无从校验")
	}
	if strings.TrimSpace(r.PlanID) == "" {
		return errors.New("receipt 缺 plan_id（内部错误）")
	}
	n := len(r.Done) + len(r.Partial) + len(r.NotRun)
	if n != r.Total {
		return fmt.Errorf("receipt 三段条数 %d ≠ 总步数 %d（内部错误：done %d / partial %d / not_run %d）",
			n, r.Total, len(r.Done), len(r.Partial), len(r.NotRun))
	}
	seen := make(map[string]struct{}, n)
	for _, s := range r.planReceiptAllSteps() {
		if strings.TrimSpace(s.ID) == "" {
			return errors.New("receipt 里有步 id 为空（内部错误）")
		}
		if _, dup := seen[s.ID]; dup {
			return fmt.Errorf("receipt 里步 %q 出现两次（内部错误）", s.ID)
		}
		seen[s.ID] = struct{}{}
	}
	return nil
}

// planReceiptFileName —— 回执件名：plan id 里的路径分隔符 / 危险字符一律换成 `_`
// （plan id 是外部输入，✗ 不许它把件写到 `plan-receipts/` 之外）。
func planReceiptFileName(planID string) string {
	var b strings.Builder
	for _, r := range planID {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	name := strings.ReplaceAll(b.String(), "..", "_")
	name = strings.Trim(name, ".")
	if name == "" {
		name = "plan"
	}
	return name + ".json"
}

// planReceiptPath —— 回执件位置（唯一取值口 · 写读两侧共用，✗ 各拼各的）。
//
// ★ 2026-11-09 T5 端到端验收实证：回执原来只按 `plan_id` 命名 ⇒ `flow append` 长出 r2 后，
// r2 读到的是 r1 的回执，步数/步集对不上 ⇒ 续跑被拒（真跑读数见 flow-e2e）。
// 版本位进键：r2 用 `<plan_id>.r2.json`，与 r1 互不覆盖；老件（无 revision）仍是 `<plan_id>.json`。
func planReceiptPath(planID, revision string) string {
	return filepath.Join(stateDirOf(), "plan-receipts", planReceiptPathBase(planID, revision))
}

// planReceiptPathBase —— 只出**文件名**（save 侧要 dir + name 两段，✗ 再拼一次目录）。
func planReceiptPathBase(planID, revision string) string {
	name := planReceiptFileName(planID)
	if r := strings.TrimSpace(revision); r != "" {
		name = strings.TrimSuffix(name, ".json") + "." + r + ".json"
	}
	return name
}

// planReceiptLoad —— 读回执（T2 续跑的唯一输入口）。
//
// 件不存在 ⇒ (nil, nil)（首跑，不是错误）；件坏了 ⇒ 交错误（fail-closed：
// 回执读不出来就**不许**把「没有进度」当成「全部重跑」，那是拿幂等性赌博）。
func planReceiptLoad(planID, revision string) (*planReceipt, error) {
	p := planReceiptPath(planID, revision)
	b, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var r planReceipt
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("回执不是合法 JSON（%s）：%v", p, err)
	}
	return &r, nil
}

// planReceiptResumable —— 回执是否**未收口**（还有 not_run 或 partial）。
//
// 续跑只认这一个事实：有没跑完的步 ⇒ 允许再跑一次（记 kind=resume）；
// 全 done ⇒ 视为已收口，同键再跑按「已消费」拒（防重放）。
// 读不出来 / 没有回执 ⇒ false（不许把「未知」当「可续」）。
func planReceiptResumable(planID, revision string) bool {
	r, err := planReceiptLoad(planID, revision)
	if err != nil || r == nil {
		return false
	}
	return len(r.NotRun) > 0 || len(r.Partial) > 0
}

// planReceiptRunLock —— **执行级锁**（T2）：同一 plan 同时只许一路真跑。
//
// 和 planReceiptLock 的区别：那把锁只护「落盘这一步」（毫秒级），挡不住两路同时执行；
// 这把锁覆盖整个执行期，且**非阻塞** —— 抢不到就当场拒并点名，✗ 排队（排队会让第二路
// 在别人跑完之后才动手，等于偷跑一次）。
func planReceiptRunLock(planID, revision string) (*os.File, error) {
	path := planReceiptPath(planID, revision) + ".run"
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("此计划正被另一路执行（%s 被占）", path)
	}
	return f, nil
}

// planReceiptHas —— 某步是否已在某一段里。
func planReceiptHas(r *planReceipt, seg, id string) bool {
	if r == nil {
		return false
	}
	var list []planReceiptStep
	switch seg {
	case planReceiptDone:
		list = r.Done
	case planReceiptPartial:
		list = r.Partial
	case planReceiptNotRun:
		list = r.NotRun
	}
	for _, s := range list {
		if s.ID == id {
			return true
		}
	}
	return false
}

// planReceiptSameSteps —— 回执里的步集合是否与本次计划的步集合完全一致。
//
// 不一致（计划被改过 / 回执串了另一份计划）⇒ 续跑拒：拿旧进度配新步骤，就是把
// 「某步过了」错记到另一步头上。
func planReceiptSameSteps(r *planReceipt, ids []string) bool {
	if r == nil || len(r.Done)+len(r.Partial)+len(r.NotRun) != len(ids) {
		return false
	}
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	for _, list := range [][]planReceiptStep{r.Done, r.Partial, r.NotRun} {
		for _, s := range list {
			if !want[s.ID] {
				return false
			}
			delete(want, s.ID)
		}
	}
	return len(want) == 0
}

// planReceiptDirSyncForTest —— **测试注入点**（生产路径一律不设 ⇒ 走真目录刷盘）。
// 只为证明「rename 之后目录项也刷」这一段在真路径上，而不必真掉电。
var planReceiptDirSyncForTest func(dir string) error

// planReceiptSyncDir —— rename 之后把**目录项**也刷到介质：不刷目录，掉电后 rename 可能整个
// 丢失（文件内容在、名字不在）。刷盘原语复用仓内既有标准 awFullSync（atomic_fsync_darwin.go：
// macOS 上 F_FULLFSYNC，非 darwin 退回 File.Sync），✗ 不另写一套；失败**外传**，✗ 静默吞。
func planReceiptSyncDir(dir string) error {
	if hook := planReceiptDirSyncForTest; hook != nil {
		return hook(dir)
	}
	d, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("打开回执目录失败：%w", err)
	}
	defer func() { _ = d.Close() }()
	if err := awFullSync(d); err != nil {
		return fmt.Errorf("同步回执目录失败：%w", err)
	}
	return nil
}

// planReceiptLock —— 同一 plan_id 的落盘互斥（独占 · 阻塞），锁件 = `<状态目录>/plan-receipts/
// <plan_id>.lock`。flock 口径复用 plan_ledger.go 的 planLedgerLock / planLedgerUnlock
// （syscall.Flock(LOCK_EX) · 顺带 MkdirAll），✗ 不另立第二套。
func planReceiptLock(recPath string) (*os.File, error) {
	return planLedgerLock(strings.TrimSuffix(recPath, string(filepath.Ext(recPath))))
}

// planReceiptNewProgress —— **过程账初值**：全部步先登记为 not_run。
//
// 为什么这样起：`planReceiptSave` 要求守恒（三段之和 == total）。若按旧法「只写跑完的」，
// 中途落盘必然不守恒 ⇒ 只能等收尾一次性写。把未跑的步先记成 not_run，守恒从第一秒就成立，
// 于是每推进一步都能安全落盘 —— 崩溃后读到的就是真实进度（2026-11-09 T1）。
func planReceiptNewProgress(planID, revision string, ids []string) (*planReceipt, error) {
	r := planReceiptNew(planID, len(ids))
	r.Revision = strings.TrimSpace(revision)
	for _, id := range ids {
		if err := planReceiptAdd(r, planReceiptNotRun, id, ""); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// planReceiptMark —— 步级推进的唯一原语：把某一步从当前段迁到目标段。
//
// 语义严格：步必须已在回执里（✗ 凭空推进），迁移后三段仍无重复 ⇒ 守恒可继续成立。
// 过程账每调一次就落一次盘（见 plan_run.go 的调用点），所以崩溃点前后的状态都可读。
func planReceiptMark(r *planReceipt, id, seg, note string) error {
	if r == nil {
		return errors.New("receipt 为空指针 —— 没有可推进的回执")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("步 id 为空 —— 拒绝推进")
	}
	found := false
	drop := func(in []planReceiptStep) []planReceiptStep {
		out := in[:0]
		for _, s := range in {
			if s.ID == id {
				found = true
				continue
			}
			out = append(out, s)
		}
		return out
	}
	r.Done = drop(r.Done)
	r.Partial = drop(r.Partial)
	r.NotRun = drop(r.NotRun)
	if !found {
		return fmt.Errorf("步 %q 不在回执里（✗ 凭空推进 —— 过程账只许迁移已登记的步）", id)
	}
	step := planReceiptStep{ID: id, Note: strings.TrimSpace(note)}
	switch strings.TrimSpace(seg) {
	case planReceiptDone:
		r.Done = append(r.Done, step)
	case planReceiptPartial:
		r.Partial = append(r.Partial, step)
	case planReceiptNotRun:
		r.NotRun = append(r.NotRun, step)
	default:
		return fmt.Errorf("未知回执段 %q（只收 %s / %s / %s）", seg, planReceiptDone, planReceiptPartial, planReceiptNotRun)
	}
	return nil
}

// planReceiptSave —— 守恒校验通过后落盘（临时件 + fsync + rename + **目录刷盘** ⇒ 半截件不会被
// 读到，掉电也不会丢目录项），回执件绝对路径。
//
// 并发：同一 plan_id 两个进程同时 save，不加锁就是「谁最后 rename 谁赢」、且各自的临时件与
// rename 之间可被别人插进来 ⇒ 结果不可复现。整段（写临时件 → rename → 目录刷盘）落在
// `<plan_id>.lock` 的 flock 里。
func planReceiptSave(r *planReceipt) (string, error) {
	if err := planReceiptConserve(r); err != nil {
		return "", err
	}
	dir := filepath.Join(stateDirOf(), "plan-receipts")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, planReceiptPathBase(r.PlanID, r.Revision))
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return "", err
	}
	b = append(b, '\n')
	lock, err := planReceiptLock(path)
	if err != nil {
		return "", err
	}
	defer planLedgerUnlock(lock)
	tmp, err := os.CreateTemp(dir, ".receipt-*.tmp")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		cleanup()
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanup()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return "", err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		cleanup()
		return "", err
	}
	if err := os.Rename(tmpName, path); err != nil {
		cleanup()
		return "", err
	}
	// ④ 目录项落盘：rename 之后必须刷目录，否则掉电后名字可能不在（内容在、读到的是旧名或没有）。
	if err := planReceiptSyncDir(dir); err != nil {
		return "", err
	}
	return path, nil
}
