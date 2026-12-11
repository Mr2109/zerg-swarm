// budget.go — 对话时间预算闸的轮次耗时估计器
//
// 算法出处：RFC 6298 (Computing TCP's Retransmission Timer) §2。
// 这不是自创：α=1/8、β=1/4、K=4 全是该 RFC 的标准值。
//
// 为什么用 SRTT 而不是分位数：
//   - n=1 就能用（(2.2) 首次测量 ⇒ SRTT=R, RTTVAR=R/2），没有冷启动空窗；
//   - 有数学上界（SRTT + 4*RTTVAR ≈ 3σ），而「取历史最大值」只是历史最高点、无统计含义；
//   - 每轮自动校准，一次异常慢轮只影响一个 α，不会被永久记住。
//
// 已知边界（设计稿 §4.5）：本估计器只用于「判断还能不能再开一轮」，
// 不能约束「当前这一轮本身」跑多久 —— 那是 RoundTimeoutFor 的职责。
package loopcore

import "time"

// budgetState —— 一趟 Run 的轮次耗时估计器（局部变量，不落库、不跨会话）。
type budgetState struct {
	prior   time.Duration // 先验值：尚无样本时用它（对应 RFC 6298 (2.1) 的 initial RTO）
	srtt    time.Duration // smoothed RTT：平滑后的轮次耗时
	rttvar  time.Duration // RTT variance：均值偏差（注意是 mean deviation，不是标准差）
	samples int           // 已观察的轮次数
}

// newBudgetState 构造。prior <= 0 ⇒ 返回 nil（闸不启用）。
//
// ★ nil 是「不启用」的信号：调用方拿到 nil 就不该做任何判断。
func newBudgetState(prior time.Duration) *budgetState {
	if prior <= 0 {
		return nil
	}
	return &budgetState{prior: prior}
}

// estimate 返回本轮预估耗时。nil 接收者返回 0（= 闸不启用）。
//
// 公式：est = SRTT + 4*RTTVAR，再夹到 >= prior（对应 RFC 6298 (2.4) 的下限保护）。
func (b *budgetState) estimate() time.Duration {
	if b == nil {
		return 0
	}
	if b.samples == 0 {
		return b.prior
	}
	est := b.srtt + 4*b.rttvar
	if est < b.prior {
		est = b.prior
	}
	return est
}

// observe 记录一轮的实际耗时。
//
// ★★ 顺序陷阱（RFC 6298 (2.3) 逐字要求）：
//
//	"The value of SRTT used in the update to RTTVAR is its value
//	 before updating SRTT itself using the second assignment."
//
// 即：**RTTVAR 必须用「更新前的 SRTT」算**。写反会得到不同的数（budget_test.go
// 的 TestBudgetOrderTrap 钉着这一条）。
func (b *budgetState) observe(actual time.Duration) {
	if b == nil {
		return
	}
	if b.samples == 0 {
		// (2.2) 首次测量：SRTT = R, RTTVAR = R/2
		b.srtt = actual
		b.rttvar = actual / 2
	} else {
		// (2.3) 后续测量：RTTVAR <- (1-β)*RTTVAR + β*|SRTT_old - R'|，β = 1/4
		b.rttvar = (b.rttvar*3 + absDuration(b.srtt-actual)) / 4
		// SRTT <- (1-α)*SRTT + α*R'，α = 1/8
		b.srtt = (b.srtt*7 + actual) / 8
	}
	b.samples++
}

// absDuration 返回 d 的绝对值。
//
// 自己写而不是引 math：time.Duration 是 int64，用整数运算避免浮点误差。
func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}
