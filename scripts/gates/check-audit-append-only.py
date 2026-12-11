#!/usr/bin/env python3
# check-audit-append-only.py —— 只读门（唯一例外：只写它自己的存证件）：审计「只追加」自证。
#
# 缺口 GAP-20261205-10（2026-12-05 实测）：`docs/skills/zerg-overview.md` 的审计行先前读到两条
# （14:34 空串→986d9139436d、986d→313058a99a39），再读只剩一条（16:12:40 after=0572fb16363f1518）
# ⇒ 行数 2 → 1 ⇒ 「审计只追加」本身没有出口，无法证明前部行没被改写。
#
# 口径（客观 · 可复现）：
#  ① 真源 = `<状态目录>/edit_audit.jsonl`；存证件 = `<状态目录>/zerg-cli-audit-chain.json`（本门自留，
#     除此之外 ✗ 不写任何东西）。
#  ② 存证 = 「行数 + 逐行 sha256 的前缀链 hash」。每次跑把现读前缀链与存证比：
#     现账行数 < 存证行数 ⇒ 红（1，点名）；存证前 N 行的链 hash 与现账前 N 行不符 ⇒ 红（1，点名）。
#  ③ 只追加（现账行数 ≥ 存证行数 且前 N 行链 hash 逐字同）⇒ 0（绿）。
#  ④ 没有存证件 ⇒ 当场立存证并只报告（0）——首刻基线由本门建立，之后只许「追加」，✗ 不许覆盖存证。
#  ⑤ 账为空且存证为空 ⇒ 不给结论（8）——拒绝静默空转（假绿）。
#  ⑥ 存证或账读不成 ⇒ 不给结论（8）。
#  ⑦ 退码：0 绿/只报告 · 1 命中 · 2 用法错 · 8 不给结论。

import hashlib
import json
import os
import sys


def row_hash(row: str) -> str:
    return hashlib.sha256(row.encode("utf-8")).hexdigest()


def prefix_hash(rows):
    h = ""
    for r in rows:
        h = hashlib.sha256((h + row_hash(r)).encode("utf-8")).hexdigest()
    return h


def check(state_dir: str, stdout, stderr):
    audit = os.path.join(state_dir, "edit_audit.jsonl")
    chain = os.path.join(state_dir, "zerg-cli-audit-chain.json")
    if not os.path.exists(audit):
        print("✗ 审计真源读不到 ⇒ 不给结论（假绿）：%s" % audit, file=stderr)
        return 8
    rows = [l.strip() for l in open(audit, encoding="utf-8") if l.strip()]
    if not rows:
        print("✗ 账里一个件都没有 ⇒ 拒绝静默空转（假绿）：%s" % audit, file=stderr)
        return 8
    good = [r for r in rows if _parses(r)]
    bad = len(rows) - len(good)
    n, h = len(rows), prefix_hash(rows)
    if not os.path.exists(chain):
        with open(chain, "w", encoding="utf-8") as fh:
            fh.write(json.dumps({"rows": n, "prefix_hash": h, "rows_list": [row_hash(r) for r in rows], "at": _now()}, ensure_ascii=False) + "\n")
        print("── 审计只追加（只读 · 只写本门存证件）──")
        print("  首刻立存证：行数 %d · 前缀链 %s（只报告）" % (n, h[:16]))
        return 0
    try:
        c = json.loads(open(chain, encoding="utf-8").read().strip())
    except Exception:
        print("✗ 存证件读不成 ⇒ 不给结论（假绿）：%s" % chain, file=stderr)
        return 8
    cn, ch = int(c.get("rows", 0)), (c.get("prefix_hash") or "")
    print("── 审计只追加（只读 · 只写本门存证件）──")
    print("  存证 %d 行（%s）· 现读 %d 行（%s）" % (cn, ch[:16], n, h[:16]))
    hits = []
    if n < cn:
        hits.append("行数减少：%d → %d ⇒ 前部行被删/被重写" % (cn, n))
    # 前 N 行逐字比对（N = 存证行数）
    old_rows = c.get("rows_list") or []
    if old_rows:
        for i, r in enumerate(old_rows):
            if i >= len(rows):
                break  # 行数已减少（前面那一格已红）⇒ 不越界
            if row_hash(rows[i]) != r:  # 存证存的是逐行 hash ⇒ 比 hash（✗ 不比原始行，否则逐行全假红）
                hits.append("第 %d 行被改（存证 %s · 现读 %s）" % (i + 1, r[:12], row_hash(rows[i])[:12]))
    else:
        # 没有逐行存证时比「前 N 行的前缀链」（N = 存证行数）——整段 hash 的前缀不是前 N 行的链 ⇒ 会假红
        if prefix_hash(rows[:cn]) != ch and n >= cn:
            hits.append("前 %d 行的前缀链与存证不符 ⇒ 前部行被改" % cn)
    for x in hits:
        print("  ✗ %s" % x)
    if bad:
        print("⚠ 行读不成 JSON：%d 条 ⇒ 这些行不给结论（别当健康）" % bad, file=stderr)
    if not hits and n >= cn:
        # 只追加成立：刷新存证（存证只允许前移，不覆盖历史口径：记录行数与前缀链 + 逐行 hash）
        with open(chain, "w", encoding="utf-8") as fh:
            fh.write(json.dumps({"rows": n, "prefix_hash": h, "rows_list": [row_hash(r) for r in rows], "at": _now()}, ensure_ascii=False) + "\n")
        print("  ✓ 只追加成立 ⇒ 存证前移（行数只增）")
    if bad:
        return 8
    return 1 if hits else 0


