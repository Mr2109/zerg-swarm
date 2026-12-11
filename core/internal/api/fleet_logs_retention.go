package api

// fleet_logs_retention.go — 机群日志库的保留策略（GAP-20261102-02 · GAP-20260927-202 ① 段1 补）。
//
// 库会无限长：`fleet_logs.db` 实测 421,298,176 B / 1,575,194 行 / 22.8 天，
// 日增 69,070 行、18.5 MB，年增约 6.7 GB；而「保留 30 天」此前只在三处**文字**里
// （`gateway/protocol.md:84` · `gateway/design.md:223` · 本仓 fleet_logs_store.go 头注释），
// 全仓 `DELETE FROM logs` / `retention` / `prune` / `VACUUM` 命中 0 —— 即**零实现**。
//
// 本件落的就是这条策略（参数与理由见 `fleetLogsRetentionPolicyFromEnv` 与 §口径）：
//
//	① 时间轴：`ERROR`/`WARN` 保 90 天，其余保 30 天；
//	② 保险丝：活数据 `(page_count-freelist_count)*page_size` > 1.5 GB ⇒ 从最旧删到 ≤ 1.2 GB，
//	   但**有效时间距今 < 7 天的行一律不删**（保底 7 天）；
//	③ 手法：按 `id` 水位、每事务 2 万行分批删 —— 幂等（重跑删 0 行）、可控（单事务不长时间占写锁）；
//	④ ✗ 不自动 `VACUUM`：`auto_vacuum=0`、`journal_mode=wal`，实测空闲页被后续写入复用，
//	   文件停在「30 天高水位」，强 VACUUM 代价大且不必要（设计稿 §3.4）；
//	⑤ 节奏：进程内**打开库时跑一次 + 每小时一次**（±2 分钟抖动，避开整点撞车）；单实例由 `sync.Once` 保证；
//	   ★ **缺省 = 真删**（30/90 天到期就删 —— 缺口要的就是「库不再只涨」；只报不删等于没修）；
//	   只想观察不删 ⇒ `ZERG_FLEET_LOGS_RETENTION_DRY_RUN=1`（只报「本应删 N 行」，一行不动）；
//	   `ZERG_FLEET_LOGS_RETENTION=off` 整只关掉（连预演都不跑）。
//	   保留天数可配：`ZERG_FLEET_LOGS_RETENTION_DAYS`（缺省 30）/ `ZERG_FLEET_LOGS_RETENTION_ERROR_DAYS`（缺省 90）；
//	   非法值（非正整数 / ERROR 期小于普通期）⇒ 退回缺省并打日志，✗ 不静默变成 0 天全删。
//	   冲突裁决见 `fleetLogsRetentionSwitchFromEnv`。
//
// 有效时间 = `COALESCE(NULLIF(received_at,''), ts)`：`received_at` 是**主控收件钟**，
// 该列后加 ⇒ 老行为 NULL，退回节点钟 `ts`（两者实测最大偏差 14 分钟，不影响 30/90 天粒度）。
//
// ★ 只认 RFC3339 形状的时间串（GLOB 白名单）。形状不符的行**永不删** ——
// 宁可留一条脏行，也不拿字符串比较去误删（比较是文本序，坏串可能落进「很旧」）。
//
// ★★ 与 `core/internal/store/zdb/archive.go` §四.3 第①条的关系（**必须显式知道**）：
// 该条写「✗ 不用范围 `DELETE` 做保留 —— 删大量行是 O(rows × indexes)、留 free page、碎片化文件；
// 唯一例外 = 幂等表行级 DELETE」。本件是**范围 DELETE**，即对该铁律的一处例外。
// 理由：fleet_logs 是本仓唯一「纯追加 + 按时间查 + 无每实体单调序号 + 无 FK 被引 + 年增 >100 MB」
// 全中的表（正好是 §四.3 附 L.3 的可分表判据），但既有 `zdb.EnsureWindowTable` 模板只有
// `(id INTEGER PRIMARY KEY, ts TEXT NOT NULL)` 两列，接本表 9 列 + `UNIQUE(machine,event_id)`
// 要改模板与全部查询面（query/trace/errors/stats 四条），改动面远大于本件；
// 且 `DROP TABLE` 在 `auto_vacuum=0` 下**并不还盘**（§四.3 第③条原文），
// 其「O(1)」优势在本库同样被 free page 抵消。二者都留 free page，差别只在锁粒度 ——
// 本件用 2 万行/事务把锁切成短段，正好补上范围 DELETE 唯一的实操缺点。
//
// 代价（写明白，不粉饰）：
//   · 单次删除走 `O(删掉的行 × 命中索引数)`；实测 20 万行 ≈ 数十秒量级（本件只按 2 万行/批切）；
//   · 删完文件**不变小**（只长 freelist），要还盘须停写后 `VACUUM` —— 本件**不做**，
//     由 `freelist_count` 随写入回落自证页被复用；
//   · 首次上线的 30/90 天回填是一次性大删（预演数字见交付说明），之后每小时只剩增量。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"math/rand"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ───────────────────── 口径常量（改这里 = 改策略，别散落到各处） ─────────────────────

