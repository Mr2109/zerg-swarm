# check-git-env-hygiene —— 门禁：hook / 门禁脚本对外仓·合成仓的 git 调用先清环境（通用纪律 + 一条自检）

> 脚本本体：`core/cmd/zerg/check_git_env_hygiene.go`（**Go 真搬 · 唯一真源** · inproc 键 `check-git-env-hygiene`@`core/cmd/zerg/gate_inproc_table.go:72`；原 py 件 `scripts/gates/check-git-env-hygiene.py` 已登记退场）（**本文件是它的说明书，也是那条纪律的成文落点** ——
> 纪律一个字都不许藏在脚本注释里、也不许只活在任务单里；改脚本必须同笔改本文件）。
> 立项出处（`W-43` · `R-07`）：仓外 `Zerg-docs/项目文档/v2.5.12/承接自-v2.5.11/调研-缺口-门禁证据-20260923.md:120`；
> 任务单行 = `Zerg-docs/项目文档/v2.5.12/任务清单-本版全做-v2.5.12-20260924.md` §一 序125（§三 `波11`）。
> 私有编号（本件绑私有面 ⇒ **不进公开面**）：组4 §二.4 `W-43` · `R-07`。

---

## 一、纪律（一句话，逐字可照抄）

**凡脚本对「外仓」（另一个 git 仓）或「合成仓」（测试/夹具自建的 git 仓）发 git 调用，
调用前必须把 `git rev-parse --local-env-vars` 列出的**每一个**变量从环境里清掉。**

- **名单不写死**：正源**只有一处** —— `git rev-parse --local-env-vars` **现跑**读。今天 15 个
  （含 `GIT_DIR` / `GIT_WORK_TREE` / `GIT_INDEX_FILE` / `GIT_CONFIG*` …），git 版本一变就跟着变；
  写死名单的脚本会随 git 升级**静默**少清一个 ✗。
- **为什么**：git 官方 `githooks` 文档逐字（本机 `git help hooks` 现读同一句）——
  > "Environment variables, such as `GIT_DIR`, `GIT_WORK_TREE`, etc., are exported … If your hook needs
  > to invoke Git commands in a foreign repository or in a different working tree of the same repository,
  > then it should clear these environment variables so they do not interfere with Git operations at the
  > foreign location."

  官方给的形态本身就是「全清」：
  ```
  foreign_desc=$(unset $(git rev-parse --local-env-vars); git -C ../foreign-repo describe)
  ```
- **病灶长什么样**（本仓现成，不是假想）：提交闸在 hook 里被调起 ⇒ `GIT_INDEX_FILE` 等由 git
  **导出进环境**；闸的 ⑮′ 组随后在**合成仓**里跑一串 git 调用。调用方只清三个变量时，
  「今天没炸」只是运气 —— 少清的那 12 个一旦在某个 git 版本上生效，闸就会在**别人的仓**上做判断
  （实测形态：`GIT_DIR` 一泄漏，`git rev-parse --git-dir` 当场指到**假仓**；见 §三 第 ② 格）。

## 二、两条形态（照抄用）

```sh
# 形态 A（本仓现行 · 手写 -u 串）—— 想「清全部」就得把 15 个都写上（不推荐手写，见下）
cd "${root}" && env -u GIT_INDEX_FILE -u GIT_DIR -u GIT_WORK_TREE git diff --name-only HEAD

# 形态 B（官方 · 正源全清 · 推荐）—— 名单由 git 现跑给，永不陈旧
( unset $(git rev-parse --local-env-vars); git -C "${root}" diff --name-only HEAD )
```

```python
# 形态 C（Python 侧同一条纪律）：进程 env 里把正源分量逐个 pop 掉，再起子进程
env = {k: v for k, v in os.environ.items() if k not in local_env_vars()}
subprocess.run(["git", "-C", foreign, ...], env=env)
```

