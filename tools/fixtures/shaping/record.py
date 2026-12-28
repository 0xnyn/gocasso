"""record.py N SEED OUT: differential cases for internal/enrich/steps/shaping."""
import sys, json, gzip, copy, random, glob, io, contextlib, tempfile
from pathlib import Path
sys.path.insert(0, 'tools/oracle')
import oracle
REF = oracle.DEFAULT_REFERENCE
oracle.import_reference(REF)
import click
from modules import graphmaker, helpers, resource_transformers, config_loader

N, SEED, OUT = int(sys.argv[1]), int(sys.argv[2]), sys.argv[3]
rnd = random.Random(SEED)

class OSet(dict):
    """An insertion-ordered set, so that consolidate_nodes is deterministic."""
    def __init__(self, items=()): super().__init__((i, None) for i in items)
    def add(self, x): self[x] = None

def consolidate(d):
    graphmaker.set = OSet
    try: return graphmaker.consolidate_nodes(d)
    finally: del graphmaker.set

def simplify(d): graphmaker.simplify_graphdict(d); return d

FUNCS = {
    'consolidate': consolidate,
    'variants': graphmaker.handle_variants,
    'repeated': graphmaker.group_repeated_types,
    'annotated': graphmaker.place_annotation_groups,
    'simplify': simplify,
}
def boxed2(d):
    p = helpers._get_provider_config_constants  # noqa
    c = graphmaker._load_config_constants(d)
    first = sorted({helpers.get_no_module_name(n).split('.')[0] for n in d['graphdict']})[:3]
    return resource_transformers.auto_group_by_type(d, first, 3, 2, c['LOGICAL_GROUP_NODES'][0])
FUNCS['boxed2'] = boxed2

COMMON = {'null_resource', 'random_string', 'tv_made_up'}
POOL = {}
for p in ('aws', 'azure', 'gcp'):
    U = p.upper() + '_'
    c = config_loader.load_config(p)
    g = lambda k: list(getattr(c, U + k, []))
    POOL[p] = {
        'box': sorted(set(g('GROUP_NODES'))),
        'logical': g('LOGICAL_GROUP_NODES'),
        'cons': [list(x)[0] for x in g('CONSOLIDATED_NODES')],
        'consname': [list(x.values())[0]['resource_name'] for x in g('CONSOLIDATED_NODES')],
        'var': list(getattr(c, U + 'NODE_VARIANTS')) + ['aws_lb_listener', 'aws_rds_cluster', 'azurerm_virtual_machine_extension'],
        'shared': g('SHARED_SERVICES'),
        'simple': g('SIMPLIFIED_REMOVE_NODES') + g('SIMPLIFIED_GATEWAY_TYPES') + g('SIMPLIFIED_COMPUTE_TYPES') + g('SIMPLIFIED_INTERNET_GATEWAY_TYPES'),
        'plain': {'aws': ['aws_s3_bucket', 'aws_sqs_queue', 'aws_lambda_function', 'aws_instance'],
                  'azure': ['azurerm_app_service', 'azurerm_lb', 'azurerm_storage_account'],
                  'gcp': ['google_storage_bucket', 'google_pubsub_topic', 'google_compute_disk']}[p],
    }
PREFIX = {'aws': 'aws', 'azure': 'azurerm', 'gcp': 'google'}
VALUES = [True, False, None, '', [], {}, 0, 1, 1.5, 'mysql', 'aurora-mysql', 'postgres', 'FARGATE', ['EC2'], 'n1-standard-1', 'n2',
          'linux', 'Windows', 'basic', 'network', ' "Gateway" ', 'application', '${var.t}', 'odd', 'hyperdisk-ml',
          [None, '', {}, {'a': True, 'b': [True]}], [{'enabled': True, 'x': 'paloaltonetworks'}], "it's"]
KEYS = ['engine', 'load_balancer_type', 'type', 'launch_type', 'compute_config', 'tags', 'count', 'plan', 'name', 'publisher']

