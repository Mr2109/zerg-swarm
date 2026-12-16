#!/usr/bin/env python3
# inspect.py —— 内部体检 P0（脚本面）：manifest / next / record / verify
#
# 设计依据：Zerg-docs/项目文档/设计-内部体检-逐件代码审查-20261213.md（定稿 v3）
#   §3.1 1 任务=12–20 步、1 步=1 件；§3.4 三本账 + 观测件；§4 卡字段与 repro 强制
# 落点（裁定 C3）：账全部在 <状态目录>/code-audit/（仓外）
#
# 子命令：
#   manifest [--root <目录>]  生成/刷新 manifest.jsonl（git ls-files · sha256 · lines · unit）
#   next     [--lane N]       取下一件（sha 未变已审则跳过；按 churn 排序）
#   record   --json <file>    落一条 coverage 行 + 卡（无 repro ⇒ suspicion）
#   verify                    覆盖账终态校验：缺终态 ⇒ rc=1；账空 ⇒ rc=8
import argparse, hashlib, json, os, re, subprocess, sys, time

STATE = os.environ.get('ZERG_STATE_DIR') or os.path.expanduser('~/.zerg/state')
AUD = os.path.join(STATE, 'code-audit')
MAN = os.path.join(AUD, 'manifest.jsonl')
COV = os.path.join(AUD, 'coverage.jsonl')
RUN = os.path.join(AUD, 'audit-run.jsonl')
CARDS = os.path.join(AUD, 'cards')
REPO = os.path.expanduser('~/00Zerg')
TERMINAL = {'verified', 'finding', 'waived', 'blocked'}
EXCL = re.compile(r'(_gen\.go$|/vendor/|/testdata/|\.min\.(js|css)$)')
CODE = re.compile(r'\.(go|py|sh|rs)$')
MAX_LINES = 400


def now():
    return time.strftime('%Y-%m-%dT%H:%M:%S%z')


def sh(*a, cwd=REPO):
    r = subprocess.run(a, cwd=cwd, capture_output=True, text=True)
    return r.returncode, r.stdout, r.stderr


def sha256_file(p):
    h = hashlib.sha256()
    with open(p, 'rb') as f:
        for chunk in iter(lambda: f.read(1 << 20), b''):
            h.update(chunk)
    return h.hexdigest()


def unit_key(path, sha, unit=''):
    """★ 必须带 unit：>400 行的件按函数切成多个单元，共享同一 path+sha；
    只用 path@sha 会把同件所有函数算成同一个键 ⇒ 一条覆盖行让 162 个单元一起变终态（实测）。"""
    base = '%s@%s' % (path, sha[:16])
    return base + ('#' + unit if unit else '')


def go_funcs(path):
    """把 >400 行的 Go 件按顶层 func 切（最简：行首 func/方法），返回 [(name,start,end)]"""
    lines = open(path, encoding='utf-8', errors='replace').read().split('\n')
    starts = []
    for i, l in enumerate(lines, 1):
        m = re.match(r'^func\s+(?:\(([^)]*)\)\s*)?([A-Za-z_]\w*)', l)
        if m:
            starts.append((m.group(2), i))
    out = []
    for idx, (name, start) in enumerate(starts):
        end = (starts[idx + 1][1] - 1) if idx + 1 < len(starts) else len(lines)
        out.append((name, start, end))
    return out


