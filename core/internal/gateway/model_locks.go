// model_locks.go —— 设备模型锁的**读侧**（设计-设备模型锁定-v0.5 §5.1）。
//
// 口径：
//
//	① 锁表热读（mtime+size），写侧在 modellock 包；本件只读、0 写盘；
//	② 锁机只服务锁定的模型：lockAllows(model, host) 对「锁给别的模型」返回 false；
//	③ 坏件 ⇒ **忽略锁**（按无锁放行）+ 告警——一个坏 JSON 不许打死全局路由（§4.1）。
package gateway

import (
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/modellock"
)

type lockCacheEntry struct {
	mtime time.Time
	size  int64
	table *modellock.Table
	bad   bool
}

var (
	lockCacheMu sync.Mutex
	lockCache   = map[string]*lockCacheEntry{}
)

// lockTableAt —— 按 (mtime,size) 热读锁表；坏件 ⇒ (nil,true)。
func lockTableAt(path string) (*modellock.Table, bool) {
	st, err := os.Stat(path)
	if err != nil {
		return &modellock.Table{ID: modellock.TableID}, false
	}
	lockCacheMu.Lock()
	defer lockCacheMu.Unlock()
	if e, ok := lockCache[path]; ok && e.mtime.Equal(st.ModTime()) && e.size == st.Size() {
		return e.table, e.bad
	}
	t, lerr := modellock.Load(path)
	e := &lockCacheEntry{mtime: st.ModTime(), size: st.Size(), table: t}
	if lerr != nil {
		e.bad = true
		e.table = nil
		log.Printf("🚨 [ALERT] 锁表坏件（%s）：%v ⇒ 本次忽略锁（按无锁路由），请尽快修复", path, lerr)
	}
	lockCache[path] = e
	if len(lockCache) > 8 {
		var oldestKey string
		var oldestTime time.Time
		for k, v := range lockCache {
			if k == path {
				continue
			}
			if oldestKey == "" || v.mtime.Before(oldestTime) {
				oldestKey = k
				oldestTime = v.mtime
			}
		}
		if oldestKey != "" {
			delete(lockCache, oldestKey)
		}
	}
	return e.table, e.bad
}

// lockAllowsAt —— host 是否允许接 model。未锁/无锁表/坏件 ⇒ true。
// 注意：这是**纯锁判定**（只查锁表），不校验 host 对 model 是否驻留（resident）。
// residency 校验在调用侧（gateway.go 候选循环）做——本函数签名不变。
func lockAllowsAt(path, model, host string) bool {
	t, bad := lockTableAt(path)
	if bad || t == nil {
		return true
	}
	locked, _, ok := modellock.Lookup(t, host)
	if !ok {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(locked), strings.TrimSpace(model))
}

// lockAllows —— 默认路径版本（落点 = modellock.Path()，可用 ZERG_MODEL_LOCKS 覆盖）。
func lockAllows(model, host string) bool {
	return lockAllowsAt(modellock.Path(), model, host)
}
