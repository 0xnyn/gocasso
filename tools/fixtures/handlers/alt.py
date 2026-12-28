import sys,json,subprocess,os,gzip
src,line=sys.argv[1],int(sys.argv[2]); c=json.loads(open(src).read().splitlines()[line-1]); seen={}
for seed in range(30):
    r=subprocess.run([sys.executable,'run.py'],input=json.dumps(c)+"\n",capture_output=True,text=True,env={**os.environ,"PYTHONHASHSEED":str(seed)}).stdout.strip()
    seen.setdefault(r,seed)
with gzip.open('alt.gz','wt') as f:
    for r,s in seen.items(): f.write(json.dumps({**c,"title":f"hash seed {s}",**json.loads(r)})+"\n")