def cmd_manifest(args):
    root = args.root or 'core/internal/api'
    rc, out, err = sh('git', 'ls-files', '--', root)
    if rc != 0:
        print('git ls-files 失败:', err[:200]); return 2
    os.makedirs(AUD, exist_ok=True)
    rows = []
    for rel in out.split('\n'):
        rel = rel.strip()
        if not rel or not CODE.search(rel) or EXCL.search(rel):
            continue
        p = os.path.join(REPO, rel)
        try:
            text = open(p, encoding='utf-8', errors='replace').read()
        except OSError:
            continue
        n = text.count('\n') + (0 if text.endswith('\n') else 1)
        sha = sha256_file(p)
        if n <= MAX_LINES:
            rows.append(dict(v=1, path=rel, sha256=sha, lines=n, unit='', kind='go', lenses=[], excluded=False))
        else:
            for name, s, e in go_funcs(p):
                rows.append(dict(v=1, path=rel, sha256=sha, lines=e - s + 1, unit=name,
                                 span=[s, e], kind='go', lenses=[], excluded=False))
    with open(MAN, 'w') as f:
        for r in rows:
            f.write(json.dumps(r, ensure_ascii=False) + '\n')
    files = len({r['path'] for r in rows})
    print('manifest: %d 行（%d 件 · 单元 %d）→ %s' % (len(rows), files, len(rows), MAN))
    return 0


def load_cov():
    last = {}
    if os.path.isfile(COV):
        for line in open(COV):
            line = line.strip()
            if not line:
                continue
            try:
                d = json.loads(line)
            except Exception:
                continue
            last[d.get('unit_key')] = d
    return last


CLAIMS = os.path.join(AUD, 'claims.jsonl')


def load_claims():
    out = {}
    if os.path.isfile(CLAIMS):
        for line in open(CLAIMS, encoding='utf-8'):
            line = line.strip()
            if not line:
                continue
            try:
                d = json.loads(line)
            except Exception:
                continue
            out[d.get('unit_key')] = d
    return out


def cmd_next(args):
    if not os.path.isfile(MAN):
        print('缺 manifest（先跑 manifest）'); return 2
    cov = load_cov()
    claimed = load_claims()
    man = [json.loads(l) for l in open(MAN) if l.strip()]
    # churn 排序：首战役优先改得最多的件
    rc, out, _ = sh('git', 'log', '--format=', '--name-only', '-n', '2000')
    churn = {}
    if rc == 0:
        for l in out.split('\n'):
            l = l.strip()
            if l:
                churn[l] = churn.get(l, 0) + 1
    man.sort(key=lambda r: (-churn.get(r['path'], 0), r['path'], r.get('span') or [0])[0])
    for r in man:
        k = unit_key(r['path'], r['sha256'], r.get('unit') or '')
        prev = cov.get(k)
        if prev and prev.get('state') in TERMINAL and prev.get('to_sha') == r['sha256']:
            continue
        # ★ 已认领（已派出去还没回账）的单元不再派 —— 实测：同一 tick 内 lane2/lane3 都拿到同一单元
        c = claimed.get(k)
        if c:
            # 认领超过 2 小时仍未回账 ⇒ 视为失败认领，允许重派（防死锁）
            try:
                ts = time.mktime(time.strptime(c.get('at', '')[:19], '%Y-%m-%dT%H:%M:%S'))
                fresh = (time.time() - ts) < 2 * 3600
            except Exception:
                fresh = False
            if fresh:
                continue
        print(json.dumps(dict(lane=args.lane, unit_key=k, path=r['path'], unit=r['unit'],
                              lines=r['lines'], sha256=r['sha256'], churn=churn.get(r['path'], 0)),
                         ensure_ascii=False))
        return 0
    print('{}')
    return 0


