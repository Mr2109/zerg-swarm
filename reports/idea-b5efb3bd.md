# idea-意见#b5efb3bd · 锁前校验，防某模型候选全落冷启池

## 1 意见原文

> 建议3：锁前校验，防某模型候选全落冷启池。

## 2 代码落点

- `core/internal/gateway/model_locks.go:71` — `lockAllowsAt(path, model, host)`：仅检查 host 的锁是否匹配 model（`modellock.Lookup(t, host)`），不校验该 host 对 model 是否驻留（resident）。
- `core/internal/gateway/gateway.go:1542` — 路由候选循环中 `lockAllows(model, candidate.Host)` 通过后，候选进入后续评估（熔断、心跳、能力门槛），最终选出 `best`。
- `core/internal/gateway/gateway.go:1778` — 若 `evOf[best.Host] != evResident`，触发 `coldStartFn`。若冷启失败，回退循环（行 1786-1799）再查 `evOf[c.Host] != evResident` 但此时所有候选都非 resident ⇒ 回退也找不到 ⇒ 整发失败。

## 3 是否成立

**成立**（代码层面确实无此校验）。依据：

- `lockAllowsAt`（model_locks.go:71-81）是纯锁表判定，不涉及驻留状态；调用点（gateway.go:1542）不附加 `evResident` 检查。
- 当某 model 的全部候选都通过 `lockAllows`（未锁或锁到该 model），但无一台 `evResident` 时，每次请求都会走 `coldStartFn`（gateway.go:1779），且冷启失败后回退循环（1786-1796）也找不到 resident 候选 ⇒ 整发 500/502。
- 现有告警 `noteRouteAlert("no_candidate", ...)`（gateway.go:1760）只在**所有候选被锁过滤掉**时触发，不覆盖"全部通过锁但全冷"的情形。

## 4 可跑判据

```bash
zerg gate check check-model-locks-residency
```

该闸不存在（当前 `zerg gate find model-locks` 无此条目），但可手动复现：构造一个单候选 model，该候选通过 `lockAllows`（未锁）但 `evOf[host] != evResident`，路由时必定进入 `coldStartFn` 路径且无法回退到 resident——证明"全落冷启池"在现行代码下无前置拦截。

## 5 补充说明

此意见属于"成立但当前无对应机制"——即系统确实存在这条路径，但设计意图中是否要加校验取决于 Mr2109 拍板：是否认为"全冷候选 ⇒ 每次触发冷启"是可接受行为（靠 `coldStartFn` 有界等待兜底），还是认为应在 `lockAllows` 通过后加一道 residency 预检（类似 `evKeep` 在 1535 的位置），提前发出明确告警或拒绝。

