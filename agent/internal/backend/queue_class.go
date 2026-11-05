// queue_class.go —— 队列的**档位序**（queue-class：interactive > cocoon > batch）。
//
// 为什么落在这儿（子端等待队列）而不是主控：引擎侧做不了请求级优先（一个 worker 一次只吃
// 一件），所以「谁先出队」唯一有意义的落点就是这条队列；主控只负责把**令牌档**带下来
// （签发时冻结，见 core/internal/api/token_class.go）。
//
// 口径与主控 core/internal/prioqueue **同一份实现**（shared/prio）：
//   - 高档先出队；同档按入队序号（稳定 FIFO，不许出现「同档乱序」）；
//   - 空 class ⇒ cocoon（Q-F），未知字面量由入站面拒（本源不猜）。
//
// ★ 本单只做**档位序**：老化 30 s / 保留位 N=4（queue-aging）是另一单，不在本文件。
//
//	在那条落地之前，「高档持续灌入 ⇒ 低档等待变长」是已知且**显式**的行为（不装作已解决）。
package backend

// outranks —— a 是否应排在 b 之前：档位高者先；同档按入队序号
// （seq 单调递增到 uint64 上限，生产不可能回绕；判序因此是**全序**，不依赖切片位置）。
func outranks(a, b qReq) bool {
	if wa, wb := a.class.Weight(), b.class.Weight(); wa != wb {
		return wa > wb
	}
	return a.seq < b.seq
}

// bestIndexLocked —— 服务序的第 0 名（调用方必须持 q.mu）。队空 ⇒ -1。
func (q *p2Queue) bestIndexLocked() int {
	best := -1
	for i := range q.items {
		if best < 0 || outranks(q.items[i], q.items[best]) {
			best = i
		}
	}
	return best
}
