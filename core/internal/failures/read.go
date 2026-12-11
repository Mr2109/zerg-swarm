// read.go —— 失败账本的读取面（2026-12-07 · 与写入面同源）。
//
// 为什么单独一件：`ledger.go` 只管写（`Record`），此前**全仓零读取面** ⇒
// 面板/TUI/排障都看不见失败事实，账本等于黑洞。`zerg failures ls` 是第一个读取方。
//
// 口径：坏行（半行/非法 JSON）**跳过并计数**，绝不因一行坏掉整份账
// （与 `chat_obs` 读取面同口径）；路径一律经 `statepath.File` ⇒ 与写入同源。
package failures

import (
	"bufio"
	"encoding/json"
	"os"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// Path —— 账本文件绝对路径（读/写同源，✗ 各写一份路径）。
func Path() string { return statepath.File(ledgerName) }

// Load —— 读出全部事实（按文件顺序），返回坏行数与**按 dedupe_key 折叠掉的重复条数**。
// 文件不存在 ⇒ 返回空 + bad=0 + dup=0 + err=nil（"还没失败过"是正常态，不是错误）。
//
// 去重口径（2026-12-07 · MO 审计发现设计稿有 `dedupe_key` 而实现漏了）：
// 同一条 `subject|kind|basis` 只保留**首次**出现的那条，其余计入 dup ——
// 这样「同一轮重试两次」不会在列表里显得像两个独立失败。
func Load() (recs []Facts, bad int, dup int, err error) {
	f, err := os.Open(Path())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, 0, 0, nil
		}
		return nil, 0, 0, err
	}
	defer f.Close()

	seen := make(map[string]bool, 64)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024) // 单行上限 4MB（证据行可能很长）
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var r Facts
		if err := json.Unmarshal(line, &r); err != nil {
			bad++
			continue
		}
		key := r.DedupeKey
		if key == "" {
			key = DedupeKeyOf(r) // 老行没有该字段 ⇒ 现算，保证新旧口径一致
		}
		if seen[key] {
			dup++
			continue
		}
		seen[key] = true
		recs = append(recs, r)
	}
	return recs, bad, dup, sc.Err()
}
