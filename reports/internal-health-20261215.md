# 内部健康检查报告 — 2026-12-15

## 结论

| 检查项 | 命令 | rc | 状态 |
|--------|------|----|------|
| 编译 | `cd core && go build ./...` | 0 | ✅ 通过 |
| 任务审计五格 | `zerg task audit task-1797268814728546000` | 0 | ✅ 五格可读（③ 无 report.md、④ 工作树干净，属本步前状态） |
| 兼容清单闸 | `zerg gate check check-compat-manifest` | 1 | ❌ 1 类问题（R4 状态文件未登记） |

## 唯一失败项

**R4 状态文件未登记**：`zerg-cli-gaps.jsonl`（被 `core/internal/api/gaps.go` 引用）未列入 `core/internal/compat/compat.json` 的 entries 或 excluded。
门禁原文：`❌ R4 状态文件已登记（代码→清单）：状态文件 'zerg-cli-gaps.jsonl' … 未登记`；清单条目 14 · 明确不登记 31 · schema 1。

处置建议：补登记（非删——按「面对缺失默认补齐保留」原则），写进 compat.json 的 entries 并带 schema 版本，或进 excluded 并给理由。

## 已消除的历史项

上一轮（task 早前跑批）报的 `cmd/zerg/family_cocoon_app.go` 三处编译错误（`"os" imported and not used`、`inv.flagJSON undefined` ×2）本轮**已不存在**：当前盘上该文件无 `flagJSON` 引用、无 `os` 导入，整树 build 干净通过。

## 附带发现

- `precommit-gates.sh --fast` 无法在对话工具面直跑（bash 不在白名单，`zerg fs run` 拒执），改跑等价面 `zerg gate run --fast`：rc=1，末步 `35-release__B13b_建议池私有面` rc=1。
- 任务工作树：无独立提交、无 diff（本步为纯文档步）。

## 取证凭据

- 编译 exec_id=x-25565cdd（rc=0）
- 审计 exec_id=x-90d26a12（rc=0）
- 闸 exec_id=x-d152426d（rc=1）
- 等价面 gate run --fast exec_id=x-3ce811be（rc=1）
- 报告落盘复核 exec_id=x-ba33ee71（`zerg search files internal-health --path /Users/ms01/00Zerg`，命中 20261213/20261214 两份，本报告为第三份）

## 环境

- 机器 ms01 · 模型 qwen4-35b · 片 internal-20261215-health
- 构建方式：`cd core && go build ./...`（rc=0）

