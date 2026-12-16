package api

// task_done.go —— HTTP 面的 `POST /api/tasks/{id}/done`（缺口 GAP-20261027-01 的第二半）。
//
// 为什么需要它：主控在跑时 CLI 的 `zerg task done` 被「唯一写者」闸拒（core_running·§2.6），
// 而这条 HTTP 路由此前没接 ⇒ done 只能靠停主控写，停主控在本版又未开放 ⇒ 任务只增不减。
// 本件把「结算」搬进主控进程内：三格证据的**格式**与 CLI 同口径，落盘走同一份任务账。
//
// 边界：① 只接 queued/paused；running 须先 terminate；终态返回 already_done（幂等）。
//      ② 证据必须定得住锚：reading 含任务 id / slice_id / cmd 命令形片段，三者有一即可。
//      ③ ★ 锚封顶 weak（缺口 GAP-20261105-07）：主控无从**真跑**客户端递来的 cmd，
//         字符串自述不配当强证据 ⇒ 强锚只由 CLI 侧真跑相符（`taskDoneRunCheck`）给出。
//      ③ 不改 closed_*（撤下语义），done 只落 DoneEvidence。

import (
	"container/heap"
	"fmt"
	"strings"
	"time"
)

// DoneEvidenceSamples —— 三格证据的**三条合格样例**（只作报错文案与 `task done --help` 的
// 照抄底稿；判据本身一个字都没动，仍在 ParseDoneEvidence 里）。
//
//	① 三格齐全：cmd= / rc= / reading= 三段都在，分隔逐字 ` · `；
//	② 真跑过的命令（非 `--help`）：弱证据源那一档的合格对照；
//	③ reading 自带锚：含任务号，且带 cmd 的命令形片段。
//
// ★ 三条必须都能过本件 ParseDoneEvidence（测试 `TestParseDoneEvidenceErrorTextCarriesSample`
// 逐条跑同一枚校验器）—— 改判据就得同批改样例，✗ 不许样例与判据分家。
var DoneEvidenceSamples = [3]string{
	// ① 三格齐全（最容易踩：少一格 / 分隔不是 ` · `）
	"cmd=zerg task ls --json id,status · rc=0 · reading=task-demo，zerg task ls 读到该任务 status=queued",
	// ② 真跑过的命令（`--help` 只证明旗标存在 ⇒ 不收）
	"cmd=zerg task ls --where status=queued --json id · rc=0 · reading=task-demo，zerg task ls --where 命中该任务",
	// ③ reading 定得住锚（任务号 ＋ 命令形片段）
	"cmd=zerg task ls --json id · rc=0 · reading=task-demo，zerg task ls --json id 输出该 id",
}

