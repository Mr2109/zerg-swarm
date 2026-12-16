#!/usr/bin/env python3
"""mirror-public-lib.py — 逐提交镜像引擎（B1，《设计-源码式发布与升级》§四.1）。

做什么（对私有仓**只读**；产出只落在 --out）：

  1. 按 --range 取**拓扑序**提交列表。默认 `auto`：读 `--out/.mirror-state` 里记录的
     last-mirrored 私有 sha ⇒ 区间 `<sha>..HEAD`；没有状态文件（首次）⇒ 全历史 `HEAD`。
  2. **差分驱动**：每笔提交只与它的**第一父提交**做 `git diff-tree --name-status -z`，
     只处理改动的路径 —— 不做「每笔都导出整棵树」（上千笔提交会跑到天荒地老）。
  3. 对改动的路径：命中白名单（publish/whitelist.txt）且未被 EXCLUDES / 映射表丢弃的：
     取 blob → 套替换规则（真源 publish/replace-rules.tsv）→ **逐 blob 敏感扫描（硬门禁）**
     → `git hash-object -w` 写入镜像对象库 → 暂存进镜像索引；删除的路径从镜像索引移除。
  4. `git write-tree` + `git commit-tree`：保留原 **message / author / committer / 日期**，
     message 末尾追加 trailer `GitOrigin-RevId: <私有 sha>`（一笔对一笔，可 blame/bisect）。
  5. 整批成功后才 `update-ref`（**一次**）把分支指到末尾提交，并物化工作树（供门禁脚本检查）。
  6. `.mirror-state`（确定性内容、无时间戳）随每笔提交落进镜像树：镜像到哪笔私有 sha。

纪律（与设计稿 §十/§十一 对齐）：
  · 私有仓只读 —— 本文件只对私有仓发只读命令（rev-list / diff-tree / ls-tree / cat-file / log）。
  · 单笔命中 ⇒ **整批中止**（Q3）：若 --out 是本进程新建的，直接整体删除 ⇒ 产出目录**零提交**。
  · 确定性（验收 ①）：无时间戳、无随机数；同输入两次运行 ⇒ 相同 tree hash、相同提交哈希。

复用（单一真源，不另抄一份规则）：
  · publish/whitelist.txt、publish/replace-rules.tsv、publish/private-paths.txt
  · scripts/gates/check-history-secrets.py —— 白名单 / 排除项 / 替换规则 / BLOCK·INFO 模式 / blob 去重扫描
  · scripts/gates/check-public-tree-private.py —— 私有面黑名单解析（含 `!` 豁免）+ is_allowed
· scripts/build/publish-preflight.sh —— **推送前置硬闸**（占位符残留 / 私有面 / 旧 token / 产物可构建），由发布流程调用
  · scripts/build/publish-public.sh 的 `EXCLUDES=( … )` —— 由上面那个 checker 解析，唯一真源
  · scripts/公开标记.tsv —— 第三张公开面登记表（`public=no` 行）；与上面三件同入**规则指纹**
    （`FINGERPRINT_ASSETS` · 缺口 `GAP-20260926-223` ⑵）

只读对拍档（`--registry-parity` · 零写盘/零联网）：
  · 三处登记对拍（`公开标记.tsv` `no` 行 ⟷ `EXCLUDES` ⟷ `DROP_EXACT`/`DROP_PREFIX`）+ 空指棘轮
    （缺口 `GAP-20260926-223` ⑶：`EMPTY_POINTER_RATCHET` 只许降不许升）；
  · 发布机制件纪律句守卫（`scripts/build/zerg-swap-agent.sh` 的 `bash <绝对路径> 启动 ⇒ 不依赖 x 位`
    被反转/抹掉即报 · 缺口 `GAP-20260926-193`：按键也**验内容**）—— 三态：件在盘 ⇒ 校验件本体；
    件缺 ∧ 其 **Go 真搬件**（`core/cmd/zerg/swap_agent.go`）在盘 ⇒ **退役容忍**（件已 Go 真搬 ⇒
    不过问该退役件、改校验其 Go 半承载的**同一句**）；两半皆缺 ⇒ fail-closed rc=2（真·缺件 ≠ 退役）。
"""

from __future__ import annotations

import argparse
import fnmatch
import hashlib
import importlib.util
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
REPO_ROOT = os.path.dirname(HERE)          # publish/ 的父目录 = 本仓根

STATE_NAME = ".mirror-state"
TRAILER_KEY = "GitOrigin-RevId"
# ── 规则指纹（治「差分驱动」病根）──
# 病根：本器按 `git diff-tree` **差分驱动** ⇒ 规则后补时，没被后续提交碰过的老文件
# **永不带新替换** ⇒ 公开树上「实现件已换名、测试件/文档件仍写旧代号」两侧错位（K2/Ornith 两次实测红）。
# 治法：给「决定公开面字节」的三件资产算一个确定性指纹，随每笔写进 `.mirror-state`（镜像元数据件）。
#   发现指纹与上一版不同 ⇒ 本批走**全树重写**（逐笔把该笔提交的**整棵公开面**与索引逐件对表，
#   字节与索引里一致者跳过 ⇒ 只重写真变了的件），否则仍走差分（快）。
#   ★ 指纹面只收数据（规则表/白名单/黑名单），不收生成器代码 —— 代码改动走 git 提交即会触及受影响件。
FINGERPRINT_KEY = "replace_rules_fingerprint"
# ── 登记面常量（缺口 `GAP-20260926-223` / `GAP-20260926-193`）──
#   `MARKS_TABLE_REL` = 第三张登记面（`public=no` 行）—— 与 EXCLUDES / DROP 两表同属「公开面登记」，
#     故一并入指纹（⑵「三表入同一指纹」）：任一表改动 ⇒ 指纹变 ⇒ 全树重写断言能报。
MARKS_TABLE_REL = "scripts/公开标记.tsv"
#   `SWAP_AGENT_REL` = 发布机制件之一（EXCLUDES / DROP_EXACT 已按件名排它）；本器另按其**内容**设守卫：
#     该件里的「纪律句」被反转/抹掉时任何门此前都不报（缺口 `GAP-20260926-193`：按键不按内容）。
SWAP_AGENT_REL = "scripts/build/zerg-swap-agent.sh"
#   `SWAP_AGENT_GO_HALF_REL` = 该件的 **Go 真搬件**（正门 `zerg swap agent` · 缺口 `GAP-20260927-140` 同族）。
#     退役容忍判据用（同族 `check_approve_closedset.go:79-83` 的 `cacsSyncRetired` · 缺口 `GAP-20261007-16`）：
#     件退役后纪律句的落点随之迁到 Go 半的 `usage` 正文（**同一句 · 逐字在**）⇒ 旧路照旧、**只换真源**
#     （✗ 不拆断言 · ✗ 不放宽到永真）。
SWAP_AGENT_GO_HALF_REL = "core/cmd/zerg/swap_agent.go"
SWAP_AGENT_DISCIPLINE_REQUIRED = ("bash <绝对路径>", "不依赖 x 位")   # 启动作法口径句（正向）
SWAP_AGENT_DISCIPLINE_FORBIDDEN = ("⇒ **依赖 x 位**",)                  # 反转形态 ⇒ 必报
#   `EMPTY_POINTER_RATCHET` = 「三处登记对拍」的空指棘轮（缺口 `GAP-20260926-223` 账[3]⑷：
#     存量空指**只报不判红**，但**只许降不许升**）。初值 7 = 现读（2026-10-08）EXCLUDES 2 + DROP_EXACT 5
#     + `公开标记.tsv` 0；上调（清理进度回退）⇒ 判红。
EMPTY_POINTER_RATCHET = 7
FINGERPRINT_ASSETS = ("publish/replace-rules.tsv", "publish/whitelist.txt",
                      "publish/private-paths.txt", "publish/excludes.txt", MARKS_TABLE_REL)
MODE_FULL = "full"
MODE_DIFF = "diff"
# 身份映射（B1 复核裁决）：公开仓统一署名，与旧压平快照 / LICENSE / CI 的作者身份一致
SWARM_AUTHOR_NAME = "The Zerg Swarm Authors"
SWARM_AUTHOR_EMAIL = "47194037+Mr2109@users.noreply.github.com"
BINARY_SUFFIX = (".png", ".jpg", ".jpeg", ".gif", ".pdf", ".zip", ".gz", ".tgz", ".bundle",
                 ".dylib", ".so", ".a", ".o", ".ttf", ".ttc", ".otf", ".woff", ".woff2",
                 ".mp3", ".mp4", ".mov", ".webp", ".ico", ".icns", ".lock")
MAX_SCAN_BLOB = 2 * 1024 * 1024          # 单 blob 扫描上限（与 check-history-secrets 一致）
WARN_BLOB_BYTES = 5 * 1024 * 1024        # 超大 blob 只告警（历史里可能有，不因它整批中止）
TEXT_MODES = ("100644", "100755", "120000")

