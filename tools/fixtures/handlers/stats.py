import gzip,json,sys,collections
n=collections.Counter();a=collections.Counter();e=collections.Counter();msg=collections.Counter()
for l in gzip.open(sys.argv[1],'rt'):
    c=json.loads(l);k=c['name'];n[k]+=1
    if c.get('output'):a[k]+=1
    if 'error' in c:e[k]+=1;msg[k+' '+c['error'][:90]]+=1
for k in n:print(f"{k:45}{n[k]:6}{a[k]:6}{e[k]:5}")
for k,v in msg.most_common(40):print(v,k)
