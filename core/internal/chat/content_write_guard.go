package chat

// content_write_guard.go — 【压缩·03】存储面 / 发送面分离的守卫（铁规的机器执行面）。
//
// 铁规：messages.content 是**原文**（证据面）。卸载 / 降级 / 裁剪 / 摘要一律只影响**发送面**：
//   · 发送面写点 = messages.pruned_content（剪枝占位，见 PruneOldToolResults）；
//   · 摘要 = 另起一行 INSERT（content 以「【历史摘要】」开头），旧摘要只置 active / superseded 标记；
//   · 真正发给模型的那份 = historyMsg()（有 pruned 发 pruned）+ GetActiveMessages() 的 active 过滤。
// 任何 UPDATE messages SET content 的写入都在这里被拒执，报 `❌ 拒绝回写原文`。
//
// 两道闸，一软一硬：
//  ① 软闸 GuardOriginalContentWrite(stmt)：写路径**在 Exec 之前**的检查（走 execGuarded）。
//     代价为零、报错早；盲区是「没走它的调用点」。
//  ② 硬闸 guardTriggerSQL：SQLite BEFORE UPDATE OF content 触发器，装在库上。
//     盲区为零（含未来新写的 Go 路径、含外部 sqlite3 手改）；代价是只能按行判
//     —— 于是用 OLD.role 表达例外面。
//
// **唯一例外**：UpdateMessageContent（P0 点编辑，用户改自己的话）。它不是卸载 / 降级 / 裁剪，
// 且 SQL 自带 role = 'user' 限定。硬闸按 `OLD.role = 'user' 且非摘要行` 放行；
// 软闸不套在它身上（见 chat_message.go 该函数的注释）。

import (
	"database/sql"
	"fmt"
	"regexp"
	"strings"
)

// OriginalRewriteRejected — 拒执原文回写时的固定报错前缀（验收按这一句点名）。
const OriginalRewriteRejected = "❌ 拒绝回写原文"

// reUpdateMessages — 抓 `UPDATE [OR …] messages SET <body>`，引号 / 方括号包裹的表名也认。
var reUpdateMessages = regexp.MustCompile(`(?is)\bupdate\s+(?:or\s+\w+\s+)?["` + "`" + `\[]?messages["` + "`" + `\]]?\s+set\s+(.+)$`)

// reContentAssign — SET 体里出现 `content =`。
// `pruned_content = ?` **不命中**：下划线是词字符，`\bcontent` 在 `_content` 里没有词边界。
var reContentAssign = regexp.MustCompile(`(?i)\bcontent\s*=`)

// GuardOriginalContentWrite — 前置守卫：语句若是「回写原文」，返回带 `❌ 拒绝回写原文` 的错。
// 只认 UPDATE messages SET … content = …；INSERT / DELETE / UPDATE pruned_content 一律放行。
func GuardOriginalContentWrite(stmt string) error {
	m := reUpdateMessages.FindStringSubmatch(stmt)
	if m == nil {
		return nil
	}
	// 只看 SET 体；WHERE 里出现 content（如 `WHERE content LIKE …`）不算改写。
	body := m[1]
	if i := strings.Index(strings.ToUpper(body), " WHERE "); i >= 0 {
		body = body[:i]
	}
	if !reContentAssign.MatchString(body) {
		return nil
	}
	return fmt.Errorf("%s：messages.content 是原文，裁剪/降级/摘要只许写 pruned_content 或另起摘要行（拒执语句：%s）",
		OriginalRewriteRejected, oneLineSQL(stmt))
}

// execGuarded — 发送面写点统一入口：先过软闸，再落库。
// 今日唯一的调用方是 PruneOldToolResults（写 pruned_content）；将来任何「顺手把原文改了」的
// 改动都会在这里当场见红，而不是等到库里的原文没了才发现。
func (s *ChatStore) execGuarded(stmt string, args ...any) (sql.Result, error) {
	if err := GuardOriginalContentWrite(stmt); err != nil {
		return nil, err
	}
	return s.db.Exec(stmt, args...)
}

// guardTriggerSQL — 硬闸：装一次、永久生效（CREATE TRIGGER IF NOT EXISTS ⇒ 幂等、只加不删）。
//
// 放行面写得比「非 user 行」更窄一格：摘要行（正文以「【历史摘要】」开头）即使用 user 角色落库
// （摘要角色交替会挑 user），也不许被改写 —— 摘要只能新增 + 换标记，不能就地改。
const guardTriggerSQL = `
CREATE TRIGGER IF NOT EXISTS trg_guard_original_content
BEFORE UPDATE OF content ON messages
FOR EACH ROW
WHEN OLD.role <> 'user' OR OLD.content LIKE '【历史摘要】%'
BEGIN
  SELECT RAISE(ABORT, '❌ 拒绝回写原文');
END`

// oneLineSQL — 报错里带的语句压成一行（日志/测试断言好读）。
func oneLineSQL(stmt string) string {
	s := strings.Join(strings.Fields(stmt), " ")
	if len([]rune(s)) > 160 {
		s = string([]rune(s)[:160]) + "…"
	}
	return s
}