// ParseDoneEvidence 解析三格证据并判锚；错误文本直接面向人。
func ParseDoneEvidence(raw, taskID, sliceID, stepID, anchorWant string) (*DoneEvidence, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, fmt.Errorf("缺 evidence（三格必填：cmd=… · rc=… · reading=…）⇒ 合格样例：%s", DoneEvidenceSamples[0])
	}
	var cmd, rcStr, reading, kind string
	for _, part := range strings.Split(s, "·") {
		p := strings.TrimSpace(part)
		switch {
		case strings.HasPrefix(p, "cmd="):
			cmd = strings.TrimSpace(strings.TrimPrefix(p, "cmd="))
		case strings.HasPrefix(p, "rc="):
			rcStr = strings.TrimSpace(strings.TrimPrefix(p, "rc="))
		case strings.HasPrefix(p, "reading="):
			reading = strings.TrimSpace(strings.TrimPrefix(p, "reading="))
		case strings.HasPrefix(p, "kind="):
			kind = strings.TrimSpace(strings.TrimPrefix(p, "kind="))
		}
	}
	if cmd == "" || rcStr == "" || reading == "" {
		return nil, fmt.Errorf("三格不齐（要有 cmd= · rc= · reading= 三段，用 ` · ` 分隔）⇒ 合格样例：%s", DoneEvidenceSamples[0])
	}
	var rc int
	if _, err := fmt.Sscanf(rcStr, "%d", &rc); err != nil {
		return nil, fmt.Errorf("rc=%q 不是整数（rc 只收十进制整数：`0` / `1` / `2`，空值或 `abc` 一律不算证据）⇒ 合格样例：%s", rcStr, DoneEvidenceSamples[0])
	}
	// ★ 证据种类（缺口 J4）：现认 manual（客户端自述三格）/ judge（带判官 verdict）；
	//   默认 manual，未声明即收；声明为其它非法值一律拒（防客户端凭空造种类）。
	if kind == "" {
		kind = "manual"
	} else if kind != "manual" && kind != "judge" {
		return nil, fmt.Errorf("未知证据种类 %q（只收 manual / judge）⇒ 合格样例：%s", kind, DoneEvidenceSamples[0])
	}
	// ★ 强锚**不在这里给**（缺口 GAP-20261105-07）：主控无从真跑客户端递来的 cmd ——
	//   字符串里出现命令形片段只是自述，不是「跑过」⇒ 这一侧封顶 weak。
	//   强锚只由 CLI 侧 `task done` 真跑相符给出（`taskDoneRunCheck`）。
	if weakSource, why := notEvidenceSource(cmd); weakSource {
		return nil, fmt.Errorf("%s ⇒ 合格样例：%s", why, DoneEvidenceSamples[1])
	}
	anchor := ""
	switch {
	case taskID != "" && strings.Contains(reading, taskID):
		anchor = "weak"
	case sliceID != "" && strings.Contains(reading, sliceID):
		anchor = "weak"
	case stepID != "" && strings.Contains(reading, stepID):
		anchor = "weak"
	case cmd != "" && strings.Contains(reading, firstEvidenceToken(cmd)):
		anchor = "weak"
	}
	// ★ 新路「请求弱锚」：三格齐全、rc 合法的前提下，anchorWant=="weak" ⇒ 即便 reading 不含任务号/slice_id/cmd 形片段，也放行并标 weak（缺口弱锚结账）。
	if anchor == "" && anchorWant == "weak" {
		anchor = "weak"
	}
	if anchor == "" {
		return nil, fmt.Errorf("证据定不住锚（reading 既不含任务 id / slice_id，也不含 cmd 的命令形片段）⇒ 合格样例：%s", DoneEvidenceSamples[2])
	}
	return &DoneEvidence{
		Kind:            kind,
		At:              time.Now().UTC().Format(time.RFC3339),
		Machine:         "core",
		ExpectedRC:      0,
		Anchor:          anchor,
		AnchorRequested: anchorWant, // 落账须原样保留请求锚等级，✗ 不许静默升级成 strong
		Before:          nil,
		After:           DoneReading{Cmd: cmd, RC: rc, Reading: reading},
	}, nil
}

// notEvidenceSource —— 明确不收的弱证据源（缺口 GAP-20261105-07）：`--help` 只证明旗标
// 存在、`gap show` 读的是缺口账自身状态 —— 两者都不是「判据跑过」。
func notEvidenceSource(cmd string) (bool, string) {
	f := strings.Fields(cmd)
	for i, a := range f {
		if i == 0 {
			continue
		}
		if a == "--help" || a == "-h" || a == "help" {
			return true, "弱证据源：`--help` 只证明旗标存在，不证明跑过 ⇒ 不收"
		}
	}
	if len(f) >= 3 && f[1] == "gap" && f[2] == "show" {
		return true, "弱证据源：`gap show` 读的是缺口账自身状态，不是判据真跑 ⇒ 不收"
	}
	return false, ""
}

func firstEvidenceToken(s string) string {
	if f := strings.Fields(s); len(f) > 0 {
		return f[0]
	}
	return s
}