const (
	// fleetLogsRetentionDays —— 普通行保留天数（INFO/DEBUG/未知级别）。
	fleetLogsRetentionDays = 30
	// fleetLogsErrorRetentionDays —— ERROR/WARN 保留天数（排障要回看一个季度）。
	fleetLogsErrorRetentionDays = 90
	// fleetLogsFuseHighBytes —— 保险丝触发线：活数据 > 1.5 GB 即开删。
	// 用十进制 GB（与 `df -H` / Finder 口径一致），取小不取大 = 偏保守。
	fleetLogsFuseHighBytes int64 = 1_500_000_000
	// fleetLogsFuseTargetBytes —— 保险丝目标：删到 ≤ 1.2 GB 停手（留 20% 余量，避免天天触发）。
	fleetLogsFuseTargetBytes int64 = 1_200_000_000
	// fleetLogsFuseFloorDays —— 保险丝保底：距今 < 7 天的行**任何情况都不删**（含 ERROR）。
	fleetLogsFuseFloorDays = 7
	// fleetLogsDeleteBatch —— 单事务删除行数上限（2 万行/事务）。
	fleetLogsDeleteBatch = 20_000
	// fleetLogsRetentionMaxChunks —— 单轮分批次数上限（2 万 × 500 = 1000 万行）——
	// 防止一次运行把写锁占太久；删不完的下一小时接着删（水位法天然可续）。
	fleetLogsRetentionMaxChunks = 500
	// fleetLogsRetentionInterval —— 定时周期。
	fleetLogsRetentionInterval = time.Hour
	// fleetLogsRetentionJitter —— 周期抖动 ±2 分钟（多实例/多库不同时撞点）。
	fleetLogsRetentionJitter = 2 * time.Minute
	// fleetLogsBusyTimeoutMS —— 保留动作所在连接的 busy 超时；撞上写入方时等而不是立刻失败。
	// （库级 DSN 的 busy_timeout 属另一件事，见交付说明 N1，未在本件顺带改。）
	fleetLogsBusyTimeoutMS = 5_000
)

// fleetLogsEffectiveTS —— 「哪一列算这条日志的时间」：主控收件钟优先，老行退回节点钟。
const fleetLogsEffectiveTS = "COALESCE(NULLIF(received_at, ''), ts)"

// fleetLogsTSSHAPE —— 合法时间串形状（RFC3339 前缀：`YYYY-MM-DDTHH:MM:SS`）。
// 用 GLOB 而不是 `datetime()`：① 不走函数（省一次解析/行）；② 形状不符 = 不匹配 = 不删。
const fleetLogsTSSHAPE = `[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]T[0-9][0-9]:[0-9][0-9]:[0-9][0-9]*`

// fleetLogsErrLevels —— 走 90 天档的级别（闭集，照 protocol.md 的 level 取值）。
const fleetLogsErrLevels = "'ERROR','WARN'"

// ───────────────────── 策略 / 结果 ─────────────────────

// FleetLogsRetentionPolicy — 一次保留运行的全部参数（零值不可用，走 DefaultFleetLogsRetentionPolicy）。
type FleetLogsRetentionPolicy struct {
	RetentionDays      int   // 普通行保留天数
	ErrorRetentionDays int   // ERROR/WARN 保留天数
	FuseHighBytes      int64 // 活数据触发线；<=0 ⇒ 关掉保险丝
	FuseTargetBytes    int64 // 保险丝目标
	FuseFloorDays      int   // 保险丝保底天数
	BatchSize          int   // 单事务删除行数
	MaxChunks          int   // 单轮分批上限
	DryRun             bool  // 只数不删
}