**边界（写死，防假红）**：
- **裸** `git …`（无 `env` / `unset` 前缀）**不进**判据 —— 「它是不是在动外仓 / 合成仓」是**语义**
  问题，静态判不出。在**本仓**里跑的裸调用（例：`.githooks/pre-commit` 的
  `git rev-parse --show-toplevel`）属正常形态，判它就是假红。
- **故意设** `GIT_DIR` / `GIT_WORK_TREE` 去驱动一个外仓的件（例：`publish/mirror-public-lib.py`：
  它**就是**那个外仓的驱动器，只清「泄漏进来的」`GIT_INDEX_FILE`）⇒ 口径不适用，**只点名、不判**。

## 三、判据与自检

判据（`zerg gate check check-git-env-hygiene --list-rules`（Go 真搬 · 原 py 件已退场） 同一份）：

| # | 判据 | 读法 |
|---|---|---|
| ① | **清面 ⊇ 全量** | 站点清掉的集合必须覆盖 `git rev-parse --local-env-vars` 的**全部**分量（现跑读，不写死） |
| ② | **扫面非空** | 站点 0 个 ⇒ `rc=2`（空转 = 假绿） |

退码：`0` 判到了（**报告档**：逐站点点名 + 清面计数 · 命中不阻断）· `1` 只有 `--strict` 才可能
（任一站点清面不全）· `2` **不给结论**（正源读不到 / 站点 0 个 / 自检不过）。

**自检（`--self-test` · 合成仓夹具 · 不扫真目标 · 现读 13 格 0 失败）** —— 成对，**两半都能红**：

| 格 | 内容 |
|---|---|
| 前置 | 干净环境下两条取证 `rc=0`；**污染后不清理 ⇒ 取证必须漂到假仓**（污染真起作用，否则下面的正控是假的） |
| ① 正控 | **清全部** ⇒ `rc=0` · `--git-dir` 与 `--show-toplevel` **都**取证到真仓自己 |
| ② 负控 | **留一个** 不清 ⇒ 判红：留 `GIT_DIR` ⇒ `git-dir` 漂 · 留 `GIT_WORK_TREE` ⇒ `toplevel` 漂（`R-07` 逐字的「留一个 ⇒ 判红」） |
| ③ 文本判据 | 清面 = 全量 ⇒ True · 少一个 ⇒ False · 官方形态（`unset $(…)`）⇒ True |
| ④ 抽取器 | 两种形态各抽一条、**裸调用不抽**；`env` 形态清 3 个 ⇒ 判不全（现读站点就是这一形态） |

两条取证都拿（`--git-dir` + `--show-toplevel`）是有意的：不同的泄漏变量显在不同的量上，只钉一条会漏另一个。

## 四、现读（2026-09-24 · 本件落地时 · 逐条照实）

```
正源：`git rev-parse --local-env-vars` 现读 **15** 个变量
站点 **8** 个 · 达标 0 · 未达标 8   ← 全部在 scripts/gates/precommit-gates.sh（清面 3/15）
  :579 :580 :1132 :1133 :1134 :1136 :1137 :1147
未判（点名登记 · 不判）：publish/mirror-public-lib.py（故意设 GIT_DIR/GIT_WORK_TREE ⇒ 口径不适用）
⇒ 判到了（rc=0 · 报告档）· `--strict` ⇒ rc=1
```

★ **未做（照实 · 不代改）**：把 8 个站点的清面从 3 升到 15（或改用官方形态 B）**不在本笔** ——
落点 `scripts/gates/precommit-gates.sh` **不在本波（`波11`）件面**（件面 = `scripts/gates/**（新判据件）`），
且它同时是**提交闸本体**（改它要连带刷新 `add_step` 计数与自检组号）⇒ 本件只**点名**，不代拍、不代改。
`--strict` 就是留给那一笔的**阻断开关**：改完全绿之后把它接进提交闸的 `docs`/`pub` scope 即成立。
