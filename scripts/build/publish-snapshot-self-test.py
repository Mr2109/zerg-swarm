#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""公开快照自测（缺口 `Q-229`）：把公开 CI 的**同款步骤**在本地公开快照上先跑一遍。

为什么要它：CI 面只有**推完远端**才知道红（2026-09-25 连红三层、白烧两轮）。
本件把 `publish/ci/*.yml`（发货给公开仓的 CI 件）里的 `run:` 步骤**原样**在本地
快照里执行 —— 判据真源就是那两件 yml，本件**不另写一套判据**（一处真源）。

退码（照本仓 fail-closed 口径）：
  0 = 全部步骤通过
  1 = 有步骤失败（红点与失败步骤的 stdout/stderr 尾部原样打印）
  2 = 判不了（快照目录缺 / 工作流件缺 / 步骤里含 GitHub 上下文表达式 ⇒ 不猜、如实列为 SKIP）

用法：
  python3 scripts/build/publish-snapshot-self-test.py <公开快照目录> [--job 作业名] [--json]

★ 2026-09-30（观测缺口补齐 · `laneB275-b17fix`）：本件**逐步骤计时**（原来只打印 ✓/✗，
  不打印任何耗时 ⇒「哪条 `run:` 吃掉了这一步」在日志里不可判）。计时是**纯观测**：
  不改任何步骤的命令行、不改判据、不改汇总口径。
★ 同批（`laneB275-b17fix`）：快照树（无 `.git`）上，**凭机检**把「要一个 git 仓」的步骤
  如实列 SKIP（真 CI 里这些步骤前面有 `actions/checkout` ⇒ 树是 git 仓，本地再现缺的正是那层）。
  机检条件两条**都成立**才 SKIP：① 判据树里没有 `.git`；② 步骤 body 里机检到
  **需要仓**的 git 子命令（`rev-parse`/`rev-list`/`status`/`log`… 一类）或点名
  `check-manifest-freshness*`（该族脚本内部 `_git_strict` 调 `git rev-parse`）。
  ⇒ `git config --global` 这种**不需要仓**的形态**不算**（它照旧真跑，不许被误列 SKIP）。
  口径：**不删步骤 · 不改步名 · SKIP 与 PASS 分列 · SKIP 必给理由**。

★ 2026-10-29（`publish-selftest-env-and-tree` · **真缺陷 A**）：本件从前**只重放 `run:` 段**，
  不吃 yml 里 workflow 级的 `env:`（`publish/ci/*.yml` 顶层的 `ZERG_PUBLIC_TREE_ROOT: "1"` 就是它）。
  后果是**假红**：`core/cmd/zerg/root.go:79` 的公开树识别认不出仓根 ⇒ 判据件报
  「zerg: 解析不到仓根」rc=2/8 ⇒ 同一批步骤在真 CI 里是绿的，本地工具却报红。
  现口径：**env 一律现读 yml、按 `env:` 块的缩进收键值**（workflow / job / step 三层，
  后者覆盖前者，同 GitHub Actions 的优先级）——**不写死任何键名**；值里含 `${{ }}`
  （GitHub 上下文 / secrets）的键**不猜、不注入**，如实列在报告头（跳过理由一并印）。
  跳过（不注入）的键名与理由会在报告里点名 ⇒ 「没注入」也是一条可读的结论。

用法：
  python3 scripts/build/publish-snapshot-self-test.py <公开快照目录> [--job 作业名] [--json]
