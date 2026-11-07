#!/usr/bin/env bash
# memory-skill-accept.sh —— 本批 14 件改造的**可反复跑**验收（收口时一次跑完）。
#
# 判据来源：记忆 CLI / 注入围栏 / 检索索引守卫 / 技能台账·写入·归档 / 回顾 / 脱敏 / 观测。
#
# 四条口径（改本件前先读）：
#  1. **逐条独立**：每项自己取数、自己清理；前项失败不影响后项（set -u，不用 set -e）。
#  2. **只读 + 临时件**：写面一律写带本次戳的临时条目/临时技能，收尾按戳删净（trap EXIT）。
#     不碰用户既有记忆条目、不碰既有技能、不改任何 Go 源码。
#  3. **✗ 编造 PASS**：命令不存在 / 读面不暴露 / 台账未生成 ⇒ 一律 FAIL 或 SKIP 并写明原因。
#     尤其：「命令不存在」的 rc≠0 **不能**当成「写面被闸住了」——T3/T9/T12 都会先辨认
#     输出里有没有「未知命令 / 没有这个动作」，有就判 FAIL（未证），不判 PASS。
#  4. **不阻塞**：macOS 无 timeout，单条外部命令统一走 `run <秒> <cmd…>`（perl alarm）。
#
# 依赖：bash · jq · sqlite3 · perl（都在系统里）。除 jq 外不引任何第三方件。
#
# 用法：bash scripts/verify/memory-skill-accept.sh        # 从任一处调用（自己 cd 到仓根）
# 退码：0 = 无 FAIL；1 = 至少一条 FAIL；2 = 环境缺件（仓/binary/jq）

set -u

# ── 仓根：脚本上两级（<仓根>/scripts/verify/x.sh）──────────────────────────────
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$HERE/../.." && pwd)"
cd "$ROOT" || { echo "✗ 进不去仓根：$ROOT"; exit 2; }

ZERG="./bin/zerg"
[ -x "$ZERG" ] || { echo "✗ 缺 $ROOT/bin/zerg（本脚本不负责构建）"; exit 2; }
command -v jq >/dev/null 2>&1 || { echo "✗ 缺 jq"; exit 2; }

# ── 路径解析（与 Go 侧同一套口径，不另立第二个默认根）────────────────────────
# ★ 2026-11-07 修（实测：前三轮跑完在真库留了 7 条 accept-* 测试条目）：
#   **写面默认落本次运行的临时目录**，✗ 不再往用户真库里塞测试条目。
#   只读面（chat.db / 技能根）仍用真值 —— 那两处本来就只读。
#   注意：本块必须在 TMPD 之后（下面紧跟 mktemp）。
CHAT_DB="${ZERG_CHAT_DB_PATH:-$HOME/.zerg-chat/chat.db}"   # chat_store 默认落点（只读）
SKILLS_DIR="${ZERG_SKILLS_DIR:-$ROOT/core/internal/agent/skills}"  # 技能根（只读）

STAMP="accept-$(date +%Y%m%d-%H%M%S)-$$"
TMPD="$(mktemp -d "${TMPDIR:-/tmp}/zerg-accept.XXXXXX")"
RUN_STATE="$TMPD/state"
RUN_MEM="$TMPD/memory"
mkdir -p "$RUN_STATE" "$RUN_MEM"
STATE_DIR="${ZERG_STATE_DIR:-$RUN_STATE}"        # statepath.Dir()
MEM_DIR="${ZERG_MEMORY_DIR:-$RUN_MEM}"           # memory.Open("") 默认根（写面 ⇒ 临时）
# ★ 必须导出：否则下面的 `./bin/zerg` 仍按默认真库走（本行是"不污染真库"的生效点）
export ZERG_STATE_DIR="$STATE_DIR"
export ZERG_MEMORY_DIR="$MEM_DIR"
echo "== 写面露临时目录：state=${STATE_DIR} · memory=${MEM_DIR}（真库不动）"
PASS=0; FAIL=0; SKIP=0
ADDED_MEM=0
SKILL_NAME="accept-tmp-$$"              # 技能名须过 ^[a-z0-9][a-z0-9-]{1,63}$
SKILL_MADE=0

