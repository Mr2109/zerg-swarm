#!/bin/bash
# volume-ready-exec.test.sh —— volume-ready-exec.sh 的三条自测（GAP-20261013-16）
#
#   ① 就绪即 exec：挂载表有卷 + 哨兵可读 ⇒ 真件被跑、rc=0、参数到位。
#   ② 永不就绪（含「空目录假就绪」）：目录在、哨兵可读，但挂载表无该卷 ⇒ 超时、
#      rc=75、报话含超时时长、真件一次都没跑。
#   ③ 参数逐字透传 + 退出码透传：含空格/引号/$/*/空串/中文，真件 dump 逐字比对；
#      真件 rc=42 ⇒ 本件 rc=42。
#   ④ 干跑（--dry-run）：rc=0、只打印将 exec 的 argv（含 "--" 之后的目标侧 --dry-run
#      逐字透传）、真件一次都没跑、不落盘；卷未就绪也 rc=0 且计划里写「挂载表:否」；
#      且不等（远小于超时上限）。
#
# 全程只用临时目录模拟卷（TMPDIR 下），不碰 /Volumes、不碰 launchd。
set -uo pipefail

HERE=$(cd "$(dirname "$0")" && pwd)
SUT="$HERE/volume-ready-exec.sh"
BED=$(mktemp -d "${TMPDIR:-/tmp}/vre-selftest.XXXXXX") || exit 1
trap 'rm -rf "$BED"' EXIT

PASS=0
FAIL=0
ok()  { printf 'PASS  %s\n' "$*"; PASS=$(( PASS + 1 )); }
bad() { printf 'FAIL  %s\n' "$*"; FAIL=$(( FAIL + 1 )); }

# 假卷：一个临时目录 + 一个假挂载表打印件（就绪时）/ 空打印件（不就绪时）
VOL="$BED/vol"
mkdir -p "$VOL" "$BED/bin"
printf 'ok\n' > "$VOL/sentinel.txt"

printf '#!/bin/bash\necho "/dev/disk9s1 on %s (apfs, local, journaled)"\n' "$VOL" > "$BED/mount-ready"
printf '#!/bin/bash\nexit 0\n' > "$BED/mount-empty"   # 挂载表里没有这个卷
chmod +x "$BED/mount-ready" "$BED/mount-empty"

cat > "$BED/bin/fake-target.sh" <<'EOS'
#!/bin/bash
printf 'FAKE-TARGET run\n'
if [ -n "${FAKE_DUMP:-}" ]; then
  : > "$FAKE_DUMP"
  for a in "$@"; do printf '%s\n' "$a" >> "$FAKE_DUMP"; done
fi
exit "${FAKE_RC:-0}"
EOS
chmod +x "$BED/bin/fake-target.sh"

echo "  被测件: $SUT"
echo "  临时床: $BED"
echo

# ---------------- ① 就绪即 exec ----------------
out=$(
  ZERG_WAIT_MOUNT_BIN="$BED/mount-ready" \
  "$SUT" --volume "$VOL" --timeout 5 --interval 1 --sentinel "$VOL/sentinel.txt" \
    -- "$BED/bin/fake-target.sh" one 2>"$BED/t1.err"
)
rc=$?
if [ "$rc" -eq 0 ] && printf '%s' "$out" | grep -qF 'FAKE-TARGET run'; then
  ok "① 就绪即 exec：rc=0，真件已跑"
else
  bad "① 就绪即 exec：rc=${rc}（应为 0）· stdout=[$out] · stderr=$(cat "$BED/t1.err")"
fi
grep -qF '卷就绪（挂载表:是 可读:是' "$BED/t1.err" && ok "① 报话：双检均「是」" \
  || bad "① 报话缺双检读数：$(cat "$BED/t1.err")"

# ---------------- ② 永不就绪 / 空目录假就绪 ----------------
start=$(date +%s)
out=$(
  ZERG_WAIT_MOUNT_BIN="$BED/mount-empty" \
  "$SUT" --volume "$VOL" --timeout 2 --interval 1 --sentinel "$VOL/sentinel.txt" \
    -- "$BED/bin/fake-target.sh" 2>"$BED/t2.err"
)
rc=$?
elapsed=$(( $(date +%s) - start ))
msg=$(cat "$BED/t2.err")

[ "$rc" -eq 75 ] && ok "② 超时 rc=75（EX_TEMPFAIL）" || bad "② 超时 rc=${rc}（应为 75）"
printf '%s' "$msg" | grep -qF '超时时长 2s' && ok "② 报话含超时时长「超时时长 2s」" \
  || bad "② 报话缺超时时长：$msg"
printf '%s' "$msg" | grep -qF '挂载表:否 可读:是' && ok "② 空目录不假就绪（可读:是 但挂载表:否 ⇒ 仍判不就绪）" \
  || bad "② 双检读数不对：$msg"
printf '%s' "$out" | grep -qF 'FAKE-TARGET run' && bad "② 不就绪却跑了真件（假成功）" \
  || ok "② 真件一次未跑（无 stdout）"
