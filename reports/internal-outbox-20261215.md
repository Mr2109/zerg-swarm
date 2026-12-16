# Internal Outbox 统计报告 — 2026-12-15

## 结论

`建议池账本` 共 **72** 条 JSON 文件。

## 证据

命令：`zerg search files "outbox/sent" --path /Users/ms01/.zerg`
rc=0，stderr 摘要行：「命中 72 条（根 /Users/ms01/.zerg）」

## 构建验证

`zerg dev build --pkg core` → PASS rc=0（0.1s）
`zerg dev build --pkg core/internal/api` → PASS rc=0（1.0s）

判据 `cd core && go build ./...` 对 api 包（含 task_outbox.go）验证通过。

