import sys,os,json,copy,re,tempfile,pathlib,difflib
sys.dont_write_bytecode=True
R=os.path.abspath(__file__).rsplit('/tools/fixtures/',1)[0]+'/reference/terravision-0.60'
sys.path.insert(0,R)
import click
import modules.annotations as A, modules.agentcore_project as P, modules.helpers as H
WARN=[]
def echo(m='',*a,**k):
    t=click.unstyle(str(m)).strip()
    if t.startswith('WARNING: '): WARN.append(t[9:])
click.echo=echo
KEYS=('graphdict','meta_data','original_metadata','annotations','consolidated_into','node_list','hidden','provider_detection')
def st(s): return {k:copy.deepcopy(s[k]) for k in KEYS if k in s}
def run(op,a):
    a=copy.deepcopy(a); s=a.get('state'); s=st(s) if s is not None else None
    def f():
        if op=='merge': return A.merge_annotations(a.get('ai'),a.get('user'),a.get('cli'))
        if op=='add_annotations': A.add_annotations(s); return s
        if op=='apply_ai': A.apply_ai_annotations(s,a['ai']); return s
        if op=='resolve': return A.resolve_annotation_names(a['annotations'],s)
        if op=='modify': A.modify_nodes(s['graphdict'],a['annotations']); A.modify_metadata(a['annotations'],s['graphdict'],s['meta_data']); return s
        if op=='badges':
            n,e,l=A.compute_flow_step_numbers(a['flows']); return [n,[[list(k),v] for k,v in e.items()],l]
        if op=='check_flows': A.check_flows(a['flows']); return None
        if op=='flow_warnings': return A.flow_warnings(a['flows'],s['graphdict'])
        if op=='edge_labels_to_connect': return A.edge_labels_to_connect(a['labels'])
        if op=='apply_edge_labels': w=A.apply_edge_labels(s,a['connect']); return [w,s]
        if op=='check_updates': A.check_attribute_updates(a['update'],a['what']); return None
        if op=='apply_updates': w=A.apply_attribute_updates(s,a['update']); return [w,s]
        if op=='load':
            with tempfile.TemporaryDirectory() as d:
                p=os.path.join(d,'a.yml')
                if a['text'] is not None: open(p,'w',encoding='utf-8',newline='').write(a['text'])
                try: return A.load_graph_annotations(p,s['graphdict'])
                except H.TerravisionError as e: raise H.TerravisionError(str(e).replace(p,'PATH'))
                finally: WARN[:]=[w.replace(p,'PATH') for w in WARN]
        if op=='closest': return A._closest_node(a['name'],a['nodes'])
        if op=='ratio': return [difflib.SequenceMatcher(None,x,a['word']).ratio() for x in a['against']]
        if op=='host': return P._host(a['url']) or ''
        if op=='inject':
            with tempfile.TemporaryDirectory() as d:
                d=os.path.realpath(d)
                for n,t in a['files'].items():
                    q=pathlib.Path(d,n); q.parent.mkdir(parents=True,exist_ok=True); q.write_text(t,encoding='utf-8')
                s['codepath']=d; os.environ.pop('TV_AGENTCORE',None)
                pathlib.Path(d,'.git').mkdir(exist_ok=True)
                P.inject_agentcore_project(s); s.pop('codepath')
                WARN[:]=['cannot read' if w.startswith('cannot read') else w for w in WARN]
                return s
        if op=='enrich':
            old=H.pretty_name; H.pretty_name=lambda n,*x,**k:'P\n'+n
            try: P.enrich_agentcore(s); return s
            finally: H.pretty_name=old
        raise SystemExit(op)
    WARN.clear()
    try: out={'out':f()}
    except H.TerravisionError as e: out={'invalid':str(e)}
    except Exception as e: out={'crash':type(e).__name__+': '+str(e)[:80]}
    if 'crash' not in out: out['warnings']=list(WARN)
    return out
def ok(v):
    if isinstance(v,dict): return all(isinstance(k,str) and ok(x) for k,x in v.items())
    if isinstance(v,(list)): return all(ok(x) for x in v)
    return v is None or isinstance(v,(str,int,float,bool))
