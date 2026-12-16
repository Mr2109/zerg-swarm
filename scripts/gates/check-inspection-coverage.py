#!/usr/bin/env python3
# check-inspection-coverage.py —— 体检覆盖账终态闸（P1-1）
#
# 判据：manifest 里每个单元在 coverage 的**末行**必须是 verified|finding|waived|blocked。
# 退码：0 全终态 / 1 有未终态（逐条点名）/ 2 用法错 / 8 读不成或账空（不给结论）
# 自证：--self-test 跑 5 格（正控 + 4 负控）
import argparse, json, os, sys, tempfile

TERM = {'verified', 'finding', 'waived', 'blocked'}


def key(r):
    return '%s@%s' % (r['path'], r['sha256'][:16])


def load(p):
    if not os.path.isfile(p):
        return None
    out = []
    for line in open(p, encoding='utf-8', errors='replace'):
        line = line.strip()
        if not line:
            continue
        try:
            out.append(json.loads(line))
        except Exception:
            return 'CORRUPT'
    return out


def check(man_path, cov_path):
    man = load(man_path)
    if man is None:
        print('缺 manifest：%s' % man_path); return 8
    if man == 'CORRUPT':
        print('manifest 有坏行 ⇒ 不给结论'); return 8
    if not man:
        print('manifest 空 ⇒ 不给结论（拒静默空转）'); return 8
    cov = load(cov_path)
    if cov == 'CORRUPT':
        print('coverage 有坏行 ⇒ 不给结论'); return 8
    last = {}
    for row in (cov or []):
        if row.get('unit_key'):
            last[row['unit_key']] = row
    bad = []
    for r in man:
        k = key(r)
        st = last.get(k, {}).get('state')
        if st not in TERM:
            bad.append((r['path'], r.get('unit') or '', st or 'none'))
    print('单元 %d · 已终态 %d · 未终态 %d' % (len(man), len(man) - len(bad), len(bad)))
    for b in sorted(bad)[:50]:
        print('  ✗ %s%s  状态=%s' % (b[0], ('#' + b[1]) if b[1] else '', b[2]))
    if bad:
        print('⇒ 覆盖账未闭合（%d 条）' % len(bad))
        return 1
    print('⇒ 覆盖账闭合')
    return 0


def self_test():
    ok = 0; total = 0
    d = tempfile.mkdtemp()
    man = os.path.join(d, 'm.jsonl'); cov = os.path.join(d, 'c.jsonl')

    def w(p, rows):
        with open(p, 'w') as f:
            for r in rows:
                f.write(json.dumps(r) + '\n')

    base = [{'v': 1, 'path': 'a.go', 'sha256': 'a' * 64}, {'v': 1, 'path': 'b.go', 'sha256': 'b' * 64}]
    # 格1 正控：全终态 ⇒ 0
    w(man, base); w(cov, [{'unit_key': key(base[0]), 'state': 'verified'},
                          {'unit_key': key(base[1]), 'state': 'finding'}])
    total += 1; r = check(man, cov); ok += (r == 0); print('格1 正控 rc=%d %s' % (r, 'PASS' if r == 0 else 'FAIL'))
    # 格2 负控：一条未终态 ⇒ 1
    w(cov, [{'unit_key': key(base[0]), 'state': 'verified'}])
    total += 1; r = check(man, cov); ok += (r == 1); print('格2 负控 rc=%d %s' % (r, 'PASS' if r == 1 else 'FAIL'))
    # 格3 负控：末行是过程态（同 unit 先 finding 后 scanning）⇒ 1
    w(cov, [{'unit_key': key(base[0]), 'state': 'finding'}, {'unit_key': key(base[0]), 'state': 'scanning'},
            {'unit_key': key(base[1]), 'state': 'verified'}])
    total += 1; r = check(man, cov); ok += (r == 1); print('格3 负控(末行过程态) rc=%d %s' % (r, 'PASS' if r == 1 else 'FAIL'))
    # 格4 负控：manifest 空 ⇒ 8
    w(man, []); w(cov, [])
    total += 1; r = check(man, cov); ok += (r == 8); print('格4 负控(空账) rc=%d %s' % (r, 'PASS' if r == 8 else 'FAIL'))
    # 格5 负控：coverage 坏行 ⇒ 8
    w(man, base)
    open(cov, 'w').write('{"unit_key":"x"}\nNOT-JSON\n')
    total += 1; r = check(man, cov); ok += (r == 8); print('格5 负控(坏行) rc=%d %s' % (r, 'PASS' if r == 8 else 'FAIL'))
    print('自检 %d/%d' % (ok, total))
    return 0 if ok == total else 1


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--manifest')
    ap.add_argument('--coverage')
    ap.add_argument('--self-test', action='store_true')
    a = ap.parse_args()
    if a.self_test:
        return self_test()
    st = os.environ.get('ZERG_STATE_DIR') or os.path.expanduser('~/.zerg/state')
    aud = os.path.join(st, 'code-audit')
    return check(a.manifest or os.path.join(aud, 'manifest.jsonl'),
                 a.coverage or os.path.join(aud, 'coverage.jsonl'))


if __name__ == '__main__':
    sys.exit(main())