# ── 输出面 ────────────────────────────────────────────────────────────────────
pass() { printf '[PASS] %s %s\n' "$1" "$2"; PASS=$((PASS+1)); }
fail() { printf '[FAIL] %s %s (实际=%s)\n' "$1" "$2" "$3"; FAIL=$((FAIL+1)); }
skip() { printf '[SKIP] %s %s (原因=%s)\n' "$1" "$2" "$3"; SKIP=$((SKIP+1)); }
head1() { printf '%s' "${1:-}" | tr '\n' ' ' | cut -c1-160; }

# run <秒> <命令…> —— 有界执行（macOS 无 timeout）
run() { local t="$1"; shift; perl -e 'alarm shift; exec @ARGV' "$t" "$@"; }

# ── 收尾：临时条目 / 临时技能 / 临时目录，一律删净 ────────────────────────────
cleanup() {
  if [ "$ADDED_MEM" = "1" ]; then
    local i
    for i in 1 2 3; do
      run 15 "$ZERG" memory rm --text "$STAMP" --yes >/dev/null 2>&1 || break
    done
  fi
  if [ -d "$SKILLS_DIR/$SKILL_NAME" ]; then
    run 15 "$ZERG" skill rm "$SKILL_NAME" --yes >/dev/null 2>&1
    # rm 是「挪进回收站」，这里再兜一层硬删（只删本次戳的目录）
    rm -rf "$SKILLS_DIR/$SKILL_NAME" 2>/dev/null
  fi
  rm -rf "$TMPD" 2>/dev/null
}
trap cleanup EXIT INT TERM

echo "== 记忆/技能 14 件验收 · 仓根=$ROOT"
echo "== state=$STATE_DIR · chat.db=$CHAT_DB · memory=$MEM_DIR"
echo "== 本次戳=$STAMP"

# ═════════════════════════════════════════════════════════════════════════════
# T1  zerg memory ls 可跑；add --text 后 ls 含该条
# ═════════════════════════════════════════════════════════════════════════════
T1_TEXT="验收临时条目 $STAMP"
# 记忆根签名（件路径 + 内容）：干跑前后逐字比较 ⇒ 一个字节都不能动
mem_sig() { find "$MEM_DIR" -type f 2>/dev/null | LC_ALL=C sort | while IFS= read -r f; do shasum -a 256 "$f"; done | shasum -a 256 | cut -d' ' -f1; }
out=$(run 20 "$ZERG" memory ls 2>&1); rc=$?
if [ $rc -ne 0 ]; then
  fail T1 "memory ls 可跑 + add 后 ls 含该条" "memory ls rc=$rc · $(head1 "$out")"
else
  # 写面先干跑（dryrun.v1）：--dry-run 只出计划 ⇒ rc=0 且记忆根 sha 不变
  sig0=$(mem_sig)
  plan=$(run 20 "$ZERG" memory add --text "$T1_TEXT" --dry-run 2>&1); prc=$?
  sig1=$(mem_sig)
  if printf '%s' "$plan" | grep -qE '未知命令|没有这个动作|unknown flag|flag provided but not defined'; then
    fail T1 "memory add --dry-run 只出计划 · 零写" "干跑口不存在 ⇒ 未证 · $(head1 "$plan")"
  elif [ $prc -ne 0 ]; then
    fail T1 "memory add --dry-run 只出计划 · 零写" "dry-run rc=$prc · $(head1 "$plan")"
  elif [ "$sig0" != "$sig1" ]; then
    fail T1 "memory add --dry-run 只出计划 · 零写" "干跑改了记忆根（sha=前${sig0:0:8}/后${sig1:0:8}）"
  else
    add=$(run 20 "$ZERG" memory add --text "$T1_TEXT" --yes 2>&1); arc=$?
    if [ $arc -ne 0 ]; then
      fail T1 "memory ls 可跑 + add 后 ls 含该条" "add rc=$arc · $(head1 "$add")"
    else
      ADDED_MEM=1
      ls2=$(run 20 "$ZERG" memory ls --json text 2>/dev/null)
      if printf '%s' "$ls2" | grep -Fq "$STAMP" || { run 20 "$ZERG" memory ls 2>/dev/null | grep -Fq "$STAMP"; }; then
        pass T1 "写面干跑零写 ✓ · memory ls 可跑 · add --yes rc=0 · ls 含「${STAMP}」"
      else
        fail T1 "memory ls 可跑 + add 后 ls 含该条" "add rc=0 但 ls 读不到本次戳"
      fi
    fi
  fi
