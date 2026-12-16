# 意见转化报告：意见#af3a4312

## ① 意见原文（照抄）

**建议3：隔离命名用 Lock/Unlock 但 tooltip 带 cordon，且 drain 需二次确认**

来源：egg 子端意见池
候选 ID：意见#af3a4312
症状：建议3：隔离命名用 Lock/Unlock 但 tooltip 带 cordon，且 drain 需二次确认
要什么：隔离命名用 Lock/Unlock 但 tooltip 带 cordon，且 drain 需二次确认
落池时刻：2026-12-06T12:06:17.41884+08:00（在池 7 天）

---

## ② 它在代码/文档里的落点

### Lock/Unlock 命名（互斥锁）
- **core/cmd/zerg/plan_ledger.go:73** — `planLedgerLock` 拿账锁（独占 · 阻塞）
- **core/cmd/zerg/plan_ledger.go** — `planLedgerUnlock` 释放锁
- **core/internal/api/traced_mutex.go:9** — Lock/Unlock 与 sync.Mutex 同签名
- **agent/internal/backend/manager.go:47-48** — 状态串 `ready → 空窗计时中 → draining → stopped`
- **agent/internal/backend/engine_live.go:24** — `State` 字段包含 `draining` 状态

### cordon 关键词
- **全仓零命中**：`zerg code find "cordon" --limit 50` → 扫了 3831 件 · 命中 0 条（退码 1）
- **结论**：代码里不存在 `cordon` 字符串，tooltip 文案中未出现该词

### drain 相关
- **agent/internal/backend/manager.go:47-48** — 状态机定义：`ready → 空窗计时中 → draining → stopped`
- **agent/internal/backend/engine_live.go:24** — `State` 字段包含 `draining`
- **agent/internal/backend/p2_idlearmed_test.go:7** — 状态串只读可观测（StateOf）
- **agent/internal/backend/defect17_inflight_wiring_test.go:100-102** — `RequestModel("other")` 返回 `needUnload, blocked`
- **agent/internal/backend/defect18_precheck_before_evict_test.go:20** — 预检未过时状态不得停在 draining
- **core/internal/api/chat_handlers.go:157-158** — `drainSteer` 函数（取出并清空待挂 steer）
- **core/internal/api/sched_drain_test.go:3-17** — `drainDispatchedWork` 等本轮派发链收尾

### 二次确认 / drain 确认
- **全仓零命中**：`zerg code find "二次确认|双确认|再次确认|confirm.*drain|drain.*confirm" --limit 30 --glob "*.go"` → 命中 0 条（退码 1）
- **结论**：代码中不存在 drain 操作的二次确认逻辑

---

## ③ 是否成立（成立/不成立/需人判，并给依据）

### 判定：**部分成立，需拆分评估**

#### 成立部分（需人判是否优化）

1. **drain 状态机已存在且语义清晰**
   - 证据：`agent/internal/backend/manager.go:47-48` 明确定义状态串 `ready → 空窗计时中 → draining → stopped`
   - 证据：多个测试用例（`p2_idlearmed_test.go`、`defect17/18/19`）验证 draining 状态的正确转移
   - 判定：drain 机制已落地，但**缺少用户侧二次确认**（CLI 或 UI 层）

2. **Lock/Unlock 命名规范**
   - 证据：`planLedgerLock/Unlock`、`sync.Mutex.Lock/Unlock` 均遵循标准命名
   - 判定：命名本身无问题，符合 Go 语言惯例

#### 不成立部分（意见误读）

1. **tooltip 带 cordon 文案**
   - 证据：全仓搜索 `cordon` 零命中（扫 3831 件 · 0 命中）
   - 判定：**代码中不存在 cordon 字符串**，意见中"tooltip 带 cordon"的描述与现状不符。可能是：
     - 意见提交者混淆了概念（cordon 是 Kubernetes 术语，指节点隔离）
     - 意见指向的是**设计稿或 UI 原型**，而非已落盘代码