# ── 路径映射：私有树 → 公开树（照 publish-public.sh §2 + 行 150 的 overlay 语义）──
MAP_EXACT = {
    "publish/LICENSE": "LICENSE",
    "publish/NOTICE": "NOTICE",
    "publish/THIRD_PARTY_LICENSES.md": "THIRD_PARTY_LICENSES.md",
    "publish/CONTRIBUTING.md": "CONTRIBUTING.md",
    "publish/SECURITY.md": "SECURITY.md",
    "publish/config.example.yaml": "gateway/fleet.example.yaml",
    "publish/gitleaks.toml": ".gitleaks.toml",
    "publish/install.sh": "install.sh",
}
# 发布机制自身 / 私有面检查器：**不进公开面**（它们含私有目录名与规则表引用）。
# 注：publish/private-paths.txt 目前不含 scripts/gates/check-history-secrets.py 等名字，
#     所以镜像器自带这份清单兜住（比旧发布器更严）；建议 B8 收尾时补进黑名单。
# 历史遗留**构建产物/垃圾文件**：B1 复核决定不入公开面（它们让公开历史多出 ~45MB 且无意义）。
# 前缀规则见 DROP_PREFIX（agent/bin/ 下的历史二进制、core/zerg-agent 等）。
DROP_PREFIX = (
    "agent/bin/",          # 历史误提交的 linux/darwin 构建产物
    "core/zerg-agent",     # 同上（core/ 根下的旧二进制）
    # 2026-09-26（**公开线 · 攒批修 第 2/3 笔**）：判据件的**夹具目录** —— 与 `scripts/build/publish-public.sh`
    #   的 `EXCLUDES` 那条目录级登记**逐条一致**（两器同批）。为什么落在本表而**不**进 `DROP_EXACT`：
    #   那张表是**精确匹配**（`rel in DROP_EXACT`）⇒ 目录条目写在那边一条子件都排不掉（= 空指）；
    #   目录级一律走前缀表（本表原有 `agent/bin/` 同理）。面：`scripts/gates/fixtures/approve-merge/`
    #   盘上**恰好 14 件**、且全是 `scripts/公开标记.tsv` 判 `public=no` 的那 14 件 ⇒ 精确覆盖 · 零误伤。
    "scripts/gates/fixtures/approve-merge/",
    # 2026-10-02 门57 R2-a · B9 判据⑥：门禁侧新件（判据件 + 名单数据件）不入产出树 ⇒ 与侧甲 EXCLUDES 同批。
    "scripts/gates/git-needs.tsv",
    # 2026-10-04 收口批 · 三枚新门件（判据/普查/取证工具）不入产出树 ⇒ 三表同批（照 2026-10-02 门57 R2-a 先例）。
    "scripts/gates/overlay-guard.sh",
    # 2026-10-04 wave23 尾批 · 同 publish-public.sh EXCLUDES 同批（三表同批）。
    #   ★ 2026-10-07 退役批：`check-write-face-gate.py` 已 Go 化退场 ⇒ 从本表摘除。
    "scripts/docs/inplace-window.py",
    # 2026-10-04 wave34 · 预存红收口（与 EXCLUDES 同批 · 三表同批）。
    # 2026-10-04（新件门接到底 · 与 publish-public.sh EXCLUDES 同批 · 三表同批）。
    # 2026-10-04（门禁面三新只读门接线 · 与 publish-public.sh EXCLUDES 同批 · 三表同批）。
    # 2026-10-05（新门接线批 · 门110/门111 · 与 publish-public.sh EXCLUDES 同批 · 三表同批）。
    # ── 2026-10-05（新件 `scripts/gates/check-verify-cmd-real.py` 落件 · 三表同批登记）──
    #   `scripts/gates/check-verify-cmd-real.py`（「判据须能真判」门 · 缺口 `GAP-20260926-55` ·
    #   报告档首版 · 只读）：判据件本体不进产出树（表 `scripts/公开标记.tsv:314` 判 `public=no`；同族同规）
    #   ⇒ 收进本表（与侧甲 `EXCLUDES` 逐条一致）。条数：净增 1 条 · 无删行。
)
DROP_EXACT = {
    # 历史遗留垃圾（Mr2109若要清理私有仓，另行决定；镜像侧一律丢弃）
    # 2026-10-24：第 136 笔误提交的编译产物（59.6 MB · 二进制 ⇒ 扫描器判非文本）；公开面丢弃。
    "core/cmd/zerg/zerg",
    "core/internal/o1.json",
    "out_t4.txt",
    "deadcode_ca.md",
    "scripts/build/publish-public.sh",
    # ── 2026-10-07 退役批（甲组 4 件 · 与侧甲 `EXCLUDES` 同批 · 逐条一致）──
    #   `check-doc-meta.py` · `check-history-secrets.py` · `check-public-tree-private.py` ·
    #   `check-placeholder-residue.py` 已退场 ⇒ 本表（DROP_EXACT）删 4 条（**174 → 170**）。
    "scripts/build/publish-snapshot-self-test.py",
    # 2026-11-23（门57 R2-a · 与侧甲同批）：内部件，公开面不发
    "scripts/gates/check-gap-pool-private.md",
    "scripts/diag/chat-metrics.py",
    "scripts/gates/refresh-docs.sh",
    "scripts/gates/refresh-docs-selftest.sh",
    "scripts/build/publish-preflight.sh",   # 发布机制脚本（与同类同规：不进公开树）
    # 2026-09-21（公开线）：`scripts/公开标记.tsv:72` 逐字标为 public=no ⇒ 与上面同规排除
    # （与 EXCLUDES 同步，避免两器漂移；它是本表自己的判据脚本，含 4 处合成令牌样例）。
    # 2026-09-22（2.5.11 第 5 项 · 小口清扫）：这里原有 `scripts/mirror-public.sh` 与
    # `scripts/mirror-public-lib.py` 两条 —— 脚本分域后盘上无 `scripts/mirror-*`（已 `git mv` 进
    # `publish/`）⇒ **空指**，逐条现读确认后清掉（与 `publish-public.sh` 的 EXCLUDES 同批）。
    # 下面 `publish/` 那几条**盘上有件、是真排除**，保留原样。
    "publish/mirror-public.sh",
    "publish/mirror-public-lib.py",
    "publish/mirror-acceptance.sh",
    "publish/mirror-verify-tree.py",
    "agent/zerg-agent",          # 误入库的 10MB 二进制（内嵌 /Users/<user> 构建路径；已被 .gitignore 忽略，历史里仍在）
    # 2026-09-26（**公开面收口 · 攒批 第 3 笔** · 与 `EXCLUDES` 同批收）：`scripts/dev/isolate-ro.sh` ——
    #   `scripts/公开标记.tsv:223` 逐字判 `public=no`（B 类·开发工具 · 缺口 `GAP-20260926-20` P0：
    #   只读隔离「在别处试」· 硬拷贝独立工作树防符号链接把 `rm` 透传回真仓；正门应是 `zerg isolate-ro …`，
    #   命令面补齐前只是**临时实现** ⇒ 不进产出树）。★ 本件现读**未跟踪**（`git ls-files` 查无此件）
    #   ⇒ 判据⑥（`check-publish-face-sync.py` 只看得见已跟踪件）此刻**暂无声**；一旦 `git add` 即报
    #   「表说 no、链上却仍会发 1 条」rc=1 ✗ ⇒ 本批**先收排除**（入库前已对齐，不留出闸窗口）。
    #   与 `agent/zerg-agent` **同式样**（同一数组、同一段落、同一「与 EXCLUDES 逐条一致」纪律）：
    #   漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。
    # ── 2026-09-28（与 `scripts/build/publish-public.sh` 的 EXCLUDES 同批 · 判据⑥ 5 条）──
    # 2026-10-04（新件门接到底 · 与 EXCLUDES 逐条同步 · 三表同批）。
    # 2026-10-04（门禁面三新只读门接线 · 与 EXCLUDES 逐条同步 · 三表同批）。
    # 2026-10-05（新门接线批 · 门110/门111 · 与 EXCLUDES 逐条同步 · 三表同批）。
    # ── 2026-09-21（公开线⑤ · 攒批修）：`scripts/公开标记.tsv` 的 `public=no` 行**逐件落成链上排除** ──
    # 依据与口径逐条写在本仓 `scripts/build/publish-public.sh` 的 EXCLUDES 同段（那一份是**单一真源**，
    # 本数组只做**逐条同步**：两器口径必须一致 —— 漂移由 `scripts/gates/check-publish-face-sync.py`
    # 判据① 与判据⑥（表说 no、两器却都发 ⇒ 红）秒级兜住）。
    # ★ 为什么是「丢弃」而不是「中止」：`abort` 那一套（逐笔私有面硬门禁）是整批中止、一个字节都不推；
    #   本批要的是「这些件不进产出树、其余照发」⇒ 走 DROP 这一套（EXCLUDES / DROP_EXACT 等价物）。
    # 现读（本批开工时）：`public=no` 109 行 ⇒ 两器都发的 100 条 + 表自身 1 条 = **101** 条（与 EXCLUDES 逐条一致）。（2026-09-21 公开线⑥ 后：表 `no` 124 · `yes` 16 ⇒ 本数组同期少 6 条。）
    "scripts/公开标记.tsv",          # 表自身：逐行写着哪些是私有面 ⇒ 判据的真源不许跟着出公开面（D 档 D3）
    # 2026-09-22（2.5.11 第 3 项 · 门禁⑮）：`scripts/公开标记.tsv` 里新登记的 3 条 `public=no` 逐件落成链上排除 ——
    # 与 `publish-public.sh` 的 EXCLUDES 逐条同步（漂移由 check-publish-face-sync.py 判据①/⑥ 秒级兜住）。
    "scripts/gates/check-dangling-refs.md",     # 上件说明书
    "scripts/gates/dangling-refs-registry.json", # 门禁⑮ 的豁免/登记表（内含私有档案路径）
    # 2026-09-22（2.5.11 人签 D 批 · 门⑭⑮⑯ 接线）：`scripts/公开标记.tsv:53-55` 新登记的三条 `public=no`
    # 逐件落成链上排除 —— 三枚判据都绑私有面（扫仓外 `Zerg-docs/` · 读 `~/.zerg/state/` 与 `git log`）⇒ 不开源。
    # 与 `publish-public.sh` 的 EXCLUDES 逐条同步；漂移由 check-publish-face-sync.py 判据①/⑥ 秒级兜住。
    # 2026-09-22（2.5.11 人签 E 批）：`公开标记.tsv:52` 新登记的一条 `public=no`（E2 判据件 · 同族私有面）
    # —— 两器同批收，避免 release: B9「发布面同步」那一格回红。
    # 2026-09-23（2.5.11 人签 F 批 · 门⑱⑲⑳ 接线）：本批三枚新判据件**都绑私有面**（读 `~/.zerg/state/` ·
    #   读仓外 `Zerg-docs/` 的成文口径与登记表 · 跑 `bin/zerg` 与 `ssh-keygen`）⇒ 与同族同规：**不进公开面**。
    #   与 `publish-public.sh` 的 `EXCLUDES` 逐条同步（漂移由 check-publish-face-sync.py 判据①/⑥ 秒级兜住）。
    #   ★ 信任根那枚**审计副本**的落点**不在这里预留**（它还不在盘上 ⇒ 预留给不存在的件 = 空指；
    #     落地那一步同批补两器 + 标记表 + 现跑负控，见门⑱ 的判词与 F 批形状稿）。
    # 2026-09-23（2.5.11 **波④ 接线收口** · 门㉑–门㉘ 接线）：波③ 的八枚判据件**一次性**收进本数组 ——
    #   八枚**判据全都绑私有面**：读**仓外**并排仓 `Zerg-docs/`（门㉑/㉔/㉕/㉗）· 跑 `ps`+`launchctl`+
    #   `bin/zerg doctor`（门㉒）· 读仓外归档区与其归档记录（门㉓）· 读 `dist/` 制品（门㉔/㉗）·
    #   跑两遍真目标（门㉖）· 读本机案卷件 + 粗扫 `ui/` 全树（门㉘）⇒ 与同族同规：**不进公开面**。
    #   与 `publish-public.sh` 的 `EXCLUDES` 逐条同步（漂移由 check-publish-face-sync.py 判据①/⑥ 秒级兜住）。
    #   ★ 案卷件 `keep-marks-registry.json` 同批收 —— 它是门㉘ 的**真源件**（登记表），与上面同族同规。
    #   ★ 2026-10-06（GAP-20260926-185 · 公开面收口小批）：原登记的 `.github/workflows/public-green-profile.yml`
    #     条**已删** —— `.github/` 非白名单目录 ⇒ 本器（`map_path` / `DROP_EXACT`）无物可排；甲侧 `EXCLUDES` 同批同步。



    "scripts/gates/keep-marks-registry.json",        # 门㉘ 的案卷（真源件：登记表 + 只增不减）
    # 2026-09-23（波A 收口 · 与公开标记/EXCLUDES 三处同批）：

    # 2026-09-23（波E 收口 · 与公开标记/EXCLUDES 三处同批）：
    # 2026-09-23（波E 收口④ · 门⑱ 审计副本落地 · `P17` 红线 2「副本绝不进公开面」）：
    #   信任根审计副本（本体 + 件旁标记）⇒ 两件逐条排。★ 本体那条字面串是门⑱ W4 的判据。
    "core/internal/contract/trustroot-audit-copy/operator.pub",
    "core/internal/contract/trustroot-audit-copy/README.md",
    # ★ 2026-09-23（**同批自查补漏** · 波③b 的三枚已提交**却漏登记**）：`check-public-marks.py` 的
    #   B2「漏登记」当场报 3 处（rc=1 ⇒ **该判据**（`zerg gate check check-public-marks` · `public` scope）在快速档里 ⇒ 提交闸会被自家拦下；★ 挂 `release: B9` 的是 `check-publish-face-sync` —— 与它不是同一条 · B9 不进快档）。三枚现读**零私有面命中**
    #   （已逐件 grep：`Zerg-docs` / `/Volumes/AHZ` / `/Users/ms01` / 内网段 0 命中），但它们判的正是
    #   **本仓**的棘轮件与步骤表（那些件现读**都已登记 `no`**）、外部复现产品离得开它们 ⇒ 照
    #   `scripts/gates/` 面同族口径（61 `no` / 5 `yes`，`yes` 全是有 CI 调用点的）登记为**不进公开面**。
    # ★ 2026-09-23（**同批自查补漏** · 与上面三枚同批）：棘轮台账 `scripts/gates/baseline-audit.jsonl` ——
    #   `3fd46ca5` 同批已登记进 `scripts/公开标记.tsv:151`（`public=no`），却漏收本数组与 `EXCLUDES`
    #   ⇒ `check-publish-face-sync.py` 判据⑥ 现读 rc=1（表说 no、链上却仍会发）。本件是 `baseline-ratchet.py`
    #   的**唯一留痕件**（append-only · 判据只对本仓棘轮件成立）⇒ 照上面三枚同族处置：**不进公开面**。
    #   ★ 本条与 `publish-public.sh` 的 `EXCLUDES` **逐条一致**（漂移由同步门判据①/⑥ 秒级兜住）。
    "scripts/gates/baseline-audit.jsonl",            # 门内台账（append-only · 本仓棘轮的现状锚与改动留痕）
    # ↑ 表自身（判据的真源）：不进公开面
    # ↑ 2026-09-21（公开线⑤ · 件 2）：表里原先**未登记**的 20 件（`scripts/exportnames/` 2 + `scripts/sandbox-probes/` 18）
    #   已逐条登记为 `public=no` ⇒ 同批同步进本数组（与 EXCLUDES 逐条一致；漂移由同步门判据①/⑥ 兜住）。
    "scripts/exportnames/go.mod",
    "scripts/exportnames/main.go",
    "scripts/sandbox-probes/README.md",
    "scripts/sandbox-probes/conn_jit.py",
    # ★ 2026-10-08（GAP-20261008-05 · 与 `EXCLUDES` 同批）：`scripts/sandbox-probes/egg-prototype-pack.py`
    #   已登记退场（死原型）⇒ 盘上无此件、本条成空指 ⇒ **摘除**（两器逐条一致）。
    "scripts/sandbox-probes/evidence-gate-and-watchdog.txt",
    "scripts/sandbox-probes/evidence-linux-bwrap.txt",
    "scripts/sandbox-probes/evidence-two-states-wall.txt",
    "scripts/sandbox-probes/evidence-two-states.txt",
    "scripts/sandbox-probes/jitprobe.py",
    "scripts/sandbox-probes/lx2-linux.py",
    "scripts/sandbox-probes/miniprobe.py",
    "scripts/sandbox-probes/negctl-two-states.sh",
    "scripts/sandbox-probes/pA.sb",
    "scripts/sandbox-probes/pD.sb",
    "scripts/sandbox-probes/pE.sb",
    "scripts/sandbox-probes/pF.sb",
    "scripts/sandbox-probes/pJ.sb",
    "scripts/sandbox-probes/verify-two-states.py",
    "scripts/sandbox-probes/writeout-probe.py",
    "core/cmd/compressor_demo/main.go",
    "scripts/build/test-publish-parity.sh",
    "scripts/build/zerg-upgrade.sh",
    "scripts/calib/calib-local-model.sh",
    "scripts/calib/calib-task-budget.py",
    "scripts/calib/calib-x3-model.sh",
    "scripts/docs/doc-freshness.config.json",
    "scripts/docs/edit-assert",
    "scripts/docs/edit-assert-rule-template.yml",
    "scripts/docs/edit-assert.md",
    # ★ 2026-10-09（退场批-A3-ab-campaigns-20261009 · GAP-20261001-13/20261008-05 · 与 `EXCLUDES` 同批）：`scripts/evals/ab-campaigns.py`
    #   已登记退场（retire_ledger 187→188 · Go 真身 core/cmd/zerg/eval_ab_campaigns.go · 命令面 zerg eval run ab-campaigns）⇒
    #   盘上无此件、本条成空指（一条也排不掉）⇒ **摘除**（两器逐条一致）。
    # ★ 2026-10-09（退场批-A2-三件-20261009 · GAP-20261009-03/04 · 与 `EXCLUDES` 同批）：三件已登记退场
    #   （retire_ledger 184→187 · Go 真身 core/cmd/zerg/eval_{chat_harness,wall_argv,replay_fidelity}.go）⇒ 盘上无此件、
    #   本条成空指（一条也排不掉）⇒ **摘除**（两器逐条一致）。
    "scripts/evals/v24_full_test.py",
    "scripts/evals/_archive/v25_agent_tasks.py",
    "scripts/evals/_archive/v25_benchmark.py",
    "scripts/evals/_archive/v25_complex_tasks.py",
    "scripts/evals/_archive/v25_eval_task.py",
    "scripts/evals/_archive/v25_full_test.py",
    "scripts/evals/_archive/v25_m1_accept.py",
    "scripts/evals/_archive/v25_more_classes.py",
    "scripts/evals/_archive/v25_more_tasks.py",
    "scripts/evals/_archive/v25_ornith_tasks.py",
    "scripts/evals/_archive/v25_real10.py",
    "scripts/evals/_archive/v25_real10_v2.py",
    "scripts/evals/_archive/v25_real_tasks.py",
    "scripts/evals/_archive/v25_realproj.py",
    "scripts/evals/_archive/v25_research.py",
    "scripts/gates/accept-no-probe-selftest.sh",
    "scripts/gates/accept-no-probe.sh",
    # ── 2026-10-07 退役批（段2 · 2 件 · 与侧甲 `EXCLUDES` 同批 · 逐条一致）──
    #   `check-cli-contract.py` · `check-glossary.py` 已退场 ⇒ 本表（DROP_EXACT）删 2 条（entries 174 → 172）。
    "scripts/gates/check-doc-freshness.md",
    "scripts/gates/check-doc-meta.md",
    "scripts/gates/check-doc-name.md",
    "scripts/gates/check-gate-bootstrap.sh",
    "scripts/gates/check-gate-coverage.md",
# ★ 2026-10-08（退役批8-20261008 · DEV-2002 · GAP-20261007-16）：`scripts/gates/check-help-shape.py` 已登记退场
#   （retire_ledger 2026-10-08 · Go 真搬 `core/cmd/zerg/check_help_shape.go` 在盘 ＋ inproc 键 `check-help-shape`）⇒ 盘上无此件、
#   本条成空指 ⇒ **摘行**；两器同批（`EXCLUDES` 与镜像器 `DROP_EXACT` 同步摘除）。生效排除条数 −1。

    # ★ 2026-10-08（退役续批4-20261008 · GAP-20261001-13）：`scripts/gates/check-slice.py` 已登记退场
    #   （retire_ledger 2026-10-08 · Go 真搬 `core/cmd/zerg/check_slice.go` 在盘 ＋ inproc 键 `check-slice`）⇒ 盘上无此件、
    #   本条成空指 ⇒ **摘行**；两器同批（镜像器 `DROP_EXACT` 同步摘除）。生效排除条数 −1。
    "scripts/gates/check-version-sources.md",
    "scripts/gates/check-wired-scripts.md",
    # ★ 2026-10-08（退役批9-20261008 · DEV-2013）：`scripts/gates/check-wired-scripts.py` 已登记退场（Go 真搬 check_wired_scripts.go ＋ inproc 键）
    #   ⇒ 盘上无此件、本条成空指 ⇒ 摘行；两器同批（EXCLUDES 同步摘除）。生效排除条数 −1。
    "scripts/gates/cli-contract-baseline.json",
    "scripts/gates/doc-cmds-baseline.json",
    "scripts/gates/gate-coverage.config.json",
    "scripts/gates/mutate-scan",
    "scripts/gates/mutate-scan.md",
    "scripts/gates/precommit-gates.md",
    "scripts/gates/precommit-gates.sh",
    "scripts/gates/probe-build-all-wall-wiring.sh",
    "scripts/gates/redaction-probes.sh",
    "scripts/gates/slice-probes.json",
    "scripts/gates/two-states-gate-mutate.py",
    # 2026-10-13（GAP-20261013-11 · 本机步取源牙 · 与 `publish/excludes.txt` + 侧甲 `EXCLUDES` + `公开标记.tsv` 三处同批）：门禁「本机步取源」静态判据 —— 判据件不开源（同目录 accept-no-probe* 同规）。
    "scripts/gates/check-upgrade-local-source.sh",
    # 2026-10-13（GAP-20261013-13 · agent 单元名缺省牙 · 与 `publish/excludes.txt` + 侧甲 `EXCLUDES` + `公开标记.tsv` 三处同批）：门禁「agent 单元名缺省」静态判据 —— 判据件不开源（同目录 accept-no-probe* 同规）。
    "scripts/gates/check-agentd-unit-default.sh",
    "scripts/gates/check-build-cocoon-optin.sh",
    "scripts/sandbox/test-fleet-sandbox.sh",
    "scripts/sandbox/test-relay-sandbox.sh",
    "scripts/sandbox/test-setup-sandbox.sh",
    "scripts/sandbox/test-update-sandbox.sh",
    "scripts/svc/fleet-relay.sh",
    # ★ 2026-10-08（退场批 · 九面摘行）：`scripts/svc/archive-mount.sh` 已登记退场（retire_ledger
    # 2026-10-08 · DEV-2031 · Go 真搬 core/cmd/zerg/archive_mount.go · 命令面 `zerg archive mount`）
    # ⇒ 盘上无此件、本条成空指 ⇒ **摘行**；两器同批（侧甲 `EXCLUDES` 同步摘除）。生效排除条数 −1。
    # ★ 2026-10-08（退场批7 · 九面摘行）：`scripts/svc/zerg-cron-submit.sh` 已登记退场
    #   （retire_ledger 2026-10-08 · 干净候选 · 零消费者 · 主控 cron 任务提交器本版无调用方）
    #   ⇒ 盘上无此件、本条成空指 ⇒ **摘行**；两器同批（侧甲 `EXCLUDES` 同步摘除）。生效排除条数 −1。
    # 2026-09-23（`T-03` 公开文档面收口 · **三处同批登记**）：门㉝ 本件内置词表**逐条写着哪些词属私有面**
    #（`AHZ`/`BXC`/`Zerg-docs`/缺口号/私有编写角色称谓/私有模型代号/私有卷路径 …）⇒ 让它跟着公开面走，
    #   等于把「哪些别写」的答案**连同判据一起**发出去（同 `scripts/公开标记.tsv` 的 D3 口径）⇒ **不进公开面**。
    #   三处 = 本数组 + `scripts/build/publish-public.sh` 的 `EXCLUDES` + `scripts/公开标记.tsv`（`public=no`）；
    #   漂移由 `check-publish-face-sync.py` 判据⑥ 秒级兜住。★ 本件**判的**是 `publish/docs/**` + 根面 8 件
    #   （不含 `publish/` 机制件、也不含 `scripts/gates/` 自身）⇒ 本数组这一条与它自己的自豁免**不是**同一件事。
    "scripts/wall/two-states-wall-evidence.py",
    "scripts/wall/wall-bridge-mutate.py",
    "scripts/wall/wall-macos-evidence.py",
    "scripts/wall/wall-macos-mutate.py",
    # ★ 2026-10-08（退场批9-20261008 · GAP-20260926-194）：`scripts/x3/zerg-egg.py` 已登记退场
    #   （retire_ledger 2026-10-08 · Go 真搬 `core/cmd/zerg/zerg_egg.go` 在盘 ＋ inproc 键 `zerg-egg`）⇒ 盘上无此件、
    #   本条成空指 ⇒ **摘行**；两器同批（镜像器 `DROP_EXACT` 同步摘除）。生效排除条数 −1。
    # ── 2026-09-21（公开线⑥ · Mr2109「按建议」）：下面 6 件由 `public=no` 改判 `yes` ⇒ 从本数组**拿掉** ──
    # 原样逐条抄 `scripts/build/publish-public.sh` 的 EXCLUDES 同段（那一份是单一真源，本数组只做逐条同步）：
    #   scripts/gates/check-shell-unicode-vars.py · check_version.py · check-gotoolchain.py ·
    #   check-compat-manifest.py · check_docs.py · scripts/evals/make-manifest.py。
    # 依据：公开 CI 自己在跑这 6 件 ⇒ 属公开面（判据①）；两器必须一致，漂移由同步门判据⑥ 秒级兜住。
    # 2026-09-24（`T-13` 公开面漂移锚落地 · **三处同批登记**）：`scripts/公开标记.tsv:175` 逐字判
    #   `public=no`（判据绑私有面：件头把设计真源与逐字引文全指向仓外 `Zerg-docs/项目文档/v2.5.12/`
    #   且逐条带私有编号 `Q-…`/`E-2`）⇒ 与 `check-public-marks.py` 同族同规：**不进公开面**。
    #   三处 = 本数组 + `publish-public.sh` 的 `EXCLUDES` + `scripts/公开标记.tsv`（`public=no`）——
    #   收前现读 `check-publish-face-sync.py` 判据⑥ rc=1（逐字「镜像器仍发 1 条 ⇒ 会进产出树」），
    #   本条与 `EXCLUDES` 同批补齐后 rc=0；漂移由该门判据①/⑥ 秒级兜住。
    # 2026-09-24（`T-14` 公开面命令名抽取器 + 反向探针落地 · **三处同批登记**）：`scripts/公开标记.tsv`
    #   同批判 `public=no`（判据绑私有面：件头把设计真源与逐字引文全指向仓外 `Zerg-docs/项目文档/v2.5.12/`
    #   且逐条带私有编号 `T-14`/`Q-137`/`Q-131`）⇒ 与 `check-public-marks.py` / 门㉝ / 漂移锚同族同规：
    #   **不进公开面**。三处 = 本数组 + `scripts/build/publish-public.sh` 的 `EXCLUDES` +
    #   `scripts/公开标记.tsv`（`public=no`）—— 漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。
    # 2026-09-24（`T-12` 公开面成对闸落地 · **三处同批登记**）：`scripts/公开标记.tsv` 同批判 `public=no`
    #   （判据绑私有面：件头把设计真源与逐字引文全指向仓外 `Zerg-docs/项目文档/v2.5.12/`
    #   且逐条带私有编号 `T-12`/`E-1`/`Q-128`）⇒ 与 `check-public-marks.py` / 门㉝ / 漂移锚 /
    #   命令名抽取器同族同规：**不进公开面**。三处 = 本数组 + `scripts/build/publish-public.sh` 的
    #   `EXCLUDES` + `scripts/公开标记.tsv`（`public=no`）—— 漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。
    # 2026-09-24（**波4 · 序89** · 组4 `W-04` 新判据件落地 · **三处同批登记**）：`scripts/公开标记.tsv`
    #   同批判 `public=no`（判据绑私有面：件头把判据来源与逐字引文全指向仓外 `Zerg-docs/项目文档/v2.5.12/`
    #   且逐条带私有编号 `W-04`/`W-06`/`R24`）⇒ 与 `check-public-marks.py` / 门㉝ / 漂移锚 / 命令名抽取器 /
    #   成对闸同族同规：**不进公开面**。三处 = 本数组 + `scripts/build/publish-public.sh` 的 `EXCLUDES` +
    #   `scripts/公开标记.tsv`（`public=no`）—— 漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。
    # 2026-09-24（**波5 · 序90** · 组4 `W-05` 新判据件落地 · **三处同批登记**）：`scripts/公开标记.tsv`
    #   同批判 `public=no`（判据绑私有面：件头把判据来源与逐字引文全指向仓外 `Zerg-docs/项目文档/v2.5.12/`
    #   且逐条带私有编号 `W-05`/`W-31`/`R47`）⇒ 与 `check-public-marks.py` / 门㉝ / 漂移锚 / 命令名抽取器 /
    #   成对闸同族同规：**不进公开面**。三处 = 本数组 + `scripts/build/publish-public.sh` 的 `EXCLUDES` +
    #   `scripts/公开标记.tsv`（`public=no`）—— 漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。
    # 2026-09-24（**波6 · 序70** · 组3 §一 序12 / 缺口 `Q-012` · **三处同批登记**）：
    #   `scripts/公开标记.tsv` 同批判 `public=no`（判据绑私有面：件头把判据来源与逐字引文全指向仓外
    #   `Zerg-docs/项目文档/v2.5.12/` 且逐条带私有编号 `Q-012`/`G-20`/`G-45`）⇒ 与 `check-public-marks.py`
    #   / 门㉝ / 漂移锚 / 命令名抽取器 / 成对闸同族同规：**不进公开面**。三处 = 本数组 +
    #   `scripts/build/publish-public.sh` 的 `EXCLUDES` + `scripts/公开标记.tsv`（`public=no`）——
    #   漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。
    # 2026-09-24（**波8 · 序98** · 组4 §二.1 `W-14` · **三处同批登记**）：`scripts/公开标记.tsv` 同批
    #   判 `public=no`（判据绑私有面：件头与八条规则的出处全指向仓外 `Zerg-docs/项目文档/v2.5.12/`，
    #   且逐条带私有编号 `W-14`/`R43`）⇒ 与 `check-public-marks.py` / 门㉝ / 漂移锚 / 命令名抽取器 /
    #   成对闸同族同规：**不进公开面**。三处 = 本数组 + `scripts/build/publish-public.sh` 的 `EXCLUDES` +
    #   `scripts/公开标记.tsv`（`public=no`）—— 漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。
    # 2026-09-24（**波9 · 序104** · 组4 §二.2 `W-21`（跨件合并 · `研-影:122` `G-15` · `研-禁:131` `R-18`）·
    #   **三处同批登记**）：`scripts/公开标记.tsv` 同批判 `public=no`（判据绑私有面：件头把判据来源与逐字
    #   引文全指向仓外 `Zerg-docs/项目文档/v2.5.12/` 且逐条带私有编号 `W-21`/`R-18`/`G-15`）⇒ 与
    #   `check-public-marks.py` / 门㉝ / 漂移锚 / 命令名抽取器 / 成对闸同族同规：**不进公开面**。三处 = 本
    #   数组 + `scripts/build/publish-public.sh` 的 `EXCLUDES` + `scripts/公开标记.tsv`（`public=no`）——
    #   漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。
    # 2026-09-24（**波2 遗留的两器漂移 · 本笔顺手修** · 判据 = `check-publish-face-sync.py` 判据⑥）：
    #   `scripts/公开标记.tsv` 已判 `scripts/gates/check-unsubstituted-placeholders.py` 为 `public=no`，
    #   但本数组与 `scripts/build/publish-public.sh` 的 `EXCLUDES` 两处都没收 ⇒ 判据⑥ 报「表说 no、
    #   链上却仍会发 1 条」。照判据⑥ 的处置取「收进 `EXCLUDES` + `DROP_EXACT`」这一条（不许改判据凑绿 ✗）。
    # 2026-09-24（**波11 · 序125** · 组4 §二.4 `W-43`（`研-禁:120` `R-07`）· **三处同批登记**）：
    #   `scripts/gates/check-git-env-hygiene.py` ＋同件说明书 `.md` —— **hook / 门禁脚本对外仓·合成仓的
    #   git 调用先清环境**（清面 ⊇ `git rev-parse --local-env-vars` 全量 · 默认报告档 / `--strict` 阻断档 ·
    #   本笔不挂门）。`scripts/公开标记.tsv` 同批判 `public=no`（判据绑私有面：件头把判据来源与逐字引文
    #   全指向仓外 `Zerg-docs/项目文档/v2.5.12/` 且逐条带私有编号 `W-43`/`R-07`）⇒ 与 `check-public-marks.py`
    #   / 门㉝ / 漂移锚 / 命令名抽取器 / 成对闸同族同规：**不进公开面**。三处 = 本数组 +
    #   `scripts/build/publish-public.sh` 的 `EXCLUDES` + `scripts/公开标记.tsv`（`public=no`）——
    #   漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。
    "scripts/gates/check-git-env-hygiene.md",
    # 2026-09-24（**波12 · 序77** · 组3 §一 序33 `Q-036` · **三处同批登记**）：
    #   `scripts/gates/check-gap-ledger-face.py` —— **两套手写缺口账的表头 / 状态值域闭集 ↔ 现读对拍**
    #   （四件账的表头逐字句与状态列取值必须有闭集登记 · 值域外 ⇒ rc=1 并点名 ·
    #   **已挂门**：`gates` scope · 门㉟ · `tri` 阻断 · 在默认集 · 门表 105 → 107 · 不进快速档）。
    #   判据绑私有面：件头把判据来源与逐字引文**全指向仓外** `Zerg-docs/项目文档/v2.5.12/` 且带私有编号
    #   `Q-036` ⇒ 与 `check-public-marks.py` / 门㉝ / 漂移锚 / 命令名抽取器 / 成对闸同族同规：**不进公开面**。
    # 2026-09-24（**波12 · 序127** · 组4 §二.4 `W-45`（`研-禁:130` `R-17` · `研-禁:133` `R-20`）·
    #   **三处同批登记**）：`scripts/gates/check-anchor-uniqueness.py` —— **内容锚唯一性自检**（锚号带类型
    #   前缀 · 每条内容锚在目标件里 `grep -F` 恰好命中 1 处 · 0 命中 / 多命中 ⇒ 必报 ·
    #   **已挂门**：`gates` scope · 门㊱ · `tri` 阻断 · 在默认集 · 门表 105 → 107 · 不进快速档）。
    #   判据绑私有面（同上一段：来源与逐字引文全在仓外 `Zerg-docs/` · 私有编号 `W-45`/`R-17`/`R-20`）。
    #   三处 = 本数组 + `scripts/build/publish-public.sh` 的 `EXCLUDES` + `scripts/公开标记.tsv`（`public=no`）——
    #   漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。
    # 2026-09-24（**波13 · 序82** · 组3 §一 序48 `Q-066` · **三处同批登记**）：
    #   `scripts/gates/check-pending-decisions.py` —— **作业单「待拍 / 已拍」闭集值域 + 条数**
    #   （值域 ∈ `已拍`/`已入账`/`待拍` · 条数按**条命中**与作业单逐条对拍 · 每条依据 `grep -F` 恰好 1 处 ·
    #   「行命中」只作对照格；**已挂门**：`gates` scope · 门㊲ · `tri` 阻断 · 在默认集 · 门表 107 → 109 ·
    #   不进快速档）。判据绑私有面：件头把判据来源与逐字引文**全指向仓外** `Zerg-docs/项目文档/v2.5.12/`
    #   且带私有编号 `Q-066` ⇒ 与 `check-public-marks.py` / 门㉝ / 漂移锚 / 命令名抽取器 / 成对闸
    #   同族同规：**不进公开面**。
    # 2026-09-24（**波13 · 序129** · 组4 §二.4 `W-47`（`研-禁:125` `R-12` 学 · `Q-010`/`Q-076`）·
    #   **三处同批登记**）：`scripts/gates/check-verdict-record.py` —— **「算不算过」的机器读落点 +
    #   稳定指纹**（落点面：判据件结论不许写 `/tmp` · 本件自豁免且打印理由；指纹面：内容算出 ·
    #   不含行号 / 排版；可比性走显式 `--compare`；**已挂门**：`gates` scope · 门㊳ · `tri` 阻断 ·
    #   在默认集 · 门表 107 → 109 · 不进快速档）。判据绑私有面（同上一段：来源与逐字引文全在仓外
    #   `Zerg-docs/` · 私有编号 `W-47`/`R-12`/`Q-010`/`Q-076`）。
    #   三处 = 本数组 + `scripts/build/publish-public.sh` 的 `EXCLUDES` + `scripts/公开标记.tsv`（`public=no`）——
    #   漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。
    # 2026-09-24（**波14 · 序84** · 组3 §一 序54 `Q-073`「两张账的编号没对齐」· **三处同批登记**）：
    #   `scripts/gates/check-idspace-map.py` —— **号段映射一格**（判对象 = **仓外** `Zerg-docs/项目文档/
    #   v2.5.12/` 的登记件两张表：§二 映射表 / §三 同号两义登记）：记号在同一条号线上唯一（唯一白名单 =
    #   逐字「≥2：登记行 + 入账行」）· 跨 ≥2 条号线重名**必登记**（同号两义 ⇒ 红）· 三列值域 ·
    #   缺件 / 表头缺 / 映射表空 ⇒ rc=2（不给结论）；**已挂门**：`gates` scope · 门㊴ · `tri` 阻断 ·
    #   在默认集 · 门表 109 → 111 · 不进快速档。判据绑私有面（来源与逐字引文全在仓外 · 私有编号 `Q-073`）。
    # 2026-09-24（**波14 · 序120** · 组4 §二.3 `W-37`（`研-归:70` `C3`/`C4`/`Q-009` · `研-归:71` `C4`/`E4`/`Q-011`）·
    #   **三处同批登记**）：`scripts/gates/check-two-pass-identity.py` —— **同一判据跑两遍 · 逐字对拍**
    #   （J1：剥掉「运行时刻」抖动登记后 `sha256` 同值 · 原始两值照实打印；J2/J3 对象口径：只对
    #   只读/已封出结论 · 可变件逐条「无可比基准」+ rc=8 · 不许给绿）；**已挂门**：`gates` scope · 门㊵ ·
    #   `tri` 阻断 · 在默认集 · 门表 109 → 111 · 不进快速档。判据绑私有面（同上一段 · 私有编号
    #   `W-37`/`Q-009`/`Q-011`）。
    #   三处 = 本数组 + `scripts/build/publish-public.sh` 的 `EXCLUDES` + `scripts/公开标记.tsv`（`public=no`）——
    #   漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。
    # 2026-09-24（**波15 · 序136** · 组4 §二.4 `W-54`（`研-禁:139` `R-26` · 与组3 `Q-062` 同条）·
    #   **三处同批登记**）：`scripts/gates/check-private-path-forms.py` —— **过滤 / 脱敏面形态枚举 +
    #   成对负控**（E1 出处可核 · E2 枚举齐全 · E3 覆盖或登记 · E4 实例≠形态只打不红）；**已挂门**：
    #   `gates` scope · 门㊷ · `tri` 阻断 · 在默认集 · 门表 111 → 113 · 不进快速档。判据绑私有面
    #   （同上一段：形态表逐字列着私有卷名 / 私有仓路径 / 私有项目名与代号 · 私有编号 `W-54`/`R-26`）。
    #   三处 = 本数组 + `scripts/build/publish-public.sh` 的 `EXCLUDES` + `scripts/公开标记.tsv`（`public=no`）——
    #   漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。
    # 2026-09-24（**缺口 `Q-210`** · 账 §附录四十六 · 脚本面 · ★★★ · **三处同批登记**）：
    #   `scripts/gates/check-signature-identity.py` —— **签名档三格**（G1 `Identifier` ≠ `a.out` ·
    #   G2 `flags` 不含 `adhoc` · G3 `Signature` ≠ `adhoc`；被判件 = `bin/zerg` + `bin/zerg-core`）。
    #   **已挂门**：`gates` scope · 门㊸ · `tri` 阻断 · 在默认集 · 门表 **113 → 114** · **不进快速档**
    #   （要 `codesign` + 盘上重编过的 `bin/` 两件 ⇒ 非 macOS 必然 rc=2 · 同门㉑/㉔ 口径）。
    #   为什么排它：本 scope 其余判据件同规 —— **门脚本本体不进产出树**（判据/退码/自检夹具这一整套
    #   是本仓私有面的运维判据，公开面只讲「虫族是什么」）。
    #   三处 = 本数组 + `scripts/build/publish-public.sh` 的 `EXCLUDES` + `scripts/公开标记.tsv`
    #   （`public=no` · 同批登记）；漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。
    # ── 2026-09-26（**公开线 · 攒批修 第 2/3 笔**：判据 B2「漏登记」已清零的那 25 件**同批收处置**）──
    #   ★ 上一笔已给 `scripts/公开标记.tsv` 追 25 行 `public=no`（11 只门脚本 + 14 件夹具 ⇒ B2 当场 rc 1→0）。
    #     但**登记完必须同批收处置**：判据⑥ 只看得见**已跟踪件**（`zerg gate check check-publish-face-sync` 现读的
    #     `git ls-files`）⇒ 这批一入库，⑥ 立刻报「表说 no、链上却仍会发 25 条」⇒ 本批同批收进两器。
    #   ★ 粒度照现写法：11 只门脚本**逐件**（本表）；14 件夹具**目录级**一条 —— 但它走
    #     `DROP_PREFIX`（本表是精确匹配，目录条目写这里排不掉子件 = 空指），见本文件 :86 上方那一行。
    #   ★ 三处同批 = 本数组 + `scripts/build/publish-public.sh` 的 `EXCLUDES` + `scripts/公开标记.tsv`
    #     （`public=no`）；漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。**净增 11 条 · 无删行**。
    "scripts/gates/all.sh",                      # 门面统一入口（判据面 = 门禁面本体 ⇒ 与门脚本同族）
    "scripts/gates/mutation-smoke.sh",           # 变异自检工装（内部体检用 · 发布侧用不上）
    # ── 2026-09-26（**公开面收口 · 今晚新落三只门/件同批收** · 与 `EXCLUDES` 逐条一致）──
    #   三件现读**均未跟踪**（`git ls-files` 查无）⇒ 判据⑥ 此刻暂无声；**一旦 `git add` 即报**
    #   「表说 no、链上却仍会发 3 条」rc=1 ⇒ 本批**在入库之前**先收排除，不留出闸窗口。
    #   逐件为什么排它 = `scripts/build/publish-public.sh` 的 `EXCLUDES` 同批段落（那一份写全）+
    #   `scripts/公开标记.tsv` 同批三行（`public=no`）—— 漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。
    #   净增 3 条 · 无删行。
    "scripts/gates/real-gates.sh",                   # 门面真跑档（面 = 门禁面本体 · 内嵌私有落点名册）
    # ── 2026-09-26（**公开面收口 · 攒批第 4 笔 · 收 B2 剩余 2 件** · 与 `EXCLUDES` 逐条一致）──
    #   两件现读**均未跟踪**（`git ls-files` 查无）⇒ 判据⑥ 此刻暂无声；**一旦 `git add` 即报**
    #   「表说 no、链上却仍会发 2 条」rc=1 ⇒ 本批**在入库之前**先收排除，不留出闸窗口。
    #   逐件为什么排它 = `scripts/build/publish-public.sh` 的 `EXCLUDES` 同批段落（那一份写全）+
    #   `scripts/公开标记.tsv` 同批两行（`public=no` · 缺口 `GAP-20260926-104`）—— 漂移由
    #   `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。净增 2 条 · 无删行。
    # ★ 2026-10-08（退役续批4-20261008 · GAP-20261001-13）：`scripts/docs/gen-gap-ledger.py` 已登记退场
    #   （retire_ledger 2026-10-08 · Go 真搬 `core/cmd/zerg/gen_gap_ledger.go` 在盘 ＋ inproc 键 `gen-gap-ledger`）⇒ 盘上无此件、
    #   本条成空指 ⇒ **摘行**；两器同批（镜像器 `DROP_EXACT` 同步摘除）。生效排除条数 −1。
    # ── 2026-09-28（**公开面收口 · 9/28 新落两件同批收** · 与 `EXCLUDES` 逐条一致）──
    #   两件现读**均未跟踪**（`git ls-files` 查无）⇒ 判据⑥ 此刻暂无声；**一旦 `git add` 即报**
    #   「表说 no、链上却仍会发 2 条」rc=1 ⇒ 本批**在入库之前**先收排除，不留出闸窗口。
    #   逐件为什么排它 = `scripts/build/publish-public.sh` 的 `EXCLUDES` 同批段落（那一份写全）+
    #   `scripts/公开标记.tsv:231-232` 同批两行（`public=no`）—— 漂移由
    #   `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。净增 2 条 · 无删行。
    # ★ 2026-10-08（退役批7-20261008 · GAP-20260926-48 · DEV-1998）：`scripts/docs/check-outrepo-dead-refs.py` 已登记退场（retire_ledger 2026-10-08 · Go 真搬 `core/cmd/zerg/check_outrepo_dead_refs.go` 在盘 ＋ inproc 键 `check-outrepo-dead-refs`）⇒ 盘上无此件、本条成空指 ⇒ **摘行**；两器同批（`EXCLUDES` 与镜像器 `DROP_EXACT` 同步摘除）。生效排除条数 −1。
    # ★ 2026-10-08（退场批9-20261008 · GAP-20260926-94）：`scripts/dev/writer-lock.sh` 已登记退场
    #   （retire_ledger 2026-10-08 · Go 真搬 `core/cmd/zerg/writer_lock.go` 在盘 ＋ inproc 键 `writer-lock`）⇒ 盘上无此件、
    #   本条成空指 ⇒ **摘行**；两器同批（镜像器 `DROP_EXACT` 同步摘除）。生效排除条数 −1。
    # ── 2026-09-28（**公开面收口 · 9/28 新落第四件同批收** · 与 EXCLUDES 逐条一致）──
    #   本件现读**未跟踪**（git ls-files 查无）⇒ 判据⑥ 此刻暂无声；**一旦 git add 即报**
    #   「表说 no、链上却仍会发 1 条」rc=1 ⇒ 本批**在入库之前**先收排除，不留出闸窗口。
    #   逐件为什么排它 = `scripts/build/publish-public.sh` 的 `EXCLUDES` 同批段落（那一份写全）+
    #   `scripts/公开标记.tsv:234` 同批一行（`public=no`）—— 漂移由
    #   `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。净增 1 条 · 无删行。
# ── 2026-09-28（**公开面收口 · 批1 第五片 门75 同批收** · 与 EXCLUDES 逐条一致）──
#   逐件为什么排它 = `scripts/build/publish-public.sh` 的 `EXCLUDES` 同批段落（那一份写全）——
#   判据绑**本机状态目录**（缺口账真源 `$ZERG_STATE_DIR` / `~/.zerg/state/zerg-cli-gaps.jsonl`）。
# ── 2026-09-29（**公开面收口 · 今晚新落同批收** · 与 EXCLUDES 逐条一致）──
#   本件现读**已跟踪**（`git ls-files` 命中）⇒ 判据⑥ 现读即报「表说 no、链上却仍会发 1 条」rc=1
#   ⇒ 本笔先收排除，不留出闸窗口。逐件为什么排它 = `scripts/build/publish-public.sh` 的 `EXCLUDES`
#   同批段落（那一份写全）+ `scripts/公开标记.tsv:112` 同批一行（`public=no`）—— 漂移由
#   `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。净增 1 条 · 无删行。
    # ★ 2026-10-08（GAP-20261008-05 · 与 `EXCLUDES` 同批）：`scripts/gates/repo-diffstat-check.py`
    #   已登记退场（薄壳委托正门 `zerg repo diffstat`）⇒ 盘上无此件、本条成空指 ⇒ **摘除**（两器逐条一致）。
    # ── 2026-09-29（**提速第一批两新件同批收** · 与 EXCLUDES 逐条一致）──
    #   两件现读**已跟踪**（`git ls-files` 命中 · 随 `73cb1437` 入库）⇒ 判据⑥ 现读即报
    #   「表说 no、链上却仍会发 2 条」rc=1 ⇒ 本笔先收排除，不留出闸窗口。逐件为什么排它 =
    #   `scripts/build/publish-public.sh` 的 `EXCLUDES` 同批段落（那一份写全）+
    #   `scripts/公开标记.tsv:241/242` 同批两行（`public=no`）—— 漂移由
    #   `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。净增 2 条 · 无删行。
    "scripts/gates/shard-go-test.sh",                # 贵步分片并发执行器（判据 = 门禁贵步怎么切）
    # ── 2026-09-29（**提速第二批 · 门77 墙钟棘轮接线**「同批随动 · 与 EXCLUDES 逐条一致」）──
    #   两件 = 墙钟棘轮的**基线件**与 **append-only 台账**；`scripts/公开标记.tsv` 同批两行（`public=no`）——
    #   漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。净增 2 条 · 无删行。
    "scripts/gates/wallclock-baseline.json",         # 三档 secs 现值容器（daily = 实测 24.763s · 只许降）
    "scripts/gates/wallclock-audit.jsonl",           # append-only 台账（每一次 --write 逐条留痕）
    # ── 2026-09-29（**提速第三批 · 核章档（第四档）新件同批收**「同批随动 · 与 EXCLUDES 逐条一致」）──
    #   本件 = 核章档（第四档）判据件（章链覆盖 + 新鲜度 + 链式摘要 · 不真跑）；`scripts/公开标记.tsv` 同批
    #   一行 `public=no` —— 漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。净增 1 条 · 无删行。
    # ── 2026-09-30（**第三批 甲④ 两新件同批收**「同批随动 · 与 EXCLUDES 逐条一致」）──
    #   两件 = 新命令随动总账判据件与其冻结 path 基线件；`scripts/公开标记.tsv` 同批两行
    #   （`public=no`）—— 漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。净增 2 条 · 无删行。
    "scripts/gates/newcmd-paths-baseline.json",   # 冻结的 path 全集基线（含私有命令树逐条 path）
    # ── 2026-09-30（**提速第二批 甲①②③ 三新件同批收**「同批随动 · 与 EXCLUDES 逐条一致」）──
    #   三件 = 受影响步选择 + 输入指纹缓存 + bench 汇总（均门禁侧工具件 · 只报告/留痕档）；`scripts/公开标记.tsv`
    #   同批三行（`public=no`）—— 漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。净增 2 条 · 无删行。
    # ── 2026-09-30（**核章档章账换落点 · N6 修 + 两器排除同批收**「同批随动 · 与 EXCLUDES 逐条一致」）──
    #   章账落点改 `scripts/gates/seal/ledger.jsonl`（原路径与判据件 `seal-ledger.py` 同目录同基名
    #   ⇒ 撞 N6）；`scripts/公开标记.tsv` 同批一行 `public=no` —— 漂移由
    #   `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。净增 1 条 · 无删行。
    "scripts/gates/seal/ledger.jsonl",            # append-only 章账（升格真跑产物 · 不进产出树）
    # ── 2026-10-01（**提速第二批 甲① 受影响面选择器 · 第 0 刀 两新件同批收**「同批随动 · 与 EXCLUDES 逐条一致」）──
    #   两件 = 受影响面声明真源（`affected-map.json` · schema `affected-map/1` · 由同族机检件 `--emit`
    #   现读生成）与其**双向差集机检件**（`check-affected-map.py` · fail-closed · `--emit`/`--check`/
    #   `--self-test` 三选一）；`scripts/公开标记.tsv` 同批两行（`public=no` · 第 249/250 行）——
    #   漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。净增 2 条 · 无删行。
    "scripts/gates/affected-map.json",            # 件→步/面 声明真源（现读生成 · ✗ 手敲）
    # 2026-10-01（M1 批A · 判据注册表族三新件同批收 · 与 EXCLUDES 逐条一致）：
    "scripts/gates/judge-registry.json",          # M1 判据注册表真源（`--emit` 现读生成 · ✗ 手敲）
    "scripts/gates/judge-adoption.json",  # 门79 人签半真源（数据件·不进公开面）
    "scripts/gates/git-needs.tsv",  # 门57 R2-a 同族（EXCLUDES:123 + DROP_PREFIX:97 已在，本表此前缺 ⇒ 补齐不对称）
    # 2026-10-01（M1 批1 · 件级锁 judge-lock.py ＋ 台账读侧 check-judge-ledger.py · 与 EXCLUDES 逐条一致）：
    # 2026-10-02（**M2 主体入库随动件同批收** · 与 EXCLUDES 逐条一致）：
    #   随 `d2201183`（M2 判据搬 Go 主体入库）同落 `scripts/gates/` 且表判 `public=no` 的**三件**
    #   （`scripts/公开标记.tsv` 第 251 / 263 / 264 行）此前两器均漏收 ⇒ `check-publish-face-sync.py`
    #   判据⑥ 现读即报「表说 no、链上却仍会发 3 条」rc=1 ⇒ 本笔补两器排除，不留出闸窗口。净增 2 条 · 无删行。
    #   ① `scripts/gates/judge-run-ledger.jsonl` —— M1-08 读侧判据件的**运行台账真源**（append-only ·
    #      一行 = 一次转发；六字段 `raw_rc`/`detail`/`sha256`/`head`/`judge_resolved`/`dry_run`）⇒ 与同族
    #      append-only 台账 `baseline-audit.jsonl` / `wallclock-audit.jsonl` / `seal/ledger.jsonl` 同规：
    #      本仓私有运维账不进公开面（判据①：公开 CI 不跑它）。
    #   ② `scripts/gates/gate-check-write-tools.json` —— 门禁侧**分类台账**（schema `gate-check-write-tools/1` ·
    #      `items` 逐件 file/class/level/target；由同族机检件 `check-writer-guard.py` 的 G0/G1 双向差集机检）⇒
    #      与同族数据件 `judge-registry.json` / `affected-map.json` 同规：门禁侧数据件不进公开面。
    "scripts/gates/judge-run-ledger.jsonl",       # M1-08 读侧运行台账真源（append-only · 六字段）
    "scripts/gates/gate-check-write-tools.json",  # 门禁侧分类台账（写面分类真值表 · 由 check-writer-guard.py 机检）
    # 2026-10-04 收口批 · 三枚新门件（判据/普查/取证工具）不入产出树 ⇒ 三表同批（照 2026-10-02 门57 R2-a 先例）。
    "scripts/gates/overlay-guard.sh",
    # 2026-10-04 wave23 尾批 · 与 EXCLUDES 同批（三表同批）。
    #   ★ 2026-10-07 退役批：`check-write-face-gate.py` 已 Go 化退场 ⇒ 从本表摘除。
    "scripts/docs/inplace-window.py",
    # 2026-10-03 门57 R2-a / B9 判据⑥：取证靶 judge-targets.sh 此前只有 `公开标记.tsv` 判 no、
    #   本表与 EXCLUDES 均漏 ⇒ 门57 R2-a 点名「缺侧甲 + 侧乙」、B9 判据⑥「表说 no、链上却仍会发」。
    #   照处置「收进 EXCLUDES + DROP_EXACT」，本笔补本表。漂移由 check-publish-face-sync.py 判据①/⑥ 兜住。
    #   净增 1 条 · 无删行。
    "scripts/gates/judge-targets.sh",
    # ★ 2026-10-08（退役续批-20261008 · GAP-20260927-102）：`scripts/gates/check-selfcount.py` 已登记退场
    #   （retire_ledger 2026-10-08 · Go 真搬 `core/cmd/zerg/check_selfcount.go` 在盘 ＋ inproc 键 `check-selfcount`）⇒ 盘上无此件、
    #   本条成空指 ⇒ **摘行**；两器同批（镜像器 `DROP_EXACT` 同步摘除）。生效排除条数 −1。
    # 2026-10-04（缺口 `GAP-20260927-197` · 门93 dev-targets 静态断言接线 · `scripts/公开标记.tsv` 判 no）：
    #   表判 no 的件逐条收进本表（`DROP_EXACT` 精确匹配）⇔ 侧甲 `scripts/build/publish-public.sh` 的 `EXCLUDES`
    #   同批（两器逐条一致）；照处置取「收进 EXCLUDES + DROP_EXACT」（**不许**放宽判据凑绿 ✗）。净增 1 条 · 无删行。
    # 2026-10-04（随动批 · 门94/门95/门96 三判据件接线 · `scripts/公开标记.tsv` 判 no）：
    #   表判 no 的件逐条收进本表（`DROP_EXACT` 精确匹配）⇔ 侧甲 `scripts/build/publish-public.sh` 的 `EXCLUDES`
    #   同批（两器逐条一致）；照处置取「收进 EXCLUDES + DROP_EXACT」（**不许**放宽判据凑绿 ✗）。净增 1 条 · 无删行。
    # 2026-10-04 wave34 · 预存红收口（门57 R2-a / 判据⑥；三表同批）。净增 1 条 · 无删行。
    # 2026-10-05（GAP-20261005-31 新件门 · 与 `scripts/build/publish-public.sh` 的 `EXCLUDES` 同批 ·
    #   三表同批）：`scripts/gates/check-stale-frozen.py`（冻结件 stale 报告 · 只读只报 · 默认 rc=0）——
    #   判据件本体不进产出树（判据出处绑私有面缺口号 `GAP-20261005-31`；同目录 accept-no-probe* 同规）
    #   ⇒ 收进本表（`DROP_EXACT` 精确匹配）。与侧甲 `EXCLUDES` 逐条一致；漂移由
    #   `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。净增 1 条 · 无删行。
    # ── 2026-10-05（新件 `scripts/gates/check-verify-cmd-real.py` 落件 · 三表同批登记）──
    #   `scripts/gates/check-verify-cmd-real.py`（「判据须能真判」门 · 缺口 `GAP-20260926-55` ·
    #   报告档首版 · 只读）：判据件本体不进产出树（表 `scripts/公开标记.tsv:314` 判 `public=no`）⇒ 收进本表
    #   （`DROP_EXACT` 精确匹配 · 与侧甲 `EXCLUDES` / 侧乙 `DROP_PREFIX` 逐条一致）。净增 1 条 · 无删行。
    # ── 2026-10-07（**语言冻结门接入 · 门114 入表 · 新数据件** · 两器三表同批登记）──
    #   语言冻结门 `check-lang-freeze` 的冻结快照（schema `zerg-lang-freeze/1` · 由同件 `--emit` 现读生成）
    #   ⇒ 收进本表（`DROP_EXACT` 精确匹配 · 与侧甲 `EXCLUDES` / 侧乙 `DROP_PREFIX` 逐条一致；
    #   表 `scripts/公开标记.tsv` 判 `public=no`）。净增 1 条 · 无删行。
    "scripts/gates/lang-freeze-baseline.json",
    # ── 2026-10-08（**防波门数据件随动** · 两器三表同批登记）──
    #   `scripts/gates/py-go-pairing-drift.ratchet.json`（防波门 `check-py-go-pairing-drift` 的差集棘轮数据件 ·
    #   判据件本体 py 已于 2026-10-07 退役批 Go 化退场；Go 半 `check_py_go_pairing_drift.go:46` 仍消费本件）
    #   ⇒ 收进本表（`DROP_EXACT` 精确匹配 · 与侧甲 `EXCLUDES` 逐条一致；表 `scripts/公开标记.tsv:182` 判 `public=no`）。
    #   净增 1 条 · 无删行。
    "scripts/gates/py-go-pairing-drift.ratchet.json",
    # ★ 2026-10-08（退场批10-20261008 · GAP-20261008-05）：`scripts/gates/check-retire-consistency.py` 已登记退场
    #   （retire_ledger 2026-10-08 · Go 真搬 `core/cmd/zerg/check_retire_consistency.go` 在盘 ＋ inproc 键 `check-retire-consistency`）⇒ 盘上无此件、
    #   本条成空指 ⇒ **摘行**；两器同批（镜像器 `DROP_EXACT` 同步摘除）。生效排除条数 −1。
    # ★ 2026-10-08（退场批8-20261008 · GAP-20260928-59）：`scripts/gates/check-genflag-surface.py`
    #   已登记退场（retire_ledger 2026-10-08 · Go 真搬 `core/cmd/zerg/check_genflag_surface.go` 在盘 ＋ inproc 键
    #   `check-genflag-surface`）⇒ 盘上无此件、本条成空指 ⇒ **摘行**；与 `publish/excludes.txt`（真源）及侧甲 `EXCLUDES` 同批摘除。生效排除条数 −1。
    # ── 2026-10-11（DEV-2467 发布审计台账首版随动 · 与 `publish/excludes.txt` / 侧甲 `EXCLUDES` 逐条一致）──
    #   `scripts/gates/publish-audit.jsonl` —— 发布器 `publish/mirror-public.sh` 的 append-only **审计台账**
    #   （十四格 · 一行 = 一次真推送 / 拒绝 / 注记）：本仓发布面私有运维账 ⇒ 与同族 append-only 台账
    #   `baseline-audit.jsonl` / `wallclock-audit.jsonl` / `judge-run-ledger.jsonl` / `seal/ledger.jsonl` 同规：
    #   不进公开面（判据①：公开 CI 不跑它）。净增 1 条 · 无删行。
    "scripts/gates/publish-audit.jsonl",          # 发布审计台账真源（append-only · 十四格）
    # ── 2026-10-11（check-dryrun-semantics 说明书随动 · **三处同批登记**）──
    #   `scripts/gates/check-dryrun-semantics.md` —— 门⑩ 干跑语义「登记体例」说明书；判据真身在
    #   `core/cmd/zerg/check_dryrun_semantics.go`，本页只成文。件头引仓外 `Zerg-docs/项目文档/v2.5.12/`
    #   与私有编号（`GAP-20261010-31`）⇒ 与同族门脚本本体同规：不进公开面（判据①：公开 CI 不跑它）。
    #   表 `scripts/公开标记.tsv:171` 判 `public=no`；与本真源 `publish/excludes.txt` / 侧甲 `EXCLUDES` 逐条一致。
    "scripts/gates/check-dryrun-semantics.md",

    # ── 2026-10-11（DEV-2489 公开标记撤回 · 与 `publish/excludes.txt` / 侧甲 `EXCLUDES` 逐条一致）──
    #   `core/cmd/zerg/family_fleet_render_test.go` —— family_fleet.go（cmdFleetRender）的伴生回归牙：
    #   门public B3 现读命中私有面 28 处（家目录一类 ＋ 内网地址一类 ＋ 机型名一类），夹具值逐字抄真名册
    #   ⇒ 触私有面；`_test.go` 不是 `go build ./...` 的输入 ⇒ 不进公开面（与同族先例
    #   `scripts/sandbox-probes/README.md` 同规）。表 `scripts/公开标记.tsv:174` 判 `public=no`。净增 1 条 · 无删行。
    "core/cmd/zerg/family_fleet_render_test.go",
    # ── 2026-10-15（F48 清账 · 门57/public B2「漏登记」收口 · **三处同批登记**）──
    #   `scripts/gates/fast-excluded.txt` —— 快档「声明位」台账（门 `check-step-switch` 的「档位反向
    #   差集」断言的显式声明面 · 一行一个步名 ＋ 理由 · 只增不删）；判据真身 = Go 件
    #   `core/cmd/zerg/check_step_switch.go`，本件只成册、由该门现读消费 ⇒ 本仓门禁私有运维面：
    #   **不进产出树**（表 `scripts/公开标记.tsv` 判 `public=no`；缺口 `GAP-20260927-21`）。
    #   与真源 `publish/excludes.txt` / 侧甲 `EXCLUDES` 逐条一致。★ 净增 1 条 · 无删行。
    "scripts/gates/fast-excluded.txt",
    # ── 2026-10-21（gap6face ＋ mkcp 合笔 · **三处同批登记** ｜ 与侧甲 EXCLUDES / 真源 excludes.txt 逐条一致）──
    #   五件 = 对话评测三件（run_p0 · run_smoke · s5 注入夹具）＋ 主控看门狗两件（launchd 模板 ＋ 自愈脚本）；
    #   评测面要起模型、运维面要 launchd ⇒ 不进产出树（表 `scripts/公开标记.tsv` 第 211–215 行判 public=no）。
    #   ★ 净增 5 条 · 无删行。
    "scripts/chat-eval/run_p0.py",
    "scripts/chat-eval/run_smoke.py",
    "scripts/chat-eval/fixtures/injected-gaps.jsonl",
    "scripts/ops/core-watchdog.sh",
    "scripts/ops/com.zerg.watchdog.plist",
    # ── 2026-10-23（volume-ready 两件 · 与 `publish/excludes.txt` / 侧甲 `EXCLUDES` **三处同批**）──
    #   `scripts/ops/volume-ready-exec.sh`（卷就绪等待器 · 缺口 `GAP-20261013-16` B 案）＋ 其三条自测
    #   `volume-ready-exec.test.sh`：件内 `/Volumes/AHZ` 外置卷字面量（私有面 · 默认卷／示例 argv／
    #   判词三处）＋ 本机 launchd 运维面（公开 CI 无从 spawn）＋ 非 `go build ./...` 输入、无 add_step
    #   收它 ⇒ 不进产出树。表 `scripts/公开标记.tsv` 第 231–232 行判 `public=no`。★ 净增 2 条 · 无删行。
    "scripts/ops/volume-ready-exec.sh",
    "scripts/ops/volume-ready-exec.test.sh",
    # ── 2026-10-27（T-05 夜间全量门 ＋ T-09 确定性体检工装 · **三处同批登记** ｜ 与真源
    #    `publish/excludes.txt` / 侧甲 `EXCLUDES` 逐条一致）──
    #   表 `scripts/公开标记.tsv` 第 247–249 行判 `public=no`：`scripts/nightly-gate.sh` 委派私有侧
    #   `precommit-gates.sh` 全量档 ＋ core/agent 两棵 module 全测（含本机闸锁路径 / launchd 口径 ⇒
    #   公开树里没有它委派的门脚本，发出去只是个跑不动的壳）；`scripts/checks/determinism-lint.sh`
    #   的判据绑本仓 `core/**/*_test.go` 的存量债与基线件（发布侧用不上）。
    #   ★ **件级**落条目（✗ 不写目录 `scripts/checks`）：本表**精确匹配**（`rel in DROP_EXACT`），
    #     目录条目一条子件都排不掉（= 空指）；门76 面⑤ 亦按件名逐件比对 ⇒ 目录条目会红。
    #   ★ 净增 2 条 · 无删行。
    "scripts/nightly-gate.sh",
    "scripts/checks/determinism-lint.sh",
    # ── 2026-10-29（B16 D4「树内未登记件」收口 · **三处同批** ｜ 与真源 `publish/excludes.txt`
    #    末条 / 侧甲 `EXCLUDES` 末位逐条一致）──
    #   `scripts/nightly-gate.README.md` —— 上一条 `scripts/nightly-gate.sh` 的说明书（同族同档：
    #   本体不进产出树，说明书逐字写本机布局 —— 外置卷仓根 / 家目录状态目录 / launchd plist 落点）。
    #   表 `scripts/公开标记.tsv` 第 249 行判 `public=no`。
    #   ★ **件级**落条目（✗ 不写 `scripts/*.md` 通配）：本表**精确匹配**（`rel in DROP_EXACT`）。
    #   ★ 净增 1 条 · 无删行。
    "scripts/nightly-gate.README.md",
    # ★ 2026-10-29（同批补逗号 · 纯语法修复 · 零语义变更）：下列三件是 2026-10-23 批**照 bash 数组
    #   抄过来**时漏了行尾逗号 ⇒ Python 把三条**隐式拼接成一条**假路径（`…json`+`…md`+`…json`）：
    #   这三件在本表里**一条也没登记上**（实际排除靠侧甲 `publish/excludes.txt` 先判 ⇒ 未漏发），
    #   而那条假条目自己成一条**空指**。逐条补逗号后 = 3 条独立条目（三件皆 tracked ⇒ 空指 −1）。
    "scripts/gates/bucket-zero-close.json",
    "scripts/gates/check-doc-number-live.md",
    "scripts/gates/doc-number-live.config.json",
    # ── 2026-11-06（门57 R2-a 现读点名 6 件 · **三处同批** ｜ 与真源 `publish/excludes.txt`
    #    末批 6 条 / 表 `scripts/公开标记.tsv` 逐条一致）──
    #   六件皆已判 `public=no`：两枚判据件基线 json（`py-residue-baseline.json` 表第 43 行 /
    #   `affected-map-baseline.json` 表第 123 行 —— 门禁判据的数据件，进产出树无意义）、
    #   门内台账 `scripts/checks/determinism-violations.tsv`（表第 256 行）、
    #   测试夹具 `core/cmd/zerg/egg_logs_test.go`（表第 276 行 · 含本机机型名与端口样例）、
    #   内部 eval `scripts/evals/intent_find_eval.py`（表第 277 行）、
    #   构建工具内部用例 `scripts/build/cmd/zerg-build-all/cocoons_test.go`（表第 284 行）。
    #   侧甲已收、本表此前未收 ⇒ 镜像器仍会发（R2-a 6 件）。件级精确匹配 · ✗ 目录通配。
    #   ★ 净增 6 条 · 无删行。
    "scripts/gates/py-residue-baseline.json",
    "scripts/gates/affected-map-baseline.json",
    "scripts/checks/determinism-violations.tsv",
    "core/cmd/zerg/egg_logs_test.go",
    "scripts/evals/intent_find_eval.py",
    "scripts/build/cmd/zerg-build-all/cocoons_test.go",
    # ── 2026-11-06（门57 R2-b 入库前预警 1 件 · **三处同批** ｜ 与真源 `publish/excludes.txt` 末条 /
    #    表 `scripts/公开标记.tsv` 第 300 行逐条一致）──
    #   `scripts/gates/plan-bindings.json` —— 写面 × 计划绑定棘轮数据件（schema `plan-bindings/1`：
    #   `unbound_max:0` / `bindings_min:3` ＋ `_口径`/`_取数`/`_判据`/`_上调理由` 四格）；判据本体是 Go 件
    #   `core/cmd/zerg/plan_binding.go`（`pbTableRel` 现读消费），本件只承载本仓基线数字与取数口径 ⇒
    #   门禁侧数据件不进产出树（同族 `judge-registry.json` / `affected-map.json` / `wallclock-baseline.json`
    #   同规）。件级精确匹配（✗ 目录通配）。★ 净增 1 条 · 无删行。
    "scripts/gates/plan-bindings.json",
    # 2026-12-07（Q5/failures 族）：与 EXCLUDES 逐条一致（两器同批）
    "core/cmd/zerg/family_failures.go",
    "core/cmd/zerg/family_route_lock.go",
    "core/cmd/zerg/family_task_setmodel.go",
    # 2026-12-08：与 EXCLUDES 逐条一致（判据⑥ 同批）
    "scripts/gates/check-agent-unit.sh",
    "scripts/gates/check-audit-append-only.md",
    "scripts/gates/check-audit-append-only.py",
    "scripts/gates/check-audit-disk-match.md",
    "scripts/gates/check-audit-disk-match.py",
    "scripts/gates/zero-step-scripts.json",
    "scripts/ops-tools/failures-negctl.sh",
    "scripts/ops-tools/failures-zero-check.sh",
    "scripts/probe_first_token.py",
    "scripts/run_baseline.py",
}


