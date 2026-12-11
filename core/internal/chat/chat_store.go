// chat_store.go — v2.5.7 对话模块存储（借鉴 Hermes sessions/messages 双表——Mr2109定 Go SQLite）
// SQLite: modernc.org/sqlite（纯 Go 无 CGO——跨平台 node-a/mini）
// 表: sessions（会话元数据）+ messages（消息流）+ messages_fts（FTS5 全文索引）+ schema_version

package chat

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	_ "modernc.org/sqlite"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ChatStore — 对话 SQLite 存储（会话 + 消息）
type ChatStore struct {
	db           *sql.DB
	compactLocks sync.Map // P4-39 T6: 会话级压缩锁（sessionID→struct{}——压缩中防并发双压）
	rtLocks      sync.Map // P4-50 渐进式常驻: 会话级运行时锁（sessionID→*sync.Mutex）
	rtMap        sync.Map // P4-50 渐进式常驻: sessionID → *ToolRuntime（对话级状态——活跃期内存）
}

// GetToolRuntime — 取会话渐进式常驻状态（lazy 创建——不跨会话背债）
func (s *ChatStore) GetToolRuntime(sessionID string) *ToolRuntime {
	if v, ok := s.rtMap.Load(sessionID); ok {
		return v.(*ToolRuntime)
	}
	lockI, _ := s.rtLocks.LoadOrStore(sessionID, &sync.Mutex{})
	lock := lockI.(*sync.Mutex)
	lock.Lock()
	defer lock.Unlock()
	if v, ok := s.rtMap.Load(sessionID); ok {
		return v.(*ToolRuntime)
	}
	rt := NewToolRuntime()
	s.rtMap.Store(sessionID, rt)
	return rt
}

// schemaVersion — 当前 schema 版本（升级迁移用）
// v1: 初始（C1）
// v2: D3 多模态——messages 加 image_path 列（图片消息存储）
// v3: P4-32 对话 ID 系统升级——sessions 加 source/parent_session_id + messages 加 parent_message_id（分支 DAG 预留）+ 索引
// v4: 中文检索修复（Mr2109拍板方案 A 2026-09-10）——messages_fts 重建为 trigram 分词器
//
//	（unicode61 把连续 CJK 当一个 token——实测 MATCH '工具' 零命中；trigram 支持 ≥3 字 MATCH，<3 字由查询侧走 LIKE）
//
// v6: 丙批 §4.1——sessions 加 system_prompt/prompt_hash/prompt_model（系统提示会话内冻结）
// v5: 甲批 T3（2026-09-10 Mr2109拍板）——两阶段清理：sessions 加 purge_after 列（软删→宽限→级联硬删）
const schemaVersion = 6

