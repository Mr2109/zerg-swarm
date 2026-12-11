#!/usr/bin/env bash
# check-gate-bootstrap.sh —— 门禁自举（§九 M11 · 调研-M11 条文 `G1`/`G2`/`G4`）。
#
# 五条判据（任一不通过 ⇒ rc=1；**空转/缺件/无 git ⇒ rc=2 不给结论**）：
#
#   R1 **最小入口还在，而且真的能跑**（`G1-b`/`G1-e`）：`scripts/gates/precommit-gates.sh`
#      就地存在 + `--list` rc=0 + 步骤表**非空**（0 步 = 空转 = 假覆盖）。
#      路径是**条款的一部分**：它搬家/改名 = 破坏自举（要单独一次提交 + 人拍）。
#   R2 **hook 里零命令面**（`G1-d`）：`.githooks/pre-commit` 里**不许**出现任何 `zerg …`
#      —— 提交闸不能依赖它自己守的东西（自举的最小入口必须不依赖命令面）。
#   R3 **同一判据跑两遍、两遍必须一致**（`G2-d` 的「第二路径」口径）：`--list` 与 `--self-test`
#      各跑两遍，**逐字节对拍**（去掉耗时列）。不一致 ⇒ 红 —— 「门禁改坏了怎么知道」的正解
#      就是这条（GCC 三阶段自举同构），不是再写一份判据。
#   R4 **`-h` 走标记切、不走行号硬编码**（`G4-b`/`P-054`）：本脚本的 `-h` 必须用
#      `sed -n '/^# ── 用法开始 ──$/,/^# ── 用法结束 ──$/p'` 一类**标记**切；
#      出现 `sed -n '19,140p'` 这种**行号**硬编码 ⇒ 红（头注释一改就静默截断 --help）。
#   R5 **需 git 的门在无 .git 树上必须拒绝给结论**（`GAP-20260927-105` /`GAP-20260927-111`）：
#      主判 = **rc=2**（不给结论 · **不是** rc=1 —— 自举门不许替那些门宣布「发现红」）。② 树形态用
#      `git rev-parse --git-dir`（✗ 不用 `-d .git`：worktree/submodule 会误判）；③ 先剥 hook 会泄漏的
#      `GIT_DIR`/`GIT_WORK_TREE`/`GIT_INDEX_FILE`；④「无 .git」与「git 不可用」**两串不同理由**；
#      并扫 `scripts/gates/*.sh` 里调 git 却没进同目录纯数据件 `git-needs.tsv` 的件（**漏登记 ⇒ rc=1**）。
#
# ★ 为什么把 R3 放进门：门禁的判据是**确定的**才叫判据。同一判据两次不一致，说明它读的东西
#   有随机的成分（时间/进程/临时目录）—— 那种门今天绿、明天红，人就会开始忽略它。
#
# 用法：
#   bash scripts/gates/check-gate-bootstrap.sh [仓库根]
#   bash scripts/gates/check-gate-bootstrap.sh --self-test    # 成对负控（4 类反例 + 好件）
set -u

REPO_ROOT_DEFAULT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"

fail() { echo "✗ $*"; FAILED=1; }
FAILED=0
NOT_CONCLUDED=0

strip_time() {
  # 去掉耗时列与时间戳（那是**允许**变的东西；判据看的是内容）
  # ★ 2026-10-29：补一条**行内**耗时（`3.23s` / `0.14s` 这种**实测读数**）—— 原来只剥行尾 `Ns`，
  #   而行内读数（如 ⑲′ 的「实测 3.23s」）随机器负载在 3.01↔3.23 之间漂 ⇒ 同一判据两遍内容不等
  #   ⇒ R3 假红（那正是「耗时列允许变」这条注释本想放过的）。只剥**带小数**的秒（阈值写的是整数
  #   `≤3s`/`2s`/`999s`，一律照留 ⇒ 判据文本仍逐字对拍）。
  sed -E 's/[0-9]+\.[0-9]+s/<耗时>/g; s/[0-9]+s$//; s/[0-9]{8}T[0-9:]+Z?//g; s/zerg-(precommit|gates)-[0-9]{8}-[0-9]{6}/<outdir>/g; s/[0-9]{4}-[0-9]{6}az?//g'
}