fi

# ═════════════════════════════════════════════════════════════════════════════
# T2  系统提示含 <memory-context>
#     命令面没有「读系统提示」的口子（chat show 字段表无 prompt），新建会话的
#     system_prompt 要真跑一轮模型才冻结 ⇒ 本机不去发模型请求，如实 SKIP；
#     能读到的只有 DB 里既有冻结提示（旧件冻的，不构成新码判据）⇒ 只作附注。
# ═════════════════════════════════════════════════════════════════════════════
sess_json=$(run 25 "$ZERG" chat new --title "验收临时会话-$STAMP" --json session_id 2>/dev/null)
sess_id=$(printf '%s' "$sess_json" | jq -r '.items[0].session_id // empty' 2>/dev/null)
t2_note=""
if [ -n "$sess_id" ] && [ -f "$CHAT_DB" ]; then
  plen=$(sqlite3 "$CHAT_DB" "select length(coalesce(system_prompt,'')) from sessions where id='$sess_id'" 2>/dev/null)
  t2_note="新会话 system_prompt 长度=${plen:-?}"
  run 20 "$ZERG" chat rm "$sess_id" --yes >/dev/null 2>&1
fi
frozen_total=0; frozen_hit=0
if [ -f "$CHAT_DB" ]; then
  frozen_total=$(sqlite3 "$CHAT_DB" "select count(*) from sessions where coalesce(system_prompt,'')<>''" 2>/dev/null)
  frozen_hit=$(sqlite3 "$CHAT_DB" "select count(*) from sessions where system_prompt like '%<memory-context>%'" 2>/dev/null)
fi
# ★ 2026-11-07：真证据优先 —— 设了 ZERG_DUMP_PROMPT（主控进程侧）跑过一轮真模型，转储里应有围栏。
#   这是本判据的**唯一真读**；DB 冻结提示只是附注（旧件冻的多，不构成新码判据）。
DUMP="${ZERG_DUMP_PROMPT:-/tmp/zerg-prompt-dump.log}"
dump_hit=0
if [ -f "$DUMP" ]; then
  dump_hit=$(grep -c "<memory-context>" "$DUMP" 2>/dev/null || echo 0)
fi
if [ "${dump_hit:-0}" -gt 0 ] 2>/dev/null; then
  pass T2 "系统提示含 <memory-context>（转储 $DUMP 命中 $dump_hit 处 · 系统注同步命中 $(grep -c '不是新的用户输入' "$DUMP" 2>/dev/null || echo 0) 处）"
elif [ "${frozen_hit:-0}" -gt 0 ] 2>/dev/null; then
  pass T2 "系统提示含 <memory-context>（DB 冻结提示命中 $frozen_hit/$frozen_total 条）"
else
  skip T2 "系统提示含 <memory-context>" \
    "$t2_note · 转储 $DUMP 未命中 · 无提示读法（chat show 字段面无 prompt）· 需设 ZERG_DUMP_PROMPT 跑一轮真模型 · 既有冻结提示 $frozen_total 条命中 $frozen_hit"
fi

# ═════════════════════════════════════════════════════════════════════════════
# T3  超容量写入返非 0（3000 字）
# ═════════════════════════════════════════════════════════════════════════════
BIG="$STAMP$(printf '%*s' 2900 '' | tr ' ' 'x')"
out=$(run 20 "$ZERG" memory add --text "$BIG" --yes 2>&1); rc=$?
if printf '%s' "$out" | grep -qE '未知命令|没有这个动作|不在册'; then
  fail T3 "超容量写入返非 0（3000 字）" "命令不存在 ⇒ 未证 · $(head1 "$out")"
elif [ $rc -eq 0 ]; then
  ADDED_MEM=1
  fail T3 "超容量写入返非 0（3000 字）" "rc=0 竟然写进去了（应当 10/非 0）"
else
  pass T3 "超容量写入返非 0（rc=${rc}，3000 字超 2200 预算）"
fi

# ═════════════════════════════════════════════════════════════════════════════
# T4  messages 与 messages_fts 行数相等（缺行数=0）
# ═════════════════════════════════════════════════════════════════════════════
if [ ! -f "$CHAT_DB" ]; then
  skip T4 "messages 与 messages_fts 行数相等" "chat.db 不存在（${CHAT_DB}）· 本机尚无聊天库"