def map_path(rel):
    """私有树路径 → 公开树路径；None = 不进公开面。"""
    if rel in DROP_EXACT or any(rel.startswith(p) for p in DROP_PREFIX):
        return None
    if rel in MAP_EXACT:
        return MAP_EXACT[rel]
    if rel == "docs/skills/tool-upgrade.md":      # 旧 overlay 的改名映射（保留以对齐）
        return "docs/design/工具升级规范.md"
    if rel.startswith("publish/docs/design/"):
        return "docs/design/" + os.path.basename(rel)
    if rel.startswith("publish/docs/"):
        base = os.path.basename(rel)
        if base in ("README.md", "README.zh-CN.md"):
            return base                            # README 家族放仓库根（语言切换互链）
        return "docs/" + base
    if rel.startswith("publish/ci/"):
        return ".github/workflows/" + os.path.basename(rel)
    if rel.startswith("publish/"):
        return None                                # 其余 publish/ 资产（规则表/白名单/黑名单）不进公开面
    return rel


# ── ui/Cargo.toml 的跨仓依赖解除（publish-public.sh §3a 的等价物，逐版本同样生效）──
# 逐茧解依赖（C9 第 4 步：圆桌派 + 文档；以后每加一个茧在这里加两行正则）：
#   ① 删掉 `optional` 的仓外 path 依赖行；
#   ② 删掉 default 里对它的引用（**整行**——default 现在是多项，故用「匹配任意 default 行」写死）；
#   ③ 把它的 feature 改回**同名空 feature**（`[]`）——公开快照没有 `dep:` ⇒ 永不被启用，
#      消除 cfg 警告，平台页照常编译（未装载形态）。
CARGO_TOML = "ui/Cargo.toml"
CARGO_SUBS = [
    (re.compile(r'^.*zerg-roundtable\s*=\s*\{\s*path\s*=.*$', re.M), ''),
    (re.compile(r'^.*zerg-cocoon-docs\s*=\s*\{\s*path\s*=.*$', re.M), ''),
    (re.compile(r'^\s*default\s*=\s*\[[^\]]*\]\s*$', re.M), ''),
    (re.compile(r'^\s*zerg-roundtable\s*=\s*\["dep:zerg-roundtable"\]\s*$', re.M),
     'zerg-roundtable = []  # 公开镜像：该虫茧（独立仓）不随发布——保留同名空 feature 以消除 cfg 警告'),
    (re.compile(r'^\s*zerg-cocoon-docs\s*=\s*\["dep:zerg-cocoon-docs"\]\s*$', re.M),
     'zerg-cocoon-docs = []  # 公开镜像：该虫茧（独立仓）不随发布——保留同名空 feature 以消除 cfg 警告'),
]
# ui/Cargo.lock 的**茧条目剔除**：path 依赖会在锁文件里留下 `[[package]] name = "zerg-…"` 块
# （无 source/path）与消费方的依赖清单引用。公开快照既然解了依赖，锁文件里就不该再留着这些条目
# （否则「快照不含茧」要被一张清单打脸；cargo 虽会自行重写，但产物本身应干净）。
# 每个茧：① 整个 [[package]] 块删掉；② 其它包的依赖清单里那一行删掉；③ 修掉被删行造成的悬空逗号。
CARGO_LOCK = "ui/Cargo.lock"
COCOON_CRATES = ("zerg-roundtable", "zerg-cocoon-docs")


