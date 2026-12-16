# 内部回执审计 20261214 · outbox 待投盘点

> 任务 task-1797180054977729000 第 2/4 步：只统计 outbox 待投文件数。
> 数字全部来自真实命令输出，无估算、无占位符。

## ① 待投

- 命令：`zerg fs inspect size 建议池账本`
- rc=0（exec_id=x-5cfb7619 · 与首跑 x-2dadd1d7 同指纹，读数复核一致）
- 输出原文：`bytes=56148` / `files=88`
- **待投文件数 = 88**（总大小 56148 字节）

### 取证备注
- 交叉面：`zerg search files '*' --path 建议池账本 --json kind,scanned` 走 mdfind 只扫到 1 条（Spotlight 未覆盖该状态目录，计数不可靠），故以 `zerg fs inspect size`（直接盘上遍历）为准。
- 本步只交付 ①；②（同一 task 多条）与 ③（超 24 小时未投）属后续步骤。

