# `docs/site/` · 虫族文档站骨架（W1）

本目录是**文档站的全部机器件**，与 `docs/` 主树**物理隔离**（站点源由脚本导出，不在主树上构建）。
规格来源：`Zerg-docs/01-设计/设计-文档体系-v1.0.md`（v1.2 · **2026-09-19 已随开发文档分家迁出工作树**，原路径 `docs/01-设计/…`）§5.2 · §5.3 · §5.6① · §8.4③④ · §9 P1。

下表只列**本路（W1）新增**的文件（本目录同时是并行施工路的落点，别的路的产物不在本表里，
例如 `frontmatter-schema.json` 就不是 W1 的）：

| 文件 | 是什么 |
|---|---|
| `mkdocs.yml` | 站点配置。**`nav:` 就是正式面白名单**（只渲正式面）；`plugins.search.lang: zh`（中文搜索必配 1/2） |
| `nav.md` | **正式面 → nav 映射表**：49 篇逐篇（40 进站 / 9 排除）+ 3 处待闭合口径 + **接线前/后两次**真跑实测数字（§4.1 / §4.2） |
| `export-and-build.sh` | 导出树 + 构建 + 断言，一条命令跑完（§8.4④ 形态 B） |
| `../../tools/site-requirements.txt` | **唯一的**依赖清单（4 行 pin，**禁 `>=`**，§5.2） |

## 0. 三条硬约束（本目录自己遵守的）

- **只 `/tmp` 干活**：venv 在 `/tmp/zerg-site-venv`、导出树与产物在 `/tmp/zerg-site-build`。
  仓库里只有**配置与脚本**，没有 `site/` 产物、没有第二种依赖清单。
- **不改 `docs/` 下任何既有文件**：构建只**读**主树、往 `/tmp` **拷**，一次都没写过源文件。
- **不 git、不发布、不装全局工具**：全套在 venv 里；发布与版本化（`mike`，P4）都没有做。

## 1. 本地起站（三种，从简到繁）

### 1.1 一条命令（推荐）

```bash
cd "/Volumes/AHZ/00 项目/模型类/Zerg"
docs/site/export-and-build.sh --serve      # 构建完直接起服务
# → http://127.0.0.1:8000   （Ctrl-C 停）
```

它会：建/复用 venv → 按 pin 装依赖 → 按 `nav` 导出正式面到 `/tmp/zerg-site-build/export` →
`mkdocs build` → 跑断言 → `mkdocs serve`。**首次跑要装依赖（几十秒）**，之后复用 venv 秒级。

**起站实测**（2026-09-18，本机）：
- **路 B②「英文面接入」后复跑**（`export-and-build.sh` 构建 → `python3 -m http.server --directory /tmp/zerg-site-build/export/site`
  起站 → `curl`；与 `mkdocs serve` 同看一个 `site/` 产物目录，只读）：首页 `http=200 / 47,697 B`
  （`<title>虫族文档</title>`）、`/zh/模块-主控/` `200 / 59,441 B`、`/zh/架构-总览/` `200 / 56,273 B`、
  `/zh/参考-版本与锚/` `200 / 63,147 B`、**`/en/` `200 / 56,417 B`**（本批新增的英文面阅读入口）、
  `/search/search_index.json` `200 / 1,576,380 B` —— 六个数字与产物文件字节数**逐字一致**；
  三处断链目标 URL 照旧全 `404`（§4）。
- 旧数（同法，供对照）：W1 = 首页 36,274 B / 索引 1,323,479 B；第一批 `docs/zh` 接线后 = 首页 46,603 B /
  `/zh/模块-主控/` 58,375 B / 索引 1,554,303 B（那次是 `mkdocs serve` 形态，日志有 `Serving on http://127.0.0.1:8000/`）。
  ⚠ 索引体积**随并行路的改动一起漂**（本批 20:40→20:41 就见过 1,565,157 → 1,576,380 B）⇒ 引用时带时刻，或做 `nav.md` §4.3 的同刻 A/B。

### 1.2 只要产物文件（不起服务）

```bash
docs/site/export-and-build.sh            # 产物落在 /tmp/zerg-site-build/export/site
python3 -m http.server 8000 --directory /tmp/zerg-site-build/export/site
```

