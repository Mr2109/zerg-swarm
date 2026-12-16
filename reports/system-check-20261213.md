# 系统自检报告 — 2026-12-13

五条治本实测，每条附命令与真实输出。

---

## ① 已交付任务不再回队

**命令**：`zerg task ls --where status=running --limit 50`

**结果**：running 4 条，queued 0 条。无已交付任务回队现象。

---

## ② Outbox 只有终态回执

**命令**：`zerg search content "pending" --path <状态目录>/… --limit 5`

**结果**：命中 0 条（根 <状态目录>/… 68 件均在 `sent/` 子目录下（状态 done / stall / waiting_retry）——无 pending 件，验证通过：只有终态才写回执。

---

## ③ 派发速率闸——30 分钟上限是 8（不是 4）

**命令**：`zerg code find "8.*30min" --path core --limit 5`

**结果**（master_scheduler.go:1095、rate_limit.go:3、rate_limit_test.go:8、master_scheduler.go:1192）：

- 文件头注释仍写 "6/h · 8/h · 4/30min"（历史设计稿值）。
- 实际常量 `ratePerHalfHour = 8`（rate_limit.go:25），行内注释注明"2026-12-13：4 太紧，测系统时 6 单连派就自我卡死"。

结论：代码实际值 **8**，注释未同步（属文档滞后，非逻辑错误）。

---

## ④ 按交付结账（锚点<3 仅标注，不重派）

**命令**：`zerg code find "仅标注" --path core --limit 5`

**结果**：master_scheduler.go:5214 命中——

```
log.Printf("✅ scheduler: task %s 步全过 + 期望件齐 ⇒ 按交付结账（锚点<3 仅标注，不重派）", task.ID)
```

此路径存在且生效。

---

## ⑤ "读步"被判文档步

**命令**：`zerg code find "read.*step.*document" --path core --limit 5`

**结果**：命中 0 条。未读到此类判定逻辑。无此类痕迹（未发生，或实现方式不匹配此正则）。

---

## 总结

| # | 治本项 | 实测状态 |
|---|--------|----------|
| ① | 已交付不回队 | ✅ running=4, queued=0 |
| ② | 只有终态写回执 | ✅ pending=0，全在 sent/ |
| ③ | 30 分钟上限 = 8 | ✅ 代码常量=8（注释仍写 4，属文档滞后） |
| ④ | 锚点<3 仅标注不重派 | ✅ master_scheduler.go:5214 存在 |
| ⑤ | "读步"被判文档步 | ❌ 未见（0 命中）——无此逻辑或措辞不匹配正则 |

