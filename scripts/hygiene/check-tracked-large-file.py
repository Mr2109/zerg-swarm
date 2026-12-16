#!/usr/bin/env python3
# check-tracked-large-file.py —— 只读门：大件不许进仓（治本 GAP：`entries` 185MB 被提交）。
#
# 为什么存在（2026-12-11 实测）
# ----------------------------
#   `~/00Zerg/entries` 194,366,820 B（666 万行 JSON），由 `check_history_secrets --json entries`
#   写在仓根，被提交 b11f4422c 顺手带进历史：
#     · `zerg code find` 永远跳过它（>2MB）⇒ 任何"零命中=通过"的判据都可能被它骗过
#     · 之后 842 个提交、`.git` 涨到 8.4GB，全是沉没成本
#   根因有两段：产面（报告默认落 CWD）+ 拦面（没有任何门问过"这件该不该进仓、多大"）。
#   本门补的就是**拦面**：入库那一刻就红，而不是等到几百个提交之后。
#
# 判据（客观 · 可复现）
# --------------------
#   ① 真源 = `git ls-files -z`（只管**已跟踪**件；未跟踪件不归本门管）
#   ② 任一件 体积 > 阈值（默认 5MB）⇒ 红（1），逐件点名「体积 + 路径」
#   ③ 例外只走允许清单 `scripts/gates/tracked-large-allow.tsv`：
#      每行 `路径<TAB>理由`；**理由为空或占位（如 "TODO"/"x"）⇒ 该行不生效**（照红）
#   ④ 允许清单里列了但盘上没有的件 ⇒ 只报告（0），提示可删行（不许静默留垃圾）
#   ⑤ 不在 git 仓里 / git 跑不动 ⇒ 不给结论（8）——拒绝静默空转（假绿）
#   ⑥ 退码：0 绿（或只报告）· 1 命中 · 2 用法错 · 8 不给结论
#
# 用法
# ----
#     python3 scripts/gates/check-tracked-large-file.py             # 默认 5MB
#     python3 scripts/gates/check-tracked-large-file.py --max-mb 10 # 换阈值
#     python3 scripts/gates/check-tracked-large-file.py --self-test # 自证（临时仓，不碰现盘）

import os
import subprocess
import sys
import tempfile

DEFAULT_MAX_MB = 5.0
ALLOW_REL = os.path.join("scripts", "hygiene", "tracked-large-allow.tsv")
PLACEHOLDER_REASONS = {"", "todo", "tbd", "x", "-", "无", "待补", "占位"}


def die(msg, code=8):
    print(msg)
    return code


def git_root():
    try:
        out = subprocess.run(
            ["git", "rev-parse", "--show-toplevel"],
            capture_output=True, text=True, check=True,
        )
        return out.stdout.strip()
    except Exception:
        return ""


def tracked_files(root):
    out = subprocess.run(
        ["git", "-C", root, "ls-files", "-z"], capture_output=True, check=True,
    )
    return [p for p in out.stdout.decode("utf-8", "replace").split("\0") if p]


def load_allow(root):
    path = os.path.join(root, ALLOW_REL)
    allow = {}
    if not os.path.exists(path):
        return allow
    with open(path, encoding="utf-8") as f:
        for line in f:
            line = line.rstrip("\n")
            if not line.strip() or line.lstrip().startswith("#"):
                continue
            parts = line.split("\t")
            rel = parts[0].strip()
            reason = parts[1].strip() if len(parts) > 1 else ""
            allow[rel] = reason
    return allow