`file://` 直接打开**不行**（搜索与相对链接依赖 HTTP 根路径），必须走一个 HTTP 服务。
（实测：`python3 -m http.server 8123 --directory .../site` 起后，首页/正文页/搜索索引三条 `curl` 全 `200`。）

### 1.3 手动（等价于脚本里干的四步，出问题时用来定位）

```bash
/opt/homebrew/bin/python3.13 -m venv /tmp/zerg-site-venv          # 1. venv（>=3.8；脚本自动挑本机第一个满足的，本机挑到 3.13）
/tmp/zerg-site-venv/bin/pip install -r tools/site-requirements.txt # 2. pin 依赖
                                                                   # 3. 导出：见 §2（必须走脚本，nav 即白名单）
cd /tmp/zerg-site-build/export && /tmp/zerg-site-venv/bin/mkdocs serve --config-file mkdocs.yml
```

## 2. 重跑一次（怎么拿到页数 / 耗时 / 索引 / 退码）

```bash
docs/site/export-and-build.sh > /tmp/w1-nonstrict.log 2>&1; echo "rc=$?"
docs/site/export-and-build.sh --strict > /tmp/w1-strict.log 2>&1; echo "rc=$?"
```

- `--strict` = §9 P1 的**验收形态**：任何 WARNING 升级为失败。**今天必红**（3 条，见 §4）——
  **英文面接入后仍是这 3 条、一条没多**（接入后 `--strict` 仍 `Aborted with 3 warnings`，那 3 条的文件:行与第一批逐字相同），照旧是**如实报红**。
- **英文面接入后的真数字**（`nav` = 42 页 / 正文 41 篇 / 索引 706 条 / 1,576,380 B / jieba 666 条；20:41 现跑）见 `nav.md` §4.3
  —— 那里做了**同刻 A/B 对照**（临时删掉 en 分组再跑一次 = 40 篇 / 699 条 / 1,565,433 B）⇒ **接入带来的差 = +1 篇 / +7 条索引 / +10,947 B**
  （上一批 = 41 页 / 40 篇 / 696 条 / 1,554,303 B / 658 条，见 `nav.md` §4.2）。
- 每次重跑都会 `rm -rf /tmp/zerg-site-build/export` 重来（幂等：同样的输入给同样的数）。
- 报告里会打印：正文篇数 / 生成首页篇数 / 导出树合计 / mkdocs 原始输出 / 墙钟耗时 /
  输入 md 数 / 产物 HTML 页数 / 产物体积 / 索引体积 / 索引条目 / `config.lang` / jieba 断言。
- 换目录：`ZERG_SITE_BUILD_DIR=/tmp/x`（导出树）、`ZERG_SITE_VENV=/tmp/v`（venv）、
  `ZERG_PYTHON=/path/to/python3`（选解释器）。
- 构建日志：`/tmp/zerg-site-build/build.log`。

### 退码语义（与 `scripts/gates/precommit-gates.sh:29` 同构）

| rc | 含义 |
|---|---|
| `0` | 全绿 |
| `1` | **有失败项** —— 脚本把 mkdocs 的 rc 原样透出（`--strict` 下有 WARNING 即 1） |
| `2` | **不给结论** —— 缺件 / nav 空转 / 缺生成文件 / 装不上依赖（jieba 装不上 = §9.2 P1 的停手条件） |

## 3. 两条断言（§9 P1 的验收判据，脚本里已落）

1. **`search/search_index.json` 的 `config.lang == ["zh"]`** —— 中文站必配 1/2。
   为什么必须显式写：`theme.language: zh` **不会**自动设搜索语言（只会让 `config.lang` 变成 `['en']`），
   后果是索引按英文切词、中文查询命中率崩，**且静默无报错**（§5.3）。
2. **索引文本含 U+200B**（= jieba 真跑过）—— 中文站必配 2/2。
   不装 jieba 时索引文本「原样保留」（整串当一个词），**同样不报错**。

> **⚠ 实测坑（§5.3 的判据要照这样实现才对）**：mkdocs-material 写索引时
> `ensure_ascii=True` ⇒ U+200B 在**文件字节里是 6 个 ASCII 字符 `\u200b`**，
> 直接用「文件内容里有没有 U+200B」判会**假红**（本路第一次跑就踩了）。
> 正确判法 = `json.load` 后看条目 `text` 字段：接线前实测 **565/603 条**含 U+200B，**接线后 658/696 条**。
> `jieba` 是否生效还可以从构建日志直接看：`Building prefix dict from the default dictionary ...`
> `Prefix dict has been built successfully.`

