# 意见转化报告 · 意见#a6a86e36

## ① 意见原文（照抄）

> 建议2：全锁补受控跨区借用，别把孤岛当常态。

来源：egg · 状态 pending · 落池时刻 2026-12-06T13:03:59.69743+08:00。

## ② 落点

现有代码中已有「只读借用档」机制（单源借用），关键位置：

- `core/cmd/zerg/family_gap.go:416` — `inv.setErr("usage", "borrow_read_only", "只读借用档下写面拒执")`
- `core/cmd/zerg/family_gap_state.go:268` — 同判词，写面拒绝
- `core/cmd/zerg/family_gap_views.go:407` — `inv.setErr("usage", "borrow_read_only", "只读借用档 ⇒ 不产视图")`
- `core/cmd/zerg/family_gap.go:795` — `inv.setErr("usage", "borrow_read_only", "只读借用档 ⇒ 不落投影")`

环境变量 `ZERG_GAP_LEDGER_BORROW`（测试见 `gap_20260929_41_lock_test.go:42`）指向借来的真源。

「跨区」仅出现一次（`core/cmd/zerg/check_unsubstituted_placeholders.go:32`），且为「本轮未跨区取样」的注释，不是机制。

无「受控跨区借用」——即多源双向借用——的实现。

## ③ 是否成立

**需人判（方向成立，范围待拍）。**

依据：现有机制是单源单向只读借用（从别的真源读、本侧不可写），意见要求的是多源双向受控借用。方向成立（孤岛确实存在——lock 测试用 TempDir 隔离），但「受控跨区借用」是未落地的新设计面，需 Mr2109 拍是否推进。

## ④ 可跑判据（若成立）

```
zerg code find "borrow_read_only" --path core/cmd/zerg --limit 5
```

当前 rc=0（命中 7 处），说明只读借用已落地；无双向/受控命中 ⇒ 确认缺口存在。

## ⑤ 若不成立

本条方向成立，不写「不成立」。若 Mr2109 认为「只读借用已足够、不需要双向受控」，则本条可标不成立——依据：现有单源只读借用已覆盖「全锁补」的需求（`gap_20260929_41_lock_test.go` 已验证跨目录借用可用），「跨区」只是措辞差异，不构成新机制缺口。

## 经验沉淀

- 事实：只读借用已落地（7 处），跨区受控双向未落地——方向成立待拍。
- 过程：`zerg code find` 用 argv 直传（含管道字符必须走 argv 数组，command 串里 `|` 被拒）。

