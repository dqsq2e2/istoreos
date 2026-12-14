#!/usr/bin/env python3
"""Resolve PHX add-ons and refresh upstream feed branches for a release build."""
import concurrent.futures, hashlib, subprocess, sys, re, time
from pathlib import Path
out=Path('build_dir/phx-refresh');out.mkdir(parents=True,exist_ok=True)
repos='''kenzok8/small-package dqsq2e2/luci-app-zTC1Control dqsq2e2/luci-app-tingreader lisaac/luci-app-dockerman lisaac/luci-lib-docker linkease/lcdsimple linkease/nas-packages linkease/nas-packages-luci jjm2473/openwrt-apps Siriling/5G-Modem-Support gdy666/luci-app-lucky kenzok8/openwrt-honk kenzok8/wall VIKINGYFY/packages immortalwrt/luci immortalwrt/packages mufeng05/openwrt-sonic-fullcone dqsq2e2/immortalwrt'''.split()
def run(*args):return subprocess.check_output(args,timeout=1200,text=True).strip()
def fetch(r):
 if isinstance(r,Path):
  branch=run('git','-C',r,'branch','--show-current');old=run('git','-C',r,'rev-parse','HEAD');run('git','-C',r,'fetch','--depth=5','origin',branch);new=run('git','-C',r,'rev-parse','FETCH_HEAD');print(r,old[:9],new[:9],flush=True);return f'{r}\t{new}\t{branch}'
 rev=run('git','ls-remote','--exit-code','https://github.com/'+r+'.git','HEAD').split()[0];assert re.fullmatch('[0-9a-f]{40}',rev)
 name=r.split('/')[1]+'-'+rev+'.tar.gz';dest=Path('dl')/name;temp=out/(name+'.tmp');print(r,rev,flush=True)
 run('curl','-fsSL','--proto','=https','--retry','2','--retry-all-errors','--connect-timeout','15','--max-time','900','-o',temp,'https://codeload.github.com/'+r+'/tar.gz/'+rev)
 with temp.open('rb') as stream: h=hashlib.file_digest(stream,'sha256').hexdigest()
 if dest.exists() and hashlib.sha256(dest.read_bytes()).hexdigest()!=h: raise ValueError('archive mismatch '+r)
 temp.replace(dest);Path(str(dest)+'.phx-sha256').write_text(h+'\n');print('verified',r,h[:10],flush=True);return f'{r}\t{rev}\t{h}'
items=repos+sorted(p.parent for p in Path('feeds').glob('*/.git'))
def get(item):
 for attempt in range(4):
  try:return fetch(item)
  except subprocess.SubprocessError:
   if attempt==3: raise
   time.sleep(2+attempt)
results=out/'results.tsv'
rows=results.read_text().splitlines() if '--resume' in sys.argv and results.exists() else []
done={line.split('\t')[0] for line in rows}
with concurrent.futures.ThreadPoolExecutor(max_workers=5) as pool:
 tasks={pool.submit(get,item):item for item in items if str(item) not in done}
 for task in concurrent.futures.as_completed(tasks):
  try:rows.append(task.result())
  except Exception as e:print('ERROR',tasks[task],e,flush=True)
  results.write_text('\n'.join(sorted(rows))+'\n')
if len(rows)!=len(items):sys.exit(1)
