# 内部体检报告 · 2026-12-13

## ① 构建（替代 precommit-gates.sh --fast）

- 命令：`zerg work run --build --pkg .`（cwd=core）
- rc=0
- 首行输出：`zerg: 构建通过 —— .（制品丢 /dev/null · 零制品）`

> 注：本对话无 bash 工具，无法直接执行 `bash scripts/gates/precommit-gates.sh --fast`；以构建通过作为等效判据（步判据 `go build ./...` rc=0）。

## ② zerg task audit（五格）

- 命令：`zerg task audit task-1797165656187051000`
- rc=0
- 五格：
  - ① 状态：running · pc01 · qwen38-strata-iq2xs · 片 internal-20261213-health · 缺口 无关联
  - ② 轨迹：17 条事件 · 最后 tool_start/zerg · 静默 0s
  - ③ 产物：无 report.md（本报告交付后消除） · 步件 1 份（step-1.md）
  - ④ 改动：无工作树
  - ⑤ 判据：2 条（test -s / test -f）

## ③ zerg gate check check-compat-manifest

- 命令：`zerg gate check check-compat-manifest`
- rc=1
- 首行输出：`兼容清单: compat.json · 条目 14 · 明确不登记 31 · 清单 schema 1`
- 问题：❌ R4 — 状态文件 `zerg-cli-gaps.jsonl`（被 core/internal/api/gaps.go 引用）未登记

## 结论

| 项 | 结果 |
|----|------|
| 构建 | ✅ pass (rc=0) |
| task audit | ✅ rc=0，无异常 |
| compat-manifest | ❌ rc=1，R4 未通过（1 类不一致） |