// DefaultFleetLogsRetentionPolicy — 拍板口径的默认值。
func DefaultFleetLogsRetentionPolicy() FleetLogsRetentionPolicy {
	return FleetLogsRetentionPolicy{
		RetentionDays:      fleetLogsRetentionDays,
		ErrorRetentionDays: fleetLogsErrorRetentionDays,
		FuseHighBytes:      fleetLogsFuseHighBytes,
		FuseTargetBytes:    fleetLogsFuseTargetBytes,
		FuseFloorDays:      fleetLogsFuseFloorDays,
		BatchSize:          fleetLogsDeleteBatch,
		MaxChunks:          fleetLogsRetentionMaxChunks,
	}
}

// validate — 参数自洽性（内部调用，不信任外部拼装）。
func (p FleetLogsRetentionPolicy) validate() error {
	if p.RetentionDays <= 0 {
		return fmt.Errorf("fleet_logs retention: RetentionDays 必须 > 0（得 %d）", p.RetentionDays)
	}
	if p.ErrorRetentionDays < p.RetentionDays {
		return fmt.Errorf("fleet_logs retention: ErrorRetentionDays(%d) 不得小于 RetentionDays(%d)",
			p.ErrorRetentionDays, p.RetentionDays)
	}
	if p.BatchSize <= 0 {
		return fmt.Errorf("fleet_logs retention: BatchSize 必须 > 0（得 %d）", p.BatchSize)
	}
	if p.MaxChunks <= 0 {
		return fmt.Errorf("fleet_logs retention: MaxChunks 必须 > 0（得 %d）", p.MaxChunks)
	}
	if p.FuseHighBytes > 0 && p.FuseTargetBytes >= p.FuseHighBytes {
		return fmt.Errorf("fleet_logs retention: FuseTargetBytes(%d) 必须小于 FuseHighBytes(%d)",
			p.FuseTargetBytes, p.FuseHighBytes)
	}
	if p.FuseFloorDays < 0 {
		return fmt.Errorf("fleet_logs retention: FuseFloorDays 不得为负（得 %d）", p.FuseFloorDays)
	}
	return nil
}

// FleetLogsRetentionStats — 一轮保留的结果（可直接进日志 / 指标）。
type FleetLogsRetentionStats struct {
	DryRun          bool          // 是否预演（true ⇒ 一行没删）
	FuseTriggered   bool          // 保险丝是否触发
	LiveBytesBefore int64         // 运行前活数据字节
	LiveBytesAfter  int64         // 运行后活数据字节
	TimeRowsDeleted int64         // 时间轴删掉的行
	FuseRowsDeleted int64         // 保险丝删掉的行
	DeletedRows     int64         // 合计删掉的行
	Batches         int           // 实际事务数
	Watermark       int64         // 本轮触到的最大 id（id 水位）
	ExpiredRows     int64         // 预演：到期行数（DryRun 时填）
	FuseTargetBytes int64         // 保险丝目标（便于日志直接对账）
	NormalCutoff    string        // 普通行截止时刻（UTC RFC3339）
	ErrorCutoff     string        // ERROR/WARN 截止时刻
	FloorCutoff     string        // 保险丝保底截止时刻
	Elapsed         time.Duration // 耗时
}

// ───────────────────── 主入口 ─────────────────────