// schemaSQL — 建表语句（借鉴 Hermes 精简）
const schemaSQL = `
CREATE TABLE IF NOT EXISTS schema_version (
    version INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS sessions (
    id TEXT PRIMARY KEY,
    title TEXT DEFAULT '',
    model TEXT DEFAULT 'ornith-1.5-35b',
    created_at REAL NOT NULL,
    last_activity_at REAL NOT NULL,
    message_count INTEGER DEFAULT 0,
    input_tokens INTEGER DEFAULT 0,
    output_tokens INTEGER DEFAULT 0,
    reasoning_tokens INTEGER DEFAULT 0,
    pinned INTEGER DEFAULT 0,
    archived INTEGER DEFAULT 0,
    parent_task_id TEXT,
    source TEXT NOT NULL DEFAULT 'desktop',
    parent_session_id TEXT,
    purge_after REAL,
    system_prompt TEXT,
    prompt_hash TEXT,
    prompt_model TEXT,
    -- read_only —— GAP-20261109-13：只读会话（执行侧只放读取面工具）
    read_only INTEGER NOT NULL DEFAULT 0,
    -- step_n —— 任务执行的**第几步**会话（0 = 父会话/非任务会话）；对话树按它排序
    step_n INTEGER NOT NULL DEFAULT 0,
    -- kind —— 会话种类（sub = 子会话/任务步；默认 sub = 普通对话）
    kind TEXT NOT NULL DEFAULT 'sub'
);
CREATE INDEX IF NOT EXISTS idx_sessions_activity ON sessions(last_activity_at DESC);
-- 注: idx_sessions_source/parent 在 init() 迁移后创建（旧表无新列时 CREATE INDEX 会失败——P4-32 实测坑）

CREATE TABLE IF NOT EXISTS messages (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id TEXT NOT NULL REFERENCES sessions(id),
    role TEXT NOT NULL,
    content TEXT,
    pruned_content TEXT,
    reasoning TEXT,
    tool_calls TEXT,
    tool_name TEXT,
    -- tool_call_id —— 2026-11-07：tool 消息 ↔ assistant 调用的配对 id（与 tool_calls 内的 id 同值）
    tool_call_id TEXT DEFAULT '',
    model TEXT,
    token_count INTEGER DEFAULT 0,
    active INTEGER DEFAULT 1,
    compacted INTEGER DEFAULT 0,
    image_path TEXT,
    parent_message_id INTEGER,
    -- step_index —— 压缩·12 方案 B：loop **逐条落库**的步骤号（1 起、一条消息一步；0 = 非逐步落库）
    step_index INTEGER DEFAULT 0,
    timestamp REAL NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_messages_session ON messages(session_id, timestamp);

CREATE VIRTUAL TABLE IF NOT EXISTS messages_fts USING fts5(content, tokenize='trigram');

-- compact_snapshots —— 压缩**边界快照**（只增不改的审计面 · 见 chat_compact_snapshot.go）。
-- 语义：一行 = 一次**真压成功**（MaybeCompact 走完并通过压缩后约束自检）；pre_failed/预压/回滚不落行。
-- 与 messages/sessions **零耦合**：不引用外键、不 UPDATE 既有表 ⇒ 删会话也不会连带改这一行（审计留痕）。
CREATE TABLE IF NOT EXISTS compact_snapshots (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id TEXT NOT NULL,
    at REAL NOT NULL,
    trigger_reason TEXT NOT NULL DEFAULT '',
    pre_fingerprint TEXT NOT NULL,
    pre_message_count INTEGER NOT NULL DEFAULT 0,
    dropped_ids TEXT NOT NULL DEFAULT '',
    dropped_count INTEGER NOT NULL DEFAULT 0,
    kept_tail_from_id INTEGER NOT NULL DEFAULT 0,
    summary_row_id INTEGER NOT NULL DEFAULT 0,
    tokens_used INTEGER NOT NULL DEFAULT 0,
    tokens_avail INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_compact_snapshots_session ON compact_snapshots(session_id, at);

CREATE TABLE IF NOT EXISTS segment_index (
    session_id TEXT NOT NULL,
    seg_id     TEXT NOT NULL,
    bytes      INTEGER DEFAULT 0,
    tokens     INTEGER DEFAULT 0,
    updated_at INTEGER DEFAULT 0,
    PRIMARY KEY(session_id, seg_id)
);
`

// chatDSN — 对话库的 DSN：在路径上挂 `busy_timeout`（毫秒）。
//
// ★ 为什么必须有它（2026-10-17 · 多任务并行的根因）：`database/sql` 的连接池里 **PRAGMA 是按连接生效**的
// （`db.Exec("PRAGMA …")` 只改了恰好借到的那一条连接），而 WAL 只允许**一个写者**在同一时刻持锁。
// 没有 busy_timeout 时第二个写者**立刻**拿到 `SQLITE_BUSY` ⇒ 两条任务线同时 `chat ask` 必有一条
// 500 `database is locked (5)`（实测复现 3/3：并发建会话 / 并发写消息各撞一次）。
// 挂上 DSN 参数后每条连接都自带等待窗口（5s）⇒ 并发写者排队而不是报错。
func chatDSN(path string) string {
	if strings.Contains(path, "?") {
		return path
	}
	return path + "?_pragma=busy_timeout(5000)"
}

