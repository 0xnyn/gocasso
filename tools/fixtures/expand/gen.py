"""gen.py OUT.jsonl.gz SEED N [golden]: differential cases for package expand."""
import copy, gzip, glob, json, os, random, sys
ROOT = __file__.rsplit("/tools/fixtures/", 1)[0]
sys.path.insert(0, ROOT + "/reference/terravision-0.60")
sys.dont_write_bytecode = True
from modules import graphmaker as gm, helpers as h

TYPES = {
 "aws": ["aws_subnet"]*5 + ["aws_security_group"]*4 + ["aws_instance"]*3 + ["aws_vpc","aws_lb","aws_alb","aws_nlb","aws_ecs_service","aws_fargate",
  "aws_vpc_endpoint","aws_security_group_rule","aws_route_table","aws_route_table_association","aws_rds_cluster","aws_db_instance","aws_eks_cluster",
  "aws_kms_key","aws_eip","aws_nat_gateway","aws_autoscaling_group","aws_eks_node_group","aws_sns_topic","aws_db_subnet_group","tv_aws_az","aws_az","aws_group",
  "aws_networkfirewall_firewall","aws_directory_service_directory","aws_elasticache_cluster"],
 "azure": ["azurerm_subnet"]*3 + ["azurerm_public_ip","azurerm_linux_virtual_machine_scale_set","azurerm_virtual_machine","azurerm_key_vault",
  "azurerm_kubernetes_cluster_node_pool","azurerm_virtual_network","tv_azurerm_zone","azurerm_subnet_network_security_group_association","azurerm_storage_account"],
 "gcp": ["google_compute_subnetwork"]*2 + ["google_compute_instance_group_manager","google_compute_region_instance_group_manager","google_compute_forwarding_rule",
  "google_compute_instance","google_compute_disk","google_compute_network","google_compute_firewall","tv_gcp_zone","google_secret_manager_secret"],
}
NAMES = ["web","web_db","a","ab","app","cluster","shared","my_subnet"]
IDX = [""]*9 + ["[0]","[1]",'["x"]','["y.z"]','["module.a"]']
MODS = [""]*8 + ["module.net.","module.net.", 'module.net["k"].', "module.a.module.b."]

def cnt(r):
    return r.choice([1,1,2,2,3,3,4,11,0,True,False,None,"","2",'"3"'," 1_1 ","${var.n}","x",2.0,1.9,0.5,-1,[],["a"],{},{"a":"b"},"٣","1__2","+2","-1"])