## 4. 今天的红灯：3 条（全部是**主树正文里的既有问题**，本路与路 B 按规矩一条都没改）

**三次接线都一样 = 同一批 3 条**（W1 接线前 3 条 / 第一批 `docs/zh` 接线后同 3 条 / 本批英文面接入后同 3 条，
**接线零新增**；`--strict` 三次都是 `Aborted with 3 warnings` + rc=1）。

| # | 文件:行（`docs/` 主树） | mkdocs 原话 | 性质（实跑更正） | 读者点开 | `docs/site` 内能解决吗 |
|---|---|---|---|---|---|
| 1 | `13-模块-对话chat-20260831.md:352` | `contains an unrecognized relative link '字不丢', it was left as is.` | **真断链**：`[继续提问/丢弃](字不丢)` —— 括注被写成了链接目标 | `…/字不丢` **404** | ❌ 不能（只能改正文；`unrecognized_links: ignore` 会连带放过今后所有同类笔误） |
| 2 | `INDEX.md:37` | `contains a link '变更-v2.5.9.md', but the target ... is not found` | **真断链 + 相对路径写错**：文件**存在**，在**隔壁目录** `docs/项目文档/v2.5.9/变更-v2.5.9.md` | `…/变更-v2.5.9/` **404** | ❌ 不能（连 nav 也修不了：mkdocs 按 INDEX.md 所在目录解析 ⇒ 必须改正文的路径） |
| 3 | `INDEX.md:43` | `contains a link '../../01-设计/设计-文件浏览器虫茧-20260913.md', but the target ... is not found` | **跨面链 + 目标已改名**：真名 `Zerg-docs/01-设计/设计-文件浏览器虫茧.md`（`-20260913` 后缀已被去掉；该页 2026-09-19 随分家迁出工作树） | `…/设计-文件浏览器虫茧-20260913/` **404** | ❌ 不能（形态 B 下这就是要的红；**别**用 `not_found: ignore`） |

`mkdocs build --strict` ⇒ `Aborted with 3 warnings in strict mode!`，rc=1。
**三条的修法命令（逐条 `python3` 断言替换 + 复验 `--strict`）在 `nav.md` §3.3** —— 属「待下一批（路 D / 专批）」，因为都在
`docs/` 主树正文里（不在 `docs/site/`、也不在那 9 篇 `docs/zh/`），按本路硬规则**不许代改**。
**第 3 条是形态 B 的「好处」不是缺陷**：它让跨面链**硬失败**（若改用 `exclude_docs`，这条会降成
`INFO`、不红，但站上读者点开 404 —— §8.4④ 明令那不叫绿）。

## 5. 站点工具链本身的一个事实（与 ADR 有关）

每次构建，**mkdocs-material 9.7.7 会打一条团队警告横幅**：MkDocs 2.0 将带来
「All plugins will stop working / All theme overrides will break / **No migration path exists**」，
并给出分析链接 `https://squidfunk.github.io/mkdocs-material/blog/2026/02/18/mkdocs-2.0/`。
这条横幅是**运行期实测**，与 §5.2 的「MkDocs 2.0 与 Material 不兼容 ⇒ 必须 pin 版本 + 写 ADR」
逐字对应；**pin 到 `mkdocs==1.6.1` 的意义就在这**（题外：横幅不影响构建、不参与 rc）。

## 6. 留给 W5 的钩子（本路**故意**没做）

