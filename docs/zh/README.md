---
title: 目录律：双语正式面（docs/zh）
type: reference
status: draft
source_of_truth: Zerg-docs/01-设计/设计-文档体系-v1.0.md
owner: Mr2109
updated_at: 2026-10-21
ai_assisted: ai
summary: docs/zh 目录律：中文为源、双侧镜像路径、锚冻结、术语表与漂移门禁的挂法。
---

# 目录律 · `docs/zh/` —— 双语正式面的**中文源树**

> 规格来源：`docs/01-设计/设计-文档体系-v1.0.md`（v1.2）**§0.6 P6**（双语）· **§5.6②**（并列目录 + 锚冻结）
> · §5.6③（术语表主表 + 四处导出）· §8.4③④（正式面白名单与构建形态）。
> 依据：`Zerg-docs/调研/调研-文档分块落地-检索与双语.md` §2.1–§2.4。
> 本页只写**律**；散文页由各批施工写入（本目录当前 12 篇为正式面中文页）。

## 1. 一棵树两套目录（并列目录，不是后缀、不是子域）

| 项 | 律 |
|---|---|
| 形态 | `docs/zh/` 与 `docs/en/` **同构并列**（对标 K8s `content/en` + `content/zh-cn`、VitePress「Separate directory for each locale」） |
| 源语言 | **中文为源、英文为译**（`source_lang: zh`）；不许「英文为准、中文跟改」 |
| 范围 | **只对正式面**（§0.6 ①）：过程档案（设计稿 / 调研稿 / 任务表 / 变更账 / 复盘）保持中文、不译、不进站点 ⇒ **规模 = 正式面 × 2** |
| 路径 | `docs/en/<path>` 与 `docs/zh/<path>` **逐字相同**（含文件名）；**译正文，不译路径**——理由：存在性对照只需同一相对路径，改路径会触发全仓链接重算（MDN 的反面教训） |
| 锚 | 中文页写 `## 中文标题 {: #slug }`，**译页写同一个显式锚** ⇒ `path#slug` 在两树里逐字相同，配对检查与检索只用**一套锚表** |
| 可扩展 | 语言集写成配置 `languages: [zh, en]`（站点配置与索引生成器共读一处）；✗ 不得硬编码 `if zh / if en` |

## 2. 三个目录区（用途不同，别混）

| 区 | 谁的东西 | 进站点？ |
|---|---|---|
| `docs/zh/<路径>` | 正式面**中文页**（人定稿后） | ✅ 由 `docs/site/mkdocs.yml` 的 `nav:` 白名单决定 |
| `docs/zh/_drafts/` | **初稿区**（机翻 / 人初稿）；译页在 `docs/en/_drafts/` | ❌ **不进站点、不进导出** |
| 本页 `README.md` | 目录律（不是正式面页面） | ❌ 不在 `nav:` 里 |

机翻初稿的状态写法：`translation_status: machine_draft` + `ai_assisted: ai`；人定稿后才移出草稿区（`reviewed` / `approved`）。
**「机翻面」与「人工面」物理分开**（MDN 先例：机翻 locale「managed in separate repositories」）——这条防的是「译稿直接当权威」。

## 3. frontmatter（契约在 schema 里，不在这页里）

- **6 件套必填**：`title` · `type` · `status` · `source_of_truth` · `owner` · `updated_at`；唯一真源 = `docs/site/frontmatter-schema.json`（`additionalProperties: false` ⇒ **未申报字段 = 错**）。
- **译页另加**：`source_lang` · `translation_of` · `translation_status` · `ai_assisted`（+ `translation_reviewer`，且**英文源页审阅与译页审阅不得同一人兼任**）。
- 门禁：`zerg gate check check-doc-meta --target docs/zh`。

## 4. 不译的物（中文页里也写英文原词）

接口名 / 代码标识符 / 命令 / 配置键 / 路径 / 错误码 —— **一律英文原词**，不造中文别名（§0.6 ③）。
术语纪律的唯一真源 = **`docs/术语表.tsv`**（本页不复制任何词表）。

## 5. 四条门禁（挂法）