check() {  # check <仓根>
  local root="$1"
  local gate="${root}/scripts/gates/precommit-gates.sh"
  local hook="${root}/.githooks/pre-commit"
  FAILED=0; NOT_CONCLUDED=0
  # ★ GAP-20261010-13：**机读面优先** —— `--list --plain`（每步 `scope<TAB>mode<TAB>名` · 无表头·无计数）；
  #   ✗ 不再 `grep -c '^共 .* 步$'` 数中文句子（文案一字变即静默失效）。人面只作退化路
  #   （旧闸脚本不认 --plain ⇒ rc≠0）；机读面在场（rc=0）而形状坏（非空却无 TAB 三格）⇒ GBS_RC=2（判不了）。
  GBS_FACE=""; GBS_RC=0
  gbs_list_face() {
    local _o _r
    _o="$(bash "${gate}" --list --plain 2>&1)"; _r=$?
    if [ "${_r}" -eq 0 ]; then
      if [ -n "${_o}" ]; then case "${_o}" in *$'\t'*) ;; *) GBS_FACE=""; GBS_RC=2; return 0 ;; esac; fi
      GBS_FACE="${_o}"; GBS_RC=0; return 0
    fi
    _o="$(bash "${gate}" --list 2>&1)"; _r=$?
    if [ "${_r}" -ne 0 ]; then GBS_FACE=""; GBS_RC=3; return 0; fi
    GBS_FACE="${_o}"; GBS_RC=0
  }

  # R5 「需 git 的门在无 .git 树上必须拒绝给结论」（`GAP-20260927-105`/`-111`）
  #   ★ 主判 = **rc=2**（不给结论），不是 rc=1 —— 自举门**不许替那些门宣布「发现红」**。
  local gd grc
  if ! command -v git >/dev/null 2>&1; then
    echo "⛔ 不给结论：**git 不可用**（PATH 上找不到 git）—— 本门自举的门多数需 git ⇒ 判不了（R5）"
    return 2
  fi
  # ★ 2026-10-29（**取证口径**修正 · 判据一字不动）：探针钉死 `LC_ALL=C LANG=C` —— 判据靠 git 自己的
  #   报错文本来分「无 .git」与「git 坏了」两支，而这文本**随 locale 变**（本机 git 2.50 在 LANG 空时
  #   按系统区域给出「致命错误：不是 Git 仓库（或者任何父目录）」⇒ 英文匹配串 `not a git repository`
  #   一处都对不上 ⇒ 自检⑥ 判红 / 同一台机器上随环境漂移 ⇒ 正是 R3「两遍不一致」那一类。
  #   钉 locale **不改判据**：仍按 git 原文分流，只是把原文固定成一种（证据可复现）。
  gd="$(LC_ALL=C LANG=C env -u GIT_DIR -u GIT_WORK_TREE -u GIT_INDEX_FILE git -C "${root}" rev-parse --git-dir 2>&1)"; grc=$?
  if [ "${grc}" -ne 0 ]; then
    case "${gd}" in
      *"not a git repository"*)
        echo "⛔ 不给结论：**无 .git**（${root} 及其祖先都不是 git 仓）—— 需 git 的门在无 .git 树上判不了（R5）" ;;
      *)
        echo "⛔ 不给结论：**git 调用异常**（rc=${grc} · ${gd:0:140}）—— 与「仓库不存在」那条是两串不同理由（R5）" ;;
    esac
    return 2
  fi
  # R5b 名单漏登记（`GAP-20260927-111`）：`scripts/gates/*.sh` 里**调 git 却没进 git-needs.tsv** 的件
  #   ⇒ rc=1（漏登记）。判定人写、扫描**只查「漏登记」**（不判判定对不对 —— 不误报的钥匙）。
  local needlist f b
  needlist="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/git-needs.tsv"
  [ -f "${root}/scripts/gates/git-needs.tsv" ] && needlist="${root}/scripts/gates/git-needs.tsv"
  if [ -f "${needlist}" ]; then
    shopt -s nullglob
    for f in "${root}/scripts/gates"/*.sh; do
      b="$(basename "$f")"
      grep -qE '(^|[^A-Za-z0-9_])git([^A-Za-z0-9_]|$)' "$f" || continue
      awk -F'\t' -v b="$b" '$1==b{f=1} END{exit f?0:1}' "${needlist}" \
        || fail "R5b 需 git 的 .sh 门未登记进 git-needs.tsv：${b}（漏登记 ⇒ 名单不完整 ⇒ 防「下一只新门又写静默绿」）"
    done
    shopt -u nullglob
  fi

  # R1 最小入口
  if [ ! -f "${gate}" ]; then
    echo "⛔ 不给结论：最小入口不在（${gate}）—— 它是自举件，缺了就不是「红」而是「没得判」"
    return 2
  fi
  local l1 l2
  gbs_list_face
  if [ "${GBS_RC}" -eq 2 ]; then
    echo "⛔ 不给结论：--list 机读面（--list --plain）在场但形状坏（非空却无 scope/mode/名 三格）⇒ 判不了"
    return 2
  fi
  if [ "${GBS_RC}" -eq 3 ]; then fail "R1 最小入口跑不起来：--list rc≠0"; fi
  l1="${GBS_FACE}"
  local n
  n="$(printf '%s\n' "${l1}" | grep -c . || true)"
  if [ "${n}" -eq 0 ]; then
    echo "⛔ 不给结论：--list 的步骤表**空转**（机读面/人面都读不到步骤 · 读不到「共 N 步」那一行）⇒ 空转 = 假覆盖"
    return 2
  fi

  # R2 hook 零命令面（G1-d）
  if [ -f "${hook}" ]; then
    local hits hit_lines zpat
    # ★ 2026-10-29（**取证口径**修正 · 判据一字不动）：判据仍是「hook 里**零**命令面调用」，但取证面上
    #   把**整行注释**（行首可选空白 + `#`）剥掉再数 —— 注释里点到 `zerg repo commit` 是**说明**，
    #   不是调用：本仓 `.githooks/pre-commit:86` 的破环口说明就这么被判红过（真依赖 = 0 处 ·
    #   该 hook 实际跑的是 `${GATE}` 脚本路径，不碰命令面）。
    #   ★ 只剥**整行**注释：行尾注释 / echo 文案**照数**（否则 `foo; zerg x  # 说明` 会被放过 ⇒ 真放宽）。
    #   成对负控见 `--self-test` ②（代码行 ⇒ 红）与 ②′（整行注释 ⇒ 绿）。
    #   ★ 写法约束（门89 棘轮）：**不许**在这里新增绕闸形态（`2>/dev/null` / `|| true`）—— 故先落变量再数。
    # ★ 2026-12-10（Mr2109 拍板 · `设计-R2-汇总-v1-20261210.md` B 案）：取证面从「全文找 `zerg `+空白」
    #   改为「只看**命令位**」，修两头错 ——
    #   ① 误报：`sed -E '/^zerg [0-9]+\.[0-9]+/d'` 这类**模式串**被判成调用
    #      （本仓 `.githooks/pre-commit:86` 清 publish/docs 旧横幅就是，曾因此判红）；
    #   ② 漏报：真调用全写成 `"${REPO_ROOT}/bin/zerg" …`，`zerg` 前是 `/` ⇒ 旧判据反而数不到
    #      （**红了却根本没在守**）。
    #   判据意图一字不动（hook 里零命令面调用），只让取证面变准；并**报行号**（否则误报不可区分）。
    #   成对负控：`--self-test` ②（裸调用 ⇒ 红）· ②′（整行注释 ⇒ 绿）· ②″（模式串 ⇒ 绿）· ②‴（bin/ 路径 ⇒ 红）。
    #   ★ 写法约束（门89 棘轮）：不新增 `2>/dev/null` / `|| true` 这类绕闸形态 —— 先落变量，再数。
    zpat='(^|[[:space:]]|[|&;(])("?[^[:space:]"'"'"']*/)?zerg"?[[:space:]]'
    #   ③ 存在性测试不算调用：`if [ -x "${REPO_ROOT}/bin/zerg" ]; then` 是在**探有没有**命令，
    #      不是在调它（本仓 pre-commit:73 就是）⇒ 只排除「if/elif/while + [ -x/-f/-e …」这一窄类，
    #      `if [ -n "$(zerg …)" ]` 这种命令替换里的真调用**照数**。
    hit_lines="$(grep -nE "${zpat}" "${hook}" \
      | grep -vE '^[0-9]+:[[:space:]]*#' \
      | grep -vE '^[0-9]+:[[:space:]]*(if|elif|while)[[:space:]]+\[[[:space:]]+-[xfe]r?[[:space:]]+.*zerg')"
    hits="$(printf '%s' "${hit_lines}" | grep -c .)"
    if [ "${hits}" != "0" ]; then
      fail "R2 ${hook} 里出现 ${hits} 处命令面调用（提交闸不许依赖它自己守的东西 · G1-d）"
      printf '%s\n' "${hit_lines}" | sed 's/^/    · 行 /' | cut -c1-150
    fi
  else
    echo "⛔ 不给结论：${hook} 不在（自举的出口②就是它）"
    return 2
  fi

  # R4 -h 按标记切（G4-b / P-054）
  if grep -qE "sed -n '[0-9]+,[0-9]+p'" "${gate}"; then
    fail "R4 -h 仍走行号硬编码（sed -n 'NN,MMp'）—— G4-b/P-054 要求按标记切"
  fi
  if ! grep -q '用法开始' "${gate}"; then
    fail "R4 头注释里没有「用法开始/结束」标记（按标记切的前提）"
  fi

  # R3 同一判据跑两遍一致
  gbs_list_face; l2="${GBS_FACE}"
  if [ "$(printf '%s' "${l1}" | strip_time)" != "$(printf '%s' "${l2}" | strip_time)" ]; then
    fail "R3 --list 两遍不一致（判据不确定 ⇒ 今天绿明天红）"
  fi
  local s1 s2
  s1="$(bash "${gate}" --self-test 2>&1 | strip_time)"
  s2="$(bash "${gate}" --self-test 2>&1 | strip_time)"
  if [ "${s1}" != "${s2}" ]; then
    fail "R3 --self-test 两遍不一致"
  fi
  # ★ 2026-10-02（缺口 GAP-20260927-177 / -181 / -182）：判据从「子串」改成**结构判据** ——
  #   结论行必须带**四件套**（断言 N 条 · 失败 M 条 · ⑮⑯⑰ 三组: 照跑|跳过），否则一枚只印
  #   「自检结论: 全过」的假样张就能把这枚 tri 门静默骗绿（全仓无第二处解析这条结论行）。
  #   ★ 不要求「照跑」：⑮⑯⑰ 按 `scripts/gates/` 面脏不脏**按需**跑 —— 干净树报「跳过」；
  #     且深度闸（ZERG_GATES_SELFTEST_DEPTH≥1）下嵌套趟一律「跳过」⇒ 若要求「照跑」，
  #     则会「今天看着绿、提交那刻起恒红」（缺口 -181 的延时炸弹现读确认仍成立且被深度闸永久化）。
  #   ★ 读不出结论（一行都匹配不上）⇒ rc=2 **不给结论**（与「真红」分流 · 缺口 -182 ②）。
  if ! printf '%s' "${s1}" | grep -qE '^自检结论: (全过|不过)'; then
    echo "⛔ 不给结论：最小入口的自检**读不出结论**（没有形态可辨的「自检结论: …」行 ⇒ 与「真红」分流）"
    return 2
  fi
  if ! printf '%s' "${s1}" | grep -qE '^自检结论: 全过（断言 [0-9]+ 条 · 失败 0 条 · ⑮⑯⑰ 三组: (照跑|跳过)）$'; then
    fail "R3 结论行形态不完整 / 自检自己不过：要四件套「断言 N 条 · 失败 0 条 · ⑮⑯⑰ 三组: 照跑|跳过」（防只印「全过」的假样张骗绿）"
  fi

  if [ "${FAILED}" -ne 0 ]; then return 1; fi
  echo "   R1 最小入口在且 --list 非空（${n}）· R2 hook 零命令面 · R3 两遍一致 · R4 -h 按标记切 · R5 树有 git 且需 git 门已登记"
  return 0
}

