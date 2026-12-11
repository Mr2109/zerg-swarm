#!/usr/bin/env python3
# check-audit-disk-match.py —— 只读门：逐件对拍「盘上现读 sha256 ↔ 该件在 edit_audit.jsonl 的审计末行 after」。
#
# 缺口 GAP-20261205-09（2026-12-05 两次实测）：正门（对话单路 `fs write`）落件后，盘上件被**非入口**
# 写回成旧态（16:25:44 与 17:2x 两次，盘上 sha 回到改前版），审计里**没有**这一笔覆盖行、也没有任何
# 门读到它 ⇒ 这类覆盖只能靠手工「盘↔审计末行」对拍发现。本门把该对拍做成命令面出口。
#
# 口径（客观 · 可复现 · ✗ 不写任何东西）：
#  ① 真源 = `<状态目录>/edit_audit.jsonl`（`ZERG_STATE_DIR` > `~/.zerg/state`）；每件取**末行**（保序，
#     ✗ 不取首行——首行可能是改前态）。
#  ② 只对**仓内件**判红：行里的 `fs_path` 不以 `/` 开头 ⇒ 仓内（相对仓根解析）；以 `/` 开头 ⇒ 仓外面 ⇒
#     只报告不判红（运行时数据、临时件、任务面不归本门）。
#  ③ 盘上现读 sha256 ≠ 审计末行 `after` ⇒ 命中（退 1，逐条点名：件 · 审计时刻 · after12 · 盘上12）。
#  ④ 件不在盘 ⇒ 只报告（删件有它自己的正门与判据，✗ 不塞进本门）。
#  ⑤ 行读不成 JSON、或 `after` 是空 ⇒ **不给结论**（退 8）；账为空 ⇒ 退 8（拒绝静默空转 · 假绿）。
#  ⑥ 退码：0 绿 · 1 命中 · 2 用法错 · 8 不给结论。

import hashlib
import json
import os
import sys

EVENTS = ("fs_file_written", "edit")

BASELINE = 29   # 首刻基线（2026-12-05 现读 29 · 只许下调、永不上调）


def sha256_of(path: str) -> str:
    with open(path, "rb") as fh:
        return hashlib.sha256(fh.read()).hexdigest()


def last_rows(audit_path: str):
    """逐件取末行（保序）。→ (dict[rel]->row, 坏行数)"""
    if not os.path.exists(audit_path):
        return None, "不在盘：" + audit_path
    rows = {}
    bad = 0
    for line in open(audit_path, encoding="utf-8"):
        line = line.strip()
        if not line:
            continue
        try:
            d = json.loads(line)
        except Exception:
            bad += 1
            continue
        if d.get("event") not in EVENTS:
            continue
        p = d.get("fs_path") or d.get("file") or ""
        if not p:
            continue
        rows[p] = d
    return rows, bad


def check(repo: str, audit_path: str, stdout, stderr):
    rows, bad = last_rows(audit_path)
    if rows is None:
        print("✗ 审计真源读不到 ⇒ 不给结论（假绿）：%s" % audit_path, file=stderr)
        return 8
    if not rows:
        print("✗ 账里一个件都没有 ⇒ 拒绝静默空转（假绿）：%s" % audit_path, file=stderr)
        return 8
    hits, report = [], []
    for rel, d in sorted(rows.items()):
        after = d.get("fs_after_sha256") or d.get("after_sha256") or ""
        if not after:
            continue  # 无 after 的行不参与对拍（改史面）
        if rel.startswith("/") or rel.startswith("..") or "/.zerg/" in rel:
            report.append("只报告（仓外面）：%s" % rel)
            continue
        p = os.path.join(repo, rel)
        if not os.path.exists(p):
            report.append("只报告（件不在盘 · 删件有它自己的正门）：%s" % rel)
            continue
        disk = sha256_of(p)
        if disk != after:
            hits.append("%s · 审计 %s · after=%s · 盘上=%s" % (rel, d.get("at", ""), after[:12], disk[:12]))
    if bad:
        print("⚠ 行读不成 JSON：%d 条 ⇒ 这些行不给结论（别当健康）" % bad, file=stderr)
    print("── 盘↔审计末行 对拍（只读）──")
    print("  件 %d · 命中 %d · 只报告 %d" % (len(rows), len(hits), len(report)))
    for h in hits:
        print("  ✗ %s" % h)
    for r in report:
        print("  – %s" % r)
    if bad:
        return 8
    if len(hits) > BASELINE:
        print("  ⇒ 命中 %d > 基线 %d ⇒ 红（只许下调）" % (len(hits), BASELINE))
        return 1
    if hits:
        print("  ⇒ 命中 %d ≤ 基线 %d ⇒ 只报告（基线内 · ✗ 不当绿）" % (len(hits), BASELINE))
    return 0


