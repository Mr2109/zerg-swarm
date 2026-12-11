// rotate.go — 失败账本的按大小轮转（2026-12-07 · Q1）。
//
// 为什么要它：`zerg-failures.jsonl` 是 append-only 事实账，**没有任何轮转** ⇒ 长期无限增长，
// 且单文件越大越难取证（`zerg fs read` 只能分页）。仓里已有先例 `chat/obs.go`（8MB×5 档），
// 这里照抄形状（Stat 超限 ⇒ rename 逐档下移 ⇒ 最旧丢弃），差别是**加了写锁**：
// `Record` 原本无锁，轮转与写入交错会出现「刚 Stat 完、另一路写完、rename 搬走新行」的丢证据风险。
//
// 保留期口径（不许拍）：单档 8 MB、5 档 = 40 MB 上限；实际「能回溯几天」= 总容量 ÷ 实测写入速率，
// 由运维按 `zerg-failures.jsonl` 的真实字节增长算，✗ 用探针突发速率外推成天数结论。
package failures

import (
	"os"
	"sync"
)

const (
	// LedgerMaxBytes —— 单档上限（与 chat_obs 同口径 8 MB）。
	LedgerMaxBytes = 8 << 20
	// LedgerMaxBackup —— 保留档数（.1 … .5，最旧丢弃）。
	LedgerMaxBackup = 5
)

// ledgerMu —— 串行化「轮转 + 追加」：轮转是 rename 链，写入是 append，两者交错会丢行。
var ledgerMu sync.Mutex

// rotateIfNeeded —— 账本超过 maxBytes 就滚动：path → .1，.1 → .2 …，最旧档删除。
//
// 参数可注入（测试用小尺寸真文件跑两态），生产调用用默认常量。
func rotateIfNeeded(path string, maxBytes int64, maxBackup int) {
	if maxBytes <= 0 || maxBackup <= 0 {
		return
	}
	fi, err := os.Stat(path)
	if err != nil || fi.Size() < maxBytes {
		return
	}
	// 先丢最旧档，再从最旧往前搬（顺序反了会把刚搬过去的那档删掉）。
	_ = os.Remove(path + "." + itoa(maxBackup))
	for i := maxBackup - 1; i >= 1; i-- {
		from := path + "." + itoa(i)
		if _, err := os.Stat(from); err != nil {
			continue
		}
		_ = os.Rename(from, path+"."+itoa(i+1))
	}
	_ = os.Rename(path, path+".1")
}

// itoa —— 避免为一个小转换引入 strconv 依赖面（档号都是 1..9）。
func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}