def run(root, max_bytes, quiet=False):
    allow = load_allow(root)
    over, allowed_used, dead_allow = [], [], []
    for rel in tracked_files(root):
        full = os.path.join(root, rel)
        try:
            size = os.path.getsize(full)
        except OSError:
            continue
        if size <= max_bytes:
            continue
        reason = allow.get(rel, "")
        if reason and reason.strip().lower() not in PLACEHOLDER_REASONS:
            allowed_used.append((rel, size, reason))
        else:
            over.append((rel, size, reason))
    for rel, reason in allow.items():
        if not os.path.exists(os.path.join(root, rel)):
            dead_allow.append(rel)

    if not quiet:
        print("大件入库门：阈值 %.1f MB · 已跟踪件 %d 个" % (max_bytes / 1048576.0, len(tracked_files(root))))
    for rel, size, reason in sorted(over, key=lambda x: -x[1]):
        why = "允许清单里理由为空/占位 ⇒ 不生效" if rel in allow else "不在允许清单"
        print("  ❌ %6.1f MB  %s  （%s）" % (size / 1048576.0, rel, why))
    for rel, size, reason in allowed_used:
        print("  ✅ %6.1f MB  %s  （允许：%s）" % (size / 1048576.0, rel, reason))
    for rel in dead_allow:
        print("  ⚠ 允许清单里列了但盘上没有：%s（可删该行）" % rel)

    if over:
        print("门禁未通过：%d 件超过阈值且没有有效理由（退码 1）" % len(over))
        return 1
    print("门禁通过：没有超出阈值的已跟踪大件 ✓（退码 0）")
    return 0


def self_test():
    """自证：临时 git 仓里造 6MB 件 ⇒ 必须红；写进允许清单并给理由 ⇒ 必须绿；占位理由 ⇒ 仍红。"""
    with tempfile.TemporaryDirectory() as td:
        subprocess.run(["git", "init", "-q", td], check=True)
        big = os.path.join(td, "big.bin")
        with open(big, "wb") as f:
            f.write(b"\0" * (6 * 1024 * 1024))
        subprocess.run(["git", "-C", td, "add", "big.bin"], check=True)

        ok = True
        rc = run(td, DEFAULT_MAX_MB * 1048576, quiet=True)
        print("  自证① 6MB 未允许 ⇒ rc=%d（期望 1）%s" % (rc, "✓" if rc == 1 else "✗"))
        ok = ok and rc == 1

        al = os.path.join(td, ALLOW_REL)
        os.makedirs(os.path.dirname(al), exist_ok=True)
        with open(al, "w", encoding="utf-8") as f:
            f.write("big.bin\t实测用的巨型测试夹具，确需入库\n")
        subprocess.run(["git", "-C", td, "add", ALLOW_REL], check=True)
        rc = run(td, DEFAULT_MAX_MB * 1048576, quiet=True)
        print("  自证② 允许清单带真理由 ⇒ rc=%d（期望 0）%s" % (rc, "✓" if rc == 0 else "✗"))
        ok = ok and rc == 0

        with open(al, "w", encoding="utf-8") as f:
            f.write("big.bin\tTODO\n")
        rc = run(td, DEFAULT_MAX_MB * 1048576, quiet=True)
        print("  自证③ 占位理由 ⇒ rc=%d（期望 1）%s" % (rc, "✓" if rc == 1 else "✗"))
        ok = ok and rc == 1

        print("门禁自测%s" % ("通过 ✓" if ok else "失败 —— 这个门禁不可信"))
        return 0 if ok else 1


def main(argv):
    if "-h" in argv or "--help" in argv:
        print(__doc__ or "check-tracked-large-file.py [--max-mb N] [--self-test]")
        return 0
    if "--self-test" in argv:
        return self_test()

    max_mb = DEFAULT_MAX_MB
    if "--max-mb" in argv:
        i = argv.index("--max-mb")
        if i + 1 >= len(argv):
            return die("用法错：--max-mb 后面要跟数字（2）", 2)
        try:
            max_mb = float(argv[i + 1])
        except ValueError:
            return die("用法错：--max-mb 不是数字（2）", 2)
        if max_mb <= 0:
            return die("用法错：--max-mb 必须 > 0（2）", 2)

    root = git_root()
    if not root:
        return die("不给结论：当前目录不是 git 仓（8）", 8)
    try:
        return run(root, max_mb * 1048576)
    except subprocess.CalledProcessError as e:
        return die("不给结论：git 跑不动（%s）（8）" % e, 8)


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
