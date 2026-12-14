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
	"time"
)

// healPausedDeviceDownLocked —— 自己加锁（探测在锁外做，别把网络调用塞进锁里）。
func (s *MasterScheduler) healPausedDeviceDownLocked() {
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