// RunRetention — 跑一轮保留（幂等：没有到期行就删 0 行、事务都不开）。
//
// ctx 只控「这一轮」；now 由调用方给（测试可注入固定钟，生产传 time.Now()）。
// 失败返回 error 且**不静默**：定时器那边打日志、下一轮重试（水位法保证不会删漏/重删）。
func (s *FleetLogStore) RunRetention(ctx context.Context, now time.Time, pol FleetLogsRetentionPolicy) (FleetLogsRetentionStats, error) {
	var st FleetLogsRetentionStats
	st.DryRun = pol.DryRun
	st.FuseTargetBytes = pol.FuseTargetBytes

	if s == nil || s.db == nil {
		return st, fmt.Errorf("fleet_logs retention: 存储未初始化")
	}
	if err := pol.validate(); err != nil {
		return st, err
	}

	started := time.Now()
	normalCut := now.AddDate(0, 0, -pol.RetentionDays).UTC()
	errCut := now.AddDate(0, 0, -pol.ErrorRetentionDays).UTC()
	floorCut := now.AddDate(0, 0, -pol.FuseFloorDays).UTC()
	st.NormalCutoff = normalCut.Format(time.RFC3339)
	st.ErrorCutoff = errCut.Format(time.RFC3339)
	st.FloorCutoff = floorCut.Format(time.RFC3339)

	// 整轮钉在同一条连接上：PRAGMA busy_timeout 是**连接级**的，用连接池会漂。
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return st, fmt.Errorf("fleet_logs retention: 取连接失败: %w", err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, fmt.Sprintf("PRAGMA busy_timeout=%d", fleetLogsBusyTimeoutMS)); err != nil {
		return st, fmt.Errorf("fleet_logs retention: 设 busy_timeout 失败: %w", err)
	}

	if st.LiveBytesBefore, err = fleetLogsLiveBytes(ctx, conn); err != nil {
		return st, err
	}

	pred, predArgs := fleetLogsExpiryPredicate(normalCut, errCut)

	// 预演：只报「现在该删多少行 / 水位到哪」，一行不动（首周观察 + 交付用的预演数字）。
	if pol.DryRun {
		wm, err := fleetLogsEligibleWatermark(ctx, conn, pred, predArgs)
		if err != nil {
			return st, err
		}
		st.Watermark = wm
		n, err := fleetLogsEligibleCount(ctx, conn, 0, wm, pred, predArgs)
		if err != nil {
			return st, err
		}
		st.ExpiredRows = n
		st.LiveBytesAfter = st.LiveBytesBefore
		st.Elapsed = time.Since(started)
		return st, nil
	}

	// ① 时间轴：先删「已过保留期」的（ERROR/WARN 90 天、其余 30 天）。
	var cursor int64
	n1, err := fleetLogsPrunePhase(ctx, conn, pred, predArgs, pol.BatchSize, pol.MaxChunks, &cursor, &st, nil, nil)
	st.TimeRowsDeleted = n1
	st.DeletedRows += n1
	if err != nil {
		st.LiveBytesAfter, _ = fleetLogsLiveBytes(ctx, conn)
		st.Elapsed = time.Since(started)
		return st, err
	}

	// ② 保险丝：活数据仍 > 1.5 GB ⇒ 从最旧删到 ≤ 1.2 GB，但保底 7 天。
	live, err := fleetLogsLiveBytes(ctx, conn)
	if err != nil {
		st.LiveBytesAfter = st.LiveBytesBefore
		st.Elapsed = time.Since(started)
		return st, err
	}
	if pol.FuseHighBytes > 0 && live > pol.FuseHighBytes {
		st.FuseTriggered = true
		fusePred, fuseArgs := fleetLogsFusePredicate(floorCut)
		var fuseCursor int64 // 保险丝从最旧重新起水位（时间轴只删了更旧的一段）
		n2, ferr := fleetLogsPrunePhase(ctx, conn, fusePred, fuseArgs, pol.BatchSize, pol.MaxChunks, &fuseCursor, &st,
			func() (int64, error) { return fleetLogsLiveBytes(ctx, conn) },
			func(cur int64) bool { return cur <= pol.FuseTargetBytes })
		st.FuseRowsDeleted = n2
		st.DeletedRows += n2
		if ferr != nil {
			st.LiveBytesAfter, _ = fleetLogsLiveBytes(ctx, conn)
			st.Elapsed = time.Since(started)
			return st, ferr
		}
	}

	st.LiveBytesAfter, err = fleetLogsLiveBytes(ctx, conn)
	if err != nil {
		return st, err
	}
	st.Elapsed = time.Since(started)
	return st, nil
}

// PlanRetention — 只读预演（= RunRetention 的 DryRun 档；给 CLI/交付数字用）。
func (s *FleetLogStore) PlanRetention(ctx context.Context, now time.Time, pol FleetLogsRetentionPolicy) (FleetLogsRetentionStats, error) {
	pol.DryRun = true
	return s.RunRetention(ctx, now, pol)
}

// ───────────────────── 谓词 ─────────────────────