self_test() {
  local ok=1 t
  t="$(mktemp -d)"
  # 夹具：一个「像门禁」的最小件 + 一个 hook
  mkdir -p "${t}/scripts/gates" "${t}/.githooks"
  git init -q "${t}" >/dev/null 2>&1   # ★ R5：合成 `.git`（正控 = 「有 .git」这一支；无 .git 见自检⑥）
  cat > "${t}/scripts/gates/precommit-gates.sh" <<'FIX'
#!/usr/bin/env bash
# ── 用法开始 ──
# 用法: precommit-gates.sh --list
# ── 用法结束 ──
case "${1:-}" in
  --list)
    case "$*" in
      *--plain*|*--json*) printf 'go\ttri\tstep-one\n' ;;
      *) echo "共 1 步" ;;
    esac
    exit 0 ;;
  --self-test) echo "自检结论: 全过（断言 123 条 · 失败 0 条 · ⑮⑯⑰ 三组: 照跑）"; exit 0 ;;
esac
exit 0
FIX
  printf '#!/usr/bin/env bash\nexit 0\n' > "${t}/.githooks/pre-commit"
  bash "${BASH_SOURCE[0]}" "${t}" >/dev/null 2>&1; local r1=$?
  echo "  自检① 好件 ⇒ rc=${r1}（要 0）"; [ "${r1}" -eq 0 ] || ok=0
  # 反例②：hook 里出现命令面
  printf '#!/usr/bin/env bash\nzerg gate run --fast\n' > "${t}/.githooks/pre-commit"
  bash "${BASH_SOURCE[0]}" "${t}" >/dev/null 2>&1; local r2=$?
  echo "  自检② hook 里调命令面 ⇒ rc=${r2}（要 1）"; [ "${r2}" -eq 1 ] || ok=0
  # 反例②′（**成对** · 2026-10-29）：同一串 `zerg …` 只出现在**整行注释**里 ⇒ 必绿。
  #   与 ② 成对钉住 R2 的**取证口径**：剥整行注释（注释是说明，不是调用），行内/行尾注释照数。
  printf '#!/usr/bin/env bash\n# 说明：本 hook 不调 zerg gate run —— 快速档由下面的脚本路径跑\nexit 0\n' > "${t}/.githooks/pre-commit"
  bash "${BASH_SOURCE[0]}" "${t}" >/dev/null 2>&1; local r2b=$?
  echo "  自检②′ 命令面只在整行注释里 ⇒ rc=${r2b}（要 0 · 与 ② 成对 · 只有注释才算说明）"; [ "${r2b}" -eq 0 ] || ok=0
  # 反例②″（2026-12-10 · 汇总 v1 补）：`zerg ` 只出现在 sed/grep 的**模式串**里 ⇒ 必绿。
  #   与 ② 成对：真调用不许漏，模式串不许误伤（本仓 pre-commit:86 曾被误判红）。
  printf '#!/usr/bin/env bash\nsed -i "" -E "/^zerg [0-9]+\\.[0-9]+/d" f.txt\n' > "${t}/.githooks/pre-commit"
  bash "${BASH_SOURCE[0]}" "${t}" >/dev/null 2>&1; local r2c=$?
  echo "  自检②″ 模式串里的 zerg ⇒ rc=${r2c}（要 0）"; [ "${r2c}" -eq 0 ] || ok=0
  # 反例②‴（2026-12-10 · 汇总 v1 补）：真调用带 `bin/` 路径前缀 ⇒ 必红（**旧判据在此漏报**）。
  printf '#!/usr/bin/env bash\n"${REPO_ROOT}/bin/zerg" gate check gen-cli-reference --emit\n' > "${t}/.githooks/pre-commit"
  bash "${BASH_SOURCE[0]}" "${t}" >/dev/null 2>&1; local r2d=$?
  echo "  自检②‴ bin/zerg 路径真调用 ⇒ rc=${r2d}（要 1 · 旧判据在此漏报）"; [ "${r2d}" -eq 1 ] || ok=0
  # 反例②⁗（2026-12-10）：`[ -x .../bin/zerg ]` 存在性测试 ⇒ 必绿（探有没有 ≠ 调用）。
  printf '#!/usr/bin/env bash\nif [ -x "${REPO_ROOT}/bin/zerg" ]; then :; fi\nexit 0\n' > "${t}/.githooks/pre-commit"
  bash "${BASH_SOURCE[0]}" "${t}" >/dev/null 2>&1; local r2e=$?
  echo "  自检②⁗ 存在性测试 [ -x zerg ] ⇒ rc=${r2e}（要 0）"; [ "${r2e}" -eq 0 ] || ok=0
  # 反例③：-h 走行号硬编码
  printf '#!/usr/bin/env bash\n# ── 用法开始 ──\n# ── 用法结束 ──\ncase "${1:-}" in\n  --list)\n    case "$*" in\n      *--plain*|*--json*) printf '"'"'go\\ttri\\tstep-one\\n'"'"' ;;\n      *) echo "共 1 步" ;;\n    esac\n    exit 0 ;;\n  -h|--help) sed -n '"'"'19,140p'"'"' "$0"; exit 0 ;;\n  --self-test) echo "自检结论: 全过（断言失败 0 条）"; exit 0 ;;\nesac\n' > "${t}/scripts/gates/precommit-gates.sh"
  printf '#!/usr/bin/env bash\nexit 0\n' > "${t}/.githooks/pre-commit"
  bash "${BASH_SOURCE[0]}" "${t}" >/dev/null 2>&1; local r3=$?
  echo "  自检③ -h 行号硬编码 ⇒ rc=${r3}（要 1）"; [ "${r3}" -eq 1 ] || ok=0
  # 反例④：判据两遍不一致
  # ★ 2026-10-29（**门⑦ R3 两遍不一致的真因**，就在这一格）：原来是 `$((RANDOM % 9 + 1))`，两处毛病 ——
  #   ① 负控本身掷骰子（1/9 概率两趟取到同一个数 ⇒ 判据「不确定」的门的负控自己不确定，自指笑话）；
  #   ② 打印行里带 `$RANDOM` 原值 ⇒ **两趟输出必然不同** ⇒ 门⑦ 的 R3 拿 self-test 自比时判**自己**红。
  #   现改成**确定性计数器**夹具：第一趟读 1、第二趟读 2 ⇒ 必不一致（负控有牙），且输出逐字可复现。
  cat > "${t}/scripts/gates/precommit-gates.sh" <<'FIX'