class G:
    def __init__(s, r):
        s.r=r; s.p=r.choices(["aws","azure","gcp"],[8,1,1])[0]
        bases=[s.name(True) for _ in range(r.randint(2,8))]
        if s.p=="aws":
            bases+=[r.choice(MODS)+"aws_subnet."+r.choice(NAMES[:4])+r.choice(IDX[8:]+['["x"]',"[0]","[1]"]) for _ in range(r.randint(1,4))]
            if r.random()<.5: b=r.choice(MODS)+"aws_subnet."+r.choice(NAMES); bases+=[b+"[0]",b+"[1]"]
            bases.append(r.choice(MODS[-6:])+r.choice(["aws_lb","aws_ecs_service","aws_vpc_endpoint","aws_networkfirewall_firewall","aws_directory_service_directory","aws_security_group","aws_security_group"])+"."+r.choice(NAMES))
        pool=[]
        for b in bases:
            x=r.random()
            if x<.6: pool.append(b)
            elif x<.95: pool+=[b+"~%d"%i for i in range(1,r.choice([2,3,3,4,4,6,12]))]+([b] if r.random()<.5 else [])
            else: pool.append(b+"~"+r.choice(["x","1 ","01","1~2"]))
        r.shuffle(pool)
        s.pool=list(dict.fromkeys(pool))
        s.graph={}
        for n in s.pool:
            if r.random()<.85:
                s.graph[n]=s.links()
        s.meta={}
        full=r.random()<.75
        for n in list(s.graph)+s.pool:
            if full or r.random()<.6: s.meta[n]=s.attrs()
        for n in list(s.meta):
            if "~" in n and (full or r.random()<.8): s.meta.setdefault(n.split("~")[0], s.attrs())
        s.orig={n:({"count":cnt(r)} if r.random()<.4 else {}) for n in s.meta if r.random()<.8}
    def name(s, plain=False):
        r=s.r
        n=r.choice(MODS)+r.choice(TYPES[s.p])+"."+r.choice(NAMES)+r.choice(IDX)
        if not plain and r.random()<.22: n+="~"+str(r.choice([1,1,1,2,2,3,4,10,11]))
        return n
    def links(s):
        r=s.r; k=r.choice([0,0,1,1,2,2,3,5])
        out=[r.choice(s.pool) for _ in range(k)]
        if r.random()<.05 and out: out.append(out[0])
        if r.random()<.1: out.append(s.name())
        if r.random()<.6: out=list(dict.fromkeys(out))
        return out
    def attrs(s):
        r=s.r; m={"module":"main"} if r.random()<.5 else {}
        for a,pr in (("count",.35),("for_each",.06),("desired_count",.05),("min_capacity",.05),("max_capacity",.08),("target_size",.04)):
            if r.random()<pr: m[a]=cnt(r)
        if r.random()<.2: m[r.choice(["launch_type","engine","compute_config","load_balancer_type","type","plan","hcl"])]=r.choice(
            ["FARGATE","EC2","aurora-mysql","mysql",True,None,[],{"a":[]},[{"x":"mysql"}],' "network" ',"gateway","${x}",{"load_balancer_type":"'Network'","type":"hyperdisk-ml"},"n1-a",{"q":{"FARGATE":""}}])
        return m
    def ref(s):
        r=s.r
        subs=[n for n in s.pool if "subnet" in n] or s.pool
        t=r.choice(subs if r.random()<.7 else s.pool+[s.name(True)]) if r.random()<.9 else r.choice(["aws_subnet.é_x","aws_subnet.a"])
        b=t.split("~")[0]; 
        b=h.get_no_module_name(b).split("[")[0]
        return r.choice(["${%s.id}","${%s[*].id}","${%s.*.id}","${[for s in %s : s.id]}","${[for k, v in %s : v.id]}","${[for s in values(%s) : s.id]}","%s.id","${%s[0].id}","${join(\",\", %s[*].id)}","${for\u00a0s in %s}"])%b
    def val(s,d=0):
        r=s.r; x=r.random()
        if x<.4: return [s.val(d+1) for _ in range(r.randint(1,4))] if d<3 else []
        if x<.6: return {k:s.val(d+1) for k in r.sample(["subnet_ids","x","for_each"],r.randint(0,2))} if d<3 else {}
        if x<.66: return r.choice([True,None,3,""])
        if s.p!="aws" and x<.85: return r.choice(["1","2\n","a\nb",'"z1" "z2"',"zone"])
        return s.ref()+(s.ref() if r.random()<.2 else "")
    def resources(s):
        r=s.r; out={}
        attrs=["subnets","security_groups","subnet_ids","subnet_mapping","dynamic","vpc_settings","connect_settings","zones","target_pools","target"]
        for f in range(r.randint(1,2)):
            bl=[]
            for n in r.sample(s.pool,r.randint(1,len(s.pool))):
                n=n.split("~")[0]; short=h.get_no_module_name(n)
                t=short.split(".")[0]
                nm=n if n.startswith("module.") else short.split(".",1)[1]
                nm=r.choice([nm,nm.split("[")[0]]) if not nm.startswith("module.") else r.choice([nm,nm.rsplit("[",1)[0]])
                bl.append({t:{nm:{a:s.val() for a in attrs if r.random()<.7}}})
            if r.random()<.03: bl.append({"aws_lb":"oops"})
            if r.random()<.01: bl.append({s.r.choice(["aws_lb","aws_instance"]):{"x":["bad"]}})
            if r.random()<.01: bl.append("bad")
            out["f%d"%f]=bl
        if r.random()<.05: out["g"]={"not":"list"}
        return out
    def state(s): 
        d={"graphdict":s.graph,"meta_data":s.meta,"original_metadata":s.orig,"provider_detection":{"primary_provider":s.p}}
        return d

GOLD=[]
def golden(r):
    if not GOLD:
        for c in sorted(glob.glob(ROOT+"/testdata/golden/*/*/")):
            full=json.load(open(c+"input.tfdata.json")); st={}
            for f in sorted(glob.glob(c+"steps/*.json"))[:12]:
                d=json.load(open(f)); full.update(d["state"])
                n=os.path.basename(f)[:2]
                if n in("08","11"): GOLD.append(json.dumps({k:full[k] for k in("graphdict","meta_data","original_metadata","all_resource","provider_detection") if k in full}))
    st=json.loads(r.choice(GOLD))
    ks=list(st["graphdict"])
    for n in r.sample(ks,min(len(ks),r.randint(1,8))):
        if isinstance(st["meta_data"].get(n),dict): st["meta_data"][n]["count"]=r.choice([1,2,2,3,3,11,"2",0])
    for n in r.sample(ks,min(len(ks),r.randint(0,4))):
        st["graphdict"][n].append(r.choice(ks))
    if r.random()<.5: r.shuffle(ks); st["graphdict"]={k:st["graphdict"][k] for k in ks}
    return st

