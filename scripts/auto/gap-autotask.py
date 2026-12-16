#!/usr/bin/env python3
"""gap-autotask.py —— 缺口账 → 任务队列（Mr2109 2026-12-14 定：记账的缺口要自动进队列）。

口径：
  · 只处理 `state == 仍缺` 的缺口（已销案/不修的不管）；
  · 幂等：slice = `gap-<缺口 id>`，队列里已有同 slice 的任务就跳过；
  · 每次最多派 N 条（默认 3），避免一次灌爆队列；
  · 派单失败只报告，不重试风暴。

用法：
  gap-autotask.py            # 真派（最多 3 条）
  gap-autotask.py --limit 1
  gap-autotask.py --dry-run
"""
import argparse
import json
import os
import subprocess
import sys

STATE = os.path.expanduser("~/.zerg/state")
GAPS = os.path.join(STATE, "zerg-cli-gaps.jsonl")
TASKS = os.path.join(STATE, "zerg-tasks.json")
ZERG = os.path.join(os.path.expanduser("~/00Zerg"), "bin", "zerg")


def load_gaps():
    latest = {}
    if not os.path.isfile(GAPS):
        return latest
    with open(GAPS, "r", errors="replace") as f:
        for line in f:
            line = line.strip()
            if not line:
                continue
            try:
                r = json.loads(line)
            except Exception:
                continue
            gid = r.get("id")
            if gid:
                latest[gid] = r  # 后写覆盖前写（账是追加式）
    return latest


def existing_slices():
    out = set()
    if not os.path.isfile(TASKS):
        return out
    try:
        doc = json.load(open(TASKS))
    except Exception:
        return out
    for sec in ("running", "queue", "waiting", "history"):
        v = doc.get(sec)
        items = v.values() if isinstance(v, dict) else (v or [])
        for t in items:
            if isinstance(t, dict) and t.get("slice_id"):
                out.add(t["slice_id"])
    return out


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--limit", type=int, default=3)
    ap.add_argument("--dry-run", action="store_true")
    a = ap.parse_args()

    gaps = load_gaps()
    have = existing_slices()
    todo = [g for gid, g in gaps.items() if g.get("state") == "仍缺"
            and ("gap-" + gid) not in have]
    todo.sort(key=lambda g: g.get("id", ""))
    todo = todo[: max(0, a.limit)]

    print(f"gaps={len(gaps)} 仍缺待派={len(todo)}")
    for g in todo:
        gid = g.get("id", "")
        symptom = (g.get("symptom") or "").strip()
        handmade = (g.get("handmade") or "").strip()
        slice_id = "gap-" + gid
        desc = (f"【缺口 {gid}】{symptom}\n\n复现：{handmade}\n"
                f"修好并出证据（复现命令不再出现 + 判据通过）后，用 `zerg gap set --state 已销案` 销案。")
        if a.dry_run:
            print("DRY", slice_id, symptom[:50])
            continue
        cmd = [ZERG, "task", "submit", "--desc", desc, "--slice-id", slice_id,
               "--acceptance", "复现命令不再出现 · 判据通过 · 缺口销案",
               "--step", "do:复现并定位根因（给出件:行）",
               "--step-check", f"1:zerg gap show {gid} | grep -q '已销案'",
               "--yes"]
        r = subprocess.run(cmd, capture_output=True, text=True, timeout=120)
        tail = (r.stdout or r.stderr).strip().splitlines()[-1:] or [""]
        print("SUBMIT", slice_id, "rc=" + str(r.returncode), tail[0][:80])
    return 0


if __name__ == "__main__":
    sys.exit(main())
