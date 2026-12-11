---
title: Vale vocab（Zerg）· 生成物说明
type: reference
status: draft
source_of_truth: docs/术语表.tsv
owner: Mr2109
updated_at: 2026-09-18
ai_assisted: ai
summary: Zerg 术语 vocab 的生成物说明：accept/reject 各是什么、为什么有的条目故意不收、怎么接进 Vale。
---

# Vale vocab · `styles/config/vocabularies/Zerg/`

> 本目录的两个文件是**生成物**（生成器 `zerg gate check gen-glossary-exports` · Go 半 `core/cmd/zerg/gen_glossary_exports.go`，从 `docs/术语表.tsv` 生成），
> **不得手改** —— jieba 与 Vale 都不吃注释，所以「请勿手改」这句话只能写在本页里（导出规则③）。
> 规格：`Zerg-docs/01-设计/设计-文档体系-v1.0.md` §5.6③（一份主表 + 四处导出 + 导出规则六条）；依据：`Zerg-docs/调研/调研-文档分块落地-检索与双语.md` §2.2。

## 这两个文件是什么

| 文件 | 内容 | Vale 的用法（官方语义） |
|---|---|---|
| `accept.txt` | 术语的**正名**：中文名 + 英文名 + 代码标识符（去重、保序） | 自动变成替换规则 `Vale.Terms`（写法统一） |
| `reject.txt` | 术语的**禁用写法**：`forbid_zh` 与 `forbid_en` 的全部条目 | 变成 `Vale.Avoid`（出现即报） |

两个文件都是**每行一条正则**（Vale 官方：`accept.txt` / `reject.txt`「contain one regular
expression per line」）。

## 三条生成规则（可复核）

1. **只收「能当正则」的短条目**：纯 ASCII 词字符（字母/数字/`_`/`.`/`-`/`/`）或纯 CJK 的条目才收；
   含其它正则元字符的条目（例如锚写法里带 `{}`、`#`、空格的形状）**故意不收** —— 免得把非法正则写进词表。
   因此 `accept.txt` 的条数**少于**主表条数 × 列数，这是设计而非缺漏。
2. **不写注释行**：Vale 对注释的支持随版本变化，且要在文件里写「请勿手改」就必须有注释 ⇒ 本页代替抬头。
3. **禁写词同源**：`reject.txt` 与 `docs/术语表.forbid.txt`、`core/cmd/zerg/check_glossary.go`（Go 半 · 原 `scripts/gates/check-glossary.py` · 已 Go 化）的 T2 档
   用的是**同一份** `forbid_*` 列 ⇒ 一处改、三处同步。

## 现状与未闭合

- 仓内**没有 `.vale.ini`**，Vale 也**未安装** ⇒ 本目录目前是**备用件**（形态已定、未接线）。
- 接进 Vale 时要同时决定：Vale 只扫散文还是也扫代码注释；`.md` 与 `.py/.go` 是否同规则集；
  中文文档的英文风格规则要不要开（G-3 的口径是**先非阻塞**，理由：否则中文文档会被英文风格规则淹没）。
  **这三条都需一句令**，本路只交形态。
- 生成物一致性门禁：`zerg gate check gen-glossary-exports --check`（只报告；等价 `git diff --exit-code`）。
