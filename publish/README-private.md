# `publish/private-paths.txt` —— 公开面「私有面」黑名单

**口径（Mr2109 2026-09-19 · 公开面铁律）**：

> 「**所有 设计 调研 帮助开发的 都不能开源；开源的文档系统，就是最新版的详细（正式面）**」

⇒ 公开面**只允许**正式面：`docs/zh` + `docs/en`（`docs/zh` 里的正式面文档 + 其英文版），
且**只讲最新版**。设计稿、调研、评审、台账、过程档案，以及一切**帮助开发**的东西，一律**不入公开树**。

## 这份清单是干什么的

`publish/private-paths.txt` 是**负向清单**（"绝不导什么"），与 `publish/whitelist.txt`
（正向："导什么"）互补：白名单 + `publish/docs/**` overlay 决定公开树的**形状**，
本清单是**兜底硬闸**——任一命中即"一个字节都不推"。

读取它的三个消费者（单一真源，不另抄）：

| 消费者 | 用法 |
|---|---|
| `core/cmd/zerg/check_public_tree_private.go`（Go 半 · 原 `scripts/gates/check-public-tree-private.py` · 已 Go 化） | 对**产物树**做包含判定；命中逐条点名 + `exit 1` |
| `scripts/build/publish-public.sh`（旧器，压平快照） | 推送前跑上面的检查器 |
| `publish/mirror-public.sh` / `publish/mirror-public-lib.py`（新器，正式通道） | **逐笔**镜像时对每个映射后的路径判一次，末树再整棵判一次 |

语法（**不得发明新语法**）：一行一个仓库根相对路径；目录以 `/` 结尾表示「该目录及其下全部」；
`#` 开头为注释；空行忽略；`!` 开头 = 显式豁免（优先级最高）。**每行只写路径本身**，
说明一律另起一行注释——带后缀文字的行**永远匹配不到任何路径**（本文件出过这类幽灵条目）。

## 逐类覆盖（2026-09-19 铁律补齐后）

| 类 | 代表路径 | 现状 |
|---|---|---|
| 设计 | `docs/01-设计/` | 已有 |
| 调研 / 02-调研 | `docs/调研/`（含 `raw/`、`multi-agent-源码/`，104 篇 7.2M）· `docs/02-调研/` | **本轮新增** / 已有。★ 第三方源树 `multi-agent-源码/`（445 件 6.2M）**已于 2026-09-19 删除（不再存在）**（先 `cp -a` 到 `Zerg-docs/调研/multi-agent-源码/`，同日按用户令从主仓移除）⇒ 黑名单**条目保留作保险**（照 `docs/虫族文档/` 退役先例），运行上今天零命中 |
| 开发辅助 | `docs/skills/` · `docs/site/`（文档站机器件） | 已有 / **本轮新增** |
| 台账 / 快照 / 评审 / 常青 | `docs/项目文档/`（含 17 套快照；★ 2026-09-19 二次分家至 `Zerg-docs/项目文档/`，黑名单行保留作保险）· `docs/issues/` · `docs/03-评审/` · `docs/常青/` | 已有 |
| 镜像 | `docs/虫族文档/`（1651 篇 20M，文档站镜像） | **本轮新增**；★ **已于 2026-09-19 退役**（源目录已从 `docs/` 移除；备份 = `~/zerg-backup/docs-虫族文档-mirror-20260919.tar.gz` + 解包副本，逐文件 sha256 与原目录一致）⇒ 黑名单**条目保留作保险**（日后若又冒出来仍不许导出），运行上今天**零命中** |
| 私有 docs 门面 | `docs/index-nav.md` · `docs/README.md` · `docs/thunderbolt/` | 已有 / **本轮新增** / 已有 |
| 术语表（帮助开发） | `docs/术语表.tsv` · `docs/术语表.md` · `docs/术语表-说明.md` · `docs/术语表.forbid.txt` · `docs/术语表.jieba.txt` | **本轮新增** |
| 开发入口与私有配置 | `AGENTS.md` · `.env` · `gateway/fleet.yaml` · `bin/` | 已有 |
| 发布机制自身 | `scripts/mirror-*.py` · `scripts/publish-*.sh` · `scripts/check-{history-secrets,hardcoded-private-paths,placeholder-residue,public-tree-hazards,public-tree-private}.py` · `publish/{private-paths.txt,whitelist.txt,replace-rules.tsv,README-private.md}` | 已有 / **本轮新增** 本文件一行 |
| 历史遗留产物 | `agent/bin/` · `core/zerg-agent` · `core/internal/o1.json` · `out_t4.txt` · `deadcode_ca.md` | 已有 |

## 第二道：正向断言（白名单式 · 默认开）

黑名单是**负向**的 ⇒ 今后**新增一个 docs 子目录/文件**它看不见。故同一脚本再加一道**正向断言**：
公开树 `docs/` 下的**每一条路径**都要落在合法集内，否则逐条点名 + `exit 1`（与负向闸同一退出码语义）。

合法集**不另抄一份规则**，每次运行**现读**两处真源：