def meta():
    r = rnd.random()
    if r < .08: return {}
    d = {k: copy.deepcopy(rnd.choice(VALUES)) for k in rnd.sample(KEYS, rnd.randint(1, 4))}
    if rnd.random() < .1: d['plan'] = {'load_balancer_type': rnd.choice(VALUES), 'type': rnd.choice(VALUES)}
    return d

def name(p, focus):
    q = POOL[p]
    if focus == 'cons' and rnd.random() < .1: return rnd.choice(q['consname'])
    kind = rnd.choice(q[focus] if rnd.random() < .6 else q[rnd.choice(['box', 'cons', 'var', 'shared', 'plain', 'simple', 'logical'])])
    if rnd.random() < .04: kind = rnd.choice(sorted(COMMON))
    mod = rnd.choice(['', '', '', '', 'module.m.', 'module.m["x.y"].', 'module.m[0].', 'module.a.module.b[1].', 'module.null_resource.'] if rnd.random() < .5 else [''])
    data = 'data.' if rnd.random() < .03 else ''
    suffix = rnd.choice(['', '', '', '[0]', '[1]', '["k"]', '["a.b"]', '~1', '~2', '[0]~1', '[1]~2', '~x', '["a~3"]'])
    return mod + data + kind + '.' + rnd.choice(['a', 'b', 'this', 'web-1']) + suffix

def state(fn, p):
    focus = {'consolidate': 'cons', 'variants': 'var', 'repeated': 'plain', 'annotated': 'box', 'simplify': 'simple', 'boxed2': 'plain'}[fn]
    nodes = list(dict.fromkeys(name(p, focus) for _ in range(rnd.randint(2, 22))))
    q = POOL[p]
    logical = q['logical'][0]
    provider = p
    if fn == 'repeated':
        for t in rnd.sample(q['plain'], 2):
            nodes += [f'{t}.n{i}' for i in range(rnd.randint(7, 14))]
        rnd.shuffle(nodes)
    if fn in ('annotated', 'repeated', 'boxed2') : nodes += [f'{logical}.g{i}' for i in range(rnd.randint(0, 3))]
    if fn in ('variants', 'simplify') and rnd.random() < .5:
        nodes.insert(rnd.randint(0, len(nodes)), f'{provider}_group.shared_services')
        if fn == 'simplify':
            nodes += [f'{t}.{x}' for t in rnd.sample(q['shared'], 3) for x in ('a["p"]', 'a["q"]', 'b[0]', 'b[1]')]
    if fn in ('annotated',) and rnd.random() < .5: nodes.append(f'{logical}.shared_services')
    nodes = list(dict.fromkeys(nodes))
    targets = nodes + [name(p, focus) for _ in range(3)] + (['null'] if rnd.random() < .05 and fn == 'consolidate' else [])
    density = rnd.choice([1, 2, 5])
    graph = {n: [rnd.choice(targets) for _ in range(rnd.randint(0, density))] for n in nodes}
    if fn != 'consolidate' or rnd.random() < .8:
        graph = {n: list(dict.fromkeys(l)) for n, l in graph.items()}
    for n in nodes:
        if 'shared_services' in n: graph[n] = rnd.sample(targets, min(len(targets), 12))
    md = {n: meta() for n in targets if rnd.random() < .9}
    for n in list(md):
        if rnd.random() < .5: md.setdefault(helpers.without_own_index(n), meta())
    d = {'graphdict': graph, 'meta_data': md, 'original_metadata': {n: meta() for n in targets if rnd.random() < .6},
         'provider_detection': {'primary_provider': p}, 'hidden': rnd.choice([[], {}, [rnd.choice(q['plain'])]])}
    if fn in ('annotated', 'simplify') and rnd.random() < .95:
        groups = [n for n in nodes if n.split('.')[0] == logical] + [f'{logical}.*', f'{logical}.missing', nodes[0]]
        pick = lambda: rnd.sample(groups, rnd.randint(0, len(groups)))
        d['annotations'] = {}
        if rnd.random() < .8: d['annotations']['add'] = rnd.choice([{g: {} for g in pick()}, pick(), None])
        if rnd.random() < .8: d['annotations']['connect'] = {g: graph.get(g, []) for g in pick()}
        if rnd.random() < .3: d['annotations']['update'] = {nodes[0]: {'label': 'x'}, 'aws_iam_role.summary': {'label': 'mine', 'k': 1}}
    return d

