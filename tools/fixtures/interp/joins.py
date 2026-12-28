import sys, json, glob, collections
sys.path.insert(0, "reference/terravision-0.60")
import click; click.echo = lambda *a, **k: None
from modules import interpreter as I
c=collections.Counter(); per=collections.Counter()
for f in sorted(glob.glob("testdata/golden/*/*/input.tfdata.json")):
    t=I.prefix_module_names(json.load(open(f)))
    for n in t["node_list"]:
        l=I.without_module_keys(n); ty,nm=I.parse_resource_node(l); b=nm.split("[")[0]
        item,key=I.find_resource_in_all_resource(ty,b,l,t)
        c["nodes"]+=1
        if not item: c["none"]+=1; continue
        c["joined"]+=1
        want=l.split("[")[0].split("~")[0]
        got=key if key.startswith("module.") else None
        kn=key.rsplit(".",1)[-1]
        if kn!=b.split("~")[0]: c["other name"]+=1; per[f.split("/")[3]]+=1
        elif got and got!=want: c["other module"]+=1; per[f.split("/")[3]]+=1
        elif not got and l.startswith("module."): c["bare key for a module node"]+=1
print(c,per)
