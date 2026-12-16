package api

// paused_heal.go —— 缺口③（2026-12-14 · Mr2109 拍「都修」）：paused 件自愈。
//
// 病：设备不可达挂起（paused + DeviceDownSince≠nil）之后没有人再管它——设备恢复了也躺在
//     history 里，要人手动 retry 才动（实测 5 条同因 paused 积压）。waiting_retry 有
//     recoverWaitingLocked 自动回队，paused 没有对应物。
//
// 治：30s 恢复循环里扫 history 的 paused 件：只要它带 DeviceDownSince 且设备**现在真可达**
//     （machineReachableNow：探 /status，不是猜）⇒ 清掉挂起计时、回队重派、记一条 note。
//     只治「设备不可达挂起」这一因（判据拒/验收未过等不进本路径，免得掩盖真问题）。

import (
	"log"
	"strconv"
	"strings"
	"time"
)

// healPausedSameCauseLocked —— GAP-20261215-09：非设备原因的 paused（判据不过/步未完成/降级结账）
// 没人管。同因 ≥3 条 ⇒ 逐条在 notes 里记一条告警（幂等），并打日志，不再「躺着没人理」。
func (s *MasterScheduler) healPausedSameCauseLocked() {
	s.mu.Lock()
	defer s.mu.Unlock()
	counts := map[string][]*Task{}
	for _, t := range s.history {
		if t == nil || t.Status != StatusPaused || t.DeviceDownSince != nil {
			continue
		}
		key := ""
		for i := len(t.Notes) - 1; i >= 0; i-- {
			s := strings.TrimSpace(t.Notes[i])
			if s == "" || strings.HasPrefix(s, "⚠️ 同因 paused") {
				continue // 跳过告警行本身（否则原因被告警文本污染、越叠越长）
			}
			key = s
			break
		}
		if key == "" {
			key = "unknown"
		}
		if r := []rune(key); len(r) > 24 {
			key = string(r[:24])
		}
		counts[key] = append(counts[key], t)
	}
	changed := false
	for k, ts := range counts {
		if len(ts) < 3 {
			continue
		}
		alert := "⚠️ 同因 paused ×" + strconv.Itoa(len(ts)) + "：" + k
		for _, t := range ts {
			idx := -1
			for i, x := range t.Notes {
				if strings.HasPrefix(x, "⚠️ 同因 paused") {
					idx = i
					break
				}
			}
			if idx >= 0 {
				if t.Notes[idx] != alert {
					t.Notes[idx] = alert
					changed = true
				}
				continue
			}
			t.Notes = append(t.Notes, alert)
			changed = true
		}
		log.Printf("⚠️ scheduler: paused 同因告警 ×%d：%s", len(ts), k)
	}
	if changed {
		_ = saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting)
	}
}

// healPausedDeviceDownLocked —— 自己加锁（探测在锁外做，别把网络调用塞进锁里）。
func (s *MasterScheduler) healPausedDeviceDownLocked() {
	s.healPausedSameCauseLocked() // GAP-20261215-09：非设备原因 paused 的同因告警
	type cand struct{ id, machine string }
	s.mu.Lock()
	var cands []cand
	for id, t := range s.history {
		if t != nil && t.Status == StatusPaused && t.DeviceDownSince != nil && t.Machine != "" {
			cands = append(cands, cand{id, t.Machine})
		}
	}
	s.mu.Unlock()
	if len(cands) == 0 {
		return
	}
	var reach []cand
	for _, c := range cands {
		if s.machineReachableNow(c.machine) {
			reach = append(reach, c)
		}
	}
	if len(reach) == 0 {
		return
	}
	s.mu.Lock()
	changed := false
	for _, c := range reach {
		t := s.history[c.id]
		if t == nil || t.Status != StatusPaused || t.DeviceDownSince == nil {
			continue // 探测期间被改过（撤销/结案）⇒ 不复活
		}
		delete(s.history, c.id)
		t.DeviceDownSince = nil
		t.WaitingSince = nil
		t.applyStatus(StatusQueued, time.Now())
		t.Notes = append(t.Notes, "设备恢复可达 ⇒ 自动回队重跑（paused 自愈）")
		s.pushQueueLocked(t)
		log.Printf("♻️ scheduler: task %s 设备 %s 已可达 ⇒ paused 自愈回队（缺口③）", c.id, c.machine)
		changed = true
	}
	if changed {
		_ = saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting)
		s.dispatchLocked()
	}
	s.mu.Unlock()
}