def strip_cocoon_lock_entries(text):
    """从 Cargo.lock 文本里移除茧包（整块 + 依赖引用行）。

    只删行、**不**碰逗号：cargo 自己写的锁文件里每一项都带尾逗号，删掉一整行后剩下的仍规范；
    「顺手修逗号」反而会让全文件偏离 cargo 的规范形（下次构建整份重写 ⇒ 快照无谓 churn）。
    """
    blocks = text.split("[[package]]")
    kept = [blocks[0]]
    for blk in blocks[1:]:
        head = "\n".join(blk.split("\n")[:3])
        if any(('name = "%s"' % c) in head for c in COCOON_CRATES):
            continue                    # 整个包块丢弃
        lines = [ln for ln in blk.split("\n")
                 if not any(re.match(r'^\s*"%s",?\s*$' % re.escape(c), ln) for c in COCOON_CRATES)]
        kept.append("\n".join(lines))
    return "[[package]]".join(kept)


# ─────────────────────────── 子进程工具 ───────────────────────────

class GitError(RuntimeError):
    pass


def fingerprint_guard(paths):
    """规则指纹 + 自洽/缺件守卫（修 GAP-20260925-39「规则变更 ⇒ 状态失效重算」）。

    · 指纹面必须与声明面 `FINGERPRINT_ASSETS` **逐一相等**（✗ 不许「声明了却不算」——
      此前 `publish/excludes.txt` 被声明进 `FINGERPRINT_ASSETS` 却没被实际哈希 ⇒ 改排除表
      不改指纹 ⇒ 增量状态不失效 ⇒ 老件静默复用旧规则产物）；
    · 任一资产取不到 ⇒ **不给结论**（`GitError` ⇒ rc=2，✗ 不许当仍有效）。

    返回 `(整体指纹, 逐件指纹 map[声明名 → sha256])`；逐件 map 供运行期**点名变化项**。
    """
    declared, actual = set(FINGERPRINT_ASSETS), set(paths)
    if declared != actual:
        raise GitError("规则指纹面与声明面 FINGERPRINT_ASSETS 不一致（声明缺:%s · 实算多:%s）⇒ 拒绝出结论 rc=2"
                       % (sorted(declared - actual), sorted(actual - declared)))
    per_asset = {}
    for label in sorted(paths):
        p = paths[label]
        if not os.path.exists(p):
            raise GitError("规则指纹资产取不到：%s（%s）⇒ 拒绝出结论 rc=2（✗ 不许当仍有效）" % (label, p))
        with open(p, "rb") as fh:
            per_asset[label] = hashlib.sha256(fh.read()).hexdigest()
    h = hashlib.sha256()
    for label in sorted(per_asset):
        h.update(label.encode("utf-8") + b"\x00")
        h.update(bytes.fromhex(per_asset[label]))
    return h.hexdigest(), per_asset


