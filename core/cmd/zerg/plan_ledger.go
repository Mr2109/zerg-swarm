package main

// plan_ledger.go —— 计划件**一次性消费账**（L1-T4a 基础能力）。
//
// 病：`plan_id` 能落进审计行（plan_binding.go 那张登记表），但没有任何一处记得住
// 「这份计划已经用过了」。同一份已批计划被写面消费两次、或一份被撤的计划被人拿去当
// 通行证，事后从审计行里看不出来 —— 账上没有「首次消费」这一刻。
//
// 治法（本件只做账，✗ 不接线写面 / ✗ 不动 family_fusion.go 的主流程）：
//
//	账   = `<状态目录>/plan-ledger.jsonl`（一行一份计划 · 只追加）；
//	哈希链 = 本行 sha = sha256(prev_sha + 本行 JSON)，`prev_sha` 是上一行的 sha（首行为空串）。
//	         ⇒ 撕掉中间一行、或改一行字，后面每一行的 sha 都对不上（planLedgerReadAll 现算现判）。
//	一次性 = 同一 `plan_id` 第二次进来 ⇒ `already=true`，**不追加**（账不重复记）。
//	并发   = 整段读-判-追加落在 `<账>.lock` 的 flock(LOCK_EX) 里 —— 两个进程同时消费
//	         同一份计划，只有一个拿到 `already=false`。
//
// 口径（照实）：状态目录与 `stateDirOf()` 同源（`ZERG_STATE_DIR` > `~/.zerg/state`），
// ✗ 不另立一套；本件不判签名有效性（那是验签那一路的事），只把 `sig_sha` / `approver` /
// `fpr` 原样记进账里当「消费时手里那枚票据」的指纹。

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// planLedgerPath —— 账件位置（唯一取值口）。
func planLedgerPath() string { return filepath.Join(stateDirOf(), "plan-ledger.jsonl") }

// planLedgerRec —— 账上一行。字段顺序即 JSON 键序（哈希按它算 ⇒ ✗ 调序）。
type planLedgerRec struct {
	TS       string `json:"ts"`
	PlanID   string `json:"plan_id"`
	SigSHA   string `json:"sig_sha"`
	Approver string `json:"approver"`
	FPR      string `json:"fpr"`
	PrevSHA  string `json:"prev_sha"`
	SHA      string `json:"sha"`
	// ★ 2026-11-09 T5a：续跑与版本化两格。**必须在末位 + omitempty**：
	// 旧行没有这两个键，omitempty 让它们逐字节复算出的哈希与当年一致 ⇒ 老账不会因为
	// 这次改字段而「链断」（历史账是不可改写的证据，✗ 不许为加字段重算全账）。
	Revision string `json:"revision,omitempty"` // 计划版本（旧件无此概念 ⇒ 空 = 唯一版本）
	Kind     string `json:"kind,omitempty"`     // "" = 首次消费 · "resume" = 续跑
}

// 账行种类（Kind 的闭集；空串是「首次消费」，为兼容老行而保留为空）。
const (
	planLedgerKindFirst  = ""
	planLedgerKindResume = "resume"
)

// planLedgerLineSHA —— 本行哈希：sha256(prev_sha + 本行 JSON)，其中「本行 JSON」是
// **sha 位留空**的那一份（留空是为了让校验方能从盘上那一行原样复算，不必猜字段序）。
func planLedgerLineSHA(prev string, rec planLedgerRec) string {
	rec.SHA = ""
	b, err := json.Marshal(rec)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256([]byte(prev + string(b)))
	return hex.EncodeToString(sum[:])
}

