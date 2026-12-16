# 信任根 · 审计副本（**本目录**）

> **审计副本 · 非运行源** ✗ —— 本目录里的 `operator.pub` 是**主仓里的审计副本**，
> **不是**运行源。运行源是**状态目录里那枚** `approvals/operator.pub`；本仓**任何运行路径都不许读本副本**。

## 这一枚是什么

| 项 | 值 | 读法 |
|---|---|---|
| 本体 | `operator.pub`（145 字节 · sha256 `cb76baee3e90ca926602f11c107acd8c8012d092fdf1db990a6ebf995758c3bb`） | 与运行源**逐字节相同**（`cmp` rc=0） |
| 拷贝姿势 | **只读拷贝**：从状态目录那枚**原样拷来**，**一个字节都没改**（本目录里没有第二份口径、没有转写） | 2026-09-23 现跑 |
| 落点谁定的 | `P17` = **甲**（落点声明写死在门⑱ 判据件 Go 半 `core/cmd/zerg/check_trustroot_witness.go` 的 `twAuditCopyRel()`） | — |
| 谁签它 | **副本该放哪个仓面、谁签它**是**人定的**（`P17` · 门⑱ 的第 ⑥ 条如实标「不可机检」） | — |

## 三条红线（`P17` 拍板 · 写死）

1. **副本不许被当运行源读**：运行路径（`core/**` · `agent/**` · `scripts/**` · `publish/**` 的已跟踪源码面）
   里不许出现副本路径的字面串 —— 副本**只作审计**。
2. **副本不进公开面**：两器（`scripts/build/publish-public.sh` 的 `EXCLUDES` 与
   `publish/mirror-public-lib.py` 的 `DROP_EXACT`）**显式排除**本目录的两件；
   `scripts/公开标记.tsv` 同批各登记一行 `public=no`（三处**同批**，否则
   `core/cmd/zerg/check_publish_face_sync.go`（Go 半 · 原 `check-publish-face-sync.py`）的判据⑥ 必红）。
3. **运行真源仍不进任何 git 面**（`L-7`）：状态目录那枚**不在任何 git 面**；进 git 的**只有本副本**。

## 门禁怎么管它

- **门⑱**（Go 半 `core/cmd/zerg/check_trustroot_witness.go` · `zerg gate check check-trustroot-witness`）——运行真源 ↔ 本副本**逐字对拍**（W2）·
  `L-7` 仍成立（W3）· 副本不许进公开面（W4）· 任何运行路径不许读副本（W5）。
- **`core/cmd/zerg/check_publish_face_sync.go`**（Go 半 · 原 `check-publish-face-sync.py` · `zerg gate check check-publish-face-sync`）判据⑥ —— 表说 `no` 的件两器都必须排除。
- **`core/cmd/zerg/check_public_marks.go`**（Go 半 · 原 `check-public-marks.py` · `zerg gate check check-public-marks`）—— 标记表与件一致（本目录两件都在表里）。

## 两条如实说明（不许当「没问题」）

1. **只读位是本地便利，不是判据**：本体件位现设 `444`，但 **git 不保存读/写位** ⇒ 换机检出后回到默认位。
   「不许改它的字」这条口径靠门⑱ 的**逐字对拍**守（谁改了字 ⇒ W2 判红），**不靠**文件位。
2. **「两份 `key_id` 一致」≠「信任根历史可信」**：历史面靠**副本逐次人签**（换钥会发生 · `P17`）。
   门⑱ 只判「此刻这两份逐字一致」，判不了「这一枚是从哪一代信任根合法延续来的」。