#!/usr/bin/env bash
# ── 用法开始 ──
# ── 用法结束 ──
CNT="$(dirname "$0")/.list-count"
_n=0
if [ -f "${CNT}" ]; then _n="$(cat "${CNT}")"; fi
_n=$(( _n + 1 ))
printf '%s' "${_n}" > "${CNT}"
case "${1:-}" in
  --list)
    case "$*" in
      *--plain*|*--json*) printf 'go\ttri\ts%s\n' "${_n}" ;;
      *) echo "共 ${_n} 步" ;;
    esac
    exit 0 ;;
  --self-test) echo "自检结论: 全过（断言失败 0 条）"; exit 0 ;;
esac
FIX
  bash "${BASH_SOURCE[0]}" "${t}" >/dev/null 2>&1; local r4=$?
  echo "  自检④ --list 两遍不一致 ⇒ rc=${r4}（要 1 · 夹具=落盘计数器，无随机）"; [ "${r4}" -eq 1 ] || ok=0
  # 反例⑤：缺最小入口 ⇒ 不给结论
  rm -f "${t}/scripts/gates/precommit-gates.sh"
  bash "${BASH_SOURCE[0]}" "${t}" >/dev/null 2>&1; local r5=$?
  echo "  自检⑤ 缺最小入口 ⇒ rc=${r5}（要 2）"; [ "${r5}" -eq 2 ] || ok=0
  rm -rf "${t}"

  # ── R5 成对负控（`GAP-20260927-105`/`-111`）：需 git 的门在无 .git 树上必须拒绝给结论 ──
  #   ★ 主判 = rc=2（不给结论），**不是** rc=1（自举门不许替那些门宣布「发现红」）。
  local tr5 out5 r5b stub
  mk_tree() {
    local d="$1" ig="$2"
    mkdir -p "${d}/scripts/gates" "${d}/.githooks"
    cat > "${d}/scripts/gates/precommit-gates.sh" <<'FIX'
#!/usr/bin/env bash
# ── 用法开始 ──
# 用法: precommit-gates.sh --list
# ── 用法结束 ──
case "${1:-}" in
  --list)
    case "$*" in
      *--plain*|*--json*) printf 'go\ttri\tstep-one\n' ;;
      *) echo "共 1 步" ;;
    esac
    exit 0 ;;
  --self-test) echo "自检结论: 全过（断言 123 条 · 失败 0 条 · ⑮⑯⑰ 三组: 照跑）"; exit 0 ;;