// planLedgerLock —— 拿账锁（独占 · 阻塞）。返回句柄必须交给 planLedgerUnlock。
func planLedgerLock(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// planLedgerUnlock —— 放锁并关 fd（先 LOCK_UN 再 Close）。
func planLedgerUnlock(f *os.File) {
	if f == nil {
		return
	}
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	_ = f.Close()
}

// planLedgerReadAll —— 读整本账并**现算校验哈希链**。调用方必须已持锁。
//
// 空件 / 件不存在 ⇒ 空账（首跑）。任一行不是合法 JSON、或哈希链断开 ⇒ 交回错误
// （fail-closed：账坏了就不许再往它后面追加，✗ 不当零条续写）。
func planLedgerReadAll(path string) ([]planLedgerRec, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	var recs []planLedgerRec
	prev := ""
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var rec planLedgerRec
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			return nil, fmt.Errorf("plan-ledger 第 %d 行不是合法 JSON：%v", n, err)
		}
		if rec.PrevSHA != prev {
			return nil, fmt.Errorf("plan-ledger 第 %d 行 prev_sha 不接上一行（要 %q · 实 %q）", n, prev, rec.PrevSHA)
		}
		if want := planLedgerLineSHA(rec.PrevSHA, rec); want != rec.SHA {
			return nil, fmt.Errorf("plan-ledger 第 %d 行哈希对不上（重算 %s · 记 %s）—— 账被动过", n, planLedgerSHA16(want), planLedgerSHA16(rec.SHA))
		}
		prev = rec.SHA
		recs = append(recs, rec)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return recs, nil
}

// planLedgerSHA16 —— 报话用的短指纹（只截前 16 位 · ✗ 拿它当校验值）。
func planLedgerSHA16(s string) string {
	if len(s) <= 16 {
		return s
	}
	return s[:16]
}

// planLedgerConsume —— 记账（★ 2026-11-09 T5a：键从 `plan_id` 单列扩成 `(plan_id, revision)`，
// 并区分「首次」与「续跑」两种消费）。
//
// 判定（整段持账锁，读-判-追加原子）：
//   - 账上无同键 ⇒ 追加一行 kind=""（首次），回 already=false
//   - 账上已有同键 且 allowResume=true ⇒ 追加一行 kind="resume"，回 already=false（续跑放行）
//   - 账上已有同键 且 allowResume=false ⇒ 回 already=true，**一个字节都不写**（真重放，拒）
//
// allowResume 由调用方按**回执是否未收口**决定（planReceiptResumable）；账本件自己不读回执
// （分层：账只管「被消费过几次」，进度是回执的事）。
func planLedgerConsume(planID, revision string, allowResume bool, sigSHA, approver, fpr string) (already bool, err error) {
	planID = strings.TrimSpace(planID)
	revision = strings.TrimSpace(revision)
	if planID == "" {
		return false, errors.New("plan id 为空 —— 拒绝记账（空 id 会让所有空 id 互相顶替）")
	}
	path := planLedgerPath()
	lock, err := planLedgerLock(path)
	if err != nil {
		return false, err
	}
	defer planLedgerUnlock(lock)

	recs, err := planLedgerReadAll(path)
	if err != nil {
		return false, err
	}
	kind := planLedgerKindFirst
	for _, r := range recs {
		if r.PlanID == planID && strings.TrimSpace(r.Revision) == revision {
			if !allowResume {
				return true, nil
			}
			kind = planLedgerKindResume
			break
		}
	}
	prev := ""
	if n := len(recs); n > 0 {
		prev = recs[n-1].SHA
	}
	rec := planLedgerRec{
		TS:       time.Now().UTC().Format(time.RFC3339),
		PlanID:   planID,
		SigSHA:   strings.TrimSpace(sigSHA),
		Approver: strings.TrimSpace(approver),
		FPR:      strings.TrimSpace(fpr),
		PrevSHA:  prev,
		Revision: revision,
		Kind:     kind,
	}
	rec.SHA = planLedgerLineSHA(prev, rec)
	b, err := json.Marshal(rec)
	if err != nil {
		return false, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return false, err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		_ = f.Close()
		return false, err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return false, err
	}
	if err := f.Close(); err != nil {
		return false, err
	}
	return false, nil
}