| 钩子 | 在哪 | 产出后怎么接 |
|---|---|---|
| **术语表 jieba 用户词典** | `mkdocs.yml` 的 `plugins.search` 注释块 | 解开 `jieba_dict_user: ../术语表.jieba.txt` 一行（**文件不存在时不要解开**：`jieba.load_userdict` 会抛错、构建直接失败） |
| **正式面真首页 `index.md`** | `export-and-build.sh` 第 2 步 | 现在是**构建期生成的临时首页**（一个正式面页面的清单页）；真首页产出后删掉那段生成逻辑、改为拷入真首页 |
| **`docs/zh/` + `docs/en/` 双语（并列目录）** | **W1 没建**（硬规则）。实测：另一路已起 `docs/zh/` 共 **9 篇**正文 + 1 篇 `README.md`（目录律），**`docs/en/` 尚未见** | ✅ **路 B 已接线（2026-09-18）**：9 篇作为**新 nav 分组** `正式面（docs/zh · 中文源）` 进站（架构 → 概念 → 模块 → 用法 → 参考 五个二级分组；`docs/zh/README.md` 不进站）。原来的反对理由「施工中会变 ⇒ 数字不可复现」已消失（这 9 篇 `status: authoritative` + `reviewed_at` 齐）。**`docs/en/` 已接 1 页（路 B②，2026-09-18）**：英文树的目录律兼「英文面阅读入口」`en/README.md`（`status: draft`）作为新 nav 分组 `English（英文面 · 初稿）` 进站，落在 `/en/`；**机翻稿 `en/_drafts/` 一律不进 nav、不进导出树**（㉒）。**英文正文页仍未接**：Material 一个 `mkdocs.yml` 只能一种语言 ⇒ 中英并排要**两个项目互链**（§5.2 官方限制），那一步需另令 |
| **`mike` 版本化（P4）** | 只装了 `mike==2.2.0`，**没用** | 需要 `site_url` + release tag；**tag 是发布动作，需专批专令**（拍板单 A6） |
| **`type:` / `status:` frontmatter 回填** | `mkdocs.yml` 已预置 `extra.status` 五值 | 回填后站上自动出现状态标记，配置无需再改 |
| **入口收敛** | 未做 | `AGENTS.md:50-53` 与 `docs/index-nav.md` 都不许改（拍板单 B12「执行需单独一句令」）⇒ 本站**不是**「唯一入口」，只是新增的一条 |

## 7. 与主树的关系（一句话）

`/tmp/zerg-site-build/export/docs/` 是 `docs/` 的**只读投影**：**41 篇正式面 + 1 个生成首页**（= 42 个 md；
`docs/zh` 接线前是 31 + 1 = 32，`docs/zh` 接线后是 40 + 1 = 41）。
**主树永远是源**，投影随建随弃（可 diff、可断言「导出树 == nav」，见 `nav.md` §5）。

## 8. 路 B「站点接线」动了什么（2026-09-18 · 只有 `docs/site/` 下三件）