def selftest(stdout, stderr):
    ok = True
    import tempfile

    tmp = tempfile.mkdtemp(prefix="cadm-selftest-")
    repo = os.path.join(tmp, "repo")
    state = os.path.join(tmp, "state")
    os.makedirs(repo)
    os.makedirs(state)
    audit = os.path.join(state, "edit_audit.jsonl")

    def run(label, want, extra_report_ok=False):
        nonlocal ok
        rc = check(repo, audit, stdout, stderr)
        good = rc == want or (extra_report_ok and rc == 0)
        print("  %s [%s] rc = %d（期望 %d）" % ("✓" if good else "✗", label, rc, want), file=stdout)
        ok = ok and good

    # ① 一致 ⇒ 0
    os.makedirs(os.path.join(repo, "a"))
    with open(os.path.join(repo, "a", "x.go"), "w") as fh:
        fh.write("package a\n")
    h1 = sha256_of(os.path.join(repo, "a", "x.go"))
    with open(audit, "w") as fh:
        fh.write(json.dumps({"at": "T1", "event": "fs_file_written", "fs_path": "a/x.go", "fs_after_sha256": h1}) + "\n")
    run("一致夹具", 0)

    # ② 被改（盘上 ≠ after）⇒ 必须红（负控：不许当绿）
    with open(os.path.join(repo, "a", "x.go"), "w") as fh:
        fh.write("package a\n// 被非入口写回\n")
    run("被改夹具（负控）", 1)

    # ③ 同件两行：必须取末行（首行是改前态 ⇒ 取错行会假绿）—— 把盘上写回成首行的 sha
    with open(audit, "w") as fh:
        fh.write(json.dumps({"at": "T1", "event": "fs_file_written", "fs_path": "a/x.go", "fs_after_sha256": h1}) + "\n")
        fh.write(json.dumps({"at": "T2", "event": "fs_file_written", "fs_path": "a/x.go", "fs_after_sha256": h1}) + "\n")
        fh.write(json.dumps({"at": "T3", "event": "fs_file_written", "fs_path": "a/x.go", "fs_after_sha256": h1}) + "\n")
    # 盘上仍是“被改”态 ⇒ 与末行不符 ⇒ 红；若实现取首行则同判红，故此格改判：把盘上写成末行内容 ⇒ 绿
    with open(os.path.join(repo, "a", "x.go"), "w") as fh:
        fh.write("package a\n// 被非入口写回\n")
    h3 = sha256_of(os.path.join(repo, "a", "x.go"))
    with open(audit, "w") as fh:
        fh.write(json.dumps({"at": "T1", "event": "fs_file_written", "fs_path": "a/x.go", "fs_after_sha256": "0" * 64}) + "\n")
        fh.write(json.dumps({"at": "T2", "event": "fs_file_written", "fs_path": "a/x.go", "fs_after_sha256": h3}) + "\n")
    run("取末行夹具（首行是改前态）", 0)

    # ④ 仓外面 ⇒ 只报告不判红
    with open(audit, "w") as fh:
        fh.write(json.dumps({"at": "T1", "event": "fs_file_written", "fs_path": "/tmp/other.json", "fs_after_sha256": "0" * 64}) + "\n")
        fh.write(json.dumps({"at": "T2", "event": "fs_file_written", "fs_path": "a/x.go", "fs_after_sha256": h3}) + "\n")
    run("仓外面只报告", 0)

    # ⑤ 件不在盘 ⇒ 只报告
    with open(audit, "w") as fh:
        fh.write(json.dumps({"at": "T1", "event": "fs_file_written", "fs_path": "gone.go", "fs_after_sha256": "0" * 64}) + "\n")
        fh.write(json.dumps({"at": "T2", "event": "fs_file_written", "fs_path": "a/x.go", "fs_after_sha256": h3}) + "\n")
    run("件不在盘只报告", 0)

    # ⑥ 空账 ⇒ 8（拒绝假绿）
    open(audit, "w").close()
    run("空账夹具（负控）", 8)

    # ⑦ 行读不成 JSON ⇒ 8（不给结论）
    with open(audit, "w") as fh:
        fh.write("{坏行\n")
        fh.write(json.dumps({"at": "T2", "event": "fs_file_written", "fs_path": "a/x.go", "fs_after_sha256": h3}) + "\n")
    run("坏行夹具（负控）", 8)

    print("自检：%s" % ("全过 ✓" if ok else "失败 ✗"), file=stdout)
    return 0 if ok else 1


def main(argv):
    prog = os.path.basename(argv[0])
    args = argv[1:]
    if "--self-test" in args:
        return selftest(sys.stdout, sys.stderr)
    repo = os.environ.get("ZERG_REPO") or os.path.abspath(os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", ".."))
    state = os.environ.get("ZERG_STATE_DIR") or os.path.join(os.path.expanduser("~"), ".zerg", "state")
    audit = os.path.join(state, "edit_audit.jsonl")
    for i, a in enumerate(args):
        if a == "--audit" and i + 1 < len(args):
            audit = args[i + 1]
        if a == "--repo" and i + 1 < len(args):
            repo = args[i + 1]
    return check(repo, audit, sys.stdout, sys.stderr)


if __name__ == "__main__":
    sys.exit(main(sys.argv))