def _parses(row: str) -> bool:
    try:
        json.loads(row)
        return True
    except Exception:
        return False


def _now():
    import datetime
    return datetime.datetime.now().astimezone().isoformat()


def selftest(stdout, stderr):
    ok = True
    import tempfile

    tmp = tempfile.mkdtemp(prefix="caao-selftest-")
    state = os.path.join(tmp, "state")
    os.makedirs(state)
    audit = os.path.join(state, "edit_audit.jsonl")
    chain = os.path.join(state, "zerg-cli-audit-chain.json")

    def run(label, want):
        nonlocal ok
        rc = check(state, stdout, stderr)
        good = rc == want
        print("  %s [%s] rc = %d（期望 %d）" % ("✓" if good else "✗", label, rc, want), file=stdout)
        ok = ok and good

    with open(audit, "w") as fh:
        for i in range(10):
            fh.write(json.dumps({"at": "T%d" % i, "event": "fs_file_written", "fs_path": "a.go", "fs_after_sha256": "%064x" % i}) + "\n")
    def wr(n, mod=None):
        with open(audit, "w") as fh:
            for i in range(n):
                r = "%064x" % i
                if mod and i == mod:
                    r = "0" * 64
                fh.write(json.dumps({"at": "T%d" % i, "event": "fs_file_written", "fs_path": "a.go", "fs_after_sha256": r}) + "\n")
    wr(10)
    run("首刻立存证", 0)
    wr(11)
    run("只追加（10→11）", 0)
    # 存证无逐行表（只有行数 + 前缀链）时，只追加必须判 0（整段 hash 的前缀 ≠ 前 N 行的链）
    os.remove(chain)
    with open(chain, "w") as fh:
        fh.write(json.dumps({"rows": 11, "prefix_hash": prefix_hash([json.dumps({"at": "T%d" % i, "event": "fs_file_written", "fs_path": "a.go", "fs_after_sha256": "%064x" % i}) for i in range(11)]), "at": "T"}) + "\n")
    wr(12)
    run("存证无逐行表 + 只追加（负控：不许假红）", 0)
    wr(10)
    run("行数减少（12→10 · 负控）", 1)
    wr(12, mod=3)
    run("前部行被改（行数不变 · 负控）", 1)
    os.remove(chain)
    with open(audit, "w") as fh:
        pass
    run("账为空（负控）", 8)
    with open(audit, "w") as fh:
        fh.write(json.dumps({"at": "T1", "event": "fs_file_written", "fs_path": "a.go", "fs_after_sha256": "0" * 64}) + "\n")
    with open(chain, "w") as fh:
        fh.write("{坏存证\n")
    run("存证读不成（负控）", 8)

    print("自检：%s" % ("全过 ✓" if ok else "失败 ✗"), file=stdout)
    return 0 if ok else 1


def main(argv):
    args = argv[1:]
    if "--self-test" in args:
        return selftest(sys.stdout, sys.stderr)
    state = os.environ.get("ZERG_STATE_DIR") or os.path.join(os.path.expanduser("~"), ".zerg", "state")
    for i, a in enumerate(args):
        if a == "--state" and i + 1 < len(args):
            state = args[i + 1]
    return check(state, sys.stdout, sys.stderr)


if __name__ == "__main__":
    sys.exit(main(sys.argv))
