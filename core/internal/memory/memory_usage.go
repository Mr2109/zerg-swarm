// memory_usage.go — T11(记忆面观测):用量观测。
//
// 回答两个问题:
//   - 记忆长了多少:每次成功写入后 entries/chars/limit 的**现算**读数(Store.Usage 亦可随时取)
//   - 每次写入动了多少:一行一条 append-only 记录,带本批 ops 的 action 集合
//
// 落点:<ZERG_STATE_DIR>/memory-usage.jsonl;未设覆盖时 = 记忆根的兄弟 `state/`
// (默认 ~/.zerg/memory → ~/.zerg/state,与 statepath.Dir() 同口径;记忆根被指到别处时
// 观测随之迁移,测试用 t.TempDir() 做根时也不会写进用户真实状态目录)。
//
// 纪律:
//   - 观测是旁路:追加失败只 log,**绝不**改写入结果(Result 字节不变)。
//   - 追加用 O_APPEND + flock(LOCK_EX) + 单次 Write ⇒ 多进程/多实例并发不撕裂行;
//     不 fsync:观测数据不值得在写入热路径上换一次落盘延迟,崩溃时最后一行可能截断,
//     读侧应丢弃解析失败的行。
//   - 只记计数与 action 集合,不记条目内容 ⇒ 凭据/隐私不进观测文件。
package memory

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const usageFileName = "memory-usage.jsonl"

// UsageRecord — 一次成功写入后的用量快照(一行一条 JSON)。
type UsageRecord struct {
	At      string `json:"at"`      // 写入时刻,RFC3339(UTC)
	Scope   string `json:"scope"`   // 归一化 scope:global / agents/<id>
	Target  string `json:"target"`  // memory | user
	Action  string `json:"action"`  // 本批 ops 的 action 集合(首次出现顺序),如 "add,replace"
	Entries int    `json:"entries"` // 写入后条目数
	Chars   int    `json:"chars"`   // 写入后字符数(§-连接后 rune 计)
	Limit   int    `json:"limit"`   // 该 target 的预算
	Evicted int    `json:"evicted"` // 本次被淘汰的条目数(当前无自动淘汰 → 恒 0)
}

// UsageFilePath — 观测文件绝对路径(按 DefaultRoot 解析;测试与外部工具用)。
func UsageFilePath() string { return usageFilePathFor(DefaultRoot()) }

// usageFilePathFor — root 是记忆根目录;ZERG_STATE_DIR 优先(与 statepath 同口径)。
func usageFilePathFor(root string) string {
	if d := strings.TrimSpace(os.Getenv("ZERG_STATE_DIR")); d != "" {
		return filepath.Join(d, usageFileName)
	}
	if strings.TrimSpace(root) == "" {
		root = DefaultRoot()
	}
	return filepath.Join(root, "..", "state", usageFileName) // Join 自带 Clean:.. 被折叠
}

// AppendUsage — 追加一行用量记录(供外部调用方/测试使用;Apply 内部走 appendUsageTo)。
func AppendUsage(rec UsageRecord) error { return appendUsageTo(usageFilePathFor(DefaultRoot()), rec) }

// appendUsageTo — O_APPEND + flock 的单行追加:一次 Write 写完「JSON+\n」,不会写出半行。
func appendUsageTo(path string, rec UsageRecord) error {
	if rec.At == "" {
		rec.At = time.Now().UTC().Format(time.RFC3339)
	}
	line, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	// 跨进程互斥:与 scope 锁(.lock)分属不同文件,不会与 Apply 的锁序成环。
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }()

	_, err = f.Write(append(line, '\n'))
	return err
}

// recordUsage — 写入成功后的旁路观测:任何失败只 log(观测绝不能把成功的写入变成失败)。
// 调用者持 s.mu(appendUsageTo 只碰观测文件,不复入 Store 锁)。
func (s *Store) recordUsage(scope string, t Target, actions string, entries, chars, limit int) {
	rec := UsageRecord{
		At:      time.Now().UTC().Format(time.RFC3339),
		Scope:   normalizeScope(scope),
		Target:  string(t),
		Action:  actions,
		Entries: entries,
		Chars:   chars,
		Limit:   limit,
	}
	if err := appendUsageTo(usageFilePathFor(s.root), rec); err != nil {
		log.Printf("memory: 用量观测追加失败(本次写入仍成功,磁盘已落盘): %v", err)
	}
}

// Usage — 现算读数:某 scope 某 target 当前的 (条目数, 字符数, 预算)。
// 读失败按 (0,0,limit) 返回——观测读数不值得让调用方处理错误;要严格判断请用 Entries。
func (s *Store) Usage(scope string, t Target) (entries int, chars int, limit int) {
	limit = targetLimit(t)
	es, err := s.Entries(scope, t)
	if err != nil {
		return 0, 0, limit
	}
	return len(es), joinedLen(es), limit
}

// actionSet — 本批 ops 的 action 集合("add,replace"),按首次出现顺序去重。
// 只有成功写入才会被记录,故此处 action 必为 add/replace/remove 之一。
func actionSet(ops []Op) string {
	seen := make(map[string]bool, len(ops))
	out := make([]string, 0, len(ops))
	for _, op := range ops {
		a := normalizeAction(op.Action)
		if seen[a] {
			continue
		}
		seen[a] = true
		out = append(out, a)
	}
	return strings.Join(out, ",")
}
