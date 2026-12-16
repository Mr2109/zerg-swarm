package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// 片6 auto-behavior-loop：主控常驻自动行为循环（设计稿 v1.7 §8）。
// 30s ticker；每行为独立 goroutine + 超时 ctx + panic recover；不持 s.mu；
// 幂等键 <id>@<时间窗起点>（时间窗内只跑一次，重启不重跑）；
// 账本 <状态>/auto-behaviors.jsonl，行 {"at","id","ms","ok","result","evidence","err","key"}；
// result 闭集 ok/fail/timeout；ok == (result=="ok") 由写账代码保证。

var autoLedgerMu sync.Mutex
var autoInflight sync.Map

func autoBehaviorLedgerPath() string {
	return filepath.Join(statepath.Dir(), "auto-behaviors.jsonl")
}

type autoLedgerRow struct {
	At       string `json:"at"`
	ID       string `json:"id"`
	Ms       int64  `json:"ms"`
	OK       bool   `json:"ok"`
	Result   string `json:"result"`
	Evidence string `json:"evidence,omitempty"`
	Err      string `json:"err,omitempty"`
	Key      string `json:"key,omitempty"`
}

// behaviorWindowStart —— 当前时间所在的时间窗起点（幂等键用）。
func behaviorWindowStart(b Behavior, now time.Time) string {
	if b.Every > 0 {
		d := b.Every
		// 以本地零点对齐，避免 UTC 整点偏差
		local := now.In(time.Local)
		midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, local.Location())
		n := int64(local.Sub(midnight) / d)
		return midnight.Add(time.Duration(n) * d).Format(time.RFC3339)
	}
	if b.DailyAt != "" {
		parts := strings.Split(b.DailyAt, ":")
		hh, mm := 0, 0
		if len(parts) == 2 {
			fmt.Sscanf(parts[0], "%d", &hh)
			fmt.Sscanf(parts[1], "%d", &mm)
		}
		local := now.In(time.Local)
		at := time.Date(local.Year(), local.Month(), local.Day(), hh, mm, 0, 0, local.Location())
		if local.Before(at) {
			at = at.AddDate(0, 0, -1)
		}
		return at.Format(time.RFC3339)
	}
	return ""
}

// autoLedgerHasKey —— 账本里是否已有该幂等键（任一结果都算跑过：时间窗内只跑一次）。
func autoLedgerHasKey(id, key string) bool {
	if key == "" {
		return false
	}
	autoLedgerMu.Lock()
	defer autoLedgerMu.Unlock()
	b, err := os.ReadFile(autoBehaviorLedgerPath())
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var row autoLedgerRow
		if json.Unmarshal([]byte(line), &row) != nil {
			continue
		}
		if row.ID == id && row.Key == key {
			return true
		}
	}
	return false
}

// appendAutoLedger —— O_APPEND 写一行账（不删不改）。
func appendAutoLedger(row autoLedgerRow) {
	autoLedgerMu.Lock()
	defer autoLedgerMu.Unlock()
	p := autoBehaviorLedgerPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	b, _ := json.Marshal(row)
	_, _ = f.Write(append(b, '\n'))
}

// runAutoBehaviorOnce —— 跑一个行为一次并记账（闭集 result；panic 记 fail）。
func runAutoBehaviorOnce(b Behavior, key string) autoLedgerRow {
	start := time.Now()
	timeout := b.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	result, evidence, errStr := "ok", "", ""
	func() {
		defer func() {
			if r := recover(); r != nil {
				result = "fail"
				errStr = fmt.Sprintf("panic: %v", r)
			}
		}()
		if err := runBehavior(ctx, b); err != nil {
			if ctx.Err() == context.DeadlineExceeded {
				result = "timeout"
			} else {
				result = "fail"
			}
			errStr = err.Error()
		} else if b.Probe != nil {
			ev, perr := b.Probe(ctx)
			if perr != nil {
				result = "fail"
				errStr = perr.Error()
			} else {
				evidence = ev
			}
		}
	}()
	ms := time.Since(start).Milliseconds()
	row := autoLedgerRow{
		At:       time.Now().Format(time.RFC3339),
		ID:       b.ID,
		Ms:       ms,
		OK:       result == "ok",
		Result:   result,
		Evidence: evidence,
		Err:      errStr,
		Key:      key,
	}
	appendAutoLedger(row)
	if result != "ok" {
		log.Printf("🤖 auto-behavior: %s → %s (%dms): %s", b.ID, result, ms, errStr)
	}
	return row
}

// startAutoLoop —— 主控 Start() 末尾起：30s ticker；只读注册表快照，不持 s.mu。
func (s *MasterScheduler) startAutoLoop() {
	if s == nil || s.stopCh == nil {
		return
	}
	s.bgWg.Add(1)
	go func() {
		defer s.bgWg.Done()
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		tick := func() {
			now := time.Now()
			for _, b := range AutoBehaviors() {
				key := behaviorWindowStart(b, now)
				if key == "" {
					continue
				}
				fullKey := b.ID + "@" + key
				if autoLedgerHasKey(b.ID, fullKey) {
					continue
				}
				if _, loaded := autoInflight.LoadOrStore(fullKey, struct{}{}); loaded {
					continue
				}
				bb := b
				go func() {
					defer autoInflight.Delete(fullKey)
					runAutoBehaviorOnce(bb, fullKey)
				}()
			}
		}
		select {
		case <-s.stopCh:
			return
		default:
		}
		for {
			select {
			case <-s.stopCh:
				return
			case <-ticker.C:
				tick()
			}
		}
	}()
}