// OpenChatStore — 打开/初始化对话数据库
// 2026-09-10 甲批 T1（Mr2109拍板）：默认落 ~/.zerg-chat/chat.db（持久，与项目路径无关；ZERG_CHAT_DB_PATH 可覆盖）。
// 旧路径 /tmp/zerg-chat/chat.db 会被一次性迁移（VACUUM INTO 一致性快照 + integrity_check + 行数比对）；
// 迁移失败则继续用旧路径（不阻断启动，旧库不删）。
func OpenChatStore() (*ChatStore, error) {
	path := ResolveChatDBPath()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("chat: 创建目录失败: %w", err)
	}
	db, err := sql.Open("sqlite", chatDSN(path))
	if err != nil {
		return nil, fmt.Errorf("chat: 打开数据库失败: %w", err)
	}
	// WAL 模式（崩溃恢复 + 读写并发）
	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		return nil, fmt.Errorf("chat: 设置 WAL 失败: %w", err)
	}
	s := &ChatStore{db: db}
	if err := s.init(); err != nil {
		db.Close()
		return nil, err
	}
	// ★ 2026-11-07（记忆与技能批次 · T4）：打开库时自检检索索引漂移。
	//   实测：messages_fts 8094 行 vs messages 8105 行 ⇒ 11 条消息搜不到（≥3 字查询走 MATCH 会漏）。
	//   根因是写入侧 FTS 插入的错误被吞；此处做一次性兜底回填（异步，不阻塞启动；drift=0 时零写）。
	//   ★ 测试进程跳过：`go test` 的二进制名以 `.test` 结尾 ⇒ 不起 goroutine，免得与并行用例抢同一批库
	//     （实测：4 个包并行时 TestCompactSnapshot* 会偶发 SQLITE_BUSY；跳过后再跑稳定）。
	if !strings.HasSuffix(os.Args[0], ".test") {
		go func(st *ChatStore) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := st.EnsureSearchIndex(ctx); err != nil {
				log.Printf("⚠ 检索索引自检失败: %v", err)
			}
		}(s)
	}
	return s, nil
}

