import json,copy,functools,os,sys
sys.path.insert(0,os.path.dirname(__file__))
import importlib.metadata as M
version=M.version
M.version=lambda name:'0.60.0' if name=='terravision' else version(name) # the CLI asks for its own, and is not installed
import modules.annotations as A, modules.agentcore_project as P
OUT=open(os.environ['HARVEST'],'a')
KEYS=('graphdict','meta_data','original_metadata','annotations','consolidated_into','node_list','hidden','provider_detection')
def ok(v):
    if isinstance(v,dict): return all(isinstance(k,str) and ok(x) for k,x in v.items())
    if isinstance(v,list): return all(ok(x) for x in v)
    return v is None or isinstance(v,(str,int,float,bool))
def st(t): return {k:copy.deepcopy(t[k]) for k in KEYS if k in t}
def wrap(m,n,op,mk):
    f=getattr(m,n)
    @functools.wraps(f)
    def g(*a,**k):
        try:
            args=mk(*a,**k)
            if args is not None and ok(args): OUT.write(json.dumps({'op':op,'args':args,'test':os.environ.get('PYTEST_CURRENT_TEST','').split(' ')[0]})+'\n'); OUT.flush()
        except Exception as e: print('HARVEST',n,repr(e))
        return f(*a,**k)
    setattr(m,n,g)
wrap(A,'merge_annotations','merge',lambda ai_annotations=None,user_annotations=None,cli_annotations=None:dict(ai=ai_annotations,user=user_annotations,cli=cli_annotations))
wrap(A,'add_annotations','add_annotations',lambda t:dict(state=st(t)))
wrap(A,'apply_ai_annotations','apply_ai',lambda t,a=None,ai_annotations=None:dict(state=st(t),ai=a or ai_annotations))
wrap(A,'resolve_annotation_names','resolve',lambda a,t:dict(state=st(t),annotations=a))
wrap(A,'modify_nodes','modify',lambda g,a:dict(state=dict(graphdict=g,meta_data={k:{} for k in g}),annotations=a))
wrap(A,'modify_metadata','modify',lambda a,g,m:dict(state=dict(graphdict=g,meta_data=m),annotations=a))
wrap(A,'compute_flow_step_numbers','badges',lambda f:dict(flows=f))
wrap(A,'check_flows','check_flows',lambda f:dict(flows=f))
wrap(A,'flow_warnings','flow_warnings',lambda f,g:dict(flows=f,state=dict(graphdict=g)))
wrap(A,'edge_labels_to_connect','edge_labels_to_connect',lambda l:dict(labels=l))
wrap(A,'apply_edge_labels','apply_edge_labels',lambda t,c:dict(state=st(t),connect=c))
wrap(A,'check_attribute_updates','check_updates',lambda u,what='update':dict(update=u,what=what))
wrap(A,'apply_attribute_updates','apply_updates',lambda t,u:dict(state=st(t),update=u))
wrap(A,'load_graph_annotations','load',lambda p,g:dict(text=open(p).read() if os.path.exists(p) else None,state=dict(graphdict=g)))
fp=P.find_project
def inj(t):
    p=fp(t.get('codepath'))
    if p is None: return None
    return dict(state=st(t),files={'agentcore/agentcore.json':open(p).read()})
wrap(P,'inject_agentcore_project','inject',inj)
wrap(P,'enrich_agentcore','enrich',lambda t:dict(state=st(t)))