// fleetLogsExpiryPredicate — 时间轴的到期谓词：
//
//	shape(eff) AND ( (level ∈ {ERROR,WARN} AND eff < errCut)
//	                 OR (level ∉ {ERROR,WARN} AND eff < normalCut) )
//
// 参数顺序与占位符严格对应：errCut 先、normalCut 后。
func fleetLogsExpiryPredicate(normalCut, errCut time.Time) (string, []any) {
	e := fleetLogsEffectiveTS
	p := "(" + e + " GLOB '" + fleetLogsTSSHAPE + "'" +
		" AND ((level IN (" + fleetLogsErrLevels + ") AND " + e + " < ?)" +
		" OR (COALESCE(level, '') NOT IN (" + fleetLogsErrLevels + ") AND " + e + " < ?)))"
	return p, []any{errCut.Format(time.RFC3339), normalCut.Format(time.RFC3339)}
}

// fleetLogsFusePredicate — 保险丝谓词：**不分级别**，只看「距今 ≥ 保底天数」。
//
// 为什么不分级别：保险丝是盘满时的最后一闸。若 ERROR 也照 90 天挡住不删，
// 「ERROR 暴涨」这类最可能撑爆盘的场景就删不到目标 —— 那保险丝等于没有。
// 保底 7 天已覆盖「今天出的错还查得到」；超过 7 天的 ERROR 另有 ≤90 天的余量，
// 真要留存应靠归档（本件不做归档，见交付说明「未完成项」）。
func fleetLogsFusePredicate(floorCut time.Time) (string, []any) {
	e := fleetLogsEffectiveTS
	p := "(" + e + " GLOB '" + fleetLogsTSSHAPE + "' AND " + e + " < ?)"
	return p, []any{floorCut.Format(time.RFC3339)}
}

// ───────────────────── 分批删除 ─────────────────────

// fleetLogsShouldStop — 叫停采样：`live` / `stop` 都是**可选回调**（真 nil 语义必须保留）。
//
// 语义：任一为 nil ⇒ 不叫停、且**不采样**（省一次读盘）；两者都在时才读一次活数据字节
// 交给 `stop` 判 —— 与原先合并判据 `stop != nil && live != nil` 的行为逐字相同。
//
// 为什么拆成两枚 `if … == nil { return }` 早退、而不是一条 `a != nil && b != nil`：
// 本包的可机检 AST 守卫（chat_callback_nilguard_test.go）只认「单个回调 ⟷ nil」的守卫
// 形态（`if cb != nil { … }` 或 `if cb == nil { return }`），合并条件会被判「未判 nil」。
func fleetLogsShouldStop(live func() (int64, error), stop func(int64) bool) (bool, error) {
	if live == nil {
		return false, nil
	}
	if stop == nil {
		return false, nil
	}
	cur, err := live()
	if err != nil {
		return false, err
	}
	return stop(cur), nil
}

// fleetLogsPrunePhase — 按 id 升序分批删满足 pred 的行，直到删完 / 到达分批上限 / stop 叫停。
//
// 水位法：先取 `MAX(id) WHERE pred` 作本轮上界 wm —— 上界之上的行（id 更大、
// 但时间更旧的乱序回填）本轮不碰，下一小时再算（幂等，不会漏；宁可晚一轮）。
// 每批：取「第 batch 个 id」作上界 hi，然后 `DELETE … WHERE id > cursor AND id <= hi AND pred`
// —— 一条范围 DELETE 打掉整批，不给 SQLite 拼 2 万个占位符（会撞变量上限）。
func fleetLogsPrunePhase(
	ctx context.Context, conn *sql.Conn,
	pred string, predArgs []any,
	batch, maxChunks int, cursor *int64, st *FleetLogsRetentionStats,
	live func() (int64, error), stop func(int64) bool,
) (int64, error) {
	wm, err := fleetLogsEligibleWatermark(ctx, conn, pred, predArgs)
	if err != nil {
		return 0, err
	}
	if wm > st.Watermark {
		st.Watermark = wm
	}
	if wm <= *cursor {
		return 0, nil
	}

	var total int64
	for i := 0; i < maxChunks; i++ {
		if cursor != nil && *cursor >= wm {
			break
		}
		done, serr := fleetLogsShouldStop(live, stop)
		if serr != nil {
			return total, serr
		}
		if done {
			break
		}

		hi, herr := fleetLogsBatchUpperBound(ctx, conn, *cursor, wm, pred, predArgs, batch)
		if herr != nil {
			return total, herr
		}
		if hi <= *cursor {
			break
		}

		res, derr := conn.ExecContext(ctx,
			"DELETE FROM logs WHERE id > ? AND id <= ? AND "+pred,
			append([]any{*cursor, hi}, predArgs...)...)
		if derr != nil {
			return total, fmt.Errorf("fleet_logs retention: 删除 id(%d,%d] 失败（已删 %d 行）: %w", *cursor, hi, total, derr)
		}
		n, _ := res.RowsAffected()
		*cursor = hi
		total += n
		st.Batches++

		if hi >= wm {
			break
		}
	}
	return total, nil
}