// init — 建表 + schema 版本检查
func (s *ChatStore) init() error {
	if _, err := s.db.Exec(schemaSQL); err != nil {
		return fmt.Errorf("chat: 建表失败: %w", err)
	}
	// schema 版本
	var v int
	err := s.db.QueryRow("SELECT version FROM schema_version LIMIT 1").Scan(&v)
	if err == sql.ErrNoRows {
		_, err = s.db.Exec("INSERT INTO schema_version(version) VALUES (?)", schemaVersion)
		if err != nil {
			return fmt.Errorf("chat: 写 schema 版本失败: %w", err)
		}
	} else if err != nil {
		return fmt.Errorf("chat: 读 schema 版本失败: %w", err)
	} else if v != schemaVersion {
		// 版本不匹配——逐级迁移
		if v < 2 {
			// v1→v2: messages 加 image_path 列（D3 多模态）
			if _, err := s.db.Exec("ALTER TABLE messages ADD COLUMN image_path TEXT"); err != nil {
				return fmt.Errorf("chat: 迁移 v2 失败: %w", err)
			}
		}
		if v < 3 {
			// v2→v3: P4-32 对话 ID 系统升级——sessions source/parent_session_id + messages parent_message_id + 索引
			if _, err := s.db.Exec("ALTER TABLE sessions ADD COLUMN source TEXT NOT NULL DEFAULT 'desktop'"); err != nil {
				return fmt.Errorf("chat: 迁移 v3 source 失败: %w", err)
			}
			if _, err := s.db.Exec("ALTER TABLE sessions ADD COLUMN parent_session_id TEXT"); err != nil {
				return fmt.Errorf("chat: 迁移 v3 parent_session_id 失败: %w", err)
			}
			if _, err := s.db.Exec("ALTER TABLE messages ADD COLUMN parent_message_id INTEGER"); err != nil {
				return fmt.Errorf("chat: 迁移 v3 parent_message_id 失败: %w", err)
			}
			// ★ 2026-11-09（GAP-20261109-13）：sessions 加 read_only —— 只读会话。
			//   语义：**执行侧**按这一位只放读取面工具（ExecContext.ReadOnly）；✗ 只靠提示词。
			//   幂等：与 superseded / tool_call_id 同一手法放在版本闸之外（version 仍是 v6）。
			if !s.hasColumn("sessions", "read_only") {
				if _, err := s.db.Exec("ALTER TABLE sessions ADD COLUMN read_only INTEGER NOT NULL DEFAULT 0"); err != nil {
					return fmt.Errorf("chat: 迁移 read_only 失败: %w", err)
				}
			}
			if _, err := s.db.Exec("CREATE INDEX IF NOT EXISTS idx_sessions_source ON sessions(source)"); err != nil {
				return fmt.Errorf("chat: 迁移 v3 source 索引失败: %w", err)
			}
			if _, err := s.db.Exec("CREATE INDEX IF NOT EXISTS idx_sessions_parent ON sessions(parent_session_id)"); err != nil {
				return fmt.Errorf("chat: 迁移 v3 parent 索引失败: %w", err)
			}
		}
		if v < 4 {
			// v3→v4: 中文检索修复——旧库 messages_fts 是 unicode61 → 重建为 trigram（含全量重建 + 行数校验）
			if err := s.migrateFTSv4(); err != nil {
				return fmt.Errorf("chat: 迁移 v4（中文检索）失败: %w", err)
			}
		}
		if v < 6 {
			// v5→v6（丙批 §4.1）：系统提示会话内冻结——sessions 加 system_prompt/prompt_hash/prompt_model
			for _, col := range []string{"system_prompt", "prompt_hash", "prompt_model"} {
				if !s.hasColumn("sessions", col) {
					if _, err := s.db.Exec("ALTER TABLE sessions ADD COLUMN " + col + " TEXT"); err != nil {
						return fmt.Errorf("chat: 迁移 v6 %s 失败: %w", col, err)
					}
				}
			}
		}
		if v < 5 {
			// v4→v5: 两阶段清理——sessions 加 purge_after（软删宽限到期时间；NULL=不在清理队列）
			if !s.hasColumn("sessions", "purge_after") {
				if _, err := s.db.Exec("ALTER TABLE sessions ADD COLUMN purge_after REAL"); err != nil {
					return fmt.Errorf("chat: 迁移 v5 purge_after 失败: %w", err)
				}
			}
		}
		_, err = s.db.Exec("UPDATE schema_version SET version = ?", schemaVersion)
		if err != nil {
			return fmt.Errorf("chat: 更新 schema 版本失败: %w", err)
		}
	}
	// 新列索引（迁移后创建——旧表先 ALTER 加列再建索引——P4-32）
	// ★ 2026-10-31：会话钉机 —— sessions 加 machine（空 = 不钉）。幂等：已加过就跳过。
	//   放在版本闸之外：老库 version 已等于 schemaVersion，那股分支不会进来。
	if !s.hasColumn("sessions", "machine") {
		if _, err := s.db.Exec("ALTER TABLE sessions ADD COLUMN machine TEXT DEFAULT ''"); err != nil {
			return fmt.Errorf("chat: 迁移 machine 失败: %w", err)
		}
	}
	// ★ 2026-11-25（GAP-20261124-04 治本）：sessions 加 last_prompt_tokens —— 本轮 prompt 用量。
	//   覆盖写（TouchSession 里 `last_prompt_tokens = ?`），与会话级终身累计的 input_tokens 区分。
	//   幂等：放版本闸之外（version 仍是 v6）；老库照样加列。
	//   回填口径：迁移后存量行值为 0（表示「未知」⇒ loopcore 走估算），✗ 不猜历史值。
	if !s.hasColumn("sessions", "last_prompt_tokens") {
		if _, err := s.db.Exec("ALTER TABLE sessions ADD COLUMN last_prompt_tokens INTEGER DEFAULT 0"); err != nil {
			return fmt.Errorf("chat: 迁移 last_prompt_tokens 失败: %w", err)
		}
	}
	if !s.hasColumn("messages", "pruned_content") {
		if _, err := s.db.Exec("ALTER TABLE messages ADD COLUMN pruned_content TEXT"); err != nil {
			return fmt.Errorf("chat: 迁移 pruned_content 失败: %w", err)
		}
	}
	// ★ 2026-11-23（task-1795069760561803000 · UI 对话树）：sessions 加 step_n。
	//   一个任务 = 一条父会话 + 每步一条子会话；step_n 记「第几步」，树按它排。
	//   ★ 必须在**版本闸之外**：老库 version 已等于 schemaVersion，闸内分支根本不进
	//   （第一版写在 v<3 里，实测新库直接报 `no such column: step_n`）。
	if !s.hasColumn("sessions", "step_n") {
		if _, err := s.db.Exec("ALTER TABLE sessions ADD COLUMN step_n INTEGER NOT NULL DEFAULT 0"); err != nil {
			return fmt.Errorf("chat: 迁移 step_n 失败: %w", err)
		}
	}
	// ★ 2026-11-23（T1 数据面地基）：sessions 加 kind —— 会话种类（sub = 子会话/任务步）。
	//   放版本闸之外：老库 version 已等于 schemaVersion，闸内分支不进来；按列存在性判、幂等。
	if !s.hasColumn("sessions", "kind") {
		if _, err := s.db.Exec("ALTER TABLE sessions ADD COLUMN kind TEXT NOT NULL DEFAULT 'sub'"); err != nil {
			return fmt.Errorf("chat: 迁移 kind 失败: %w", err)
		}
	}
	// ★ 2026-11-05（压缩·12 方案 B）：messages 加 step_index —— loop 逐步落库的步骤号。
	//   语义：一次 loop 运行内 1 起、单调递增（一条消息一步）；0 = 非逐步落库（老行 / 整轮批量收尾行）。
	//   幂等：与 pruned_content 同一手法放在版本闸之外（version 仍是 v6 ⇒ 老库照样加列）。
	if !s.hasColumn("messages", "step_index") {
		if _, err := s.db.Exec("ALTER TABLE messages ADD COLUMN step_index INTEGER DEFAULT 0"); err != nil {
			return fmt.Errorf("chat: 迁移 step_index 失败: %w", err)
		}
	}
	// ★ 2026-11-05（压缩·01）：messages 加 suspect —— 坏格式轮标记（值 "bad_tool_round"，空 = 正常）。
	//   语义与 pruned_content 同一档：**只标不删**，content 永远保原文（库是证据面）。
	//   幂等：与 pruned_content / step_index 同一手法放在版本闸之外（version 仍是 v6 ⇒ 老库照样加列）。
	if !s.hasColumn("messages", "suspect") {
		if _, err := s.db.Exec("ALTER TABLE messages ADD COLUMN suspect TEXT DEFAULT ''"); err != nil {
			return fmt.Errorf("chat: 迁移 suspect 失败: %w", err)
		}
		// 存量回填：**只在本列刚建的那一次**扫一遍（老库升级即标齐，此后不再扫表）。
		// 判据直接用 IsBadToolRound —— 不在这里另写一个 SQL LIKE 版：两套口径必然漂移，而 LIKE 版会把
		// 「正文里引用 <tool_call>」的正常回答也标上（实测 560 / 886 两条）。
		if err := s.backfillBadToolRounds(); err != nil {
			return fmt.Errorf("chat: 回填 suspect 失败: %w", err)
		}
	}
	// ★ 2026-11-05（压缩·06 摘要替换制）：messages 加 superseded —— 旧摘要已被新摘要取代的标记。
	//   语义：**只标不删**（行与 content 一个字节都不动；库是证据面，session_search 仍可取回）。
	//   与 active=0 / compacted=1 同批写；发送面只认最新一份摘要（GetActiveMessages 的
	//   newestSummaryOnly 兜底），本列用于审计 / 回放 / 统计「被替换过几次」。
	//   幂等：与 pruned_content / step_index / suspect 同一手法放在版本闸之外（version 仍是 v6）。
	if !s.hasColumn("messages", "superseded") {
		if _, err := s.db.Exec("ALTER TABLE messages ADD COLUMN superseded INTEGER DEFAULT 0"); err != nil {
			return fmt.Errorf("chat: 迁移 superseded 失败: %w", err)
		}
	}
	// ★ 2026-11-07（GAP-20261107-12）：messages 加 tool_call_id —— tool 消息的配对 id。
	//   落库适配层过去把 loopcore 的 Meta["tool_call_id"] 整袋丢了（tool_calls / tool_name 同样丢），
	//   实测 chat_20261107_174744_a1340f：27 条 assistant 逐步行 tool_calls 全空、27 条 tool 行 tool_name 全空。
	//   幂等：与 pruned_content / step_index / suspect / superseded 同一手法放在版本闸之外。
	if !s.hasColumn("messages", "tool_call_id") {
		if _, err := s.db.Exec("ALTER TABLE messages ADD COLUMN tool_call_id TEXT DEFAULT ''"); err != nil {
			return fmt.Errorf("chat: 迁移 tool_call_id 失败: %w", err)
		}
	}
	// ★ 2026-12-09（S8）：messages 加 bytes —— 段字节（P4 后半截落盘）。
	//   幂等：与 pruned_content / step_index / suspect / superseded / tool_call_id 同一手法放在版本闸之外。
	if !s.hasColumn("messages", "bytes") {
		if _, err := s.db.Exec("ALTER TABLE messages ADD COLUMN bytes INTEGER DEFAULT 0"); err != nil {
			return fmt.Errorf("chat: 迁移 messages.bytes 失败: %w", err)
		}
	}
	// ★ 2026-11-09（GAP-20261109-13）：sessions 加 read_only —— 只读会话。
	//   语义：**执行侧**按这一位只放读取面工具（ExecContext.ReadOnly）；✗ 只靠提示词。
	//   幂等：与 superseded / tool_call_id 同一手法放在版本闸之外（version 仍是 v6）。
	if !s.hasColumn("sessions", "read_only") {
		if _, err := s.db.Exec("ALTER TABLE sessions ADD COLUMN read_only INTEGER NOT NULL DEFAULT 0"); err != nil {
			return fmt.Errorf("chat: 迁移 read_only 失败: %w", err)
		}
	}
	if _, err := s.db.Exec("CREATE INDEX IF NOT EXISTS idx_sessions_source ON sessions(source)"); err != nil {
		return fmt.Errorf("chat: 建 source 索引失败: %w", err)
	}
	if _, err := s.db.Exec("CREATE INDEX IF NOT EXISTS idx_sessions_parent ON sessions(parent_session_id)"); err != nil {
		return fmt.Errorf("chat: 建 parent 索引失败: %w", err)
	}
	// ★ 2026-11-05（压缩·03 铁规）：装「拒写原文」硬闸 —— messages.content 是原文；任何
	//   UPDATE 原文（非 user 行 / 摘要行）在库层面被拒执，报 `❌ 拒绝回写原文`。
	//   CREATE TRIGGER IF NOT EXISTS ⇒ 幂等、只加不删、不动列结构；软闸见 content_write_guard.go。
	if _, err := s.db.Exec(guardTriggerSQL); err != nil {
		return fmt.Errorf("chat: 装拒写原文守卫失败: %w", err)
	}
	return nil
}