// MarkTaskDone 把一条 queued/paused 任务结为 done（锁内改态 + 迁容器 + 唯一持久点）。
func (s *MasterScheduler) MarkTaskDone(taskID string, ev *DoneEvidence) (string, error) {
	s.mu.Lock()
	for i, t := range s.queue {
		if t.ID != taskID {
			continue
		}
		if t.Status != StatusQueued && t.Status != StatusPaused {
			st := t.Status
			s.mu.Unlock()
			return "", fmt.Errorf("task %s status %s cannot be done (only queued/paused)", taskID, st)
		}
		if len(t.Steps) > 0 {
			// ★ 2026-11-18（P4 口径统一）：与 settleChatStatusLocked 的收口闸同一判据。
			// degraded 步也算已结算（D14：降级=该步成功，只是判据弱），不得因为它把任务判成"有步未 done"。
			done := 0
			for _, st := range t.Steps {
				if st.Done || st.Degraded {
					done++
				}
			}
			if done < len(t.Steps) {
				s.mu.Unlock()
				return "", fmt.Errorf("有步未 done（%d/%d）⇒ 不许结账", done, len(t.Steps))
			}
		}
		t.applyStatus(StatusDone, time.Now())
		t.DoneEvidence = ev
		s.queue = append(s.queue[:i], s.queue[i+1:]...)
		heap.Init(&s.queue)
		s.history[taskID] = t
		if err := saveTasksForCancel(s.queue, s.running, s.history, s.waiting); err != nil {
			s.mu.Unlock()
			return "", fmt.Errorf("任务 %s 结为 done 落盘失败（本次未提交）: %w", taskID, err)
		}
		s.mu.Unlock()
		return "done", nil
	}
	if t, ok := s.history[taskID]; ok {
		st := t.Status
		if st == StatusDone {
			s.mu.Unlock()
			return "already_done", nil
		}
		// ★ 2026-12-09（Mr2109 按推荐拍板）：**history 里的 paused 允许结为 done**。
		//   病灶：任务一被暂停即迁入 history，之后活真干完、缺口也销了，却因不在 queue 里
		//   永远 done 不了 ⇒ 账与事实两张皮（实测 17 条「缺口转任务」里 10 条已解却结不了账）。
		//   分寸：只放宽 paused。**cancelled 仍不放** —— 撤下是另一条语义，done 不能当洗白；
		//   证据闸照旧（三格证据 + 步覆盖申报，走 ParseDoneEvidence 与调用方）。
		if st == StatusPaused {
			t.applyStatus(StatusDone, time.Now())
			t.DoneEvidence = ev
			if err := saveTasksForCancel(s.queue, s.running, s.history, s.waiting); err != nil {
				s.mu.Unlock()
				return "", fmt.Errorf("任务 %s 结为 done 落盘失败（本次未提交）: %w", taskID, err)
			}
			s.mu.Unlock()
			return "done", nil
		}
		s.mu.Unlock()
		return "", fmt.Errorf("task %s 已在历史里，状态 %s（不是 done；cancelled 属撤下语义，不许用 done 洗白）", taskID, st)
	}
	s.mu.Unlock()
	return "", fmt.Errorf("task %s not found", taskID)
}

// MarkTaskReserved 把一条 queued/paused 任务记为「已认领」（2026-11-10 · task next --claim）。
// 只写 ReservedBy/ReservedAt，✗ 不改 status（七态是主控状态机，running 另有不可取消语义）。
func (s *MasterScheduler) MarkTaskReserved(taskID, by string) (string, error) {
	s.mu.Lock()
	for _, t := range s.queue {
		if t.ID != taskID {
			continue
		}
		if t.Status != StatusQueued && t.Status != StatusPaused {
			st := t.Status
			s.mu.Unlock()
			return "", fmt.Errorf("task %s status %s cannot be reserved (only queued/paused)", taskID, st)
		}
		if t.ReservedBy != "" {
			outcome := "already_reserved"
			s.mu.Unlock()
			return outcome, nil
		}
		now := time.Now()
		t.ReservedBy = by
		t.ReservedAt = &now
		if err := saveTasksForCancel(s.queue, s.running, s.history, s.waiting); err != nil {
			s.mu.Unlock()
			return "", fmt.Errorf("任务 %s 认领落盘失败（本次未提交）: %w", taskID, err)
		}
		s.mu.Unlock()
		return "reserved", nil
	}
	if _, ok := s.history[taskID]; ok {
		s.mu.Unlock()
		return "not_found", nil
	}
	s.mu.Unlock()
	return "not_found", nil
}
