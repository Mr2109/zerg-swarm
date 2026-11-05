// audit_rotate.go — 审计面轮转（GAP-20261102-01 · q18）。
//
// 为什么必须轮转：`edit_audit.jsonl` 是 append-only 活文件，一条 fs write 一行、一天上百行，
// 永不轮转 ⇒ 单件无限长大，读它先要读完全文（门/取证都要读），最终拖慢每一次判据。
//
// 口径（与 fileroots 一致）：8 MiB 一档 · 留 5 档 · 超 30 天的档删。
// 什么时候轮转：**写之前**量一次大小（不在写完量）—— 这样单次写的原子性不受影响，
// 且每档最多超出一条记录的大小。

package main

import (
	"fmt"
	"os"
	"time"
)

const (
	auditRotateBytes = 8 << 20 // 8 MiB
	auditRotateKeep  = 5       // 保留 .1 .. .5
	auditRotateAge   = 30 * 24 * time.Hour
)

// auditRotateIfNeeded — 超过阈值就把 path 滚成 path.1，顺移旧档，删超期档。
// 任何一步失败都返回错误（调用方据此决定「还写不写」）——不静默放过。
func auditRotateIfNeeded(path string) error {
	st, err := os.Stat(path)
	if err != nil {
		return nil // 不存在 / 读不到 ⇒ 没有可轮转的
	}
	if st.Size() < auditRotateBytes {
		return nil
	}
	// ① 删超期档
	for i := 1; i <= auditRotateKeep; i++ {
		p := fmt.Sprintf("%s.%d", path, i)
		if fi, e := os.Stat(p); e == nil && time.Since(fi.ModTime()) > auditRotateAge {
			if e := os.Remove(p); e != nil {
				return fmt.Errorf("删超期审计档失败（%s）：%w", p, e)
			}
		}
	}
	// ② 顺移：.4→.5 .3→.4 … .1→.2
	for i := auditRotateKeep; i > 1; i-- {
		oldP := fmt.Sprintf("%s.%d", path, i-1)
		newP := fmt.Sprintf("%s.%d", path, i)
		if _, e := os.Stat(oldP); e != nil {
			continue
		}
		_ = os.Remove(newP)
		if e := os.Rename(oldP, newP); e != nil {
			return fmt.Errorf("顺移审计档失败（%s→%s）：%w", oldP, newP, e)
		}
	}
	// ③ 当前 → .1
	_ = os.Remove(path + ".1")
	if e := os.Rename(path, path+".1"); e != nil {
		return fmt.Errorf("轮转审计档失败（%s）：%w", path, e)
	}
	return nil
}