// fleetLogsEligibleWatermark — 本轮上界：满足 pred 的最大 id（无 ⇒ 0）。
func fleetLogsEligibleWatermark(ctx context.Context, conn *sql.Conn, pred string, predArgs []any) (int64, error) {
	var wm int64
	if err := conn.QueryRowContext(ctx, "SELECT COALESCE(MAX(id), 0) FROM logs WHERE "+pred, predArgs...).Scan(&wm); err != nil {
		return 0, fmt.Errorf("fleet_logs retention: 取 id 水位失败: %w", err)
	}
	return wm, nil
}

// fleetLogsEligibleCount — [lo, hi] 内满足 pred 的行数（预演用）。
func fleetLogsEligibleCount(ctx context.Context, conn *sql.Conn, lo, hi int64, pred string, predArgs []any) (int64, error) {
	var n int64
	q := "SELECT COUNT(*) FROM logs WHERE id > ? AND id <= ? AND " + pred
	if err := conn.QueryRowContext(ctx, q, append([]any{lo, hi}, predArgs...)...).Scan(&n); err != nil {
		return 0, fmt.Errorf("fleet_logs retention: 数到期行失败: %w", err)
	}
	return n, nil
}

// fleetLogsBatchUpperBound — 本批上界：从 cursor 起第 batch 个满足 pred 的 id；
// 不足 batch 个 ⇒ 返回 wm（一批删到尾）。
func fleetLogsBatchUpperBound(ctx context.Context, conn *sql.Conn, cursor, wm int64, pred string, predArgs []any, batch int) (int64, error) {
	off := batch - 1
	if off < 0 {
		off = 0
	}
	q := "SELECT id FROM logs WHERE id > ? AND id <= ? AND " + pred + " ORDER BY id LIMIT 1 OFFSET ?"
	args := append([]any{cursor, wm}, predArgs...)
	args = append(args, off)
	var hi int64
	err := conn.QueryRowContext(ctx, q, args...).Scan(&hi)
	if errors.Is(err, sql.ErrNoRows) {
		return wm, nil
	}
	if err != nil {
		return 0, fmt.Errorf("fleet_logs retention: 取分批上界失败: %w", err)
	}
	return hi, nil
}

// fleetLogsLiveBytes — 活数据 = (page_count - freelist_count) * page_size。
//
// ★ 用「活页」而不是文件大小：`auto_vacuum=0` 下删行只把页挂进 freelist、文件不变；
// 拿文件大小判断保险丝会永远「已超线」（删了也不降）⇒ 保险丝会变成每轮全删到底。
func fleetLogsLiveBytes(ctx context.Context, conn *sql.Conn) (int64, error) {
	var pageSize, pageCount, freelist int64
	if err := conn.QueryRowContext(ctx, "PRAGMA page_size").Scan(&pageSize); err != nil {
		return 0, fmt.Errorf("fleet_logs retention: 读 page_size 失败: %w", err)
	}
	if err := conn.QueryRowContext(ctx, "PRAGMA page_count").Scan(&pageCount); err != nil {
		return 0, fmt.Errorf("fleet_logs retention: 读 page_count 失败: %w", err)
	}
	if err := conn.QueryRowContext(ctx, "PRAGMA freelist_count").Scan(&freelist); err != nil {
		return 0, fmt.Errorf("fleet_logs retention: 读 freelist_count 失败: %w", err)
	}
	if pageSize <= 0 {
		return 0, fmt.Errorf("fleet_logs retention: page_size 异常（%d）", pageSize)
	}
	live := (pageCount - freelist) * pageSize
	if live < 0 {
		live = 0
	}
	return live, nil
}

// ───────────────────── 进程内调度（启动一次 + 每小时 ±2min） ─────────────────────

var (
	// fleetLogsRetentionStartOnce —— 全进程只起一个定时器（多 Handler 实例 / 多路由共用库）。
	fleetLogsRetentionStartOnce sync.Once
	// fleetLogsRetentionStop —— 测试/优雅退出用；生产进程不关。
	fleetLogsRetentionStop = make(chan struct{})
)

