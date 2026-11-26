#!/bin/bash
# with-gate-lock.sh —— 构建前置：先抢**门禁那把锁**再干活（GAP-20261125-06 治本）
#
# 病态（2026-11-25 实测）：门禁快速档与 `make build` 并发 ⇒ 门73 用 PATH 里的 zerg 按仓内
# 源码现解析，恰好落在制品替换窗口 ⇒ 报 rc=8「解析面 0 项 / 无一枚布尔档」（单独跑永远绿）。
# 治本方向不是给门加重试（那会把真问题藏起来），而是**互斥**：门在跑，构建就等。
#
# 用法：with-gate-lock.sh <命令> [参数…]
#
# 干跑（dry-run）语义：本脚本**自己不解析**任何 `--dry-run` 旗标 —— 它只加锁，
# 然后把 argv 原样 exec 给被包命令；干跑与否完全由被包命令决定（本件零副作用）。
# 这句是门⑩（干跑语义逐件登记）的取数面：.sh 只要提到 dry-run 就算「本件在语义面里」。
set -u
LOCK="${ZERG_GATE_LOCK_DIR:-${TMPDIR:-/tmp}/zerg-gate-instance}/gate-run.lock"
mkdir -p "$(dirname "$LOCK")" || exit 1
exec python3 - "$LOCK" "$@" <<'PY'
import sys, os, fcntl, subprocess

lock, cmd = sys.argv[1], sys.argv[2:]
if not cmd:
    print("with-gate-lock: 缺命令", file=sys.stderr)
    sys.exit(2)

f = os.open(lock, os.O_CREAT | os.O_RDWR, 0o644)
try:
    fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)
except OSError:
    print("… 门禁正在跑（gate-run.lock 被占）⇒ 等它结束再构建（不并发替换制品）", file=sys.stderr)
    fcntl.flock(f, fcntl.LOCK_EX)  # 阻塞等，直到门禁放锁
print("✔ 已拿门锁，开始构建", file=sys.stderr)
try:
    sys.exit(subprocess.call(cmd))
finally:
    pass
PY