def cmd_record(args):
    d = json.load(open(args.json, encoding='utf-8'))
    need = ('path', 'sha256', 'state', 'lens')
    miss = [k for k in need if not d.get(k)]
    if miss:
        print('缺字段:', miss); return 2
    if d['state'] not in TERMINAL:
        print('state 不在闭集:', d['state']); return 2
    os.makedirs(CARDS, exist_ok=True)
    os.makedirs(AUD, exist_ok=True)
    k = unit_key(d['path'], d['sha256'], d.get('unit') or '')
    card_path = None
    sev = d.get('severity') or 'suspicion'
    if d.get('symptom'):
        # 无 repro ⇒ 强制降级 suspicion（定稿 §四）
        if not d.get('repro'):
            sev = 'suspicion'
        fp = hashlib.sha256(('%s\x1f%s\x1f%s' % (
            d['path'], d.get('lens', ''), re.sub(r'\s+', ' ', (d.get('symptom') or '').strip().lower()))
        ).encode()).hexdigest()
        card_path = os.path.join(CARDS, 'C-%s.md' % fp[:12])
        with open(card_path, 'w', encoding='utf-8') as f:
            f.write('---\n')
            for key in ('card', 'path', 'unit', 'lens'):
                if d.get(key) is not None:
                    f.write('%s: %s\n' % (key, d.get(key)))
            f.write('proposed_severity: %s\n' % sev)
            f.write('fingerprint: %s\n' % fp)
            f.write('anchor: %s\n' % (d.get('anchor') or ''))
            f.write('confidence: %s\n' % (d.get('confidence') or 'medium'))
            f.write('at: %s\n---\n\n' % now())
            f.write('## 症状\n%s\n\n## 证据\n%s\n\n## 复现\n%s\n\n## 判据\n%s\n' % (
                d.get('symptom', ''), d.get('evidence', ''), d.get('repro', ''),
                d.get('check', '')))
    row = dict(v=1, unit_key=k, path=d['path'], unit=d.get('unit', ''), state=d['state'],
               from_sha=d.get('from_sha', ''), to_sha=d['sha256'], card=card_path,
               lane=d.get('lane', 1), at=now(), reason=d.get('reason', ''),
               re_audited=bool(d.get('re_audited')))
    with open(COV, 'a') as f:
        f.write(json.dumps(row, ensure_ascii=False) + '\n')
    with open(RUN, 'a') as f:
        f.write(json.dumps(dict(v=1, lane=row['lane'], unit_key=k, at=row['at'],
                                lines_read=d.get('lines_read', 0),
                                suspect_empty=bool(d.get('suspect_empty'))), ensure_ascii=False) + '\n')
    note = ' (suspicion)' if (sev == 'suspicion' and d.get('symptom')) else ''
    print('record ok: %s %s%s' % (k, row['state'], note))
    return 0