def dec(o): return frozenset(o['$set']) if list(o) == ['$set'] else o

def run(fn, d, **extra):
    d.setdefault('annotations', {})
    case = {'function': fn, **extra, 'in': oracle.encode(d)}
    d = json.loads(json.dumps(oracle.encode(d)), object_hook=dec)
    if 'auto_grouped_resources' in d: d['auto_grouped_resources'] = set(d['auto_grouped_resources'])
    # no sharing, as in a loaded state
    said = []
    click.echo = lambda text='', **k: said.append(click.unstyle(str(text)).strip().removeprefix('WARNING: '))
    try: case['out'] = oracle.encode(FUNCS[fn](d))
    except Exception as e: case['raises'] = type(e).__name__
    if said: case['warnings'] = said
    return case

cases = [run(fn, state(fn, rnd.choice(['aws', 'aws', 'azure', 'gcp']))) for fn in FUNCS for _ in range(N)]

# Corpus graphs
golden = []
KEEP = ('auto_grouped_resources', 'graphdict', 'meta_data', 'annotations', 'hidden', 'provider_detection')
def overlay(case, upto):
    s = json.load(open(case + '/input.tfdata.json'))
    for f in sorted(glob.glob(case + '/steps/*.json')):
        if int(Path(f).name[:2]) > upto: break
        x = json.load(open(f), object_hook=dec); s.update(x['state'])
        for k in x['removed']: s.pop(k, None)
    return s
for case in sorted(glob.glob('testdata/golden/*/*/')):
    case = case.rstrip('/')
    for fn, step in (('simplify', 19), ('boxed2', 16), ('consolidate', 6)):
        s = {k: v for k, v in overlay(case, step).items() if k in KEEP}
        r = run(fn, s)
        o = r['out']
        golden.append({'case': '/'.join(case.split('/')[-2:]), 'function': fn, 'graphdict': o['graphdict'], 'annotations': o.get('annotations'),
                       'meta_keys': list(o['meta_data']), 'auto': o.get('auto_grouped_resources')})

# The two replays of test_annotation_groups.py
SFN = 'aws_sfn_state_machine.order_workflow'
L = ['aws_lambda_function.' + x for x in ('notify', 'process', 'validate')]
M = ['azurerm_container_registry.acr', 'azurerm_log_analytics_workspace.aks', 'azurerm_storage_account.aks']
for f, g, m in (('stepfunctions-lambda', 'aws_group.order_workflow', [SFN, *L]), ('azure-aks', 'azurerm_group.platform', M)):
    src = json.load(open(REF / 'tests/json' / f'{f}-tfdata.json'))
    src['annotations'] = {'format': 0.2, 'title': 'Group annotation test', 'add': {g: {}}, 'connect': {g: m}}
    with tempfile.TemporaryDirectory() as tmp:
        p = Path(tmp).resolve() / 'x-tfdata.json'; p.write_text(json.dumps(src))
        res = oracle.run_isolated(oracle.make_job(REF, p))
        s = dict(src)
        for st in res['steps']:
            if st['step'] in (18, '18') or 'place_annotation' in json.dumps(st.get('name', st.get('step', ''))): break
            s.update(st['state'])
        s = {k: v for k, v in s.items() if k in KEEP and k != 'meta_data'} | {'meta_data': {}}
        cases.append(run('annotated', s, name=f))

from collections import Counter
print(Counter((c['function'], c.get('raises', 'ok'), c.get('out') != c['in']) for c in cases))
print(Counter(len(c.get('warnings', [])) for c in cases))
out = {'reference': oracle.describe_reference(REF)['commit'], 'cases': cases, 'golden': golden}
Path(OUT).write_bytes(gzip.compress(json.dumps(out, ensure_ascii=False, separators=(',', ':')).encode(), 9, mtime=0))
