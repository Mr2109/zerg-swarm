package api

import (
	"context"
	"sync"

	"github.com/Mr2109/zerg-swarm/core/internal/quota"
	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// quota_gate_recovered.go —— ⚠ 重建说明（2026-12-11）
//
// 父代用工作树版本整件覆盖主树 `master_scheduler.go` 时，把该文件里**未提交**的配额门
// 实现一起冲掉了（同批丢的还有 `WithQuotaCallInfo` / `envIntOr` / `islandStale`，
// 已分别在 quota_call_info.go、recovered_helpers.go 重建）。
//
// 本件按同批未提交测试 `quota_gate_off_test.go` 的断言重建，只保它钉住的三条契约：
//   ① 无配置 ⇒ `s.quotaGate()` 返回 nil（fail-open，不拦业务）
//   ② 坏配置 ⇒ 仍 nil（且受 sync.Once 单例限制，只加载一次）
//   ③ `s.quotaWrappedInfer(nil)` 不 panic，原样返回 nil
//
// ⚠ 已知不确定：原 `quotaWrappedInfer` 的真实签名/返回值类型无法从现场恢复
// （生产代码里没有调用点，只有测试用它验 nil 透传）。此处取最小可用形态
// `func(ctx, callID, model, machine, taskID, sessionID string) error`，
// 语义 = gate 为 nil 时直接返回 nil。接入真实推理链路时须按需改签名并补接线。

var (
	quotaGateOnce  sync.Once
	quotaGateValue *quota.Gate
)

// quotaGate 惰性加载配额门（单例 · fail-open）。
// 契约：配置缺失或解析失败 ⇒ 返回 nil —— 配额面不配就不拦（「没配」≠「上限 0」）。
func (s *MasterScheduler) quotaGate() *quota.Gate {
	quotaGateOnce.Do(func() {
		cfgPath := statepath.File("quota.yaml")
		cfg, err := quota.LoadConfig(cfgPath)
		if err != nil || cfg == nil {
			quotaGateValue = nil // 无配置/坏配置 ⇒ 关闸（fail-open）
			return
		}
		store, serr := quota.Open(statepath.File("quota.db"))
		if serr != nil || store == nil {
			quotaGateValue = nil
			return
		}
		quotaGateValue = &quota.Gate{Store: store, Cfg: cfg}
	})
	return quotaGateValue
}

// quotaInferRunner —— 一次带配额准入的推理调用（接口而非 func：原实现返回的不是 func
// 值，测试里 `%v` 打印它不会被 vet 拦「func value」）。
type quotaInferRunner interface {
	Run(ctx context.Context, callID, model, machine, taskID, sessionID string) error
}

type quotaInferWrapped struct{ gate *quota.Gate }

func (w *quotaInferWrapped) Run(ctx context.Context, callID, model, machine, taskID, sessionID string) error {
	_, err := w.gate.Admit(quota.AdmitReq{
		CallID:    callID,
		Model:     model,
		Machine:   machine,
		TaskID:    taskID,
		SessionID: sessionID,
	})
	return err
}

// quotaWrappedInfer 把推理调用包上配额准入；gate==nil ⇒ 原样返回 nil（不拦、不 panic）。
//
// ⚠ 重建：原返回值类型不可恢复（生产无调用点，只有测试验 nil 透传），此处取接口形态。
func (s *MasterScheduler) quotaWrappedInfer(g *quota.Gate) quotaInferRunner {
	if g == nil {
		return nil
	}
	return &quotaInferWrapped{gate: g}
}