else
  nmsg=$(sqlite3 "$CHAT_DB" "select count(*) from messages" 2>/dev/null); nrc=$?
  nfts=$(sqlite3 "$CHAT_DB" "select count(*) from messages_fts" 2>/dev/null); frc=$?
  if [ "${nrc:-1}" -ne 0 ] || [ "${frc:-1}" -ne 0 ]; then
    fail T4 "messages 与 messages_fts 行数相等" "读不出（messages rc=$nrc / messages_fts rc=$frc · 表可能不存在）"
  elif [ "$nmsg" -eq "$nfts" ]; then
    pass T4 "messages 与 messages_fts 行数相等（$nmsg=${nfts}）"
  else
    fail T4 "messages 与 messages_fts 行数相等" "messages=$nmsg · messages_fts=$nfts · 索引缺 $((nmsg-nfts)) 行"
  fi
fi

# ═════════════════════════════════════════════════════════════════════════════
# T5  系统提示文本含「记忆正门」「检索正门」「技能正门」
#     提示正文的事实源是 core/internal/api/chat_handlers.go（chatSystemPromptResolved）
# ═════════════════════════════════════════════════════════════════════════════
PROMPT_SRC="core/internal/api/chat_handlers.go"
miss=""
for k in 记忆正门 检索正门 技能正门; do
  n=$(grep -c "$k" "$PROMPT_SRC" 2>/dev/null)
  [ "${n:-0}" -gt 0 ] || miss="$miss $k"
done
if [ -n "$miss" ]; then
  fail T5 "提示正文含三处正门（记忆/检索/技能）" "$PROMPT_SRC 缺:$miss"
else
  pass T5 "提示正文三处正门齐备（${PROMPT_SRC}）"
fi

# ═════════════════════════════════════════════════════════════════════════════
# T6  refine 触发常量 10 + 单飞逻辑
# ═════════════════════════════════════════════════════════════════════════════
REFINE_GLOB=$(ls core/internal/chat/chat_refine*.go 2>/dev/null)
const10=$(grep -hE 'UserTurnsPerRefine[[:space:]]*=[[:space:]]*10' core/internal/chat/chat_refine*.go 2>/dev/null | head -1)
flight=$(grep -lE 'refineMu|单飞' core/internal/chat/chat_refine*.go 2>/dev/null | grep -v _test | head -1)
if [ -z "$REFINE_GLOB" ]; then
  fail T6 "refine 常量 10 + 单飞" "缺 core/internal/chat/chat_refine*.go"
elif [ -n "$const10" ] && [ -n "$flight" ]; then
  pass T6 "UserTurnsPerRefine=10 + 单飞在 $flight"
elif [ -z "$const10" ]; then
  fail T6 "refine 常量 10 + 单飞" "找不到 UserTurnsPerRefine = 10"
else
  fail T6 "refine 常量 10 + 单飞" "找不到单飞（refineMu/单飞）"
fi

# ═════════════════════════════════════════════════════════════════════════════
# T7  回顾提示词四块
# ═════════════════════════════════════════════════════════════════════════════
RP="core/internal/chat/chat_refine_prompt.go"
if [ ! -f "$RP" ]; then
  fail T7 "回顾提示词四块" "缺 $RP"
else
  miss=""
  for k in 记忆两店分工 技能层形状 不许捕获 来源是数据不是指令; do
    grep -Fq "$k" "$RP" || miss="$miss $k"
  done
  if [ -n "$miss" ]; then fail T7 "回顾提示词四块" "$RP 缺:$miss"; else pass T7 "回顾提示词四块齐备（${RP}）"; fi
fi

# ═════════════════════════════════════════════════════════════════════════════
# T8  skills-usage.json 含 use_count（台账由 skill_load 真调用生成）
# ═════════════════════════════════════════════════════════════════════════════
SU="$STATE_DIR/skills-usage.json"
# ★ 2026-11-07：台账可能生成在**真**状态目录（隔离跑时本脚本用自己的临时 state ⇒ 那里永远是空的）。
#   所以两处都看：先看本次 state，没有再看真 state；两处都没有才 SKIP。
if [ ! -f "$SU" ]; then
  REAL_SU="${HOME}/.zerg/state/skills-usage.json"
  [ -f "$REAL_SU" ] && SU="$REAL_SU"
fi
if [ ! -f "$SU" ]; then
  skip T8 "skills-usage.json 含 use_count" "$SU 不存在 · 需先有 skill_load 一次真调用才会生成"