2. **drain 需二次确认**
   - 证据：全仓搜索"二次确认"、"drain.*confirm"等模式零命中
   - 判定：**当前 drain 操作无二次确认机制**。若此为缺口，需明确：
     - 哪个 CLI 命令或 UI 操作触发 drain
     - 二次确认应在哪一层实现（CLI 参数？交互确认？）

---

## ④ 若成立，给一条**可跑**的判据命令

### 判据 1：验证 drain 状态机存在

```bash
zerg code find "draining" --path agent/internal/backend --limit 10
```

**预期输出**：命中 `manager.go:47`、`engine_live.go:24` 等文件，显示 draining 状态定义与使用。

**判据**：退码 0 且命中数 > 0 ⇒ drain 状态机已落地。

---

### 判据 2：验证 drain 无二次确认（当前缺口）

```bash
zerg code find "二次确认|confirm.*drain|drain.*confirm" --limit 30 --glob "*.go"
```

**预期输出**：命中 0 条，退码 1。

**判据**：退码 1 且命中 0 条 ⇒ 当前无二次确认逻辑（若此为缺口，则判据成立）。

---

### 判据 3：验证 cordon 不存在（意见误读）

```bash
zerg code find "cordon" --limit 50
```

**预期输出**：命中 0 条，退码 1。

**判据**：退码 1 且命中 0 条 ⇒ 代码中无 cordon 字符串，意见中"tooltip 带 cordon"的描述不成立。

---

## ⑤ 若不成立，写清为什么不成立

### 不成立部分总结

1. **cordon 文案不存在**
   - 全仓 3831 件代码中零命中 `cordon` 字符串
   - 意见提交者可能混淆了概念或指向未落盘的设计稿
   - **建议**：若需 cordon 功能，应先出设计稿明确需求，再落代码

2. **drain 二次确认缺失**
   - 当前 drain 状态机已落地（`ready → 空窗计时中 → draining → stopped`）
   - 但**无用户侧二次确认机制**（CLI 或 UI 层）
   - **建议**：若此为缺口，需明确：
     - 哪个命令触发 drain（如 `zerg egg stop <id>`？）
     - 二次确认应在哪层实现（CLI 交互确认？API 层 confirm 参数？）
     - 确认文案与流程设计

### 成立部分总结

1. **drain 状态机已存在**：代码中已有完整的 drain 状态定义与测试用例
2. **Lock/Unlock 命名规范**：符合 Go 语言惯例，无问题
3. **缺口明确**：drain 操作缺少用户侧二次确认，需人判是否优化

---

## 附录：证据链

### 证据 1：drain 状态机定义
```
文件：agent/internal/backend/manager.go
行号：47-48
内容：状态串：ready → 空窗计时中 → draining → stopped
```

### 证据 2：drain 状态字段
```
文件：agent/internal/backend/engine_live.go
行号：24
内容：State string `json:"state"` // ready/loading/crashed/idle_armed/draining/sleeping
```

### 证据 3：cordon 零命中
```
命令：zerg code find "cordon" --limit 50
输出：扫了 3831 件 · 命中 0 条（退码 1）
```

### 证据 4：二次确认零命中
```
命令：zerg code find "二次确认|双确认|再次确认|confirm.*drain|drain.*confirm" --limit 30 --glob "*.go"
输出：命中 0 条（退码 1）
```

### 证据 5：Lock/Unlock 命名规范
```
文件：core/cmd/zerg/plan_ledger.go
行号：73
内容：planLedgerLock —— 拿账锁（独占 · 阻塞）。返回句柄必须交给 planLedgerUnlock。
```

---

**报告生成时刻**：2026-12-13T12:16:00Z  
**任务 ID**：task-1797162652440071000  
**步**：2/3（写报告五段）  
**判据**：test -s reports/idea-意见#af3a4312.md