def cmd_collect(args):
    """把 lane 的 spool 行收进账：校验 → 落卡 → 追加 coverage → 归档 spool。
    设计：lane 只写 spool（它是只读会话）；写账只由本命令做（单写者）。"""
    spool = os.path.join(AUD, 'spool')
    os.makedirs(spool, exist_ok=True)
    done_dir = os.path.join(spool, 'done'); os.makedirs(done_dir, exist_ok=True)
    # ★ 两源：① 状态目录 spool（系统代写）② 各任务工作树里的 reports/inspect/*.jsonl
    #   （实测：lane 只有工作树写面，写绝对状态路径会空手收工 —— task-…46384000）
    _manifest_rows = []
    try:
        _manifest_rows = [json.loads(l) for l in open(MAN, encoding='utf-8') if l.strip()]
    except Exception:
        _manifest_rows = []
    srcs = []
    if os.path.isdir(spool):
        srcs += [os.path.join(spool, f) for f in sorted(os.listdir(spool)) if f.endswith('.jsonl')]
    import glob as _glob
    srcs += sorted(_glob.glob(os.path.expanduser('~/zerg-wt/*/reports/inspect/**/*.jsonl'), recursive=True))
    n_ok = n_bad = n_susp = 0
    for src in srcs:
        fn = os.path.basename(src)
        lines = [l for l in open(src, encoding='utf-8') if l.strip()]
        keep = []
        for line in lines:
            try:
                d = json.loads(line)
            except Exception:
                n_bad += 1; print('  坏行（非 JSON）:', line[:80]); continue
            # lane 可能只写 path/unit/lens/symptom，缺 state ⇒ 由有无 symptom 推
            # ★ 归一化 lane 自己的写法（实测 lane-1-core/int.jsonl 用的是 target/verdict/summary）
            # lane 的三种写法都见过：target / file / path
            if 'path' not in d:
                for k_ in ('target', 'file'):
                    if d.get(k_):
                        d['path'] = d[k_]; break
            if not d.get('state'):
                v = (d.get('verdict') or '').lower()
                d['state'] = 'verified' if v in ('pass', 'ok', 'clean') else ('finding' if v in ('fail', 'finding') else '')
            if not d.get('unit') and d.get('symbol'):
                d['unit'] = d['symbol']
            if not d.get('state'):
                d['state'] = 'finding' if d.get('symptom') else 'verified'
            if d['state'] == 'finding' and not d.get('repro'):
                n_susp += 1
            # ★ 缺 sha256 时从 manifest 按 path 回填（lane 没有 sha 计算能力；路径唯一）
            if not d.get('sha256') and d.get('path'):
                for r in _manifest_rows:
                    if r['path'] == d['path']:
                        d['sha256'] = r['sha256']; break
            # ★ lane 常不报 lens：按默认镜片补齐并如实记 reason（✗ 假装它报了）
            if not d.get('lens'):
                d['lens'] = 'L1'
                d['reason'] = (d.get('reason') or '') + ' lens_not_reported'
            miss = [k for k in ('path', 'sha256') if not d.get(k)]
            if miss:
                n_bad += 1; print('  缺字段 %s ⇒ 跳过: %s' % (miss, line[:60])); keep.append(line); continue
            d['lane'] = d.get('lane', 1)
            try:
                rc = cmd_record(type('A', (), {'json': ''})()) if False else None
            except Exception:
                rc = None
            # 直接内联落账（复用 cmd_record 的写盘逻辑）
            tmp = os.path.join(AUD, '.rec.tmp.json')
            open(tmp, 'w', encoding='utf-8').write(json.dumps(d, ensure_ascii=False))
            rc = cmd_record(type('A', (), {'json': tmp})())
            if rc == 0:
                n_ok += 1
            else:
                n_bad += 1; keep.append(line)
        if keep:
            open(src, 'w', encoding='utf-8').writelines(keep)
        else:
            os.replace(src, os.path.join(done_dir, fn))
    print('collect: 入账 %d · 降级 suspicion %d · 跳过 %d' % (n_ok, n_susp, n_bad))
    return 0


def cmd_verify(args):
    if not os.path.isfile(MAN):
        print('缺 manifest'); return 2
    man = [json.loads(l) for l in open(MAN) if l.strip()]
    if not man:
        print('manifest 空 ⇒ 不给结论'); return 8
    cov = load_cov()
    bad = []
    for r in man:
        k = unit_key(r['path'], r['sha256'], r.get('unit') or '')
        p = cov.get(k)
        if not p or p.get('state') not in TERMINAL:
            bad.append((r['path'], r.get('unit') or '', 'none' if not p else p.get('state')))
    print('单元 %d · 已终态 %d · 未终态 %d' % (len(man), len(man) - len(bad), len(bad)))
    for b in sorted(bad)[:20]:
        print('  ✗ %s%s  状态=%s' % (b[0], ('#' + b[1]) if b[1] else '', b[2]))
    return 1 if bad else 0


def main():
    ap = argparse.ArgumentParser()
    sub = ap.add_subparsers(dest='cmd', required=True)
    m = sub.add_parser('manifest'); m.add_argument('--root'); m.set_defaults(f=cmd_manifest)
    n = sub.add_parser('next'); n.add_argument('--lane', type=int, default=1); n.set_defaults(f=cmd_next)
    r = sub.add_parser('record'); r.add_argument('--json', required=True); r.set_defaults(f=cmd_record)
    c = sub.add_parser('collect'); c.set_defaults(f=cmd_collect)
    v = sub.add_parser('verify'); v.set_defaults(f=cmd_verify)
    a = ap.parse_args()
    return a.f(a)


if __name__ == '__main__':
    sys.exit(main())
