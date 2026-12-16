#!/usr/bin/env python3
"""中枢 T10.3 基线读数跑器（B 档：每题 1 次冒烟）。

从 reports/基线-中枢-20题.md 读题面，逐题真跑 `zerg chat ask`，落 jsonl。
用法: python3 scripts/run_baseline.py <起题号> <止题号> <机器>
输出: /Users/ms01/.hermes/cache/scratch/baseline-<机器>.jsonl
"""
import json, re, subprocess, sys, time, pathlib

REPO = "/Volumes/AHZ/00 项目/模型类/Zerg"
SPEC = REPO + "/reports/基线-中枢-20题.md"
OUTDIR = "/Users/ms01/.hermes/cache/scratch"


def load_cases():
    rows = []
    for line in open(SPEC, encoding="utf-8"):
        m = re.match(r"^\|\s*(\d+)\s*\|\s*([^|]+)\|\s*([^|]+)\|", line)
        if m:
            rows.append({"n": int(m.group(1)), "cat": m.group(2).strip(), "prompt": m.group(3).strip()})
    return rows


def main():
    if len(sys.argv) < 4:
        print("用法: run_baseline.py <起> <止> <机器>")
        return 2
    lo, hi, host = int(sys.argv[1]), int(sys.argv[2]), sys.argv[3]
    cases = [c for c in load_cases() if lo <= c["n"] <= hi]
    out = pathlib.Path("%s/baseline-%s.jsonl" % (OUTDIR, host))
    with out.open("a", encoding="utf-8") as f:
        for c in cases:
            t0 = time.monotonic()
            alias = "基线-%s-%02d" % (host, c["n"])
            # --read-only：检索题要能调 zerg 只读面；不要 --no-tools
            p = subprocess.run(
                ["%s/bin/zerg" % REPO, "chat", "ask", "--as", alias, "--read-only",
                 "--host", host, "--timeout", "8m", c["prompt"]],
                cwd=REPO, capture_output=True, text=True, timeout=600,
            )
            dur = round((time.monotonic() - t0) * 1000)
            body = (p.stdout or "").strip()
            rec = {
                "n": c["n"], "cat": c["cat"], "host": host, "rc": p.returncode,
                "dur_ms": dur, "out_bytes": len(body.encode()),
                "head": body[:160].replace("\n", " "),
                "tail": body[-80:].replace("\n", " "),
                "empty": len(body) == 0,
            }
            f.write(json.dumps(rec, ensure_ascii=False) + "\n")
            f.flush()
            print(json.dumps({k: rec[k] for k in ("n", "rc", "dur_ms", "out_bytes", "empty")}, ensure_ascii=False))
    print("DONE", lo, hi, host)


if __name__ == "__main__":
    sys.exit(main())