// startFleetLogsRetention — 在「库首次打开」时挂上定时器：**立刻跑一次**，之后每小时 ±2 分钟。
//
// 为什么挂在 OpenFleetLogStore 而不是 main.go：`core/cmd/**` 本批由另三路在改（禁动），
// 而 `OpenFleetLogStore` 是主控进程打开这个库的**唯一入口**（`fleetLogsOpenFn` 默认值）。
// 语义上等价于「进程启动跑一次」：库在首个上报/查询到达时打开，差值毫秒级。
// 测试一律走 `openFleetLogStoreAt`（不带定时器）⇒ 测试不会被后台删行干扰。
func startFleetLogsRetention(s *FleetLogStore) {
	if s == nil || s.db == nil {
		return
	}
	sw := fleetLogsRetentionSwitchFromEnv()
	if !sw.Enabled {
		log.Printf("🧹 fleet_logs retention: ZERG_FLEET_LOGS_RETENTION=off — 不启动")
		return
	}
	if sw.DryRun {
		log.Printf("🧪 fleet_logs retention: ZERG_FLEET_LOGS_RETENTION_DRY_RUN=1 — 只观察（只报「本应删 N 行」，一行不动）")
	} else {
		log.Printf("🧹 fleet_logs retention: 开着（缺省真删 · 普通 %d 天 / ERROR %d 天 · 每小时一轮）",
			fleetLogsRetentionPolicyFromEnv().RetentionDays, fleetLogsRetentionPolicyFromEnv().ErrorRetentionDays)
	}
	fleetLogsRetentionStartOnce.Do(func() {
		go fleetLogsRetentionLoop(s)
	})
}

// fleetLogsRetentionLoop — 启动一次 + 每小时（±2 分钟抖动）。
func fleetLogsRetentionLoop(s *FleetLogStore) {
	run := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		st, ran, err := runFleetLogsRetentionOnce(ctx, s, time.Now())
		if !ran {
			return
		}
		if err != nil {
			log.Printf("⚠️ fleet_logs retention 失败（下一轮重试）: %v", err)
			return
		}
		if st.DryRun {
			log.Printf("🧪 fleet_logs retention 预演: 到期 %d 行（水位 %d）· 活数据 %d B · 普通截止 %s · ERROR 截止 %s",
				st.ExpiredRows, st.Watermark, st.LiveBytesBefore, st.NormalCutoff, st.ErrorCutoff)
			return
		}
		// 每轮都记一行（含「删 0 行」）—— 「删了多少行」要能从日志里数出来，不能沉默。
		if st.DeletedRows == 0 && !st.FuseTriggered {
			log.Printf("🧹 fleet_logs retention: 本轮删 0 行（无到期行）· 活数据 %d B · 普通截止 %s · ERROR 截止 %s",
				st.LiveBytesBefore, st.NormalCutoff, st.ErrorCutoff)
			return
		}
		log.Printf("🧹 fleet_logs retention: 删 %d 行（时间轴 %d · 保险丝 %d · %d 批 · 水位 %d）· 活数据 %d→%d B · %s",
			st.DeletedRows, st.TimeRowsDeleted, st.FuseRowsDeleted, st.Batches, st.Watermark,
			st.LiveBytesBefore, st.LiveBytesAfter, st.Elapsed.Round(time.Millisecond))
	}

	run()
	for {
		d := fleetLogsRetentionInterval + time.Duration(rand.Int63n(int64(2*fleetLogsRetentionJitter))) - fleetLogsRetentionJitter
		t := time.NewTimer(d)
		select {
		case <-fleetLogsRetentionStop:
			t.Stop()
			return
		case <-t.C:
			run()
		}
	}
}

// fleetLogsRetentionSwitch -- 两枚旋钮解析后的终态：跑不跑、真删还是只观察。
type fleetLogsRetentionSwitch struct {
	Enabled bool // false ⇒ 连预演都不跑（`ZERG_FLEET_LOGS_RETENTION=off`）
	DryRun  bool // true ⇒ 只数不删（**显式 opt-in**：`DRY_RUN=1`）
}

