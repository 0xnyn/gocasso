import sys,json,subprocess,os,collections
# distribution of results over many hash seeds, for each case file line that ever varies
src=sys.argv[1]; res=[]
for seed in range(60):
    res.append(subprocess.run([sys.executable,'run.py'],stdin=open(src),capture_output=True,text=True,env={**os.environ,"PYTHONHASHSEED":str(seed)}).stdout.splitlines())
for i in range(len(res[0])):
    c=collections.Counter(r[i] for r in res)
    if len(c)>1: print("line",i+1,"distinct results:",sorted(c.values(),reverse=True))