def run(op,args,st,maxn):
    if maxn is None: os.environ.pop("TV_MAX_NODES",None)
    else: os.environ["TV_MAX_NODES"]=str(maxn)
    try:
        if op=="detect": gm.detect_and_set_counts(st); res=None
        elif op=="create": gm.create_multiple_resources(st); res=None
        elif op=="cleanup": gm.cleanup_cross_subnet_connections(st); res=None
        elif op=="pipeline":
            for f in (gm.detect_and_set_counts,gm.create_multiple_resources,gm.cleanup_cross_subnet_connections): f(st)
            res=None
        elif op=="extend_sg": gm.extend_sg_groups(st); res=None
        elif op=="singular": gm.handle_singular_references(st); res=None
        elif op=="suffix": res=gm.add_number_suffix(args[0],args[1],st)
        elif op=="parents": gm.add_multiples_to_parents(args[0]-1,args[1],args[2],st); res=None
        elif op=="needs": res=gm.needs_multiple(args[0],args[1],st)
        elif op=="parent_count": res=h.any_parent_has_count(st,args[0])
        elif op=="variant": res=h.check_variant(args[0],args[1],st) or ""
        elif op=="consolidated": res=h.consolidated_node_check(args[0],st) or ""
        elif op=="parse": res=gm._parse_count_value(args[0])
        elif op=="instances": res=gm._get_instance_count(args[0])
        elif op=="matching":
            pats=getattr(gm._get_provider_config(st),st["provider_detection"]["primary_provider"].upper()+"_MULTI_INSTANCE_PATTERNS")
            t=args[0].split(".")[0]
            res=gm.find_matching_node_in_graphdict(args[0],st["graphdict"],next((p for p in pats if t in p["resource_types"]),{}))
        elif op=="count_refs":
            pats=getattr(gm._get_provider_config(st),st["provider_detection"]["primary_provider"].upper()+"_MULTI_INSTANCE_PATTERNS")
            p=pats[args[0]]["resource_pattern"]
            res=[gm._count_references(args[1],p,st["graphdict"]),gm.extract_resource_references(args[1],p)]
        else: raise SystemExit(op)
        return {"result":res}
    except h.TerravisionError as e: return {"error":"TerravisionError","detail":str(e)}
    except Exception as e:
        return {"error":type(e).__name__,"detail":str(e)}

OPS=["detect"]*8+["create"]*16+["cleanup"]*4+["pipeline"]*8+["extend_sg"]*8+["singular"]*4+["suffix"]*2+["parents"]*4+["needs"]*5+["parent_count","variant","variant","consolidated","parse","parse","instances","matching","count_refs","count_refs"]
def case(r,gold):
    if gold:
        st=golden(r); op=r.choice(["detect","create","create","cleanup","pipeline","extend_sg"]); return op,[],st,None
    g=G(r); st=g.state(); op=r.choice(OPS); a=[]; m=None
    nodes=list(g.graph) or ["aws_vpc.x"]
    if op in("detect","pipeline"): st["all_resource"]=g.resources()
    if op in("create","pipeline") and r.random()<.08: m=r.choice([0,5,20,30])
    if op=="suffix": a=[r.randint(1,3),r.choice(nodes+g.pool)]
    if op=="parents": a=[r.randint(1,3),r.choice(nodes+g.pool).split("~")[0],r.sample(nodes,r.randint(0,len(nodes)//2))]
    if op=="needs": a=[h.get_no_module_name(r.choice(nodes+g.pool)) if r.random()<.6 else r.choice(nodes+g.pool),r.choice(nodes+g.pool)]
    if op in("parent_count","consolidated"): a=[r.choice(nodes+g.pool)]
    if op=="variant": a=[r.choice(nodes+[g.name() for _ in range(4)]+["aws_lb.x","aws_ecs_service.x","aws_db_instance.a","aws_rds_cluster.q"]),g.attrs()]
    if op=="parse": a=[cnt(r) if r.random()<.6 else r.choice([10**30,"9"*25," 12\n","१२","1_","_1","","- 1","𝟗𝟟","1.5",'""3""',1e20])]
    if op=="instances": a=[g.attrs()]
    if op=="matching": a=[r.choice(nodes).split("~")[0]]
    if op=="count_refs": a=[r.randrange(3 if g.p=="azure" else 2 if g.p=="gcp" else 7),g.val()]
    return op,a,st,m

if __name__=="__main__":
    out,seed,n=sys.argv[1],int(sys.argv[2]),int(sys.argv[3]); gold=len(sys.argv)>4
    r=random.Random(seed); stats={}
    import io,contextlib
    f=gzip.GzipFile(out,"wb",9,mtime=0)
    for i in range(n):
        op,a,st,m=case(r,gold)
        before=json.dumps(st); a0=json.dumps(a)
        st=json.loads(before)
        res=run(op,a,st,m)
        rec={"id":f"{seed}/{i}","op":op,"args":json.loads(a0),"max_nodes":m,"in":json.loads(before),**res}
        if "error" not in res:
            rec["changed"]=json.dumps(st)!=before
            if rec["changed"]: rec["graphdict"]=st["graphdict"]; rec["meta_data"]=st["meta_data"]
        k=(op,res.get("error","ok"),rec.get("changed")); stats[k]=stats.get(k,0)+1
        f.write((json.dumps(rec,separators=(",",":"))+"\n").encode())
    f.close()
    for k in sorted(stats,key=str): print(k,stats[k])
