# 夹具 · 人签跨机合并视图（`Q-080` · `A5` / `A6`）

> 出处：`Zerg-docs/项目文档/v2.5.13/设计-人签跨机合并视图-v0.1.md` §六 **推荐第 10 条**——
> 「**先落 `A5`/`A6` 两枚判据的夹具 + 负控**（红/2 两档先有牙）✓，再谈取数面」。
> 本目录**只有数据**（无 `.py` / `.sh`、无可执行件）⇒ **不进**脚本现状清单与门覆盖扫描面 ✓。

## 判据原文（逐字 · 设计件 `:142` / `:143`）

- **`A5`**「**"负数不许默认本机"的机器形态**：产出面里 `"本机"` 当值 = **0** 处」
  ⇒ 形态：`grep -n '"本机"' <产出> > <临时件>; echo $?` 期望 **1**（0 命中）；**再对它做变异（写死 `ms01`）⇒ 期望红**。
- **`A6`**「**必填格缺一不许写这一行**（同族纪律照 `family_approve.go:679-696` `complete()`）」
  ⇒ 形态：造缺 `src_machine` / 缺偏移的夹具 ⇒ 期望 `row_state=缺证据` + **rc=2** + `missing_cells` 点名。

## 怎么跑（零依赖 · 只用 python3 标准库 · 不碰真目标）

```bash
zerg gate check check-approve-merge --self-test        # 夹具 + 反例产出 + 变异 + 用法错（三档）
zerg gate check check-approve-merge --fixture-only     # 只跑夹具（逐案对 rc/行）
zerg gate check check-approve-merge --audit-view <产出.json>   # 只审计一份**产出面**（A5 的检索面）
```

夹具里 `@FIX@` = 本目录绝对路径（运行期替换）⇒ 整个目录可拷到别处跑，**不依赖**本机状态目录、
**不依赖**真名册（案子用 `--roster-nodes ms01,node-a` 显式给键集）。

## 逐案与「它抓的错」

| 案 | 是什么 | 期望 | 抓的错 |
|---|---|---|---|
| `A0-ok-merge` | 三枚来源机依据各不同（`path_prefix` / `argv` / `audit_cell`） | rc=**0** 三行「能合」 | —— 正控（证明夹具**会绿**，不是恒红） |
| `A5-neg-no-machine-cell` | 来源机格**全缺** | rc=**2** · `src_machine_known=false` · **省掉**那一格 | 把「缺来源机」蒙成绿 / 顺手填本机 |
| `A6-missing-required-cell` | 缺偏移 + 缺 `key_id` | rc=**2** · `missing_cells` 点名 | 必填格缺还当「能合」写出来 |
| `A7-conflict-not-arbitrated` | 同 `(tool,key_id)` 两台机内容不一致 | rc=**1** · 两行都在 · `conflict_with` 互指 | 静默取一 / 自造裁判权 |
| `rejects/*`（3 枚**反例产出**） | 错实现的**真产出** | rc=**1**（必须抓住） | 见下 |

### 三枚反例产出（负控的「反面」）

1. `A5-neg-not-machine/view.bad-honest-label.json` —— **最毒**：来源格缺 ⇒ 填成 `本机`，
   且 `src_machine_known=true` · `missing_cells=[]` · `row_state=能合` ⇒ **跨机那一格当场假绿、且看不出来**。
   （现网真有这段写法：`core/internal/api/handlers.go:223` `t.Machine = "本机"` / `:280`，设计件 §三.3 反例 1。）
2. `A5-neg-not-machine/view.bad-localhost.json` —— 拿 `localhost` / hostname 形态当机器名
   （本机现读 `hostname = ms01deMac-Studio.local` ≠ 名册键 `ms01`）⇒ 名册对拍必红。
3. `A5-neg-not-machine/view.bad-default-node.json` —— 拿名册的 `default_node: ms01` 给来源机**兜底**：
   值**恰好在册**（今天本机就是 `ms01`）⇒ 值面看不出错，**只有依据格露馅**（`default_node` 不在 §二.2 三个合法来源里）。
   设计件 §三.3 反例 2 逐字点过这一条「更毒」。
4. `A5-neg-not-machine/view.bad-hardcoded-ms01.json` —— 设计件 §三.4 **负控②**（「把实现里 `src_machine` 写死成
   `ms01` ⇒ **别机那一行必须红**」）的产出面形态：这一行的**回指载体**写着 `node-a:`（`path_prefix`）、
   来源机格却写死 `ms01` ⇒ **值与载体不自洽** ⇒ 判红。
   ★ **明标缺口**（不许读成已封）：写死**且**同时声称 `src_basis=argv` ⇒ 产出面上与合法 argv 传参**不可分**
   （载体是命令行、不在产出面里）—— 那一半只有变异自检与「载体为 cell/prefix 的行」抓得住。

## 三态怎么来的（本笔只到「拿夹具跑出三态」）

`能合`（A0 · rc=0）· `合不了`（A7 · rc=1）· `缺证据`（A5/A6 · rc=2）。
**本笔不落「能合 ⇒ 它真是真的」这一层** —— 来源机列是**载体级**证据（审计行 / 路径前缀 / 显式传参，三者皆可改），
**不是**不可伪造级；本笔也**不做验签**（`sig_state` 一律「未验·…」，不许读成「签名坏」）。

## 两处待拍（本笔没自作主张当已定）

- 退码定序：设计件 §二.3 **未定**「同一次运行里 `合不了` 与 `缺证据` 并存」谁优先 ⇒ 本件自定 **红 > 2**。
- 「本机」检索面：§三.1 口径 2 与 §二.1 第 10 格枚举 `未验·本机无此钥` **逐字冲突**（枚举值自己含「本机」）
  ⇒ 本件把检索面**收窄**到机器面格（`src_machine` / `src_basis` / `src_path` / `clock_basis`）
  ＋任何字段**精确等于** `本机`；**不收窄**就会把设计件自己的枚举值判红。
- 「写死来源机 + 同时声称 `argv`」在产出面上不可判（见上条第 4 点的明标缺口）⇒
  是否要把 `argv` 那一支的依据也落进产出面，**待拍**。
