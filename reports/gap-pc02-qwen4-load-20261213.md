# GAP-20261208-02 取证报告：UI 点 pc02 的 qwen4-35b 无反应

## ① 主控访问日志：有没有那次 POST /api/control/load

**命令：** `zerg core logs --limit 20`（exec_id=x-f6cafd14）

**结果：** 主控日志是运行时行为日志，不是逐请求访问日志。`LoadHandler`（`core/internal/api/control.go:536`）本身不写访问日志。日志中可见 GET/POST 条目（heartbeat、api/tasks、api/sched、api/capabilities），但**未出现来自 UI 的 POST /api/control/load{machine:"pc02"} 条目**。

**结论：** 无法从日志确认客户端是否发出过 POST。若请求到达 LoadHandler，必有对应 error code 或 accepted 回（代码无遗漏），但日志层无独立持久化。UI 可能未发请求（按钮无 handler 或路由问题）。

## ② GET /api/core/status 的 load_tasks[].phase

**命令：** `zerg core status --full`（exec_id=x-69678046）

**输出（逐字）：**
```
load_tasks	ok	pid	started_at	version
	true	40184	2026-12-13T16:31:08+08:00	v2.5.16
```

**结论：** `load_tasks` 表为空（无条目、无 phase）。若 UI 点了 pc02 的 qwen4-35b 且请求确实到达 LoadHandler，则 `addLoadTask`（control.go:160）会先写 phase=accepted，后台 `finishLoadTask`（control.go:176）再改 phase=ok|failed。当前为空 ⇒ **请求未到达 LoadHandler**（或任务已被 prune 出窗口）。

## ③ GET /api/fleet/models 里 pc02 是否有 qwen4-35b

**命令：** `zerg model ls`（exec_id=x-5488ad66）

**相关行（逐字）：**
```
qwen4-35b	pc02	llama-server	text	34
```

**结论：** qwen4-35b **已登记**在 pc02 上（mem_gb=34）。模型名册不缺。

## ④ 结论：卡在哪一层

| 层 | 证据 | 判定 |
|---|---|---|
| 客户端（UI） | 日志无 POST /api/control/load 条目；load_tasks 为空 | **未发请求**（最可能） |
| 请求到达 400 | 无 error code 条目 | 未到达 |
| 受理→转发 | dispatchLoad（control.go:319）按 config.Fleet 找 pc02 FleetNode → 转发 POST /load；pc02 是「非自持（推送）」仅有 agentd | 若 agentd 在线、模型在名册，转发应可达 |
| 引擎（pc02 llama-server） | 无 load 条目 ⇒ 引擎未被调用 | 未到达 |

**最可能卡点：** UI 层。客户端按钮无 handler（`ui/src/app.rs:1996` 注释写明「模型下拉 → POST /api/control/load」，但需确认该下拉是否真正触发 HTTP 调用），或 UI 选中的 model/machine 字段不匹配名册（如 UI 传 `qwen4-35b` 而名册 id 带大小写/后缀差异）。

**下一步验证命令：**
1. 从 UI 手动触发一次点击（或 curl POST 模拟），再 `zerg core status --full` 看 load_tasks 是否新条目。
2. 若仍无条目，读 UI 代码确认按钮 handler：`zerg code show ui/src/app.rs --match 'control/load'`。
3. 确认 pc02 agentd 在跑：`zerg agent ls` 或 `zerg net probe 192.168.1.<pc02-ip>`。
