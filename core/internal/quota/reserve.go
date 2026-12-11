package quota

import "sync"

// ReserveReq 预占准入请求。Limit==0 表示不限（只记账，不做上限判定）。
// ExpiresAt 由调用方给；Reserve 不校验其有效性。
type ReserveReq struct {
	CallID, Tier, OwnerPID, OwnerSession string
	WindowStart, Estimate, Limit         int64 // Limit==0 表示不限
	ExpiresAt                            int64 // 由调用方给；Reserve 不校验
}

// ReserveResult 预占判定结果。
type ReserveResult struct {
	OK    bool
	Used  int64  // 判定时的已用量（含本请求之前的活跃 hold）
	Cause string // OK=false 时："limit_exceeded" / "busy"
}

// reserveLocks 是包级 Store→互斥 映射。Reserve 的「读 Used→判定→插 hold」
// 全程持同一把锁，保证并发安全；不改 store.go（Store 上不加字段）。
var (
	reserveMu    sync.Mutex
	reserveLocks = make(map[*Store]*sync.Mutex)
)

// storeReserveLock 返回（并按需创建）该 Store 专属的 Reserve 互斥锁。
func storeReserveLock(s *Store) *sync.Mutex {
	reserveMu.Lock()
	defer reserveMu.Unlock()
	mu, ok := reserveLocks[s]
	if !ok {
		mu = &sync.Mutex{}
		reserveLocks[s] = mu
	}
	return mu
}

// Reserve 预占准入（CAS）：
//   - Limit==0 ⇒ 直接 InsertHold 成功（0=不限，只记账）；
//   - 否则 Used(tier,windowStart)+Estimate > Limit ⇒ {OK:false, Cause:"limit_exceeded"}，不插 hold；
//   - 否则 InsertHold 成功 ⇒ {OK:true, Used:used}。
//
// 「读 Used→判定→插 hold」在同一把包内互斥下完成，保证并发安全。
func (s *Store) Reserve(req ReserveReq) (ReserveResult, error) {
	mu := storeReserveLock(s)
	mu.Lock()
	defer mu.Unlock()

	if req.Limit == 0 {
		if err := s.InsertHold(req.CallID, req.OwnerPID, req.OwnerSession, req.Tier, req.WindowStart, req.Estimate, req.ExpiresAt); err != nil {
			return ReserveResult{}, err
		}
		return ReserveResult{OK: true}, nil
	}

	used, err := s.Used(req.Tier, req.WindowStart)
	if err != nil {
		return ReserveResult{}, err
	}
	if used+req.Estimate > req.Limit {
		return ReserveResult{OK: false, Used: used, Cause: "limit_exceeded"}, nil
	}
	if err := s.InsertHold(req.CallID, req.OwnerPID, req.OwnerSession, req.Tier, req.WindowStart, req.Estimate, req.ExpiresAt); err != nil {
		return ReserveResult{}, err
	}
	return ReserveResult{OK: true, Used: used}, nil
}