def _run(argv, cwd=None, env=None, inp=None, text=True, check=True):
    r = subprocess.run(argv, cwd=cwd, env=env, input=inp, capture_output=True, text=text)
    if check and r.returncode != 0:
        err = r.stderr if isinstance(r.stderr, str) else (r.stderr or b"").decode("utf-8", "replace")
        raise GitError("命令失败(%d): %s\n%s" % (r.returncode, " ".join(argv), err.strip()))
    return r


def _s(b):
    return b.decode("utf-8", "replace") if isinstance(b, bytes) else b


class PrivateRepo:
    """私有仓 —— 只读访问。"""

    def __init__(self, path):
        self.path = os.path.abspath(path)
        if not os.path.isdir(os.path.join(self.path, ".git")):
            raise GitError("不是 git 仓：%s" % self.path)

    def git(self, args, text=True, check=True):
        return _run(["git", "-C", self.path] + args, text=text, check=check)

    def out(self, args):
        return self.git(args).stdout

    def out_bytes(self, args):
        return self.git(args, text=False).stdout

    def head(self):
        return self.out(["rev-parse", "HEAD"]).strip()

    def revs(self, spec):
        return [s for s in self.out(["rev-list", "--reverse", "--topo-order", spec]).split() if s]

    def parents_of(self, sha):
        return self.out(["rev-list", "--parents", "-n", "1", sha]).split()[1:]

    def changed(self, sha, parents):
        """[(status, old_path, new_path)] —— 与第一父提交的差分；根提交用 --root。"""
        args = ["diff-tree", "-r", "-z", "--name-status", "--no-commit-id"]
        args += [parents[0], sha] if parents else ["--root", sha]
        raw = _s(self.out_bytes(args))
        toks = raw.split("\0")
        res, i = [], 0
        while i < len(toks) and toks[i]:
            st = toks[i]
            if st[0] in ("R", "C"):
                res.append((st[0], toks[i + 1], toks[i + 2]))
                i += 3
            else:
                res.append((st[0], toks[i + 1], None))
                i += 2
        return res

    def ls_tree_map(self, sha, paths):
        """{path: (mode, blob_sha)}；分批调用避免命令行过长。"""
        res = {}
        for i in range(0, len(paths), 200):
            args = ["ls-tree", "-r", "-z", sha, "--"] + paths[i:i + 200]
            for t in [x for x in _s(self.out_bytes(args)).split("\0") if x]:
                meta, _, path = t.partition("\t")
                bits = meta.split()
                if len(bits) == 3 and bits[1] == "blob":
                    res[path] = (bits[0], bits[2])
        return res

    def ls_tree_all(self, treeish):
        """{path: (mode, blob_sha)} —— **整棵树**（不分批；全树模式用）。"""
        raw = _s(self.out_bytes(["ls-tree", "-r", "-z", treeish]))
        res = {}
        for t in [x for x in raw.split("\0") if x]:
            meta, _, path = t.partition("\t")
            bits = meta.split()
            if len(bits) == 3 and bits[1] == "blob":
                res[path] = (bits[0], bits[2])
        return res

    def commit_meta(self, sha):
        fmt = "%an%x00%ae%x00%ad%x00%cn%x00%ce%x00%cd"
        raw = self.out(["log", "-1", "--date=raw", "--format=" + fmt, sha]).rstrip("\n")
        an, ae, ad, cn, ce, cd = raw.split("\0")
        return {"an": an, "ae": ae, "ad": ad, "cn": cn, "ce": ce, "cd": cd}

    def commit_message_bytes(self, sha):
        return self.out_bytes(["log", "-1", "--format=%B", sha])