esac
exit 0
FIX
    printf '#!/usr/bin/env bash\nexit 0\n' > "${d}/.githooks/pre-commit"
    [ "${ig}" = "1" ] && git init -q "${d}" >/dev/null 2>&1
    return 0
  }
  # ⑥ 无 .git ⇒ rc=2（且理由串点名「无 .git」）
  tr5="$(mktemp -d)"; mk_tree "${tr5}" 0
  out5="$(bash "${BASH_SOURCE[0]}" "${tr5}" 2>&1)"; r5b=$?
  echo "  自检⑥ R5 无 .git ⇒ rc=${r5b}（要 2 · 不是「发现红」）"; [ "${r5b}" -eq 2 ] || ok=0
  case "${out5}" in *"无 .git"*) echo "  自检⑥ 理由串点名「无 .git」⇒ ✓" ;; *) echo "  自检⑥ 理由串缺「无 .git」⇒ ✗"; ok=0 ;; esac
  rm -rf "${tr5}"
  # ⑦ 加合成 .git ⇒ rc=0（与 ⑥ 成对：同形树只差一个 .git）
  tr5="$(mktemp -d)"; mk_tree "${tr5}" 1
  bash "${BASH_SOURCE[0]}" "${tr5}" >/dev/null 2>&1; r5b=$?
  echo "  自检⑦ R5 加合成 .git ⇒ rc=${r5b}（要 0 · 与 ⑥ 成对）"; [ "${r5b}" -eq 0 ] || ok=0
  rm -rf "${tr5}"
  # ⑧ 未登记的需 git 门（`scripts/gates/*.sh` 调 git 但不在 git-needs.tsv）⇒ rc=1
  tr5="$(mktemp -d)"; mk_tree "${tr5}" 1
  printf '#!/usr/bin/env bash\ngit rev-parse HEAD >/dev/null 2>&1\nexit 0\n' > "${tr5}/scripts/gates/unregistered.sh"
  printf '# 件\t判定\t依据\t失败落点\n' > "${tr5}/scripts/gates/git-needs.tsv"
  out5="$(bash "${BASH_SOURCE[0]}" "${tr5}" 2>&1)"; r5b=$?
  echo "  自检⑧ R5 未登记的需 git 门 ⇒ rc=${r5b}（要 1 · 漏登记）"; [ "${r5b}" -eq 1 ] || ok=0
  rm -rf "${tr5}"
  # ⑨ 已在册（判定=has-fallback）⇒ rc=0（登记了就不算漏）
  tr5="$(mktemp -d)"; mk_tree "${tr5}" 1
  printf '#!/usr/bin/env bash\ngit rev-parse HEAD >/dev/null 2>&1\nexit 0\n' > "${tr5}/scripts/gates/hasfallback.sh"
  printf '# 件\t判定\t依据\t失败落点\nhasfallback.sh\thas-fallback\t夹具\t-\n' > "${tr5}/scripts/gates/git-needs.tsv"
  bash "${BASH_SOURCE[0]}" "${tr5}" >/dev/null 2>&1; r5b=$?
  echo "  自检⑨ R5 已登记（has-fallback）⇒ rc=${r5b}（要 0）"; [ "${r5b}" -eq 0 ] || ok=0
  rm -rf "${tr5}"
  # ⑩ git 可执行但坏（stub）⇒ rc=2 且理由与 ⑥ **不同**（不许同形）
  tr5="$(mktemp -d)"; mk_tree "${tr5}" 1
  stub="$(mktemp -d)"
  printf '#!/usr/bin/env bash\necho "boom: injected git failure" >&2\nexit 3\n' > "${stub}/git"; chmod +x "${stub}/git"
  out5="$(PATH="${stub}:${PATH}" bash "${BASH_SOURCE[0]}" "${tr5}" 2>&1)"; r5b=$?
  echo "  自检⑩ R5 git 坏（stub）⇒ rc=${r5b}（要 2）"; [ "${r5b}" -eq 2 ] || ok=0
  case "${out5}" in *"无 .git"*) echo "  自检⑩ 理由串**误用**「无 .git」⇒ ✗（两串理由必须不同）"; ok=0 ;; *) echo "  自检⑩ 理由串与「无 .git」不同 ⇒ ✓" ;; esac
  rm -rf "${tr5}" "${stub}"
  echo "自检结论: $([ "${ok}" -eq 1 ] && echo 全过 || echo '**有断言失败**')"
  [ "${ok}" -eq 1 ]
}

if [ "${1:-}" = "--self-test" ]; then
  self_test
  exit $?
fi

ROOT="${1:-${REPO_ROOT_DEFAULT}}"
echo "── 门禁自举：最小入口 + hook 零命令面 + 同一判据两遍一致 + -h 按标记切 + 树有 git/名单无漏登记（§九 M11 · R5）──"
check "${ROOT}"
rc=$?
case "${rc}" in
  0) echo "⇒ 全绿（rc=0）" ;;
  1) echo "⇒ 门禁红（rc=1）：自举面被破坏" ;;
  2) echo "⇒ 不给结论（rc=2）" ;;
esac
exit "${rc}"