| 门禁 | 命令 | 档位 |
|---|---|---|
| 术语表命中 / 禁写词 / `en` 空词条进译稿 / 译页三必填 / 标识符零改动 | `zerg gate check check-glossary --lang zh`（`--enforce` 把术语档升为阻塞） | 阻塞档 T1 立刻生效；**术语档 T2 先非阻塞**（§0.6 ④ 的 G-3 节奏），收敛后再翻 |
| 双语漂移三件套 | `zerg gate check check-i18n-drift`（`--phase exist/stale/comment`） | **提交闸档位 = 阻断**（`tri` · 2026-10-13 拍板「统一档位名」把档位名改成真拦）；①存在性 ②commit 级过期 = 阻塞相；③源文注释 = 告警相 |
| frontmatter 契约 | `zerg gate check check-doc-meta --target docs/zh` | 缺失只告警、不合法即红（第一波回填口径） |
| 生成物一致性 | `zerg gate check gen-glossary-exports --check` | 只报告（等价 `git diff --exit-code`） |

## 6. 现状（现读，不是计划）

- `docs/zh/` 已有 **12 篇**正式面中文页（架构 / 概念 / 模块 / 用法 / 参考）；`docs/en/` 侧已有 **3 篇**同路径译页（`README.md` · `参考-命令行.md` · `用法-命令行入门.md`），其余**尚无同路径译页**
  ⇒ 跑 `zerg gate check check-i18n-drift --phase exist` 会报 **9 处「缺 en 侧」** —— **这是现状，不是缺陷**：
  英文面按「机器初翻 → 人定稿」逐篇补，缺一侧本来就是要被记账的事。
- ★ **9 页「缺 en 侧」已按 2026-10-13 拍板（账 `GAP-20261003-03`）登记豁免并留痕**（同拍板：把该步档位名由
  「只报告」统一为「阻断」）。★ **豁免不是放宽判据**：存在性对照判据一格未动（**新出现的**缺一侧仍照红）；
  下表只把这批**已认下的存量**逐条点名（英文面按「机器初翻 → 人定稿」逐篇补，**✗ 不手写假 en 页凑数**）。
  豁免落点 = 本表 ＋ 同目录 `README` 的英文侧说明（`zerg gate check check-i18n-drift --phase exist` 只认
  「两侧同路径都在」这一条判据，本表**不进判据**；要收口须真补译页或按判据登记另开一拍）。

| # | 缺 en 侧的中文页（`docs/zh/` 下） | en 侧应落点（同相对路径） | 出处 | 处置 |
|---|---|---|---|---|
| 1 | `参考-版本与锚.md` | `docs/en/参考-版本与锚.md` | `GAP-20261003-03` | 登记豁免 · 待机器初翻 |
| 2 | `架构-总览.md` | `docs/en/架构-总览.md` | `GAP-20261003-03` | 登记豁免 · 待机器初翻 |
| 3 | `概念-虫卵与孵化.md` | `docs/en/概念-虫卵与孵化.md` | `GAP-20261003-03` | 登记豁免 · 待机器初翻 |
| 4 | `模块-主控.md` | `docs/en/模块-主控.md` | `GAP-20261003-03` | 登记豁免 · 待机器初翻 |
| 5 | `模块-任务与片.md` | `docs/en/模块-任务与片.md` | `GAP-20261003-03` | 登记豁免 · 待机器初翻 |
| 6 | `模块-子端.md` | `docs/en/模块-子端.md` | `GAP-20261003-03` | 登记豁免 · 待机器初翻 |
| 7 | `模块-网关与路由.md` | `docs/en/模块-网关与路由.md` | `GAP-20261003-03` | 登记豁免 · 待机器初翻 |
| 8 | `用法-安装与启动.md` | `docs/en/用法-安装与启动.md` | `GAP-20261003-03` | 登记豁免 · 待机器初翻 |
| 9 | `用法-对话链路.md` | `docs/en/用法-对话链路.md` | `GAP-20261003-03` | 登记豁免 · 待机器初翻 |

  现读两态（2026-10-13 · 仓根跑 `zerg gate check check-i18n-drift`）：**未改判据前** rc=2（相① 缺一侧 9 · 相② 过期 1）；
  本拍板**只改档位名与登记豁免**，门脚本判据/退码**一字未改** ⇒ 读数照旧，✗ 不许拿它当「已修」的凭据。
- 已知待接线一处：`docs/site/mkdocs.yml` 里 `plugins.search.jieba_dict_user` 仍是**注释行**（W1 留的占位）；
  词表已生成（`docs/术语表.jieba.txt`），**接线需另一步**（谁接、接哪个路径，见 `docs/术语表-说明.md` §4）。