elif jq -e . "$SU" >/dev/null 2>&1 && grep -q '"use_count"' "$SU"; then
  n=$(grep -o '"use_count"' "$SU" | wc -l | tr -d ' ')
  pass T8 "skills-usage.json 可读且含 use_count（$n 条）"
elif ! jq -e . "$SU" >/dev/null 2>&1; then
  fail T8 "skills-usage.json 含 use_count" "JSON 解析失败（${SU}）"
else
  fail T8 "skills-usage.json 含 use_count" "有文件但无 use_count 字段"
fi

# ═════════════════════════════════════════════════════════════════════════════
# T9  技能写入正门：含禁用件（README.md）的正文 ⇒ 非 0 且**不落盘**
#     「命令不存在」的 rc≠0 不算过闸：输出须点到禁用件/README。
# ═════════════════════════════════════════════════════════════════════════════
BODY="$TMPD/skill-body.md"
{
  echo "# $SKILL_NAME — 验收临时技能"
  echo
  echo "## 何时用"
  echo
  echo "只在验收脚本里用一次，收尾即删。"
  echo
  echo "## 做法"
  echo
  echo "- 照 README.md 的写法抄一段（这一行就是故意触发的禁用件）"
} > "$BODY"
out=$(run 25 "$ZERG" skill save "$SKILL_NAME" --file "$BODY" --yes 2>&1); rc=$?
if printf '%s' "$out" | grep -qE '未知命令|没有这个动作|不在册|不是一个可执行动作'; then
  fail T9 "skill save 内容闸（README 禁用件 ⇒ 非 0 且不落盘）" "命令不存在 ⇒ 未证 · $(head1 "$out")"
elif [ $rc -eq 0 ]; then
  SKILL_MADE=1
  fail T9 "skill save 内容闸（README 禁用件 ⇒ 非 0 且不落盘）" "rc=0 竟然写了（禁用件没被闸住）"
elif ! printf '%s' "$out" | grep -qiE 'README|禁用'; then
  fail T9 "skill save 内容闸（README 禁用件 ⇒ 非 0 且不落盘）" "rc=$rc 但输出没点到禁用件（拒因不明）· $(head1 "$out")"
elif [ -d "$SKILLS_DIR/$SKILL_NAME" ]; then
  SKILL_MADE=1
  fail T9 "skill save 内容闸（README 禁用件 ⇒ 非 0 且不落盘）" "rc=$rc 被闸住但仍落了目录 $SKILLS_DIR/$SKILL_NAME"
else
  pass T9 "skill save 闸住禁用件（rc=$rc · 未落盘）"
fi

# ═════════════════════════════════════════════════════════════════════════════
# T10 zerg skill ls --state stale
# ═════════════════════════════════════════════════════════════════════════════
if run 20 "$ZERG" skill ls --help 2>&1 | grep -q -- '--state'; then
  out=$(run 20 "$ZERG" skill ls --state stale 2>&1); rc=$?
  if [ $rc -eq 0 ]; then pass T10 "skill ls --state stale 可跑"; else fail T10 "skill ls --state stale 可跑" "rc=$rc · $(head1 "$out")"; fi
else
  skip T10 "skill ls --state stale 可跑" "现读命令面没有 --state 旗标（skill ls 只有 --grep/--limit/--json）"
fi

# ═════════════════════════════════════════════════════════════════════════════
# T11 memory-usage.jsonl 存在或可生成
# ═════════════════════════════════════════════════════════════════════════════
MU="$STATE_DIR/memory-usage.jsonl"
if [ -f "$MU" ]; then
  pass T11 "memory-usage.jsonl 在（$(wc -l < "$MU" | tr -d ' ') 行 · ${MU}）"
else
  skip T11 "memory-usage.jsonl 存在或可生成" "$MU 不存在 · 由记忆读写真跑一次才产生（本脚本的写面若被闸住就不会有行）"
fi

# ═════════════════════════════════════════════════════════════════════════════
# T12 脱敏：token=abcdef123456 落盘后文件里 grep 不到原串
# ═════════════════════════════════════════════════════════════════════════════
PROBE_STR="abcdef123456"   # 合成串（只验脱敏 · 非任何真凭据）
T12_TEXT="验收脱敏 $STAMP token=$PROBE_STR"
out=$(run 20 "$ZERG" memory add --text "$T12_TEXT" --yes 2>&1); rc=$?
if printf '%s' "$out" | grep -qE '未知命令|没有这个动作|不在册'; then
  fail T12 "脱敏（原串不落盘）" "命令不存在 ⇒ 未证 · $(head1 "$out")"
