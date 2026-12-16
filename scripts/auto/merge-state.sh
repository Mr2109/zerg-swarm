#!/bin/bash
# merge-state.sh —— 算每条 done 任务的「合并三档」（2026-12-13 Mr2109 定）
#
# 三档（机器算，✗ 不许模型自述）：
#   merged       已合并主树   : git merge-base --is-ancestor <wt HEAD> main 为真
#   not_required 不需要合并   : 工作树 main..HEAD 提交数 = 0 且无期望交付件
#   pending      未合并       : ahead > 0 且未合并
# 子标记：
#   conflict   预演合并有冲突
#   superseded 同 slice 有更新的任务已 done/在跑
#
# 用法：merge-state.sh [--json] [--only-pending]
set -u
MAIN="${ZERG_MAIN:-$HOME/00Zerg}"
LED="$HOME/.zerg/state/zerg-tasks.json"

python3 - "$MAIN" "$LED" "$@" <<'PY'
import json,os,subprocess,sys
NOT_NEEDED=set()
_try_nn=os.path.expanduser('~/.zerg/state/merge-not-needed.txt')
if os.path.isfile(_try_nn):
    NOT_NEEDED={x.strip() for x in open(_try_nn) if x.strip()}

main,ledf=sys.argv[1],sys.argv[2]
argv=sys.argv[3:]
as_json='--json' in argv
only_pending='--only-pending' in argv

led=json.load(open(ledf))
tasks={}
for sect in ('history','running','waiting'):
    for k,v in (led.get(sect) or {}).items():
        tasks[k]=v

def git(wt,*a):
    try:
        r=subprocess.run(['git','-C',wt,*a],capture_output=True,text=True,timeout=20)
        return r.returncode,r.stdout,r.stderr
    except Exception as e:
        return 99,'',str(e)

# 同 slice 的最新任务（判 superseded）
latest={}
for k,v in tasks.items():
    sl=v.get('slice_id') or ''
    if not sl: continue
    ts=v.get('finished_at') or v.get('created_at') or ''
    if sl not in latest or ts>latest[sl][0]:
        latest[sl]=(ts,k)

rows=[]
for tid,v in tasks.items():
    if (v.get('status') or '')!='done': continue
    wt=v.get('worktree_path') or ''
    sl=v.get('slice_id') or ''
    expected=v.get('expected_files') or []
    state='not_required'; flag='none'; ahead=0; evidence=''

    if os.path.isdir(wt):
        rc,out,_=git(wt,'rev-list','--count','main..HEAD')
        ahead=int(out.strip() or 0) if rc==0 else -1
        if ahead>0:
            rc2,_,_=git(wt,'merge-base','--is-ancestor','HEAD','main')
            # ★ 内容等价也算已合并（实测：今天手工 checkout 进主树的件，git 祖先关系不成立，
            #   但它们的内容确已在主树 ⇒ 只按 is-ancestor 判会把 3 条已收件的任务永久挂在"待合并"）。
            content_same=False
            exp=[e for e in (v.get('expected_files') or []) if e]
            if not exp:
                # 未声明期望件时，用本任务改动面作比较集（实测：今天手工并入的 5 条任务没写 --deliver，
                # 只按 expected_files 判会永远挂在"待合并"）。
                rc_d,dout,_=git(wt,'diff','--name-only','main...HEAD')
                exp=[x for x in (dout or '').split('\n') if x.strip()] if rc_d==0 else []
            if exp:
                content_same=True
                for e in exp:
                    rc_a,wa,_=git(wt,'rev-parse','HEAD:'+e)
                    rc_b,mb,_=git(main,'rev-parse','main:'+e)
                    if rc_a!=0 or rc_b!=0 or wa.strip()!=mb.strip():
                        content_same=False; break
            if rc2==0 or content_same:
                state='merged'; evidence=('is-ancestor rc=0' if rc2==0 else '内容等价（%d 件 blob 相同）'%len(exp))
            else:
                state='pending'; evidence='ahead=%d, is-ancestor rc!=0'%ahead
                # 冲突预演（只读，不动工作树）
                rc3,_,_=git('' if False else wt,'merge-tree','--write-tree','main','HEAD')
                if rc3!=0:
                    flag='conflict'
        else:
            # ★ 2026-12-14（实测 IDEA-0B）：`ahead==0` 只说明**没有提交**，不等于"没有产物"。
            #   意见转化的报告常常是**未跟踪文件**（模型写了 reports/*.md 但没 commit）
            #   ⇒ 原判据把它们判成 `not_required`，等于"不需合并"，报告永久丢在工作树里。
            #   正形：ahead==0 但工作树还有未提交/未跟踪件 ⇒ 仍是 pending（产物未进主树）。
            rc_s, sout, _ = git(wt, 'status', '--porcelain')
            dirty = [x for x in (sout or '').split('\n') if x.strip()]
            if rc_s == 0 and dirty:
                state = 'pending'
                evidence = 'ahead=0 但有 %d 件未提交/未跟踪（产物未进主树）' % len(dirty)
            else:
                state='not_required'; evidence='ahead=0'
    else:
        state='not_required'; evidence='工作树已删'

    if flag=='none' and sl and latest.get(sl,('',''))[1]!=tid:
        flag='superseded'

    # ★ 2026-12-14（Mr2109：成功、不需要合并的怎么进了人工审）：
    #   验收退回/明确不并的件列在 ~/.zerg/state/merge-not-needed.txt（一行一个 task id）
    #   ⇒ 判 not_required + flag superseded（不再进 pending，不进人工审）。
    try:
        if tid in NOT_NEEDED:
            state='not_required'; flag='superseded'; evidence='人判不需要合并（override）'
    except Exception:
        pass

    rows.append({"task":tid,"slice":sl,"state":state,"flag":flag,"ahead":ahead,
                 "expected":expected,"worktree":wt,"evidence":evidence})

order={'pending':0,'merged':1,'not_required':2}
rows.sort(key=lambda r:(order.get(r['state'],9), r['slice']))

if '--write' in argv:
    # M-1：把三档落成一份机器真源（sidecar）。✗ 不写进 zerg-tasks.json ——
    #   那是 core 的结构化账，未经 struct 加字段就写会被下一次 save 覆盖掉。
    out=os.path.join(os.path.expanduser('~/.zerg/state'),'merge-state.json')
    payload={"v":1,"at":__import__('time').strftime('%Y-%m-%dT%H:%M:%S%z'),
             "counts":{k:sum(1 for r in rows if r['state']==k) for k in ('pending','merged','not_required')},
             "flags":{k:sum(1 for r in rows if r['flag']==k) for k in ('conflict','superseded','none')},
             "items":rows}
    tmp=out+'.tmp'
    open(tmp,'w').write(json.dumps(payload,ensure_ascii=False,indent=1))
    os.replace(tmp,out)

if as_json:
    print(json.dumps({"items":rows},ensure_ascii=False,indent=1))
else:
    from collections import Counter
    c=Counter(r['state'] for r in rows)
    f=Counter(r['flag'] for r in rows if r['flag']!='none')
    print("三档：", dict(c), " 子标记：", dict(f) if f else "{}")
    for r in rows:
        if only_pending and r['state']!='pending': continue
        tag={'pending':'待合并','merged':'已合并','not_required':'不需合并'}[r['state']]
        fl='' if r['flag']=='none' else ' ['+r['flag']+']'
        print('%-6s %-24s %s  ahead=%d%s' % (tag, r['slice'][:24], r['task'][-8:], r['ahead'], fl))
PY