// hasColumn — 列是否存在（迁移防重复加列）
func (s *ChatStore) hasColumn(table, col string) bool {
	rows, err := s.db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt any
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return false
		}
		if name == col {
			return true
		}
	}
	return false
}

// Close — 关闭数据库
func (s *ChatStore) Close() error {
	return s.db.Close()
}

// now — 当前时间戳（秒）
func now() float64 {
	return float64(time.Now().UnixMilli()) / 1000.0
}

// backfillBadToolRounds — 存量坏格式轮一次性打标（迁移建列时调用）。只写 suspect 一格，content 一字不动。
// 日志口径与运行期一致：会话 · 该会话第几条 assistant · 原因。
func (s *ChatStore) backfillBadToolRounds() error {
	rows, err := s.db.Query(
		`SELECT id, session_id, content, COALESCE(tool_calls, '') FROM messages
		 WHERE role = 'assistant' AND COALESCE(suspect, '') = '' ORDER BY id`)
	if err != nil {
		return err
	}
	type hit struct {
		id        int64
		sessionID string
		why       string
	}
	var hits []hit
	for rows.Next() {
		var id int64
		var sid, content, tc string
		if err := rows.Scan(&id, &sid, &content, &tc); err != nil {
			rows.Close()
			return err
		}
		if bad, why := IsBadToolRound(content, tc); bad {
			hits = append(hits, hit{id: id, sessionID: sid, why: why})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, h := range hits {
		if _, err := s.db.Exec(`UPDATE messages SET suspect = ? WHERE id = ?`, SuspectBadToolRound, h.id); err != nil {
			return err
		}
		log.Printf("🧹 坏格式轮已清理 %s · 第 %d 轮 · 因 %s", h.sessionID, s.assistantOrdinal(h.sessionID, h.id), h.why)
	}
	return nil
}

// SetSessionReadOnly —— 置/清「只读会话」位（GAP-20261109-13）。
//
// 语义：执行侧读这一位决定放不放写面工具（ExecContext.ReadOnly）。
// 会话不存在 ⇒ 报错（✗ 静默建一条 0 行影响的假成功）。
func (s *ChatStore) SetSessionReadOnly(sessionID string, on bool) error {
	v := 0
	if on {
		v = 1
	}
	res, err := s.db.Exec("UPDATE sessions SET read_only = ? WHERE id = ?", v, sessionID)
	if err != nil {
		return fmt.Errorf("chat: 置只读位失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("chat: 会话 %s 不存在 ⇒ 无法置只读位", sessionID)
	}
	return nil
}

// SessionReadOnly —— 读「只读会话」位；读不到（会话不存在 / 列缺）= false（fail-open 于读取，
// fail-closed 于执行：执行侧拿到 false 就是正常会话，只读闸靠**显式置位**才生效）。
func (s *ChatStore) SessionReadOnly(sessionID string) bool {
	var v int
	if err := s.db.QueryRow("SELECT read_only FROM sessions WHERE id = ?", sessionID).Scan(&v); err != nil {
		return false
	}
	return v != 0
}

// CountChildSessions —— 某主对话下已派出多少条子对话（派发上限用）。
// 只数 kind='sub' 且 parent_session_id = parentID 的行。
func (s *ChatStore) CountChildSessions(parentID string) (int, error) {
	var n int
	err := s.db.QueryRow(
		"SELECT COUNT(*) FROM sessions WHERE kind = 'sub' AND parent_session_id = ?",
		parentID,
	).Scan(&n)
	return n, err
}

// ListChildSessions —— 某主对话下已派出的子对话（按建时升序）。
// 判据用：验证 parent_session_id 真的落对了（树才不会断）。只取判据需要的几列。
func (s *ChatStore) ListChildSessions(parentID string) ([]*Session, error) {
	rows, err := s.db.Query(
		"SELECT id, title, model, kind, parent_session_id, COALESCE(machine,'') FROM sessions "+
			"WHERE kind = 'sub' AND parent_session_id = ? ORDER BY created_at ASC", parentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Session
	for rows.Next() {
		var se Session
		if err := rows.Scan(&se.ID, &se.Title, &se.Model, &se.Kind, &se.ParentSessionID, &se.Machine); err != nil {
			return nil, err
		}
		out = append(out, &se)
	}
	return out, rows.Err()
}