class CatFileBatch:
    """长驻 `git cat-file --batch`：整批只起一个进程读 blob（性能关键）。"""

    def __init__(self, repo_path):
        self.p = subprocess.Popen(["git", "-C", repo_path, "cat-file", "--batch"],
                                  stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
        self.ino, self.out_ = self.p.stdin, self.p.stdout

    def blob(self, sha):
        self.ino.write(sha.encode() + b"\n")
        self.ino.flush()
        header = self.out_.readline()
        parts = header.split()
        if len(parts) != 3:
            return None
        data = self.out_.read(int(parts[2]))
        self.out_.read(1)
        return data

    def close(self):
        try:
            self.ino.close()
            self.p.wait(timeout=5)
        except Exception:
            self.p.kill()


class MirrorRepo:
    """镜像产出仓（--out）：所有写操作都落这里；ref 只在整批成功后才更新。"""

    def __init__(self, out):
        self.out = os.path.abspath(out)
        self.fresh = not os.path.isdir(os.path.join(self.out, ".git"))
        self.gitdir = os.path.join(self.out, ".git")
        self.index = os.path.join(self.gitdir, "mirror-index")

    def init(self):
        os.makedirs(self.out, exist_ok=True)
        if not os.path.isdir(self.gitdir):
            _run(["git", "init", "-q", "-b", "main", self.out])
        self.env = os.environ.copy()
        self.env.update({"GIT_DIR": self.gitdir, "GIT_WORK_TREE": self.out, "GIT_CONFIG_NOSYSTEM": "1"})

    def git(self, args, env_extra=None, text=True, inp=None, check=True):
        env = dict(self.env)
        env.pop("GIT_INDEX_FILE", None)
        if env_extra:
            env.update(env_extra)
        argv = ["git", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null", "-c", "gc.auto=0"] + list(args)
        return _run(argv, env=env, text=text, inp=inp, check=check)

    def mi(self, args, env_extra=None, text=True, inp=None, check=True):
        """用**镜像索引**（差分暂存的舞台）。"""
        return self.git(args, env_extra=env_extra, text=text, inp=inp, check=check)

    def has_ref(self, ref="refs/heads/main"):
        r = self.git(["rev-parse", "--verify", "-q", ref], check=False)
        return r.returncode == 0 and _s(r.stdout).strip() != ""

    def origin_map(self, ref="refs/heads/main"):
        """{私有 sha: 镜像 sha} —— 从既有镜像提交的 trailer 读回（增量镜像用）。"""
        if not self.has_ref(ref):
            return {}
        fmt = "--format=%H%x1f%(trailers:key=" + TRAILER_KEY + ",valueonly)"
        raw = self.git(["log", fmt, ref]).stdout
        res = {}
        for line in raw.splitlines():
            if "\x1f" not in line:
                continue
            msha, _, origin = line.partition("\x1f")
            origin = origin.strip()
            if origin:
                res[origin] = msha.strip()
        return res

    def count(self, ref="refs/heads/main"):
        return int(self.git(["rev-list", "--count", ref]).stdout.strip()) if self.has_ref(ref) else 0

    def state_doc(self, ref="refs/heads/main"):
        """读**既有镜像元数据件**（`<ref>:.mirror-state`）→ dict；无 ref / 无件 / 解析失败 ⇒ {}。"""
        if not self.has_ref(ref):
            return {}
        r = self.git(["show", "%s:%s" % (ref, STATE_NAME)], check=False)
        if r.returncode != 0:
            return {}
        try:
            doc = json.loads(_s(r.stdout))
        except Exception:
            return {}
        return doc if isinstance(doc, dict) else {}

    def ls_tree_all(self, ref="refs/heads/main"):
        """{path: (mode, blob_sha)} —— 既有镜像树整棵（用于初始化「索引现状」表）。"""
        if not self.has_ref(ref):
            return {}
        raw = _s(self.git(["ls-tree", "-r", "-z", ref]).stdout)
        res = {}
        for t in [x for x in raw.split("\0") if x]:
            meta, _, path = t.partition("\t")
            bits = meta.split()
            if len(bits) == 3 and bits[1] == "blob":
                res[path] = (bits[0], bits[2])
        return res


# ─────────────────────────── 资产加载（复用既有门禁脚本）───────────────────────────

def _load_module(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    if spec is None or spec.loader is None:
        raise GitError("无法加载 %s" % path)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


# ═══════════════════ 退役态回落面（内化副本 · 解发布机制硬耦合）═══════════════════
# ★ 起因（2026-10-07 退役批 · 同族 `GAP-20261007-16`「判据件退役前置③」）：本器 `Assets` 原先
#   **硬载** `scripts/gates/check-history-secrets.py` 与 `scripts/gates/check-public-tree-private.py`
#   两个判据件（`_load_module` + `exec_module`，**无 `-f` 守卫**）—— 而这两件**待退役**（甲组
#   G22/G23）；它们一退场，本器拿不到谓词/规则表/敏感表 ⇒ 出公开面即断。
#   改法照仓内既有退役容忍成例（`scripts/gates/check-public-tree-private.py:100-230` 内联四谓词 ·
#   `core/cmd/zerg/check_public_tree_private.go:628-668` · `check_approve_backfill.go:1125` 常量内化）：
#     py 在盘             ⇒ **旧路照旧**（单一真源；两态逐字节不变）；
#     py 缺 ∧ 其 Go 半在盘 ⇒ **退役态**：由本件**内化**副本承载（逐字同构自被退役件）；
#     两半皆缺             ⇒ **fail-closed 保留**（照旧 `GitError`，✗ 不放宽成假绿）。
#   ★ 内化副本只承载**判定口径**（谓词/正则表/规则解析），数据真源（whitelist / replace-rules /
#     private-paths / EXCLUDES）仍逐处现读 —— 指纹面（FINGERPRINT_ASSETS）不受影响。

_HSEC_GO_HALF = os.path.join(REPO_ROOT, "core", "cmd", "zerg", "check_history_secrets.go")
_PTP_GO_HALF = os.path.join(REPO_ROOT, "core", "cmd", "zerg", "check_public_tree_private.go")

# ── 逐字同构自 scripts/gates/check-history-secrets.py（:47-279 的判定面，非扫描主循环）──
_INL_ISO_PREFIX = "!夹具"


def _inl_is_isolated(rel, isolated):
    """内联 = `check-history-secrets.py::is_isolated`（退役态真源回落 · 逐字同构）。"""
    return bool(rel) and any(fnmatch.fnmatch(rel, pat) for pat in isolated)


_INL_BLOCK = [
    (r"/Volumes/(AHZ|BXC)", "私有卷绝对路径"),
    (r"/Users/ms01", "用户家目录路径"),
    (r"ghp_[A-Za-z0-9]{20,}|gho_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}", "GitHub 令牌"),
    (r"sk-[A-Za-z0-9]{20,}", "API 密钥（sk-）"),
    (r"AKIA[0-9A-Z]{16}", "AWS Access Key"),
    (r"xox[baprs]-[A-Za-z0-9-]{10,}", "Slack 令牌"),
    (r"-----BEGIN [A-Z ]*PRIVATE KEY-----", "私钥块"),
    (r"(?i)\b(password|passwd|secret|api[_-]?key|access[_-]?token)\s*[:=]\s*[\"']?[A-Za-z0-9._\-]{12,}", "疑似明文口令/密钥赋值"),
    (r"\bBearer\s+[A-Za-z0-9._\-]{20,}", "Bearer 令牌"),
    (r"192\.168\.\d{1,3}\.\d{1,3}", "内网地址 192.168.x"),
    (r"\b10\.0\.0\.\d{1,3}", "内网地址 10.0.0.x"),
    # ★ 2026-10-09（GAP-20261008-17 同族 · fail-closed 兜底口）：机群机型族（低端机 + 迷你子端）。
    #   此前无替换规则、BLOCK 亦不含 ⇒ 原样出树（命中 check_public_marks.go 的私有模式）。
    #   ★ 只加 BLOCK（遇之即中止 · 不静默）；✗ 不加替换规则（纯子串无词界会误伤）。
    # ★ 2026-10-09（同批 · 误报修正）：原 `\bx3\b` 一类**裸词界**会把「非机名」的机名同形串一并拦下——
    #   实测两处误报：`tools/ocr/ocr_server.py:124` 的坐标元组 `[x3,y3]`（x3 是框顶点变量）、
    #   `core/cmd/zerg/eval_chat_harness.go:434/436` 的判据分类码 `"X3"`/`"X3-INFO"`（X 系列分类码）。
    #   ⇒ 收窄为「**机名必须是一个主机 token**」的上下文约束（只删匹配、不新增；✗ 不放行整条 BLOCK）：
    #     · 两侧必须是**非标识符**字符（左右都不是 `[0-9A-Za-z_]`，左还排 `[` = 坐标元组）；
    #     · 大写形 `X3` **额外**：左不排 `"`⇒不排（即左不含 `"`，排除 `"X3"` 代码字面），右排 `-`（排除 `X3-INFO` 连字符分类码）。
    #   真机名（`host: x3`／`--machine x3`／`X3（Linux）`／`mini1`／`x3-agent`）全部照旧命中（负控钉住）。
    (r"(?:^|[^-0-9A-Za-z_\[])\bx3(?:$|[^-0-9A-Za-z_])", "机群机型名（低端机型·小写）"),
    (r"(?:^|[^-0-9A-Za-z_\[\"])\bX3(?:$|[^-0-9A-Za-z_-])", "机群机型名（低端机型·大写）"),
    (r"(?:^|[^-0-9A-Za-z_\[])\bmini1(?:$|[^-0-9A-Za-z_])", "机群机型名（迷你子端 1）"),
    (r"(?:^|[^-0-9A-Za-z_\[])\bmini2(?:$|[^-0-9A-Za-z_])", "机群机型名（迷你子端 2）"),
]
_INL_INFO = [
    (r"(?i)\.zerg/token|auth\.json", "提到私有凭据文件路径（路径引用，非密钥值）"),
    (r"千章|边境保镖", "私有项目名（替换规则会过滤）"),
    (r"(?i)Mr2109", "人物名（替换规则会过滤）"),
]
_INL_NOISE_SUFFIX = (".bak", ".orig", ".rej")
_INL_NOISE_DIRS = ("__pycache__",)


def _inl_load_whitelist(path):
    """内联 = `check-history-secrets.py::load_whitelist`（退役态真源回落 · 逐字同构）。"""
    entries = []
    with open(path, encoding="utf-8") as fh:
        for raw in fh:
            line = raw.strip()
            if not line or line.startswith("#"):
                continue
            entries.append(line)
    return entries


def _inl_load_excludes(path):
    """内联 = `check-history-secrets.py::load_excludes`（退役态真源回落 · 逐字同构）。"""
    ex = []
    if not os.path.exists(path):
        return ex
    text = open(path, encoding="utf-8").read()
    m = re.search(r"EXCLUDES=\((.*?)\n\)", text, re.S)
    if not m:
        return ex
    for raw in m.group(1).split("\n"):
        line = raw.strip()
        if not line or line.startswith("#"):
            continue
        line = line.split("#")[0].strip().strip('"').strip("'")
        if line:
            ex.append(line)
    return ex


def _load_excludes_table(path):
    """读**新真源** `publish/excludes.txt`（行式 · 2026-10-08 切源 · `GAP-20260926-223` 账[3]）。

    口径逐字照 Go 唯一解析件 `core/cmd/zerg/excludes_rules.go::loadExcludesTable` /
    对拍闸：逐行 strip · 空行与 `#` 开头整行跳过。命中口径由调用方 `excluded()` 给
    （`rel == e` 或 `rel` 以 `e` 去尾 `/` + `/` 开头）。缺件 ⇒ 返回空（调用方据此 fail-closed rc=2，
    ✗ **不静默当零排除**）。
    """
    ex = []
    if not os.path.exists(path):
        return ex
    with open(path, encoding="utf-8") as fh:
        for raw in fh:
            line = raw.strip()
            if not line or line.startswith("#"):
                continue
            ex.append(line)
    return ex


def _inl_excluded(rel, ex):
    """内联 = `check-history-secrets.py::excluded`（退役态真源回落 · 逐字同构）。"""
    if rel.endswith(_INL_NOISE_SUFFIX) or any(part in _INL_NOISE_DIRS for part in rel.split("/")):
        return True
    for e in ex:
        if rel == e or rel.startswith(e.rstrip("/") + "/"):
            return True
    return False


def _inl_load_rules(path):
    """内联 = `check-history-secrets.py::load_rules`（退役态真源回落 · 逐字同构）。"""
    literals, regexes, isolated = [], [], []
    if not os.path.exists(path):
        return literals, regexes, isolated
    with open(path, encoding="utf-8") as fh:
        for raw in fh:
            line = raw.rstrip("\n")
            if not line.strip() or line.lstrip().startswith("#"):
                continue
            parts = line.split("\t")
            if len(parts) < 2:
                continue
            pat, rep = parts[0], parts[1]
            if pat == _INL_ISO_PREFIX:
                isolated.append(rep.strip())
            elif pat.startswith("regex:"):
                try:
                    regexes.append((re.compile(pat[6:]), rep))
                except re.error:
                    pass
            else:
                literals.append((pat, rep))
    return literals, regexes, isolated


def _inl_go_cut(text):
    """把 Go 源码切成 (可替换?, 片段)：注释与字符串字面量＝可替换，代码＝原样。

    ★ 为什么必须这么做（C3 · GAP 同族）：机型名规则用的是 `\bx3\b`，而 Go 里 `x3` 当**标识符**
      写出来时两侧全是边界 ⇒ 整篇替换会把标识符改掉、编译直接崩。
      公共面要遮的是**人写的文本**（注释/字符串），不是代码本身。
    """
    segs = []
    i, n, start = 0, len(text), 0
    while i < n:
        c = text[i]
        if c == '"':
            if start < i:
                segs.append((False, text[start:i]))
            j = i + 1
            while j < n:
                if text[j] == "\\":
                    j += 2
                    continue
                if text[j] == '"':
                    j += 1
                    break
                j += 1
            segs.append((True, text[i:j]))
            i = start = j
            continue
        if c == "`":
            if start < i:
                segs.append((False, text[start:i]))
            j = text.find("`", i + 1)
            j = n if j < 0 else j + 1
            segs.append((True, text[i:j]))
            i = start = j
            continue
        if text.startswith("//", i):
            if start < i:
                segs.append((False, text[start:i]))
            j = text.find("\n", i)
            j = n if j < 0 else j
            segs.append((True, text[i:j]))
            i = start = j
            continue
        if text.startswith("/*", i):
            if start < i:
                segs.append((False, text[start:i]))
            j = text.find("*/", i + 2)
            j = n if j < 0 else j + 2
            segs.append((True, text[i:j]))
            i = start = j
            continue
        i += 1
    if start < n:
        segs.append((False, text[start:]))
    return segs


def _inl_sub_in(chunk, literals, regexes):
    for pat, rep in literals:
        if pat in chunk:
            chunk = chunk.replace(pat, rep)
    for rx, rep in regexes:
        chunk = rx.sub(rep, chunk)
    return chunk


def _inl_apply_rules(text, literals, regexes, isolated=(), rel=None):
    """内联 = `check-history-secrets.py::apply_rules`（退役态真源回落 · 逐字同构）。

    ★ 2026-10-25（C3）：`.go` 件只替换**注释与字符串**段，代码段原样保留 ——
      否则机型名规则会改掉 Go 标识符（`x3` 这种裸名字）导致公共面编不过。
    """
    if rel is not None and _inl_is_isolated(rel, isolated):
        return text
    if rel is not None and rel.endswith(".go"):
        out = []
        for is_text, chunk in _inl_go_cut(text):
            out.append(_inl_sub_in(chunk, literals, regexes) if is_text else chunk)
        return "".join(out)
    return _inl_sub_in(text, literals, regexes)


def _inl_published_path(rel, entries):
    """内联 = `check-history-secrets.py::published_path`（退役态真源回落 · 逐字同构）。"""
    for e in entries:
        if e.endswith("/"):
            if rel.startswith(e):
                return True
        elif rel == e:
            return True
    return False


def _inl_mask(s):
    """内联 = `check-history-secrets.py::mask`（退役态真源回落 · 逐字同构）。"""
    s = s.strip()
    return s[:6] + "…" + ("（%d 字符）" % len(s)) if len(s) > 8 else s


# ── 逐字同构自 scripts/gates/check-public-tree-private.py（:48-66）──
def _inl_priv_load_rules(path):
    """内联 = `check-public-tree-private.py::load_rules`（退役态真源回落 · 逐字同构）。"""
    dirs, files, allowed = [], [], []
    with open(path, encoding="utf-8") as fh:
        for raw in fh:
            line = raw.strip()
            if not line or line.startswith("#"):
                continue
            if line.startswith("!"):
                allowed.append(line[1:].strip())
            elif line.endswith("/"):
                dirs.append(line)
            else:
                files.append(line)
    return dirs, files, allowed


def _inl_priv_is_allowed(rel, allowed):
    """内联 = `check-public-tree-private.py::is_allowed`（退役态真源回落 · 逐字同构）。"""
    return any(rel == a or (a.endswith("/") and rel.startswith(a)) for a in allowed)


# ── 逐字同构自 scripts/gates/check-public-marks.py（:80 · :179-214 的判定面，非扫描主循环）──
_INL_MARKS_COLS = ["文件", "public", "理由"]


class _InlMarksTableError(Exception):
    """表自身不合规 ⇒ rc=2（不给结论）。"""


def _inl_marks_load_table(path):
    """内联 = `check-public-marks.py::load_table`（退役态真源回落 · 逐字同构）。"""
    if not os.path.isfile(path):
        raise _InlMarksTableError("标记表不存在：%s" % path)
    rows, dup = [], {}
    for i, line in enumerate(open(path, encoding="utf-8").read().split("\n"), 1):
        if i == 1:
            header = line.rstrip("\r").split("\t")
            if header != _INL_MARKS_COLS:
                raise _InlMarksTableError("表头不符：%s（应为 %s）" % (header, "\t".join(_INL_MARKS_COLS)))
            continue
        if not line.strip():
            continue
        f = line.rstrip("\r").split("\t")
        if len(f) != len(_INL_MARKS_COLS):
            raise _InlMarksTableError("第 %d 行字段数 %d ≠ %d（列口径：%s）" % (i, len(f), len(_INL_MARKS_COLS), "\t".join(_INL_MARKS_COLS)))
        rel, pub, why = f[0].strip(), f[1].strip(), f[2].strip()
        if not rel:
            raise _InlMarksTableError("第 %d 行「文件」列为空" % i)
        if rel.startswith("/") or rel.startswith("./") or ".." in rel.split("/"):
            raise _InlMarksTableError("第 %d 行的路径不是仓相对路径（禁用绝对/`./`/`..`）：%s" % (i, rel))
        if pub not in ("yes", "no"):
            raise _InlMarksTableError("第 %d 行 public 不是 yes|no：%r" % (i, pub))
        if not why:
            raise _InlMarksTableError("第 %d 行「理由」为空（登记必须说清为什么 —— 写不清理由的标记就是洗白）" % i)
        if rel in dup:
            raise _InlMarksTableError("同一件重复登记：%s（第 %d 行与第 %d 行）" % (rel, dup[rel], i))
        dup[rel] = i
        rows.append((i, rel, pub, why))
    if not rows:
        raise _InlMarksTableError("表零数据行（只有表头）—— 空表不许当绿")
    return rows


class _InlineHsec:
    """退役态回落面：暴露与 `check-history-secrets.py` 同名的判定面（内化副本 · 逐字同构）。"""
    load_whitelist = staticmethod(_inl_load_whitelist)
    load_excludes = staticmethod(_inl_load_excludes)
    excluded = staticmethod(_inl_excluded)
    published_path = staticmethod(_inl_published_path)
    load_rules = staticmethod(_inl_load_rules)
    apply_rules = staticmethod(_inl_apply_rules)
    mask = staticmethod(_inl_mask)
    is_isolated = staticmethod(_inl_is_isolated)
    BLOCK = _INL_BLOCK
    INFO = _INL_INFO


class _InlinePriv:
    """退役态回落面：暴露与 `check-public-tree-private.py` 同名的判定面（内化副本 · 逐字同构）。"""
    load_rules = staticmethod(_inl_priv_load_rules)
    is_allowed = staticmethod(_inl_priv_is_allowed)


class _InlineMarks:
    """退役态回落面：暴露与 `check-public-marks.py` 同名的判定面（内化副本 · 逐字同构）。"""
    TableError = _InlMarksTableError
    load_table = staticmethod(_inl_marks_load_table)


class Assets:
    """复用既有门禁脚本 / 规则表 —— 单一真源（py 在盘）· 退役容忍（py 退场后由内化副本承载）。"""

    def __init__(self, repo, rules=None, whitelist=None, private_paths=None, checker=None,
                 marks_table=None):
        self.repo = os.path.abspath(repo)
        ck = checker or os.path.join(REPO_ROOT, "scripts", "gates", "check-history-secrets.py")
        pub_pv = os.path.join(REPO_ROOT, "scripts", "gates", "check-public-tree-private.py")
        excl_tbl = os.path.join(REPO_ROOT, "publish", "excludes.txt")
        # 新真源 `publish/excludes.txt`（2026-10-08 切源 · `GAP-20260926-223` 账[3]）是**数据真源**，
        # 不属退役面 ⇒ 照旧硬要求（✗ 不再读旧 `publish-public.sh` 的 `EXCLUDES` 数组）。
        if not os.path.exists(excl_tbl):
            raise GitError("缺少要复用的资产：%s" % excl_tbl)
        # ★ 退役容忍（同族 `check-public-tree-private.py:202` / `check_public_tree_private.go:630`）：
        #   py 缺 ∧ 其 Go 半在盘 ⇒ 退役态（用内化副本）；两半皆缺 ⇒ fail-closed（不给结论）。
        hsec_retired = (not os.path.exists(ck)) and os.path.exists(_HSEC_GO_HALF)
        priv_retired = (not os.path.exists(pub_pv)) and os.path.exists(_PTP_GO_HALF)
        if not os.path.exists(ck) and not hsec_retired:
            raise GitError("缺少要复用的资产：%s（其 Go 半 %s 亦不在盘 ⇒ 不给结论）" % (ck, _HSEC_GO_HALF))
        if not os.path.exists(pub_pv) and not priv_retired:
            raise GitError("缺少要复用的资产：%s（其 Go 半 %s 亦不在盘 ⇒ 不给结论）" % (pub_pv, _PTP_GO_HALF))
        self.hsec = _InlineHsec if hsec_retired else _load_module("mirror_hsec", ck)
        self.priv = _InlinePriv if priv_retired else _load_module("mirror_privface", pub_pv)
        self.hsec_retired = hsec_retired
        self.priv_retired = priv_retired


        def pick(explicit, rel_default):
            if explicit:
                return explicit
            for base in (self.repo, REPO_ROOT):
                p = os.path.join(base, rel_default)
                if os.path.exists(p):
                    return p
            return os.path.join(REPO_ROOT, rel_default)

        self.rules_path = pick(rules, os.path.join("publish", "replace-rules.tsv"))
        self.whitelist_path = pick(whitelist, os.path.join("publish", "whitelist.txt"))
        self.private_paths_path = pick(private_paths, os.path.join("publish", "private-paths.txt"))
        # 第三张登记面（`GAP-20260926-223`）：与上面三件同层取路径 ⇒ 一并进指纹（⑵）。
        self.marks_path = pick(marks_table, MARKS_TABLE_REL)
        # 缺件 ⇒ **不给结论**（照本件「缺件 ≠ 绿」纪律 · rc=2；✗ 不让指纹现读抛裸 FileNotFoundError）。
        if not os.path.exists(self.marks_path):
            raise GitError("缺少第三张登记面：%s（缺口 GAP-20260926-223 · 缺件 ⇒ 不给结论 rc=2）" % self.marks_path)

        self.entries = self.hsec.load_whitelist(self.whitelist_path)
        self.literals, self.regexes, self.isolated = self.hsec.load_rules(self.rules_path)
        excludes_src = excl_tbl
        self.excludes = _load_excludes_table(excludes_src)
        print("  · 排除项（excludes.txt 单一真源）：抽到 %d 条（%s）" % (len(self.excludes), excludes_src))
        # 解析失配守卫（GAP-20260927-192）：空 ⇒ 排除面静默缩到 0 —— 本该排除的件会被算作「会发」（私有件泄露面）
        if not self.excludes:
            raise GitError("`publish/excludes.txt` 解析出 0 条活跃条目（单一真源 %s 读不到/全注释）⇒ 排除面空转，拒绝出结论（rc=2，非假绿）" % excludes_src)
        self.blk = [(re.compile(rx), why) for rx, why in self.hsec.BLOCK]
        self.inf = [(re.compile(rx), why) for rx, why in self.hsec.INFO]
        self.pdirs, self.pfiles, self.pallowed = self.priv.load_rules(self.private_paths_path)
        # 规则指纹（治差分驱动病根 · 修 GAP-20260925-39）：**决定公开面字节的全部规则资产** → 一个 sha256。
        # ★ 此前本字典漏收 `publish/excludes.txt`（它早已被声明进 `FINGERPRINT_ASSETS`）⇒ 改排除表不改指纹
        #   ⇒ 增量状态不失效 ⇒ 老件静默复用旧规则产物（正是本缺口）。改为**由声明面派生**并过自洽守卫。
        self.fingerprint_paths = {
            "publish/replace-rules.tsv": self.rules_path,
            "publish/whitelist.txt": self.whitelist_path,
            "publish/private-paths.txt": self.private_paths_path,
            "publish/excludes.txt": excludes_src,
            MARKS_TABLE_REL: self.marks_path,
        }
        self.fingerprint, self.fingerprint_assets = fingerprint_guard(self.fingerprint_paths)

    @staticmethod
    def fingerprint_of(paths):
        """确定性指纹：按资产名排序，逐件 `名\\0 + sha256(内容)` 累进 sha256 ⇒ 十六进制。"""
        h = hashlib.sha256()
        for label, path in sorted(paths.items()):
            h.update(label.encode("utf-8") + b"\x00")
            with open(path, "rb") as fh:
                h.update(hashlib.sha256(fh.read()).digest())
        return h.hexdigest()

    def published(self, rel):
        return self.hsec.published_path(rel, self.entries)

    def exclude_kind(self, rel):
        """命中的**是哪张**排除表（None = 不进公开面·未被排除）。

        ★ 单一真源：`excluded()` 就是本函数的布尔投影（不另抄一份判定）——只读预演要
          「跳过 M 件」的**分类计数**，分类口径必须与真跑逐条同源，否则预演读数与真跑对不上。
        """
        if self.hsec.excluded(rel, self.excludes):
            return "EXCLUDES"                       # 解析 publish/excludes.txt（新真源 · 2026-10-08 切源）
        if rel in DROP_EXACT:
            return "DROP_EXACT"
        if any(rel.startswith(p) for p in DROP_PREFIX):
            return "DROP_PREFIX"
        return None

    def excluded(self, rel):
        return self.exclude_kind(rel) is not None

    def private_face_hit(self, rel):
        """公开树路径是否命中私有面黑名单（返回命中的规则，或 None）。"""
        if self.priv.is_allowed(rel, self.pallowed):
            return None
        for d in self.pdirs:
            if rel.startswith(d):
                return d
        if rel in self.pfiles:
            return rel
        return None

    def transform(self, rel, text):
        text = self.hsec.apply_rules(text, self.literals, self.regexes, self.isolated, rel)
        if rel == CARGO_TOML:
            for rx, rep in CARGO_SUBS:
                text = rx.sub(rep, text)
        elif rel == CARGO_LOCK:
            text = strip_cocoon_lock_entries(text)
        return text

    def scan(self, src, text, mirror_path):
        """→ (kind, why, sample)：block / info / clean。"""
        where = mirror_path if src == mirror_path else "%s → %s" % (src, mirror_path)
        for rx, why in self.blk:
            m = rx.search(text)
            if m:
                return ("block", "%s（%s）" % (why, where), self.hsec.mask(m.group(0)))
        for rx, why in self.inf:
            if rx.search(text):
                return ("info", "%s（%s）" % (why, where), None)
        return ("clean", None, None)


def state_bytes(private_sha, mirror_parent, count, fingerprint, fingerprint_assets=None):
    doc = {
        "schema": 1,
        "generator": "publish/mirror-public.sh",
        "note": "本仓为私有权威仓的过滤镜像：每笔提交与私有提交一一对应（trailer GitOrigin-RevId）。"
                "本文件记录镜像到哪一笔私有提交，不含任何私有内容；内容确定性、无时间戳。",
        "last_mirrored_private_sha": private_sha,
        "mirror_parent_sha": mirror_parent or "",
        "mirrored_commits": count,
        # 规则指纹（治差分驱动病根）：本批套的替换规则/白名单/私有面黑名单的指纹。
        # 下一批若与此值不同 ⇒ 自动改走**全树重写**，把没被后续提交碰过的老件一并重套规则。
        "replace_rules_fingerprint": fingerprint,
        "replace_rules_fingerprint_scope": " · ".join(FINGERPRINT_ASSETS),
        # 逐件指纹（修 GAP-20260925-39）：运行期据它**点名变化项**（哪一张规则表改了 ⇒ 状态失效）。
        "replace_rules_fingerprint_assets": fingerprint_assets or {},
    }
    return (json.dumps(doc, ensure_ascii=False, indent=2, sort_keys=True) + "\n").encode("utf-8")


# ─────────────────────────── 主流程 ───────────────────────────

def resolve_range(mr, spec):
    if spec and spec != "auto":
        return spec, "命令行指定"
    p = os.path.join(mr.out, STATE_NAME)
    if os.path.exists(p):
        try:
            sha = (json.load(open(p, encoding="utf-8")) or {}).get("last_mirrored_private_sha") or ""
            if sha:
                return sha + "..HEAD", "增量（.mirror-state: %s）" % sha[:12]
        except Exception:
            pass
    return "HEAD", "首次＝HEAD 全历史"


# ─────────────────────────── 只读预演（--list-only / --check）───────────────────────────
# 治「会发什么」今天答不出一条命令这件事（复核件 `…/v2.5.13/复核-公开面读数-20260926.md` §CLI 缺口）：
# 原 `--dry-run` 只等价 `PUSH=0` —— 实体流程照样 `MirrorRepo.init()`（建目录 + `git init` + 写
# `.git/mirror-index`），所以「不写盘地预演」当时只能靠静态推演或真跑进 `/tmp` 再删。
#
# 本入口的性质（硬约束，逐条与上面那句对齐）：
#   (a) **零写盘**：不调 `MirrorRepo.init()`（不 mkdir、不 `git init`）、不写任何文件；
#   (b) **零联网**：本函数体内**没有** push / ssh / curl / wget 任一子进程（只有 git 只读子命令）；
#   (c) 读数 = 「会发 N 件 · 跳过 M 件（分类计数）· 空指 K 条」+ 逐件可点（`--verbose` 列全名）；
#   (d) **复用同一批解析函数**：`Assets.published/exclude_kind/private_face_hit` +
#       `map_path` + `load_excludes`（EXCLUDES 单一真源）—— 不另写一套判定 ✗（否则又是双源）。
# 语义（照实说）：源面 = **私有 HEAD 树**（tracked 件，只读 `ls-tree`）；即「按现在这份白名单 /
# 规则表 / 排除表，私有 HEAD 的公开面投影会是多少件」。它**不**逐笔重放历史（那要真跑）。

SKIP_LABELS = ("EXCLUDES", "DROP_EXACT", "DROP_PREFIX", "映射丢弃", "非 blob")


def _entry_hits_anything(entry, tracked, root, hist=None, hist_dirs=None):
    """排除表条目是否命中：盘上存在（私有工作树）· 索引里有同件/子件 · **或祖先历史里出现过**。

    ★ C19（`GAP-20261013-07`）：原只查「工作树 ＋ HEAD 索引」⇒ 结构性把「历史向保险行」
      （曾存在、今不在盘、也不在 HEAD 的守卫行 —— 如 `core/internal/o1.json`）误报成「空指」；
      按它逐条清到 0 ＝ **拆掉历史守卫**（打错靶）。本笔并入**祖先历史面**
      （`_historic_paths` · 只读 `git rev-list --all --objects`）。
      ✗ 不放宽「真空指」判定：**三面**（工作树 / HEAD 索引 / 祖先历史）**全无**才算空指
      —— 路径写残那类（如 `out_t4.txt` · 历史里也没有）照旧判空指。
    """
    if os.path.exists(os.path.join(root, entry)):
        return True
    e = entry.rstrip("/")
    pre = e + "/"
    if any(p == e or p.startswith(pre) for p in tracked):
        return True
    if hist:
        if e in hist:
            return True
        if hist_dirs and e in hist_dirs:
            return True
    return False


def _historic_paths(priv):
    """祖先历史面（只读）：`git rev-list --all --objects` ⇒ `(路径集, 目录集)`。

    目录集 = 每条历史路径的**全部祖先目录**（含中间层）⇒ 目录级条目（尾 `/`）也能 O(1) 命中。
    ★ 取不到历史（空仓 / git 失败）⇒ 返回**空集**：退化到本笔之前的「工作树 ＋ 索引」两面口径
      ＝**更严**的一侧（把「读不到历史」当「历史里有」会造假绿 ⇒ ✗）。
    """
    try:
        out = _s(priv.out_bytes(["rev-list", "--all", "--objects"]))
    except Exception:
        return set(), set()
    paths, dirs = set(), set()
    for line in out.split("\n"):
        i = line.find(" ")
        if i < 0:
            continue
        p = line[i + 1:]
        if not p:
            continue
        paths.add(p)
        parts = p.split("/")
        for k in range(1, len(parts)):
            dirs.add("/".join(parts[:k]))
    return paths, dirs


def list_only_report(priv, assets, args):
    """只读预演：列「会发什么」，一个字节都不写、一次网络都不发。"""
    names = [p for p in _s(priv.out_bytes(["ls-tree", "-r", "--name-only", "-z", "HEAD"])).split("\0") if p]
    blobs = priv.ls_tree_all("HEAD")          # {path: (mode, blob_sha)} —— 只读
    tracked = set(names)

    n_whitelisted = 0
    skip = {k: 0 for k in SKIP_LABELS}
    will_send, skipped = [], []
    for src in sorted(names):
        if not assets.published(src):
            continue                           # 不在白名单：既不「会发」也不计入「跳过」
        n_whitelisted += 1
        kind = assets.exclude_kind(src)
        if kind:
            skip[kind] += 1
            skipped.append((src, kind))
            continue
        if src not in blobs:                   # 子模块 gitlink 等（非 blob）
            skip["非 blob"] += 1
            skipped.append((src, "非 blob"))
            continue
        mp = map_path(src)
        if mp is None:                         # publish/ 分支里不进公开面的那些
            skip["映射丢弃"] += 1
            skipped.append((src, "映射丢弃"))
            continue
        will_send.append((src, mp))

    n_skip = sum(skip.values())
    # ── 空指：排除表条目**一件都排不掉**（盘上无此件、索引里无同件/子件、**祖先历史里也没有**）──
    # ★ GAP-20260927-175：原为**三元组**（EXCLUDES / DROP_EXACT / DROP_PREFIX）⇒
    #   publish/private-paths.txt 的条目（pdirs=目录面 + pfiles=精确件面）**不在对账面内**
    #   ⇒ 该表里的死条目（自称有大量）无人对拍。本笔扩成**四元组**把它一并纳入空指对账
    #   （private-paths 的 `!` 豁免项不在 pdirs/pfiles 里，天然不进对账 —— 豁免是授权不是排除）。
    # ★ C19（`GAP-20261013-07`）：判定并入**祖先历史面**（只读 `rev-list --all --objects`）——
    #   「历史向保险行」不再误报空指；✗ 真空指（路径写残）照旧报。
    tables = [("EXCLUDES", list(assets.excludes)), ("DROP_EXACT", list(DROP_EXACT)),
              ("DROP_PREFIX", list(DROP_PREFIX)),
              ("private-paths", sorted(list(assets.pdirs) + list(assets.pfiles)))]
    hist, hist_dirs = _historic_paths(priv)
    empty = {}
    for label, entries in tables:
        empty[label] = sorted(e for e in entries
                              if not _entry_hits_anything(e, tracked, priv.path, hist, hist_dirs))
    n_empty = sum(len(v) for v in empty.values())

    def show(title, items, fmt):
        print("\n%s（%d 件）" % (title, len(items)))
        if not items:
            print("  （空）")
            return
        for it in (items if args.verbose else items[:20]):
            print("  " + fmt(it))
        if not args.verbose and len(items) > 20:
            print("  …（其余 %d 件省略：加 `--verbose` 列全）" % (len(items) - 20))

    print("=" * 72)
    print("只读预演（--list-only）：不建产出仓 · 不写盘 · 不联网 · 不推送")
    print("=" * 72)
    print("私有仓:  %s（HEAD=%s · 只读）" % (priv.path, priv.head()[:12]))
    print("源面:    HEAD 树 · tracked %d 件（只读 ls-tree）" % len(names))
    print("资产:    白名单 %d 条[%s] · 规则表 %d 字面+%d 正则[%s] · 排除表 %d 条[excludes.txt·单一真源 %s]"
          % (len(assets.entries), assets.whitelist_path,
             len(assets.literals), len(assets.regexes), assets.rules_path,
             len(assets.excludes), os.path.join("publish", "excludes.txt")))
    print("规则指纹: %s（**本入口只读**：不写 .mirror-state、不 update-ref）" % assets.fingerprint)
    print("-" * 72)
    print("会发 %d 件 / 跳过 %d 件（%s）/ 空指 %d 条"
          % (len(will_send), n_skip,
             " · ".join("%s %d" % (k, skip[k]) for k in SKIP_LABELS), n_empty))
    print("（对账：白名单命中 %d · 不在白名单 %d · 会发+跳过=%d）"
          % (n_whitelisted, len(names) - n_whitelisted, len(will_send) + n_skip))
    print("空指逐表：%s" % " · ".join("%s %d" % (k, len(v)) for k, v in empty.items()))
    for label, ents in empty.items():
        if ents:
            print("  ⚠ %s 空指：%s" % (label, " · ".join(ents[:20]) + (" …（共 %d）" % len(ents) if len(ents) > 20 else "")))
    # 私有面黑名单：物化路径预演（命中 ⇒ 真跑会整批中止；本入口只报，不中止）
    face = [(src, mp, assets.private_face_hit(mp)) for src, mp in will_send]
    bad = [(mp, r) for _, mp, r in face if r]
    print("私有面黑名单命中物化路径：%d 条%s" % (len(bad), " ✓" if not bad else " ⚠ " + str(bad[:5])))

    show("会发（公开路径 ← 私有路径）", will_send, lambda t: "%s  ←  %s" % (t[1], t[0]))
    show("跳过（私有路径 · 命中哪张表）", skipped, lambda t: "%s  [%s]" % (t[0], t[1]))

    print("-" * 72)
    print("只读证明（本入口的读数来源）：私有仓 HEAD 只读 · 产出仓路径**未被触碰**"
          "（未调 MirrorRepo.init()）· 本进程无 push/ssh/curl 子进程")
    print("MIRROR_LIST_ONLY " + json.dumps(
        {"will_send": len(will_send), "skipped": n_skip, "skip_by_table": skip,
         "empty_pointers": n_empty, "empty_by_table": {k: len(v) for k, v in empty.items()},
         "whitelisted": n_whitelisted, "tracked": len(names),
         "private_face_hits": len(bad), "out_touched": False, "network": False,
         "rules_fingerprint": assets.fingerprint, "list_only": True},
        ensure_ascii=False, sort_keys=True))
    return 0


# ─────────────────── 三处登记对拍 + 纪律句守卫（只读 · GAP-20260926-223 / -193）───────────────────
# 为什么要它（两笔缺口）：
#   · `GAP-20260926-223`：公开面三处登记（`scripts/公开标记.tsv` 的 `public=no` 行 / `EXCLUDES`
#     / `DROP_EXACT`+`DROP_PREFIX`）**无单一真源、无机器对拍** —— 三处靠人肉同步；先前取证要两枚卵
#     ＋父代理两次复算才得准数。本档把「三处规模 · 逐表空指 · 跨表差集（按目录级/件级分开）」
#     一次现算现打，并给机器读行 `MIRROR_REGISTRY_PARITY`。
#   · `GAP-20260926-193`：`scripts/build/zerg-swap-agent.sh` 的「`bash <绝对路径>` 启动 ⇒ 不依赖 x 位」
#     纪律句此前**只按键匹配**（本文件 DROP_EXACT 排它）⇒ 反转/抹掉该句任何门都不报。本档加**内容级**
#     守卫：正向句必须在、反转句必须不在。
#   · 退役容忍（2026-10-08 · 同族 `GAP-20261007-16` · 先例 `check_approve_closedset.go:79-83`）：该件已
#     **Go 真搬**（`core/cmd/zerg/swap_agent.go` ＋ 正门 `zerg swap agent`）⇒ 两缀分离：件在盘 ⇒ 校验件本体；
#     件缺 ∧ Go 半在盘 ⇒ **退役容忍**（不过问该退役件、改校验其 Go 半承载的同一句）；两半皆缺 ⇒ rc=2（真·缺件 ≠ 退役）。
# 口径（照实说 · ✗ 不拿它冒充「两器同步门」）：表 ⟷ 两器的**判红**归
#   `scripts/gates/check-publish-face-sync.py` 的判据⑥ 管；本档不重复判它，只把三处规模/空指/差集**现算**
#   出来（差集里「目录级 vs 件级」是**设计如此**的分工，只报不判）。
# 退码：0 全合 · 1 有差（空指 > 棘轮 或 纪律句不过）· 2 读不到真源（**不给结论**，缺件 ≠ 绿）。
def registry_parity_report(priv, assets, args):
    """只读：三处登记对拍 ＋ 发布机制件纪律句守卫（零写盘 · 零联网）。"""
    names = [p for p in _s(priv.out_bytes(["ls-tree", "-r", "--name-only", "-z", "HEAD"])).split("\0") if p]
    tracked = set(names)
    root = priv.path

    # ── ① 三处登记面 ──
    marks_err = None
    try:
        marks = _inl_marks_load_table(assets.marks_path)
    except Exception as exc:                      # 表不合规 / 读不到 ⇒ rc=2（不给结论）
        marks, marks_err = [], "%s" % exc
    marks_no = [(i, rel) for (i, rel, pub, _why) in marks if pub == "no"]
    m_set = set(rel for _i, rel in marks_no)

    tables = [("EXCLUDES", list(assets.excludes)),
              ("DROP_EXACT", list(DROP_EXACT)),
              ("DROP_PREFIX", list(DROP_PREFIX)),
              ("公开标记.tsv(no)", sorted(m_set))]
    hist, hist_dirs = _historic_paths(priv)          # ★ C19：并入祖先历史面（与 `list_only_report` 同口径）
    empty = {label: sorted(e for e in ents
                           if not _entry_hits_anything(e, tracked, root, hist, hist_dirs))
             for label, ents in tables}
    n_empty = sum(len(v) for v in empty.values())

    e_set, d_set, dp_set = set(assets.excludes), set(DROP_EXACT), set(DROP_PREFIX)

    def _dir_like(e):
        return e.endswith("/") or os.path.isdir(os.path.join(root, e))

    excl_only = sorted(e_set - d_set - dp_set)
    only_excl_files = [e for e in excl_only if not _dir_like(e)]
    only_excl_dirs = [e for e in excl_only if _dir_like(e)]
    only_drop = sorted((d_set | dp_set) - e_set)
    marks_unexcluded = sorted(m_set - e_set)

    # ── ② 纪律句守卫（内容级 · GAP-20260926-193 · 退役容忍）──
    #   两缀分离（先例 `check_approve_closedset.go:79-83` `cacsSyncRetired` · 同族缺口 `GAP-20261007-16`）：
    #     · 仅「件不在盘」不够 —— **真·缺件也长这样**；必须「其 Go 半在盘」才算**退役**。
    #     · 件在盘             ⇒ 校验**件本体**（旧路照旧 · 单一真源 · 两态逐字节不变）。
    #     · 件缺 ∧ Go 半在盘   ⇒ **退役容忍**：件已 Go 真搬 ⇒ **不过问该退役件**；纪律句随落点迁到 Go 半
    #                            （**同一句 · 逐字在**）⇒ 改校验 Go 半 —— ✗ 不拆断言、✗ 不放宽到永真。
    #     · 两半皆缺           ⇒ fail-closed rc=2（真·缺件 ≠ 退役 · **镜像器自身纪律仍硬**）。
    swap_path = os.path.join(root, SWAP_AGENT_REL)
    swap_go_half = os.path.join(REPO_ROOT, SWAP_AGENT_GO_HALF_REL)
    swap_retired = (not os.path.exists(swap_path)) and os.path.exists(swap_go_half)
    guard_state, guard_detail, guard_hits = "ok", [], 0
    guard_read = swap_go_half if swap_retired else swap_path   # 退役容忍：件缺 ⇒ 改读其 Go 半（同一纪律句）
    if not os.path.exists(guard_read):
        guard_state = "unreadable"                  # 真·缺件（两半皆缺）⇒ 不给结论
        guard_detail = ["缺件：%s（其 Go 半 %s 亦不在盘 ⇒ 缺件 ≠ 绿 ⇒ 不给结论）"
                        % (SWAP_AGENT_REL, SWAP_AGENT_GO_HALF_REL)]
    else:
        text = open(guard_read, encoding="utf-8", errors="replace").read()
        guard_hits = text.count(SWAP_AGENT_DISCIPLINE_REQUIRED[1])
        missing = [s for s in SWAP_AGENT_DISCIPLINE_REQUIRED if s not in text]
        reversed_hit = [s for s in SWAP_AGENT_DISCIPLINE_FORBIDDEN if s in text]
        if missing or reversed_hit:
            guard_state = "fail"
        guard_detail = (["缺句：%r（正向纪律句必须在）" % s for s in missing]
                        + ["出现反转句：%r（纪律句被反转 ⇒ 必报）" % s for s in reversed_hit])

    # ── 出口 ──
    print("=" * 72)
    print("只读对拍（--registry-parity）：不建产出仓 · 不写盘 · 不联网 · 不推送")
    print("=" * 72)
    print("私有仓:  %s（HEAD=%s · 只读）" % (root, priv.head()[:12]))
    print("三处登记面：公开标记.tsv `no` %d 行 · EXCLUDES %d 条 · DROP_EXACT %d 条 · DROP_PREFIX %d 条"
          % (len(m_set), len(e_set), len(d_set), len(dp_set)))
    print("空指逐表：%s ⇒ 合计 %d 条（棘轮 %d · 只许降不许升）"
          % (" · ".join("%s %d" % (k, len(v)) for k, v in empty.items()), n_empty,
             EMPTY_POINTER_RATCHET))
    for label, ents in empty.items():
        if ents:
            print("  ⚠ %s 空指：%s" % (label, " · ".join(ents[:20]) + (" …（共 %d）" % len(ents) if len(ents) > 20 else "")))
    print("跨表差集（**只报不判** —— 目录级 vs 件级是设计分工）：")
    print("  EXCLUDES 独有：件级 %d（%s）· 目录级 %d（%s）"
          % (len(only_excl_files), " · ".join(only_excl_files[:8]) or "—",
             len(only_excl_dirs), " · ".join(only_excl_dirs[:8]) or "—"))
    print("  DROP 独有：%d（%s）" % (len(only_drop), " · ".join(only_drop[:8]) or "—"))
    print("  表说 no 而 EXCLUDES 未收：%d（%s）—— 判红归 check-publish-face-sync 判据⑥（本档不重复判）"
          % (len(marks_unexcluded), " · ".join(marks_unexcluded[:8]) or "—"))
    print("纪律句守卫（%s）：正向句「%s」%s · 反转句 %s"
          % (SWAP_AGENT_REL, " / ".join(SWAP_AGENT_DISCIPLINE_REQUIRED),
             ("命中 %d 处 ✓" % guard_hits) if guard_state == "ok" else "✗",
             "未出现 ✓" if guard_state == "ok" else "✗"))
    if swap_retired:
        print("  · 退役容忍：件已退役（`%s` 不在盘 · 其 Go 半在盘）⇒ 不过问该件、改校验 Go 半 `%s`"
              "（同一纪律句 · 逐字在）" % (SWAP_AGENT_REL, SWAP_AGENT_GO_HALF_REL))
    for d in guard_detail:
        print("  ✗ %s" % d)

    rc = 0
    reason = "全合"
    if marks_err or guard_state == "unreadable":
        rc, reason = 2, "读不到真源 —— **不给结论**（缺件/坏表 ≠ 绿）"
    elif guard_state == "fail":
        rc, reason = 1, "纪律句守卫不过（%s 的反转/抹掉必报）" % SWAP_AGENT_REL
    elif n_empty > EMPTY_POINTER_RATCHET:
        rc, reason = 1, "空指 %d > 棘轮 %d（清理进度回退 ⇒ 判红）" % (n_empty, EMPTY_POINTER_RATCHET)
    print("-" * 72)
    print("结果 rc=%d：%s" % (rc, reason))
    print("MIRROR_REGISTRY_PARITY " + json.dumps(
        {"marks_no": len(m_set), "excludes": len(e_set), "drop_exact": len(d_set),
         "drop_prefix": len(dp_set),
         "empty_by_table": {k: len(v) for k, v in empty.items()}, "empty_total": n_empty,
         "empty_ratchet": EMPTY_POINTER_RATCHET,
         "excl_only_files": len(only_excl_files), "excl_only_dirs": len(only_excl_dirs),
         "drop_only": len(only_drop), "marks_unexcluded": len(marks_unexcluded),
         "swap_guard": guard_state, "swap_guard_hits": guard_hits,
         "marks_table": assets.marks_path, "swap_agent": SWAP_AGENT_REL,
         "rc": rc, "out_touched": False, "network": False, "registry_parity": True},
        ensure_ascii=False, sort_keys=True))
    return rc


def self_test():
    """自检（修 GAP-20260925-39 · 「规则变更 ⇒ 状态失效重算」）。
    只用临时目录；✗ 不碰真仓 / ✗ 不写 .mirror-state / ✗ 不联网。
    退码：0 全部通过 / 1 有格失败。"""
    fails, total = [], 0

    def check(name, cond, detail=""):
        nonlocal total
        total += 1
        ok = bool(cond)
        print("  %s %s%s" % ("✓" if ok else "✗", name, ("  ← " + detail) if detail else ""))
        if not ok:
            fails.append(name)

    print("自检：规则变更 ⇒ 状态失效重算（GAP-20260925-39）· 临时目录 · 不碰真仓/真镜像/真状态")
    tmp = tempfile.mkdtemp(prefix="zerg-fp-selftest-")

    def build(overrides=None):
        overrides = overrides or {}
        d = os.path.join(tmp, "assets")
        shutil.rmtree(d, ignore_errors=True)
        os.makedirs(d)
        paths = {}
        for i, rel in enumerate(FINGERPRINT_ASSETS):
            p = os.path.join(d, "%02d-%s" % (i, os.path.basename(rel)))
            with open(p, "w", encoding="utf-8") as fh:
                fh.write(overrides.get(rel, "asset-%d-original\n" % i))
            paths[rel] = p
        return paths

    try:
        # ── 正控：规则未变 ⇒ 状态有效（指纹确定 · 同输入同值）＋ 逐件面逐字覆盖声明面 ──
        fp0, per0 = fingerprint_guard(build())
        fp0b, per0b = fingerprint_guard(build())
        check("正控·规则未变 ⇒ 状态有效（指纹确定 · 同输入同值）", fp0 == fp0b and per0 == per0b)
        check("正控·逐件指纹面逐字覆盖 FINGERPRINT_ASSETS（本缺口回归守卫）",
              set(per0) == set(FINGERPRINT_ASSETS), "实算面=%s" % sorted(per0))
        # ── 负控①：改一处规则 ⇒ 状态须判失效（整体指纹变）并点名变化项 ──
        fp1, per1 = fingerprint_guard(build({"publish/excludes.txt": "asset-CHANGED-by-selftest\n"}))
        changed = [k for k in sorted(set(per0) | set(per1)) if per0.get(k) != per1.get(k)]
        check("负控①·改一处规则 ⇒ 状态判失效（整体指纹变）", fp0 != fp1)
        check("负控①·点名变化项 == ['publish/excludes.txt']", changed == ["publish/excludes.txt"], "changed=%s" % changed)
        # ── 负控②：规则件取不到 ⇒ 非 0 不给结论（✗ 不许当仍有效）──
        miss = build()
        miss["publish/excludes.txt"] = os.path.join(tmp, "assets", "不存在-excludes.txt")
        got = None
        try:
            fingerprint_guard(miss)
        except GitError as exc:
            got = str(exc)
        check("负控②·规则件取不到 ⇒ 非 0 不给结论（✗ 不许当仍有效）", got is not None, "未抛 GitError = 假绿")
        # ── 负控③：声明面与实算面不一致 ⇒ 非 0 不给结论（防「声明了却不算」复发）──
        drift = build()
        drift["publish/额外一条-声明面没有.txt"] = drift["publish/excludes.txt"]
        got2 = None
        try:
            fingerprint_guard(drift)
        except GitError as exc:
            got2 = str(exc)
        check("负控③·指纹面与声明面不一致 ⇒ 非 0 不给结论", got2 is not None, "未抛 GitError = 假绿")
    finally:
        shutil.rmtree(tmp, ignore_errors=True)
    print("自检结果：%d 格 · 失败 %d" % (total, len(fails)))
    return 1 if fails else 0


def main(argv=None):
    ap = argparse.ArgumentParser(description="逐提交镜像引擎（只读私有仓）")
    ap.add_argument("--repo", default=REPO_ROOT, help="私有仓路径（默认本仓）")
    ap.add_argument("--out", default=None,
                    help="镜像产出目录（**只读预演 `--list-only` 下不需要**：那条路不建产出仓、不写盘）")
    ap.add_argument("--list-only", "--check", dest="list_only", action="store_true",
                    help="**只读预演**：只列「会发 N 件 / 跳过 M 件（分类计数）/ 空指 K 条」后退出 —— "
                         "不建产出仓（不调 mr.init()）、不写盘、不联网、不推送。"
                         "注意与 `--dry-run` 的区别：`--dry-run` 只是 `PUSH=0`，实体流程照样写产出仓。")
    ap.add_argument("--registry-parity", dest="registry_parity", action="store_true",
                    help="**只读对拍**（缺口 `GAP-20260926-223` / `-193`）：三处登记面对拍"
                         "（`scripts/公开标记.tsv` 的 `public=no` 行 ⟷ `EXCLUDES` ⟷ `DROP_EXACT`/`DROP_PREFIX`）"
                         "＋发布机制件纪律句守卫（`scripts/build/zerg-swap-agent.sh`）。"
                         "不建产出仓、不写盘、不联网、不推送。"
                         "退码：0 全合 / 1 有差（空指超棘轮 或 纪律句被反转/抹掉） / 2 读不到真源（不给结论）。")
    ap.add_argument("--marks-table", dest="marks_table", default=None,
                    help="第三张登记面路径（默认本仓 `scripts/公开标记.tsv`）")
    ap.add_argument("--verbose", action="store_true",
                    help="只读预演/报告里**逐件列名**（默认只打计数 + 前 20 件样例，避免上千行刷屏）")
    ap.add_argument("--range", dest="rng", default="auto",
                    help="git rev-list 区间（默认 auto：.mirror-state 记录的 last..HEAD，首次全历史）")
    ap.add_argument("--rules", default=None)
    ap.add_argument("--whitelist", default=None)
    ap.add_argument("--private-paths", dest="private_paths", default=None)
    ap.add_argument("--checker", default=None, help="复用脚本 check-history-secrets.py 的路径")
    ap.add_argument("--report", default=None, help="JSON 报告落盘路径")
    ap.add_argument("--keep-raw-identity", action="store_true",
                    help="作者/提交者身份**原样**保留（默认套替换规则，避免主机名等私有串进公开历史）")
    ap.add_argument("--allow", default=None,
                    help="允许清单文件（每行『镜像路径<TAB>理由』）——**默认不加载**（门禁保持最严）。"
                         "只用于 B0 审计已判定良性的历史命中；加载时逐条打印豁免记录。")
    ap.add_argument("--progress-every", type=int, default=25)
    ap.add_argument("--self-test", dest="self_test", action="store_true",
                    help="自检（修 GAP-20260925-39「规则变更 ⇒ 状态失效重算」）：正控（规则未变 ⇒ 状态有效 rc=0）"
                         "＋负控两条（改一处规则 ⇒ 状态判失效并点名变化项；规则件取不到 ⇒ 非 0 不给结论）。"
                         "只用临时目录 —— ✗ 不碰真仓 / 真镜像 / 真状态。退码：0 全过 / 1 有格失败。")
    args = ap.parse_args(argv)

    if args.self_test:
        return self_test()

    allow = {}
    if args.allow:
        with open(args.allow, encoding="utf-8") as fh:
            for ln in fh:
                ln = ln.rstrip("\n")
                if not ln.strip() or ln.lstrip().startswith("#"):
                    continue
                p, _, why = ln.partition("\t")
                allow[p.strip()] = why.strip() or "（未写理由）"
        print("⚠ 允许清单已加载：%s（%d 条）——命中豁免会逐条打印，绝不静默" % (args.allow, len(allow)))

    priv = PrivateRepo(args.repo)
    assets = Assets(priv.path, rules=args.rules, whitelist=args.whitelist,
                    private_paths=args.private_paths, checker=args.checker,
                    marks_table=args.marks_table)

    # ── 只读预演：**在这里就返回** —— 下面 `MirrorRepo(...)` / `mr.init()`（mkdir + git init）
    #    一行都不会被执行 ⇒ 零写盘、零联网（本分支内只跑 git 只读子命令）。
    # ── 三处登记对拍 + 纪律句守卫（`GAP-20260926-223` / `-193`）：与 `--list-only` 同性质 ──
    #    在**这里**返回 ⇒ 不调 `MirrorRepo()` / `mr.init()`：零写盘、零联网（只跑 git 只读子命令）。
    if args.registry_parity:
        return registry_parity_report(priv, assets, args)
    if args.list_only:
        return list_only_report(priv, assets, args)
    if not args.out:
        ap.error("--out 是必需项（只有 `--list-only` 只读预演不需要）")

    mr = MirrorRepo(args.out)
    mr.init()

    spec, why = resolve_range(mr, args.rng)
    revs = priv.revs(spec)
    if not revs:
        print("区间 %s 无提交 ⇒ 已是最新（无副作用）" % spec)
        return 0

    existing = mr.origin_map()
    base_count = mr.count()
    print("私有仓:  %s（HEAD=%s）" % (priv.path, priv.head()[:12]))
    print("产出仓:  %s%s" % (mr.out, "（本次新建）" if mr.fresh else ""))
    print("区间:    %s  [%s]" % (spec, why))
    print("待镜像:  %d 笔（镜像仓现有 %d 笔）" % (len(revs), base_count))
    print("资产:    白名单 %d 条 · 替换规则 %d 字面+%d 正则 · 排除项 %d 条 · 私有面黑名单 %d 目录+%d 文件"
          % (len(assets.entries), len(assets.literals), len(assets.regexes),
             len(assets.excludes), len(assets.pdirs), len(assets.pfiles)))

    # ── 发布模式：规则指纹变没变（治「差分驱动」病根）──
    # 指纹 = 规则表 / 白名单 / 私有面黑名单三件资产的 sha256（见 FINGERPRINT_ASSETS）。
    # 与上一版不同 ⇒ **全树重写**：逐笔把该笔提交的**整棵公开面**与索引逐件对表
    # （字节已一致者跳过 ⇒ 只重写真变了的件）⇒ 规则后补时老件不再漏遮。
    prev_doc = mr.state_doc()
    prev_fp = str(prev_doc.get(FINGERPRINT_KEY) or "").strip()
    full_tree = prev_fp != assets.fingerprint
    pub_mode = MODE_FULL if full_tree else MODE_DIFF
    print("规则指纹: %s（上一版 %s）" % (assets.fingerprint, prev_fp or "无（首次 / 元数据件里没记）"))
    # 修 GAP-20260925-39：规则变更时**点名变化项**（逐件指纹对拍；上一版无逐件记录 ⇒ 如实标注，✗ 不猜测）。
    prev_assets = prev_doc.get("replace_rules_fingerprint_assets") or {}
    rules_changed_assets = []
    if full_tree:
        if isinstance(prev_assets, dict) and prev_assets:
            rules_changed_assets = [k for k in sorted(set(prev_assets) | set(assets.fingerprint_assets))
                                    if prev_assets.get(k) != assets.fingerprint_assets.get(k)]
            named = " · ".join(rules_changed_assets) if rules_changed_assets else "（逐件指纹全等，仅整体指纹不同）"
        else:
            named = "（上一版元数据件无逐件指纹记录 ⇒ 只知整面指纹变了，逐项不可点名）"
        print("规则变更项（点名）：%s" % named)
    print("发布模式: %s" % ("**全树重写**（规则指纹变更 ⇒ 逐笔全树重套规则 · 只重写真变了的件）"
                          if full_tree else "差分（规则指纹未变 ⇒ 只处理本笔改动路径）"))

    idx_env = {"GIT_INDEX_FILE": mr.index}
    # 2026-09-14 修：判据从「临时索引在不在」改为「产出仓有没有既有历史」。
    # 旧写法在克隆来的产出仓（有 main、但没有本工具遗留的临时 index 文件）上
    # 会走 --empty 分支 ⇒ 每笔提交的树只含该笔改动路径、父树其余部分被丢
    # ⇒ 公开树被"打薄"（704 文件 → 11 文件）。增量续写必须以既有 tip 的树为底座。
    if mr.has_ref():
        mr.git(["read-tree", "refs/heads/main"], env_extra=idx_env)
    else:
        mr.git(["read-tree", "--empty"], env_extra=idx_env)
    # 「索引现状」表：path → (mode, blob_sha)。与上面 read-tree 的底座**同一份**；
    # ② 里逐件对表 ⇒ 字节与索引里一致者**不写索引**（全树模式的快路径，差分模式也零冗余）。
    staged = mr.ls_tree_all() if mr.has_ref() else {}

    batch = CatFileBatch(priv.path)
    created = {}
    blob_cache = {}          # (blob_sha, is_cargo) → (mirror_blob_sha, kind, why, sample)
    warnings, infos = [], []
    allowed_hits = []
    n_staged = n_removed = n_dropped = 0
    n_unchanged = 0
    tip_sha = tip_tree = None

    def abort(title, detail, hits):
        print("\n" + "=" * 72)
        print("✗ %s" % title)
        for h in hits[:40]:
            print("    %s" % h)
        if len(hits) > 40:
            print("    …（其余 %d 处省略）" % (len(hits) - 40))
        print("⇒ 整批中止：不更新任何 ref、不推送（Q3：命中即一个字节都不推）。")
        batch.close()
        if mr.fresh:
            shutil.rmtree(mr.out, ignore_errors=True)
            print("产物目录（本次新建）已整体删除：%s ⇒ 产出**零提交**" % mr.out)
        else:
            print("产物目录是既有仓：refs 未改动（镜像仓保持原状）：%s" % mr.out)
        if args.report:
            json.dump({"status": "aborted", "reason": detail, "spec": spec,
                       "commits_in_range": len(revs), "hits": hits},
                      open(args.report, "w", encoding="utf-8"), ensure_ascii=False, indent=2)
        return 1

    print("-" * 72)
    for i, sha in enumerate(revs, 1):
        parents = priv.parents_of(sha)
        mparent = (existing.get(parents[0]) if parents else None) or (created.get(parents[0]) if parents else None)
        meta = priv.commit_meta(sha)

        if full_tree:
            # 全树模式（治差分驱动病根）：处理本笔提交的**整棵公开面**，不是本笔的差分 ——
            # 规则后补时，没被后续提交碰过的老件也在这里被重套一遍规则。
            tree_all = priv.ls_tree_all(sha)
            wants = []
            mode_map = {}
            for src, ent in tree_all.items():
                if not assets.published(src) or assets.excluded(src):
                    n_dropped += 1
                    continue
                mp = map_path(src)
                if mp is None:
                    n_dropped += 1
                    continue
                wants.append((src, mp))
                mode_map[src] = ent
            # ① 全树对表：本笔已不在公开面的索引项 ⇒ 撤掉（规则表/白名单收紧时同样收敛）
            cur = set(mp for _, mp in wants)
            for mp in [p for p in staged if p not in cur and p != STATE_NAME]:
                mr.git(["update-index", "--force-remove", "--", mp], env_extra=idx_env, check=False)
                staged.pop(mp, None)
                n_removed += 1
        else:
            changes = priv.changed(sha, parents)

            wants = []
            for st, old, new in changes:
                if st == "D":
                    continue
                src = new or old
                if not assets.published(src) or assets.excluded(src):
                    n_dropped += 1
                    continue
                mp = map_path(src)
                if mp is None:
                    n_dropped += 1
                    continue
                wants.append((src, mp))
            mode_map = priv.ls_tree_map(sha, [w[0] for w in wants]) if wants else {}

            # ① 删除 / 改名：老路径从镜像索引移除
            for st, old, _new in changes:
                if st == "D" or st == "R":
                    mp = map_path(old)
                    if mp and assets.published(old) and not assets.excluded(old):
                        mr.git(["update-index", "--force-remove", "--", mp], env_extra=idx_env, check=False)
                        staged.pop(mp, None)
                        n_removed += 1

        # ② 新增 / 修改：取 blob → 套规则 → 扫描 → 写对象 → 暂存
        for src, mp in wants:
            ent = mode_map.get(src)
            if not ent or ent[0] not in TEXT_MODES:      # 子模块 gitlink 等不进公开面
                n_dropped += 1
                continue
            mode, osha = ent
            face = assets.private_face_hit(mp)
            if face:
                return abort("私有面门禁：镜像树出现私有路径（硬门禁）", "private-path:%s" % face,
                             ["%s  ← 规则 %s（提交 %s，第 %d/%d 笔）" % (mp, face, sha[:10], i, len(revs))])
            key = (osha, src in (CARGO_TOML, CARGO_LOCK))
            cached = blob_cache.get(key)
            if cached is None:
                blob = batch.blob(osha)
                if blob is None:
                    n_dropped += 1
                    continue
                if len(blob) > WARN_BLOB_BYTES:
                    warnings.append("超大 blob %.1f MB：%s（提交 %s）" % (len(blob) / 1048576.0, mp, sha[:10]))
                kind, why2, sample = "clean", None, None
                # 注：`.lock` 在 BINARY_SUFFIX 里（默认不当文本扫），但 `.lock` **一类**实为文本清单
                # （先例 `ui/Cargo.lock` —— 那一只还要过茧条目剔除，见 transform）⇒ 这里把 `.lock` 显式放行为文本。
                # ★ 本条**只纠正「按二进制后缀误判」这一档**（默认拦不放松）：内容级判据（含 NUL /
                #   非 UTF-8 / 超 MAX_SCAN_BLOB）不受影响，仍照下方三类记 block。
                as_text = (not src.lower().endswith(BINARY_SUFFIX)) or src.lower().endswith(".lock")
                # 修 GAP-20261009-14（乙案）：三类「不可当文本处理」的 blob 原先是**静默放行**
                # （既不套替换规则、也不做 _INL_BLOCK 扫描）⇒ 机型族真机名 / 私有卷路径**原样出树**。
                # 现改为：①「非文本」按**内容**判（含 NUL 字节）∪ 二进制后缀（BINARY_SUFFIX · 保留旧口径）；
                # ②「解不开」（UTF-8 解码失败）与「超大」（> MAX_SCAN_BLOB）同列；三者一律 `kind="block"`
                # ⇒ **走既有中止链**（下方 `if kind == "block"`：先查既有 `--allow` **人签放行档**，
                # 未签 ⇒ `abort()` 整批中止 · 零提交）。默认拦 · 放行需签（`--allow` 每行『镜像路径<TAB>理由』·
                # 逐条打印进报告 `allowed_hits`，绝不静默）。✗ 正常文本（可解码 · ≤MAX_SCAN_BLOB）行为**一字不变**。
                suffix_binary = not as_text
                content_binary = b"\x00" in blob
                oversized = len(blob) > MAX_SCAN_BLOB
                text = None
                if not suffix_binary and not content_binary and not oversized:
                    try:
                        text = blob.decode("utf-8")
                    except UnicodeDecodeError:
                        text = None
                if text is not None:
                    text = assets.transform(src, text)
                    blob = text.encode("utf-8")
                    kind, why2, sample = assets.scan(src, text, mp)
                else:
                    if suffix_binary:
                        why2 = "非文本（二进制后缀）"
                    elif content_binary:
                        why2 = "非文本（内容含 NUL 字节）"
                    elif oversized:
                        why2 = "超大（%d 字节 > 上限 %d）" % (len(blob), MAX_SCAN_BLOB)
                    else:
                        why2 = "非 UTF-8（UTF-8 解码失败）"
                    kind, sample = "block", None
                if kind == "block":
                    why_allow = allow.get(mp)
                    if why_allow:
                        allowed_hits.append({"commit": sha[:10], "path": mp, "why": why_allow, "match": sample})
                        print("  ⚠ 允许清单豁免：%s（%s）私有提交 %s" % (mp, why_allow, sha[:10]))
                        kind = "allowed"
                    else:
                        return abort("逐提交敏感扫描命中（硬门禁）", "secret:%s" % why2,
                                     ["私有提交 %s（第 %d/%d 笔）  镜像路径 %s\n        ← %s  %s"
                                      % (sha[:10], i, len(revs), mp, why2, sample or "")])
                if kind == "info":
                    infos.append((sha[:10], mp, why2))
                msha = _s(mr.git(["hash-object", "-w", "--stdin"], inp=blob, text=False).stdout).strip()
                blob_cache[key] = (msha, kind, why2, sample)
            else:
                msha = cached[0]
            if staged.get(mp) == (mode, msha):
                # 索引里已是同一份字节 ⇒ 不写索引（全树模式的快路径：只重写真变了的件；
                # 差分模式下同一笔里"改回原样"的件也走这条 —— 产出树完全等价）。
                n_unchanged += 1
                continue
            mr.git(["update-index", "--add", "--cacheinfo", "%s,%s,%s" % (mode, msha, mp)], env_extra=idx_env)
            staged[mp] = (mode, msha)
            n_staged += 1

        # ③ .mirror-state（确定性内容）→ 索引 → ④ write-tree
        payload = state_bytes(sha, mparent, base_count + i, assets.fingerprint, assets.fingerprint_assets)
        st_sha = _s(mr.git(["hash-object", "-w", "--stdin"], inp=payload, text=False).stdout).strip()
        mr.git(["update-index", "--add", "--cacheinfo", "100644,%s,%s" % (st_sha, STATE_NAME)], env_extra=idx_env)
        tree = _s(mr.git(["write-tree"], env_extra=idx_env).stdout).strip()

        # ⑤ commit-tree：原 message / author / committer / 日期 + trailer
        # 2026-09-13（Mr2109：Mr2109/Mr2109 都是私有信息，公开面一律换 Mr2109）：
        # **提交信息同样是公开面** —— 原来只有文件内容套了替换规则，信息没套 ⇒ 历史里 93+ 处私有称谓直出。
        # 这里对信息也套同一套规则（UTF-8 解码 → 套规则 → 再编码），并保持原有的字节换行处理。
        try:
            _raw_msg = priv.commit_message_bytes(sha).decode("utf-8")
            msg = assets.hsec.apply_rules(_raw_msg, assets.literals, assets.regexes).encode("utf-8")
        except Exception:
            msg = priv.commit_message_bytes(sha)
        if TRAILER_KEY.encode() not in msg:
            msg = msg.rstrip(b"\n") + b"\n\n" + TRAILER_KEY.encode() + b": " + sha.encode() + b"\n"
        with tempfile.NamedTemporaryFile("wb", delete=False) as fh:
            fh.write(msg)
            msg_path = fh.name
        an, ae, cn, ce = meta["an"], meta["ae"], meta["cn"], meta["ce"]
        # 身份口径（B1 复核裁决）：默认统一映射为公开仓既有署名惯例
        # `The Zerg Swarm Authors <47194037+Mr2109@users.noreply.github.com>`
        # （与旧压平快照 / LICENSE / CI 的作者身份一致）；`--keep-raw-identity` 保留原样供本地实验。
        if not args.keep_raw_identity:
            an = cn = SWARM_AUTHOR_NAME
            ae = ce = SWARM_AUTHOR_EMAIL
        env_extra = {"GIT_AUTHOR_NAME": an, "GIT_AUTHOR_EMAIL": ae, "GIT_AUTHOR_DATE": meta["ad"],
                     "GIT_COMMITTER_NAME": cn, "GIT_COMMITTER_EMAIL": ce, "GIT_COMMITTER_DATE": meta["cd"]}
        cargs = ["commit-tree", tree] + (["-p", mparent] if mparent else []) + ["-F", msg_path]
        try:
            tip_sha = _s(mr.git(cargs, env_extra=env_extra).stdout).strip()
        finally:
            os.unlink(msg_path)
        created[sha] = tip_sha
        tip_tree = tree
        if i % max(1, args.progress_every) == 0 or i == len(revs):
            print("  …%d/%d 笔（本笔改动 %d 路径；私有 %s → 镜像 %s / tree %s）"
                  % (i, len(revs), len(wants), sha[:10], tip_sha[:10], tree[:12]))

    # ── 最终树兜底：整棵镜像树的路径再过一次私有面黑名单 ──
    all_paths = [p for p in _s(mr.git(["ls-tree", "-r", "-z", "--name-only", tip_sha]).stdout).split("\0") if p]
    bad = [(p, assets.private_face_hit(p)) for p in all_paths if assets.private_face_hit(p)]
    if bad:
        return abort("最终树私有面门禁命中", "private-path:%s" % bad[0][1],
                     ["%s  ← 规则 %s" % (p, r) for p, r in bad])

    # ── 整批成功：一次性 update-ref + 物化工作树 ──
    mr.git(["update-ref", "refs/heads/main", tip_sha])
    mr.git(["symbolic-ref", "HEAD", "refs/heads/main"], check=False)
    r = mr.git(["reset", "--hard", "refs/heads/main"], check=False)
    checkout_ok = r.returncode == 0
    batch.close()

    doc = {
        "status": "ok", "repo": priv.path, "out": mr.out, "spec": spec, "range_why": why,
        "publish_mode": pub_mode,                       # full = 全树重写 · diff = 差分
        "rules_fingerprint": assets.fingerprint,
        "rules_fingerprint_assets": assets.fingerprint_assets,
        "rules_changed_assets": rules_changed_assets,   # 规则变更时点名的变化项（空 = 未变 / 无逐件记录）
        "prev_rules_fingerprint": prev_fp,
        "private_head": priv.head(), "commits_in_range": len(revs),
        "commit_first": revs[0], "commit_last": revs[-1],
        "mirror_tip": tip_sha, "mirror_tip_tree": tip_tree,
        "mirror_commits_total": mr.count(), "mirror_files": len(all_paths),
        "staged_paths": n_staged, "removed_paths": n_removed, "dropped_paths": n_dropped,
        "unchanged_paths": n_unchanged,
        "warnings": warnings,
        "info_hits": [{"commit": c, "path": p, "why": w} for c, p, w in infos],
        "allowed_hits": allowed_hits,
        "allow_file": args.allow or "",
        "checkout_ok": checkout_ok, "created": created,
    }
    if args.report:
        json.dump(doc, open(args.report, "w", encoding="utf-8"), ensure_ascii=False, indent=2)
    print("-" * 72)
    print("✓ 镜像完成：%d 笔 → 末提交 %s / tree %s / 文件 %d 个 / 仓内共 %d 笔"
          % (len(revs), tip_sha[:12], tip_tree[:12], len(all_paths), doc["mirror_commits_total"]))
    print("  改动路径：新增或改写 %d · 删除 %d · 未入公开面 %d · 字节未变（未写索引）%d"
          % (n_staged, n_removed, n_dropped, n_unchanged))
    print("  发布模式：%s · 规则指纹 %s（上一版 %s）"
          % ("全树重写" if full_tree else "差分", assets.fingerprint, prev_fp or "无"))
    if warnings:
        print("  ⚠ 告警 %d 条（首条：%s）" % (len(warnings), warnings[0]))
    if infos:
        print("  · 提示级 %d 条（替换规则已过滤，不阻断；首条：%s %s）" % (len(infos), infos[0][1], infos[0][2]))
    if allowed_hits:
        print("  ⚠ 允许清单豁免 %d 处（清单 %s；逐条见报告 allowed_hits）" % (len(allowed_hits), args.allow))
    print("MIRROR_RESULT " + json.dumps({"tip": tip_sha, "tree": tip_tree, "commits": doc["mirror_commits_total"],
                                        "files": len(all_paths), "range": spec,
                                        "mode": pub_mode, "rules_fingerprint": assets.fingerprint},
                                       ensure_ascii=False))
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except GitError as exc:
        print("✗ %s" % exc, file=sys.stderr)
        sys.exit(2)