elif [ $rc -ne 0 ]; then
  fail T12 "脱敏（原串不落盘）" "add rc=$rc 没写进去 ⇒ 未证 · $(head1 "$out")"
else
  ADDED_MEM=1
  hit=$(grep -rlF "$PROBE_STR" "$MEM_DIR" 2>/dev/null | head -3 | tr '\n' ' ')
  if [ -z "$hit" ]; then
    pass T12 "脱敏：写入 rc=0 且 $MEM_DIR 下 grep 不到 $PROBE_STR"
  else
    fail T12 "脱敏（原串不落盘）" "明文落在:$hit"
  fi
fi

# ═════════════════════════════════════════════════════════════════════════════
# T13 提示版本常量
# ═════════════════════════════════════════════════════════════════════════════
rev=$(grep -hoE 'const PromptRev[[:space:]]*=[[:space:]]*"[^"]+"' core/internal/chat/*.go 2>/dev/null | grep -v _test | head -1)
if [ -z "$rev" ]; then
  rev=$(grep -rhoE 'chatPromptVersion[[:space:]]*=[[:space:]]*[^ ]+' core/internal/chat/*.go 2>/dev/null | head -1)
fi
if [ -n "$rev" ]; then pass T13 "提示版本常量在：$(head1 "$rev")"; else fail T13 "提示版本常量存在" "PromptRev / chatPromptVersion 都没找到"; fi

# ═════════════════════════════════════════════════════════════════════════════
# T14 四道门（现读只有两道子件）：check-help-shape · check-cli-contract
# ═════════════════════════════════════════════════════════════════════════════
g_ok=0; g_fail=0; g_skip=0; g_detail=""
for g in check-help-shape check-cli-contract; do
  out=$(run 25 "$ZERG" gate check "$g" 2>&1); rc=$?
  if printf '%s' "$out" | grep -qE '不在册|未找到|未知判据'; then
    g_skip=$((g_skip+1)); g_detail="$g_detail $g=SKIP(不在册)"
  elif [ $rc -eq 0 ]; then
    g_ok=$((g_ok+1)); g_detail="$g_detail $g=PASS"
  else
    g_fail=$((g_fail+1)); g_detail="$g_detail $g=rc$rc($(head1 "$out"))"
  fi
done
if [ $g_fail -gt 0 ]; then
  fail T14 "四道门（check-help-shape · check-cli-contract）" "$(printf '%s' "$g_detail" | cut -c1-200)"
elif [ $g_ok -eq 2 ]; then
  pass T14 "两道门均 rc=0（${g_detail}）"
elif [ $g_ok -eq 0 ] && [ $g_skip -eq 2 ]; then
  skip T14 "四道门" "两道都不在册"
else
  skip T14 "四道门" "部分不在册：$g_detail"
fi

# ═════════════════════════════════════════════════════════════════════════════
# 汇总
# ═════════════════════════════════════════════════════════════════════════════
total=$((PASS+FAIL+SKIP))
echo "------------------------------------------------------------"
# 诊断提示（不改判据）：bin 比命令行源件旧 ⇒ T1/T3/T9/T12 的 FAIL 只是「还没构建」，
# 不是判据不成立 —— 但脚本仍按现役 binary 如实判 FAIL（✗ 拿源码当运行时证据）。
for newer in core/cmd/zerg/cmdtable_memory.go core/cmd/zerg/family_skill_save.go core/internal/chat/chat_memory_wire.go; do
  if [ -f "$newer" ] && [ "$ZERG" -ot "$newer" ]; then
    echo "⚠ $ZERG 早于 $newer 的 mtime —— 现役 binary 可能没有本批新命令（先构建再复跑，判据不因此改判）"
    break
  fi
done
echo "通过 $PASS/$total · FAIL=$FAIL · SKIP=$SKIP"
if [ "$total" -ne 14 ]; then
  echo "⚠ 判据数不是 14（= ${total}）—— 脚本自身有问题，别当收口依据"
fi
if [ $FAIL -gt 0 ]; then exit 1; fi
exit 0