| 文件 | 改动 | 真跑自证 |
|---|---|---|
| `mkdocs.yml` | `nav:` 新增分组 `正式面（docs/zh · 中文源）`（5 个二级分组 9 页）；其余一字未改 | `grep -c ': .*\.md$' docs/site/mkdocs.yml` = **41**（原 32） |
| `nav.md` | 覆盖表 39 → **49 篇**逐篇（新增第 33–41 行进站行、第 50 行 `zh/README.md` 排除行）；§2 新增 §2.1 分组说明；§3.3 改为逐条「能不能在 docs/site 内解决」+ 修法命令；§4 拆成 §4.1（接线前）/**§4.2（接线后）** 两张真跑表 | §4.2 全表 |
| `README.md` | 本文件（起站法实测数字、两次真跑数字、红灯表更正、`docs/zh` 钩子状态、本表） | §1.1 / §2 / §4 |

- **没做的**：`docs/` 主树一字未改（含 `docs/zh/` 那 9 篇正文 —— 属路 D）· 没挂门禁（`precommit-gates.sh` 未动）· 没 `git` · 没发布 · 没改依赖 pin。
- **核查口径**：本目录所有数字都来自 `docs/site/export-and-build.sh`（非 strict + `--strict` 各一次）与 `--serve` 后的 `curl`，均 2026-09-18 现跑。
- **⚠ 体积类数字会漂**：20:15:38 有**并行路**改了 nav 白名单内的 8 篇（`docs/skills/*` 4 + `docs/常青/*` 4）⇒ 产物体积 6,882,072 → 6,920,222 B，
  而**索引体积/条目两次逐字相同**（1,554,303 B / 696 条）。引用时带时刻，或重跑一次（`nav.md` §4.2 有明细）。

## 9. 英文面（`docs/en/`）现状与阅读路径（路 B② · 2026-09-18）

### 9.1 接入形态（结论先行）

| 东西 | 处置 | 真跑自证 |
|---|---|---|
| `docs/en/README.md`（英文树目录律 **兼** 英文面阅读入口） | ✅ **接 1 页进 nav**（分组 `English（英文面 · 初稿）`），落在 `/en/`；`status: draft` + `translation_status: human_draft`，页首有「Draft / 初稿」横幅，nav 里带 Material 的 **草稿** 状态标记 | `curl /en/` = `200 / 56,417 B`（= 产物 `site/en/index.html` 逐字）；`/en/README/` = `404`（只有一个位置） |
| `docs/en/_drafts/设计-文档体系-v1.0.md`（机翻初稿） | ❌ **不进 nav、不进导出树**（㉒：机翻稿另立目录、不进正式面） | 导出树里 `_drafts` 命中 **0**（`find … -path '*_drafts*'`） |
| `docs/en/_drafts/README.md`（草稿区规则） | ❌ 同上 | 同上 |
| 9 篇 zh 正文的 en 镜像 | ❌ **今天一篇都没渲**（见 9.4 的建议） | nav 里 `en/*.md` 只有 1 行 |

- **与 zh 的对应关系写在 frontmatter 里**：`source_lang: zh` · `translation_of: docs/zh/README.md` · `translation_status: human_draft`。
  ⚠ **它不进漂移三件套**：`zerg gate check check-i18n-drift`（Go 半 `core/cmd/zerg/check_i18n_drift.go`）的 `list_pages` 按设计排除 `README.md`（两侧的目录律页都不参与配对）
  ⇒ **接线前后三件套输出逐字相同**（9.3 的三行）—— 这不是「没生效」，是「这一页本来就不该被配对检查管」。
- **英文正文页仍不渲**：Material 一个 `mkdocs.yml` 只能一种 `theme.language`（§5.2 官方限制）⇒ 中英并排要**两个项目互链**，
  那一步需另令。今天只保证「读得到英文面在哪、规则是什么」。
- **通向正式面的铁律（已写进 `mkdocs.yml` 该分组的注释）**：将来英文正文页进 nav 前必须满足两条 ——
  ① **路径与 zh 逐字同名**（`en/架构-总览.md` ↔ `zh/架构-总览.md`）；② `translation_status` 已是 `reviewed`/`approved`。
  `machine_draft` / `human_draft` 一律留在 `_drafts/`，不许出现在 nav 里。

### 9.2 阅读路径（读者视角五步）

1. **要权威正文** → 站上分组 `正式面（docs/zh · 中文源）`（9 篇，`status: authoritative`）。
2. **要看英文面有什么、怎么读** → 站上 `/en/`（本批接入的那一页）。
3. **要看英文树的规矩**（镜像路径 / 锚冻结 / 草稿区 / 四条门禁 / 术语纪律） → 就是 `/en/` 这一页的正文。
4. **要看机翻初稿长什么样** → 仓内 `docs/en/_drafts/`（**站上没有**，按㉒；要看得读文件，或本地起站时把该页临时加行——加行即进导出树，属改配置，不在本批）。
5. **要看 zh↔en 配对缺哪几篇** → 仓根跑 `zerg gate check check-i18n-drift`（见 9.3）。

### 9.3 漂移三件套实测（2026-09-18 · 仓根 · HEAD `4823592` · 本批改前改后各一次，输出逐字相同）

```bash
zerg gate check check-i18n-drift        # rc=2
zerg gate check check-i18n-drift --selftest   # rc=0（4 条自证通过）
```

**① 存在性对照（阻塞）——「zh 有而 en 无」的当前清单 = 9 篇 = 全部正式面**：

| # | zh 侧（源，`docs/zh/`） | 缺的 en 侧（`docs/en/`） | 笔记 |
|---|---|---|---|
| 1 | `架构-总览.md` | `架构-总览.md` | 8,157 B |
| 2 | `概念-虫卵与孵化.md` | `概念-虫卵与孵化.md` | 11,517 B |
| 3 | `模块-主控.md` | `模块-主控.md` | 10,626 B |
| 4 | `模块-任务与片.md` | `模块-任务与片.md` | 12,800 B |
| 5 | `模块-子端.md` | `模块-子端.md` | 10,866 B |
| 6 | `模块-网关与路由.md` | `模块-网关与路由.md` | 9,480 B |
| 7 | `用法-安装与启动.md` | `用法-安装与启动.md` | 8,714 B |
| 8 | `用法-对话链路.md` | `用法-对话链路.md` | 10,701 B |
| 9 | `参考-版本与锚.md` | `参考-版本与锚.md` | 12,716 B |

原文一行：`① 存在性对照：zh/en 两侧共扫描 9 个页面名，缺一侧 9 个`。
**反方向 0 篇**（没有任何 en 页缺 zh 侧）⇒ 这条「9」是**如实记账**，不是缺陷；它随 en 面逐篇补齐而减少。
（9 篇 zh 正文合计 **95,577 B**；加目录律 `zh/README.md` 5,027 B = `docs/zh/` 现读 **100,604 B**。）

**② 过期检测（阻塞）**：`1 篇译页（0 篇未记 source_commit），过期 1 篇` ——
`docs/en/_drafts/设计-文档体系-v1.0.md`，因为源页 `Zerg-docs/01-设计/设计-文档体系-v1.0.md` 在 `fd69646..HEAD` 之间动过
（**2026-09-19 补注（开发文档分家批6）**：该源页已随分家迁到 `Zerg-docs/01-设计/设计-文档体系-v1.0.md`，
译页 frontmatter 的 `translation_of` 已按此重指 —— 上面这句是**当批实测的原话**，保留不改）。
它是**练习样本**（段落级、源是过程档案），重采 `source_commit` 标记行属翻译流程的一部分（`docs/en/_drafts/README.md` §4 缺口 3），本批**没动它**。

**③ 源文注释（先非阻塞）**：`1 篇译页，缺注释 0 篇` ⇒ rc=1 都没触发。

其余三条同批门禁（与漂移三件套并列、都在 `docs/en/` 上现跑，改前改后一致）：
`zerg gate check check-doc-meta --target docs/en` ⇒ 3 篇合规 0 不合规（rc=0）；
`zerg gate check check-glossary --lang en` ⇒ T1 0 / T2 0 / T3 0（rc=0；术语表 75 条，其中 **8 条 `en` 为空**）；
`zerg gate check gen-glossary-exports --check` ⇒ 四处导出与主表一致（rc=0）。
**⚠ 本路没挂门禁**（`scripts/gates/precommit-gates.sh` 未动）⇒ 上面这些 rc 只作证据，不拦提交。

### 9.4 建议：要不要为这 9 篇建 en 镜像

**建议：要建，但按篇推进 — 不许「9 篇一次机翻直推」**。理由与执行口径如下。

- **为什么是「要建」**：`docs/zh/` 9 篇已是 `status: authoritative` + `reviewed_at` 齐（源已冻，翻译不会追着改），
  而英文面今天一篇正文都没有 ⇒ 双语口径（§0.6 P6）在站上呈现为零，外部读者读不到任何英文内容。
- **何时建**：源侧已满足开工条件，**可现在开始**；但建议**先要一句令**把 `source_commit` 收进
  `docs/site/frontmatter-schema.json`（该文件 `additionalProperties: false`，未申报字段写进 frontmatter 即红），
  否则每篇的过期判据只能继续靠注释标记行（缺口已登记在 `docs/en/_drafts/README.md` §4）。
- **先建哪几篇（读者顺序）**：
  ① `架构-总览` → ② `概念-虫卵与孵化` → ③ 模块 4 篇（主控 / 任务与片 / 子端 / 网关与路由）
  → ④ 用法 2 篇（安装与启动 / 对话链路）→ ⑤ `参考-版本与锚`。
  理由：架构/概念是**术语密度最高**的两篇，先翻先固化术语，后面复用；用法页含命令与配置键（**不译**，机翻易误改）；参考页带**锚**，必须逐字冻结，放最后并过一遍锚表。
- **由谁初翻、怎么标**：
  1. **机器初翻**（AI 第一遍）落 `docs/en/_drafts/<与 zh 逐字同名>.md`，`translation_status: machine_draft` + `ai_assisted: ai`，并把源文段落级保留在 HTML 注释块里（§2.4③ 的第三件漂移机制）；
  2. **人复核后**才移到 `docs/en/<同名>.md`（正式面侧），改 `translation_status: reviewed`，补 `translation_reviewer`（§5.6②：英文源页审阅与译页审阅**不得同一人**）；
  3. `ai_assisted` 按人介入程度记：**只校不改 = `ai`；人改写 = `mixed`；人自译 = `human`**（值与值域都在 schema 里，取值有据）；
  4. **`owner` 一律填人**（机器不改 `owner`）。
- **不许整批直推的四条机器理由**：
  ① 术语表有 **8 条 `en` 列为空** ⇒ 那些词条**不得**出现在译稿里（`core/cmd/zerg/check_glossary.go` 的 T1 B3 是**阻塞档**，今天 T1=0，别自己撞红）；
  ② **零改动检查**（T1 B5）要求正文 inline-code 集合与源文注释里的集合**完全相等** ⇒ 机翻常增删 code span，会直接红；
  ③ 9 篇正文每篇约 **10.3 条索引条目**（`nav.md` §4.2 实测）⇒ 一篇翻坏的代价落在读者检索上，不是只落在一页上；
  ④ 「译稿滞后于源比没有译稿更糟」（Vue 先例，`docs/en/README.md` §2 规 6）⇒ 一次性推 9 篇 = 一次性制造 9 处可能的滞后点。

### 9.5 本批（路 B②）动了什么

| 文件 | 改动 | 真跑自证 |
|---|---|---|
| `docs/site/mkdocs.yml` | `nav:` 新增分组 `English（英文面 · 初稿）`（1 页 `en/README.md`）；抬头注释里过期的「✗ 不建 `docs/zh`·`docs/en`」改成接线现状；其余一字未改 | `grep -c ': .*\.md$'` = **42**（原 41）；`--strict` 仍 `Aborted with 3 warnings` |
| `docs/en/README.md` | 加 frontmatter 三键（`source_lang`/`translation_of`/`translation_status`）+ §0「How to read the English face today」+ 页首「初稿」横幅；§5 换成三件套实测表 | §9.1 / §9.3；`/en/` `200 / 56,417 B` |
| `docs/site/nav.md` | 覆盖表 49 → **52 篇**（新增第 51 行**进站**行 + 第 52–53 行 `_drafts` **排除**行）；§2 分组数 9 → **10**（新增 §2.2）；§0.2 计数口径同步；§4.3 新增本批**同刻 A/B** 真跑表；§5 自检期望值 41 → 42 | §4.3 全表 · §5 三条现跑 |
| `docs/site/README.md` | 本文件（§1.1 / §2 / §4 / §6 / §7 数字更新 + §9 新增） | 同上 |

- **没做的**：`docs/zh/` 与 `Zerg-docs/项目文档/` 一字未改 · 没碰主稿正文 · 没改任何 md 的 H1/锚 · 没挂门禁 · 没 `git` · 没发布 · 没改依赖 pin · 没动 `_drafts/` 两篇。
- **本批真数字**（20:41 现跑；`nav.md` §4.3 有**同刻 A/B 对照**：临时删掉 en 分组再跑一次，两列相减即「接入带来的差」）：
  nav **42** 页 · 正文 **41** 篇（对照 40）· 生成首页 1 · 导出树 md **42**（对照 41）· 产物 HTML **43**（对照 42，含 `404.html`）·
  产物体积 **7,061,593 B**（对照 6,938,371 B ⇒ **+123,222 B**）· 索引 **1,576,380 B / 706 条**（对照 1,565,433 B / 699 条 ⇒ **+10,947 B / +7 条**）·
  jieba **666/706 条含 U+200B**（对照 661/699 ⇒ +5）· `config.lang == ["zh"]` ✅ · 构建 rc = **0**（非 strict）/ **1**（`--strict`，那 3 条既有断链）。
  ⚠ **绝对值随并行路漂**：20:39–20:41 有并行路在改 nav 白名单内 8 篇（`docs/skills/*` 4 + `docs/常青/*` 4）⇒ 索引条目见过 705 → 706、体积见过 7,056,207 → 7,061,593 B；**页数与索引条目只由本批这 1 页决定**，字节数请带时刻引用。
- **覆盖度自检三条**（`nav.md` §5 的命令，本批现跑）：① `grep -c ': .*\.md$'` = **42**；② 真拷 **正文 41 / 生成首页 1 / 合计 42**；③ 排除项串起来 `find` = **0 行**（`_drafts` 未进导出树）。