"""
import argparse
import json
import os
import re
import subprocess
import sys
import time

WORKFLOWS = ["publish/ci/ci.yml", "publish/ci/release-agent.yml"]

# ── 「这一步要不要一个 git 仓」的机检真源（见件头 ★）──────────────────────────────
#   ① 需要仓的 git 子命令（`git config --global` **不在**此列 —— 它仓外也成立）
GIT_REPO_SUBCMD = re.compile(
    r"(?:^|[\s;&|(])git\s+(?:-C\s+\S+\s+)?"
    r"(rev-parse|rev-list|status|log|describe|diff|show|ls-files|cat-file|for-each-ref|"
    r"fetch|push|commit|tag|branch|checkout|worktree|remote|stash|merge-base)\b")
#   ② 点名「清单新鲜度」族脚本（`check-manifest-freshness.py:96` → `_git_strict(repo,["rev-parse","HEAD"])`）
MANIFEST_FRESHNESS = "check-manifest-freshness"


def needs_git_repo(body):
    """步骤 body 按 CI 形态要不要一个 git 仓（纯文本机检，不跑任何东西）。"""
    if MANIFEST_FRESHNESS in body:
        return True
    return any(GIT_REPO_SUBCMD.search(ln) for ln in body.split("\n"))


# ── workflow 级 `env:` 块（缺陷 A 的修点 · 见件头 ★）────────────────────────────────
#   口径：**键名一律现读 yml**（`[A-Za-z_][A-Za-z0-9_]*`），本件里不出现任何具体键名字面量。
#   值里带 GitHub 表达式（`${{ secrets.X }}` / `${{ needs.gate.outputs.version }}`）⇒ 本地推不出来
#   ⇒ **不猜、不注入**，把键名与理由收进 skipped，报告里点名印出来（「没注入」也必须可读）。
GHA_EXPR = re.compile(r"\$\{\{")


def collect_env_block(lines, i, indent):
    """从 `env:` 行（下标 i，行缩进 indent）之后收 KEY: value。

    返回 (env, skipped, next_i)。判断「块结束」= 出现缩进 ≤ indent 的非空行。
    """
    env, skipped, j = {}, [], i + 1
    key_re = re.compile(r"^ {%d}([A-Za-z_][A-Za-z0-9_]*):[ \t]*(.*?)[ \t]*$" % (indent + 2))
    while j < len(lines):
        raw = lines[j]
        if not raw.strip():
            j += 1
            continue
        if len(raw) - len(raw.lstrip(" ")) <= indent:
            break
        m = key_re.match(raw)
        if m:
            k, v = m.group(1), m.group(2)
            if len(v) >= 2 and v[0] == v[-1] and v[0] in "'\"":
                v = v[1:-1]
            if GHA_EXPR.search(v):
                skipped.append((k, "值含 GitHub 上下文/秘密表达式（${{ }}）⇒ 本地推不出来，不猜不注入"))
            elif not v:
                skipped.append((k, "空值/块式（非标量）⇒ 不注入"))
            else:
                env[k] = v
        j += 1
    return env, skipped, j


def parse_workflow(path):
    """行式解析：`env:`（workflow / job / step 三层）与 作业 → 步骤（name / cwd / run）。

    返回 {"env": {...}, "env_skipped": [...],
          "jobs": {<job>: {"env": {...}, "env_skipped": [...], "steps": [...]}}}
    """
    jobs = {}
    job = None
    step = None
    wf_env, wf_skip = {}, []
    lines = open(path, encoding="utf-8").read().split("\n")
    i = 0
    in_jobs = False
    while i < len(lines):
        raw = lines[i]
        # ★ workflow 级 env（`jobs:` 之前的顶层 `env:`）
        if not in_jobs and re.match(r"^env:\s*$", raw):
            wf_env, wf_skip, i = collect_env_block(lines, i, 0)
            continue
        if re.match(r"^jobs:\s*$", raw):
            in_jobs = True
            i += 1
            continue
        if in_jobs:
            m = re.match(r"^  ([A-Za-z0-9_\-]+):\s*$", raw)
            if m:
                job = m.group(1)
                jobs.setdefault(job, {"env": {}, "env_skipped": [], "steps": []})
                step = None
                i += 1
                continue
            # ★ job 级 env（作业头缩进 4）
            m = re.match(r"^    env:\s*$", raw)
            if m and job:
                jenv, jskip, i = collect_env_block(lines, i, 4)
                jobs[job]["env"].update(jenv)
                jobs[job]["env_skipped"].extend(jskip)
                continue
            m = re.match(r"^      - name:\s*(.+?)\s*$", raw)
            if m and job:
                step = {"name": m.group(1).strip("'\""), "cwd": "", "run": [], "env": {}}
                jobs[job]["steps"].append(step)
                i += 1
                continue
            # ★ step 级 env（步骤头缩进 8）
            m = re.match(r"^        env:\s*$", raw)
            if m and step is not None:
                senv, sskip, i = collect_env_block(lines, i, 8)
                step["env"].update(senv)
                step.setdefault("env_skipped", []).extend(sskip)
                continue
            m = re.match(r"^\s+working-directory:\s*(.+?)\s*$", raw)
            if m and step:
                step["cwd"] = m.group(1).strip("'\"")
                i += 1
                continue
            m = re.match(r"^(\s+)run:\s*\|?\s*(.*)$", raw)
            if m and step is not None:
                indent, first = len(m.group(1)), m.group(2)
                if first.strip() and first.strip() != "|":
                    step["run"].append(first)
                    i += 1
                    continue
                i += 1
                while i < len(lines):
                    nxt = lines[i]
                    if nxt.strip() == "":
                        step["run"].append("")
                        i += 1
                        continue
                    if len(nxt) - len(nxt.lstrip()) <= indent:
                        break
                    step["run"].append(nxt.strip())
                    i += 1
                continue
        i += 1
    return {"env": wf_env, "env_skipped": wf_skip,
            "jobs": {k: v for k, v in jobs.items() if v["steps"]}}


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("snapshot")
    ap.add_argument("--job", action="append", default=None)
    ap.add_argument("--json", action="store_true")
    a = ap.parse_args()

    snap = os.path.abspath(a.snapshot)
    if not os.path.isdir(snap):
        print("判不了：快照目录不存在 %s ⇒ 退码 2" % snap, file=sys.stderr)
        return 2
    # 本件住在 <仓>/scripts/build/ ⇒ 仓根要上溯三级（少上一级会找不着 publish/ci/*.yml）
    repo = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
    missing = [w for w in WORKFLOWS if not os.path.isfile(os.path.join(repo, w))]
    if missing:
        print("判不了：工作流真源缺件 %s ⇒ 退码 2" % "、".join(missing), file=sys.stderr)
        return 2

    base_env = dict(os.environ)
    base_env["PATH"] = base_env.get("PATH", "") + ":/opt/homebrew/bin:/usr/local/go/bin"

    # 判据树形态（机检一次）：无 `.git` ⇒ 需要仓的步骤如实列 SKIP（见件头 ★）
    snap_has_git = os.path.isdir(os.path.join(snap, ".git"))

    # ★ env 注入台账（件头 ★ 缺陷 A 的修点）：键名一律现读 yml，本件不写死任何键名。
    #   三层合并优先级同 GitHub Actions：workflow < job < step（后者覆盖前者）。
    injected = []

    results, fails, skips = [], [], []
    t_all = time.monotonic()
    for wf in WORKFLOWS:
        spec = parse_workflow(os.path.join(repo, wf))
        wf_env = spec["env"]
        if wf_env:
            injected.append({"workflow": wf, "scope": "workflow", "applied": dict(wf_env)})
        for k, why in spec["env_skipped"]:
            injected.append({"workflow": wf, "scope": "workflow", "skipped": {k: why}})
        for jname, jspec in spec["jobs"].items():
            if a.job and jname not in a.job:
                continue
            for k, why in jspec["env_skipped"]:
                injected.append({"workflow": wf, "job": jname, "scope": "job", "skipped": {k: why}})
            for idx, st in enumerate(jspec["steps"], 1):
                body = "\n".join(st["run"]).strip()
                tag = "%s/%s#%d %s" % (os.path.basename(wf), jname, idx, st["name"])
                if not body:
                    continue
                if "${{" in body:
                    skips.append({"step": tag, "secs": 0.0,
                                  "why": "含 GitHub 上下文表达式（${{ }}）⇒ 本地不猜"})
                    continue
                if not snap_has_git and needs_git_repo(body):
                    skips.append({"step": tag, "secs": 0.0,
                                  "why": "判据树无 `.git`（快照树）· 本步机检含需要仓的 git 子命令"
                                         "或 `check-manifest-freshness*` ⇒ 真 CI 里由前面的 `actions/checkout` "
                                         "铺出仓、本地再现缺那层 ⇒ 如实列 SKIP（不当跑过 · 也不当红）"})
                    continue
                workdir = os.path.join(snap, st["cwd"]) if st["cwd"] else snap
                if not os.path.isdir(workdir):
                    fails.append({"step": tag, "rc": 2, "secs": 0.0,
                                  "out": "工作目录不在场：%s" % workdir})
                    continue
                t0 = time.monotonic()
                # ★ 本步环境 = 进程环境 + workflow env + job env + step env（键名全现读 yml）
                step_env = {}
                step_env.update(wf_env)
                step_env.update(jspec["env"])
                step_env.update(st.get("env", {}))
                senv = dict(base_env)
                senv.update(step_env)
                for k, why in st.get("env_skipped", []):
                    injected.append({"workflow": wf, "job": jname, "step": tag,
                                     "scope": "step", "skipped": {k: why}})
                p = subprocess.run(["bash", "-e", "-c", body], cwd=workdir, env=senv,
                                   stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
                dt = time.monotonic() - t0
                out = p.stdout.decode("utf-8", "replace")
                rec = {"step": tag, "rc": p.returncode, "secs": dt}
                if step_env:
                    rec["env_applied"] = dict(step_env)
                if p.returncode == 0:
                    results.append(rec)
                else:
                    rec["out"] = "\n".join(out.strip().split("\n")[-25:])
                    fails.append(rec)
    wall = time.monotonic() - t_all

    def env_line(d):
        return " · ".join("%s=%s" % (k, d[k]) for k in sorted(d))

    if a.json:
        print(json.dumps({"pass": results, "fail": fails, "skip": skips,
                          "snapshot_has_git": snap_has_git, "wall_secs": wall,
                          "env_injected": injected},
                         ensure_ascii=False, indent=2))
    else:
        print("── 公开快照自测（判据真源 = publish/ci/*.yml）· 快照：%s ──" % snap)
        # ★ 注入台账（缺陷 A 的观测面）：注入了哪些键 · 哪些键按理由**没**注入
        if injected:
            print("── 注入 env（现读 yml `env:` 段 · workflow/job/step 三层 · 不写死键名）──")
            for rec in injected:
                if "applied" in rec:
                    print("  + %s（%s 级）：%s" % (rec["workflow"], rec["scope"], env_line(rec["applied"])))
                else:
                    where = rec.get("step") or rec.get("job") or rec["workflow"]
                    for k, why in rec["skipped"].items():
                        print("  – %s（%s 级 · %s）⇒ %s" % (k, rec["scope"], where, why))
        else:
            print("── 注入 env：两件工作流里现读不到可注入的 `env:` 键 ──")
        for r in results:
            print("  ✓ %s" % r["step"])
        for s in skips:
            print("  – SKIP %s（%s）" % (s["step"], s["why"]))
        for f in fails:
            print("  ✗ %s（rc=%s）" % (f["step"], f["rc"]))
            for ln in f.get("out", "").split("\n"):
                if ln.strip():
                    print("      | %s" % ln[:200])
            # ★ 红灯必须能指到「这一跑给它的是什么环境」：注入了哪些键、值多少
            if f.get("env_applied"):
                print("      ⌁ 本步注入 env（yml 现读 · 三层合并）：%s" % env_line(f["env_applied"]))
        # ★ 逐步骤耗时（纯观测 · 降序 · 被跳过的步骤记 0s 并标 SKIP）——原来这一格是缺的
        rows = ([("✓ ", r) for r in results] + [("✗ ", f) for f in fails]
                + [("SKIP", s) for s in skips])
        total = sum(r["secs"] for _, r in rows)
        print("── 逐步骤耗时（降序 · 计入 %d 条 · 合计 %.1fs · 全程 %.1fs）──"
              % (len(rows), total, wall))
        for mark, r in sorted(rows, key=lambda kv: kv[1]["secs"], reverse=True):
            print("  %7.1fs  %-4s %s" % (r["secs"], mark, r["step"]))
        print("⇒ 通过 %d · 失败 %d · SKIP %d" % (len(results), len(fails), len(skips)))
    if fails:
        print("⇒ 有步骤失败 ⇒ 退码 1（**不许推**：推到远端只会红同样的几步）", file=sys.stderr)
        return 1
    print("⇒ 全过（公开 CI 同款步骤本地已绿）⇒ 退码 0")
    return 0


if __name__ == "__main__":
    sys.exit(main())