| 来源 | 怎么取 | 现行结果 |
|---|---|---|
| ① 正式面 | 写死两个前缀（Mr2109 铁律：开源的文档系统 = 最新版正式面） | `docs/zh/**` · `docs/en/**` |
| ② overlay 映射 | 枚举**会被发布**的源路径（过 `whitelist.txt` ∧ ¬排除项 ∧ ¬`DROP_*`），逐个喂给 `publish/mirror-public-lib.py` 的 `map_path()` 真身，落点仍在 `docs/` 下的即为合法 | 14 条：`docs/*.md` ×12（`ARCHITECTURE/CONFIGURATION/FAQ/MODELS/QUICKSTART/TOOLS` × `en/zh-CN`）+ `docs/design/{格式反馈协议-FFP,记忆体系}.md` |

- **不能**只拿仓库里所有 `docs` 路径过 `map_path()`：它的兜底是 `return rel`（原样透传）⇒ 不过发布侧
  谓词就会把私有面 `Zerg-docs/01-设计/**` 之类当成"合法"。发布谓词是必需的闸。
- README 家族（`publish/docs/README*.md`）被映射到**仓库根** ⇒ 不入本合法集；`docs/README.md` 两边都红
  （它同时还在黑名单里）。
- `map_path()` 里 `docs/skills/tool-upgrade.md → docs/design/工具升级规范.md` 那条改名规则**当前不可达**
  （`docs/` 不在白名单里 ⇒ 该源路径根本不会被导出）；若哪天 `docs/` 进白名单，合法集会**自动**跟上。
- 空转（公开树 `docs/` 下扫到 0 个文件）或判据读不出（镜像器/白名单/排除项缺件）⇒ **`exit 2` = 不给结论**，
  既不绿也不红，绝不静默放行。
- 负向判据**未被放宽**：两道检查各自独立跑，同一棵树可同时被两道点名。

## 自检（证明"每条条目真的在起作用"）

```bash
zerg gate check check-public-tree-private --self-test      # 成对负控：合成夹具，不碰真仓
zerg gate check check-public-tree-private <公开树目录>       # 判真目标
zerg gate check check-public-tree-private --no-docs-allowlist <公开树目录>   # 只跑负向闸
```

自检是**成对**的，不是文本检查：

- ① 判据面非空（解析出 ≥1 条规则）；
- ② 干净树（只放正式面样例 `docs/zh/x.md` · `docs/en/x.md`）⇒ **rc=0**；
- ③ **每条规则**各建一棵树（只放该规则的一个样例文件）⇒ **rc=1 且点名该规则**；
- ④ 把该规则抽掉、同一棵树再跑 ⇒ 必须**退回漏报（rc=0）**——证明 ③ 不是假绿；
- ⑤ 合法集现读得出且非空（读不出即红）；
- ⑥ 合法树（`docs/zh` + `docs/en` + 全部 14 个 overlay 目标）⇒ **rc=0**（**默认行为**，不带任何开关）；
- ⑦ 同一棵树加 `docs/设计稿/a.md` + `docs/甲方资料/a.md` ⇒ **rc=1 且逐条点名**这两个路径；
- ⑧ 抽掉正向断言（`--no-docs-allowlist`）⇒ 同一棵非法树**退回漏报（rc=0）**——证明 ⑦ 不是假红；
- ⑨ 空转（树内无 `docs/`）⇒ **rc=2 不给结论**。

用例数 = 1（判据面）+ 1（清洁）+ **2 × 规则条数** + 5（正向断言：⑤~⑨）。当前规则条数见 `--self-test`
输出首两行（13 目录 + 29 文件 = 42 条 ⇒ **91 条用例**；加正向断言前为 86 条）。
**任一条规则无效（永不命中 / 写坏语法）自检即红。**
注：③④ 的夹具放的是**黑名单样例**，正向断言本来就会判它们非法 ⇒ 那两条**显式**用 `--no-docs-allowlist`
单跑负向判据，否则 ④ 会变成 rc=1 的假回归。正向断言自己走 ⑤~⑨ 那组成对探针。

`--self-test` 为**可选**：它不改变 `publish-preflight.sh` / 两器的调用行为（发布链路的既有关卡不受影响）。

## 改这个文件时的两条硬规矩

1. **只增不减**：删除既有条目等于放宽判据。要放宽必须先说明谁批准了、为什么。
2. **同步两器口径**：本轮新增条目全部落在**白名单之外**（`docs/` 不在 `publish/whitelist.txt` 里）
   ⇒ 两器都不会导出它们，无需同步 `EXCLUDES`/`DROP_EXACT`。反之，若给**白名单内**的路径加黑名单
   条目（例如 `scripts/` 下的发布机制脚本），**必须同时**加进 `scripts/build/publish-public.sh` 的
   `EXCLUDES` 与 `publish/mirror-public-lib.py` 的 `DROP_EXACT`，否则镜像器会**整批自中止**
   （它的逐笔私有面门禁会命中）。漂移的秒级镜子：`core/cmd/zerg/check_publish_face_sync.go`（Go 半 · 原 `scripts/gates/check-publish-face-sync.py` · 已 Go 化 · `zerg gate check check-publish-face-sync`）。