// fleetLogsRetentionSwitchFromEnv -- 环境闸的**唯一真源**（启动闸与每轮策略都从这里取，✗ 别各读一次 env）。
//
// 语义（缺省 = 真删；缺口 GAP-20261102-02 要的就是「库不再只涨」）：
//
//	（两枚都不设）                          ⇒ Enabled=true  DryRun=false 真删
//	`ZERG_FLEET_LOGS_RETENTION=on`          ⇒ Enabled=true  DryRun=false 真删（显式写法 · 与缺省等价）
//	`ZERG_FLEET_LOGS_RETENTION_DRY_RUN=0`   ⇒ Enabled=true  DryRun=false 真删（保留的等价写法）
//	`ZERG_FLEET_LOGS_RETENTION_DRY_RUN=1`   ⇒ Enabled=true  DryRun=true  只观察（一行不删）
//	`ZERG_FLEET_LOGS_RETENTION=off`         ⇒ Enabled=false —             整只关掉（连预演都不跑）
//
// 冲突裁决两条，都朝「宁可少删」：`off` 压倒一切（哪怕同时 `DRY_RUN=0`）；
// `DRY_RUN=1|true` 压过 `=on`（写了真删又写了观察 ⇒ 观察）。
func fleetLogsRetentionSwitchFromEnv() fleetLogsRetentionSwitch {
	on := strings.ToLower(strings.TrimSpace(os.Getenv("ZERG_FLEET_LOGS_RETENTION")))
	dry := strings.ToLower(strings.TrimSpace(os.Getenv("ZERG_FLEET_LOGS_RETENTION_DRY_RUN")))

	if on == "off" {
		return fleetLogsRetentionSwitch{Enabled: false, DryRun: true}
	}
	observOnly := dry == "1" || dry == "true"
	return fleetLogsRetentionSwitch{Enabled: true, DryRun: observOnly}
}

// fleetLogsRetentionDaysFromEnv -- 保留天数覆盖（缺省 30/90）：非正整数 ⇒ 退回缺省并打日志。
func fleetLogsRetentionDaysFromEnv(key string, def int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		log.Printf("⚠️ fleet_logs retention: %s=%q 非法（须正整数），退回缺省 %d 天", key, raw, def)
		return def
	}
	return n
}

// fleetLogsRetentionPolicyFromEnv -- 默认口径 + 运维环境闸（DryRun 由 switch 定，缺省 false = 真删）。
//
// 天数覆盖后仍须自洽：ERROR 期 < 普通期 ⇒ 抬到普通期（宁可多留，✗ 不让配置手误把 ERROR 提前删掉）。
func fleetLogsRetentionPolicyFromEnv() FleetLogsRetentionPolicy {
	pol := DefaultFleetLogsRetentionPolicy()
	pol.DryRun = fleetLogsRetentionSwitchFromEnv().DryRun
	pol.RetentionDays = fleetLogsRetentionDaysFromEnv("ZERG_FLEET_LOGS_RETENTION_DAYS", pol.RetentionDays)
	pol.ErrorRetentionDays = fleetLogsRetentionDaysFromEnv("ZERG_FLEET_LOGS_RETENTION_ERROR_DAYS", pol.ErrorRetentionDays)
	if pol.ErrorRetentionDays < pol.RetentionDays {
		log.Printf("⚠️ fleet_logs retention: ERROR 保留期(%d 天) 小于普通期(%d 天)，按 %d 天跑",
			pol.ErrorRetentionDays, pol.RetentionDays, pol.RetentionDays)
		pol.ErrorRetentionDays = pol.RetentionDays
	}
	return pol
}

// runFleetLogsRetentionOnce — 按环境闸跑一轮（生产循环与判据件共用这一个入口）。
//
// ran=false ⇒ 闸关着：一行没动，连库都没碰（统计零值，DryRun 报闸的意图）。
func runFleetLogsRetentionOnce(ctx context.Context, s *FleetLogStore, now time.Time) (FleetLogsRetentionStats, bool, error) {
	sw := fleetLogsRetentionSwitchFromEnv()
	if !sw.Enabled {
		return FleetLogsRetentionStats{DryRun: sw.DryRun}, false, nil
	}
	st, err := s.RunRetention(ctx, now, fleetLogsRetentionPolicyFromEnv())
	return st, true, err
}

// stopFleetLogsRetentionLoop — 只给测试/优雅退出用（幂等关闭）。
func stopFleetLogsRetentionLoop() {
	select {
	case <-fleetLogsRetentionStop:
	default:
		close(fleetLogsRetentionStop)
	}
}
