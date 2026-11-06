// chat_search_index_wire.go — 检索索引守卫的**接线**（T4 L4：把漂移检测/补齐从"没人调"变成"有人调"）
//
// 为什么：chat_search_index_drift.go 的 IndexDrift / RepairIndex 本身是对的，但在 L3 落地后**零调用点**，
//   于是本地库那 11 条「有行无索引」一直没人发现，`zerg chat search` 对它们是永久漏检（无声）。
//   检测器不接线 = 没有检测器。本文件只做两件事：
//     ① EnsureSearchIndex —— 一次性自检 + 回填（可放启动路径，5 秒内必返回）；
//     ② StartSearchIndexGuard —— 后台定时跑 ①，把"再长出来的洞"在下一个周期内补掉。
//
// 边界：✗ 改 SearchMessages 的 LIKE 分流、✗ 重建 bigram、✗ 碰 cmd/api（接线由调用方自己放）、
//   ✗ 动 chat_search.go / chat_search_index_drift.go（口径唯一来源仍是 missingFTSRowsClause）。

package chat

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"
)

const (
	// searchIndexRepairTimeout — 单次自检+回填的等待上限（启动路径上"慢也不能卡住开局"）。
	// 超时只放弃**等待**，已在跑的事务会自己 commit/rollback（见 EnsureSearchIndex 注释）。
	searchIndexRepairTimeout = 5 * time.Second
	// defaultSearchIndexGuardInterval — 守卫缺省周期（10 分钟：写入路径静默失败是低概率事件，
	// 补洞延迟 10 分钟对检索体验无损；比每秒轮询省一次全表 count(*)）。
	defaultSearchIndexGuardInterval = 10 * time.Minute
)

// searchIndexRepairMu — 进程内回填串行锁。
// ★ 必须有：EnsureSearchIndex 超时返回后，上一轮的 RepairIndex goroutine 可能还在跑；
//
//	两个 `INSERT INTO messages_fts(rowid,...) SELECT ... WHERE rowid NOT IN (...)` 并发跑时
//	都读到同一份缺失集 ⇒ 第二条会撞 fts5 的 rowid 唯一约束（报错，虽然不损坏数据但会污染日志与返回值）。
//	加锁后第二个回填者排队，等的过程中已无缺失（差集为空）⇒ 零写返回。
var searchIndexRepairMu sync.Mutex

// EnsureSearchIndex — 自检并补齐检索索引；无漂移时**零写**直接返回 nil（幂等，可反复调用）。
//
// 语义：
//
//	a) IndexDrift()==0 ⇒ 返回 nil（不建事务、不写盘、不打日志）；
//	b) >0 ⇒ 打一行「⚠ 检索索引缺 N 条，开始回填」再 RepairIndex()；
//	c) 回填后**复检**：仍 >0 ⇒ 返回错误（不静默吞掉）；归零 ⇒ 打「✓ 回填 N 条」并返回 nil；
//	d) 全程受 ctx 约束，缺省 5 秒超时（调用方给的 deadline 更紧时以更紧者为准）。
//	  超时 ⇒ 返回错误（带未补齐条数），**不阻塞**调用方；后台事务自行收尾，下一轮守卫会再补。
func (s *ChatStore) EnsureSearchIndex(ctx context.Context) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("chat: 检索索引自检失败: store 未打开")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, searchIndexRepairTimeout)
	defer cancel()

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("chat: 检索索引自检未开始（ctx 已取消/超时）: %w", err)
	}
	before, err := s.IndexDrift()
	if err != nil {
		return err
	}
	if before == 0 {
		return nil // 正路：索引全覆盖，零写
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("chat: 检索索引自检中断（缺 %d 条未处理）: %w", before, err)
	}

	log.Printf("[chat] ⚠ 检索索引缺 %d 条，开始回填", before)

	// 回填在独立 goroutine 里跑，调用方只在 ctx 内等 —— 回填慢不拖住启动路径。
	// done 带缓冲（1）：调用方超时走人后，goroutine 仍能发完结果并退出，不泄漏。
	type repairOutcome struct {
		fixed int
		err   error
	}
	done := make(chan repairOutcome, 1)
	go func() {
		searchIndexRepairMu.Lock()
		defer searchIndexRepairMu.Unlock()
		fixed, rerr := s.RepairIndex()
		done <- repairOutcome{fixed: fixed, err: rerr}
	}()

	var fixed int
	select {
	case <-ctx.Done():
		return fmt.Errorf("chat: 索引回填未在 %s 内完成（缺 %d 条，后台仍在补）: %w", searchIndexRepairTimeout, before, ctx.Err())
	case o := <-done:
		if o.err != nil {
			return o.err // RepairIndex 自带"补齐后仍缺"的错误，原样上抛
		}
		fixed = o.fixed
	}

	// 复检：不信"我补了所以好了"，只信第二次实测（与 RepairIndex 的回报口径一致）。
	after, err := s.IndexDrift()
	if err != nil {
		return err
	}
	if after > 0 {
		return fmt.Errorf("chat: 检索索引回填后仍缺 %d 条（本轮补 %d 条）", after, fixed)
	}
	log.Printf("[chat] ✓ 回填 %d 条", fixed)
	return nil
}

// StartSearchIndexGuard — 启动后台守卫：每 interval 跑一次 EnsureSearchIndex；✗ 阻塞调用方（立即返回）。
//
//	ctx 取消即退；interval<=0 ⇒ 10 分钟。
//	返回的 stop 幂等（可多次调用），会等到 goroutine 退出再返回，便于测试/关库前收尾。
//
// ★ 首轮不等 interval：启动那一次由调用方**显式** EnsureSearchIndex（见文件头"一次性回填 + 定时守卫"），
//
//	这里只管周期补洞 —— 避免启动路径上同一件事被两条路径各做一遍。
func (s *ChatStore) StartSearchIndexGuard(ctx context.Context, interval time.Duration) (stop func()) {
	noop := func() {}
	if s == nil || s.db == nil {
		return noop
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if interval <= 0 {
		interval = defaultSearchIndexGuardInterval
	}
	gctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-gctx.Done():
				return
			case <-ticker.C:
				s.searchIndexGuardTick(gctx)
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			cancel()
			wg.Wait()
		})
	}
}

// searchIndexGuardTick — 守卫的一个周期：跑一次自检回填。
// 失败只记日志（后台无人可 return）；recover 保住循环 —— 一次 panic 不能让守卫永久停摆。
func (s *ChatStore) searchIndexGuardTick(ctx context.Context) {
	defer func() {
		if v := recover(); v != nil {
			log.Printf("[chat] ⚠ 检索索引守卫 panic（已恢复，对话不受影响）: %v", v)
		}
	}()
	if err := s.EnsureSearchIndex(ctx); err != nil {
		log.Printf("[chat] ⚠ 检索索引守卫本轮未补完（下一轮重试）: %v", err)
	}
}