[ "$elapsed" -ge 2 ] && [ "$elapsed" -le 6 ] && ok "② 实际等待 ${elapsed}s（按 2s 上限到点即退，无长挂）" \
  || bad "② 实际等待 ${elapsed}s（应在 2..6s）"

# ---------------- ③ 参数逐字透传 + 退出码透传 ----------------
FAKE_RC=42 FAKE_DUMP="$BED/t3.args" ZERG_WAIT_MOUNT_BIN="$BED/mount-ready" \
  "$SUT" --volume "$VOL" --timeout 5 --interval 1 --sentinel "$VOL/sentinel.txt" \
    -- "$BED/bin/fake-target.sh" \
       'a b' 'quote"x' '$HOME' '*' '' '中文 参数' '-dash-not-swallowed' >/dev/null 2>"$BED/t3.err"
rc=$?

printf '%s\n' 'a b' 'quote"x' '$HOME' '*' '' '中文 参数' '-dash-not-swallowed' > "$BED/t3.expect"

[ "$rc" -eq 42 ] && ok "③ 退出码透传：真件 rc=42 ⇒ 本件 rc=42" || bad "③ 退出码 rc=${rc}（应为 42）"
if cmp -s "$BED/t3.expect" "$BED/t3.args"; then
  ok "③ 参数逐字透传（7 枚含空格/引号/\$/星号/空串/中文/-开头，逐字比对一致）"
else
  bad "③ 参数被改：expect=$(cat "$BED/t3.expect" | tr '\n' '|') got=$(cat "$BED/t3.args" 2>/dev/null | tr '\n' '|')"
fi

# ---------------- ④ 干跑（--dry-run）：只打印 argv，不 exec、不落盘、不等 ----------------
DRY_DUMP="$BED/t4.args"
rm -f "$DRY_DUMP"
start=$(date +%s)
out=$(
  FAKE_DUMP="$DRY_DUMP" FAKE_RC=42 ZERG_WAIT_MOUNT_BIN="$BED/mount-ready" \
  "$SUT" --dry-run --volume "$VOL" --timeout 30 --interval 5 --sentinel "$VOL/sentinel.txt" \
    -- "$BED/bin/fake-target.sh" 'a b' --dry-run 2>"$BED/t4.err"
)
rc=$?
elapsed=$(( $(date +%s) - start ))

[ "$rc" -eq 0 ] && ok "④ 干跑 rc=0（计划成功，不折成目标退码）" || bad "④ 干跑 rc=${rc}（应为 0）· stderr=$(cat "$BED/t4.err")"
printf '%s' "$out" | grep -qF 'FAKE-TARGET run' && bad "④ 干跑却执行了真件（有真件 stdout）" \
  || ok "④ 干跑未执行真件（无 FAKE-TARGET 输出）"
[ ! -e "$DRY_DUMP" ] && ok "④ 干跑零副作用（真件未跑 ⇒ dump 件未落）" \
  || bad "④ 干跑落了文件：$DRY_DUMP"
printf '%s' "$out" | grep -qF 'argv[1]=a b' && ok "④ 计划含将 exec 的 argv（含空格参数逐字）" \
  || bad "④ 计划缺 argv：$out"
printf '%s' "$out" | grep -qF 'argv[2]=--dry-run' && ok "④ \"--\" 之后的目标侧 --dry-run 逐字透传" \
  || bad "④ 目标侧 --dry-run 被吞：$out"
printf '%s' "$out" | grep -q '^  exec ' && ok "④ 计划含可复算的 shell 引用形命令行" \
  || bad "④ 计划缺命令行形：$out"
[ "$elapsed" -le 2 ] && ok "④ 干跑不等待（${elapsed}s ≤ 2s，上限 30s 未触发）" \
  || bad "④ 干跑等了 ${elapsed}s（应即时返回）"

# 卷未就绪也照出计划：rc=0 + 计划写「挂载表:否」（不因未就绪折成 75）
out=$(
  ZERG_WAIT_MOUNT_BIN="$BED/mount-empty" \
  "$SUT" --dry-run --volume "$VOL" --timeout 2 --interval 1 --sentinel "$VOL/sentinel.txt" \
    -- "$BED/bin/fake-target.sh" 2>"$BED/t5.err"
)
rc=$?
[ "$rc" -eq 0 ] && ok "④ 卷未就绪：干跑仍 rc=0（不等待、不折 75）" || bad "④ 未就绪干跑 rc=${rc}（应为 0）"
printf '%s' "$out" | grep -qF '挂载表:否 可读:是' && ok "④ 未就绪计划照实写双检读数" \
  || bad "④ 未就绪计划读数不对：$out"

echo
printf '  合计：%d 条检查 · PASS %d · FAIL %d\n' "$(( PASS + FAIL ))" "$PASS" "$FAIL"
[ "$FAIL" -eq 0 ] || exit 1
echo "  四条自测全绿（rc=0）"
exit 0
