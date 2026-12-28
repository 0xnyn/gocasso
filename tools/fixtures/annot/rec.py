import sys,json,random,copy,gzip,glob,os
from ops import *
from collections import Counter
seed,n,mode,out=int(sys.argv[1]),int(sys.argv[2]),sys.argv[3],sys.argv[4]
r=random.Random(seed)
POOL=['aws_lb.elb','aws_lb.main','aws_alb.elb~1','aws_alb.elb~2','aws_alb.elb~10','aws_nlb.net','aws_lambda_function.api','aws_lambda_function.api_v2','module.a.aws_lambda_function.api','module.a["x.y"].aws_lb.elb[0]~1','aws_lambda_function.f["k.1"]','aws_ecs_service.s[0]','aws_ecs_service.s[1]','aws_fargate.s~1','aws_fargate.s~2','tv_aws_fargate.s','aws_vpc.main','aws_subnet.public~1','aws_subnet.public~2','aws_subnet.private[0]~1','aws_subnet.private[1]~2','aws_iam_role.r','aws_nat_gateway.n','aws_internet_gateway.igw','aws_api_gateway_rest_api.x','aws_route53_zone.z','aws_cloudfront_distribution.c','tv_aws_internet.internet','tv_aws_users.users','aws_ecr_repository.repo','aws_cloudwatch_log_group.logs','aws_rds.db','aws_rds_postgres.db','aws_db_instance.db','module.b.aws_ecs_service.s','aws_eks_cluster.c','aws_efs_mount_target.t[0]~1','aws_efs_mount_target.t[1]~2','aws_group.g','node1','x','aws_bedrockagentcore_agent_runtime.r','aws_bedrockagentcore_gateway.g','external.é']
GEN=['azurerm_public_ip.p','azurerm_dns_zone.z','azurerm_kubernetes_cluster.k','azurerm_virtual_network_gateway.g','google_compute_instance.i','google_dns_managed_zone.z','google_container_cluster.c','google_cloud_run_service.s','google_compute_address.a','azurerm_linux_virtual_machine.v']
WILD=['aws_lambda*','aws_*','*.logs','*','aws_cloudwatch*.logs','aws_subnet.public*','module.a*','aws_alb.elb*','lb*','nothing*']
def typo(s):
    i=r.randrange(len(s)); return r.choice([s[:i]+s[i+1:],s[:i]+r.choice('abcxyz_.')+s[i:],s.upper(),s.split('~')[0],s.split('[')[0]]) or 'q'
def name(p=.15): 
    if r.random()<p: return typo(r.choice(POOL))
    return r.choice(POOL+(GEN if r.random()<.1 else []))
def pat(): return r.choice(WILD) if r.random()<.2 else name()
JUNK=[None,5,0,1.5,True,'str','',[],{},['x'],{'k':1},[1],[None],[[]],{'aws_lb.elb':'l'},'a -> b',{'':1}]
def val(): return r.choice(['v','l é',1,2.5,True,None,'10.0.0.0/24',{'a':[1]},['p','q'],'aws_x.y -> tv_aws_fargate.z','tv_aws_fargate'])
def attrs(): return {r.choice(['label','cidr_block','icon','name','edge_labels'] if r.random()<.9 else ['k']):val() for _ in range(r.randint(0,3))}
def upattrs():
    d=attrs()
    if 'edge_labels' in d and r.random()<.8: d['edge_labels']=[tgt() for _ in range(r.randint(0,3))]
    return d
def tgt(): return {name(.05):r.choice(['lab','L2','',None,3,'x'])} if r.random()<.5 else name(.05)
def link(f): return {pat():[f() for _ in range(r.randint(0,4))] for _ in range(r.randint(0,4))}
def ref():
    m=r.random()
    if m<.5: return name()
    return name(.05)+r.choice([' -> ',' -> ','->','  ->  '])+name(.05)
def flow():
    f={'steps':[{k:v for k,v in dict(resource=ref(),detail='d',xlabel='x').items() if r.random()<.9} for _ in range(r.randint(0,4))]}
    if r.random()<.5: f['color']='#fff'
    if r.random()<.5: f['description']='desc'
    return f
def flows(): return {r.choice(['f','g','a b',"it's"]):flow() for _ in range(r.randint(0,3))}
def ann(p=.45,listadd=.05):
    a={}
    if r.random()<p: a['format']=r.choice(['0.1','0.2',0.3,0.2,'9.9',1,None])
    if r.random()<p: a['title']=r.choice(['T','',None,'tv_aws_fargate.x'])
    if r.random()<p: a['add']={name():r.choice([attrs(),{},None]) for _ in range(r.randint(0,3))} if r.random()>listadd else [name() for _ in range(2)]
    if r.random()<p: a['connect']=link(tgt)
    if r.random()<p: a['disconnect']=link(name)
    if r.random()<p: a['remove']=[pat() for _ in range(r.randint(0,3))]
    if r.random()<p: a['update']={pat():r.choice([upattrs(),upattrs(),None]) for _ in range(r.randint(0,3))}
    if r.random()<p: a['flows']=flows()
    if r.random()<.1: a['fontsize']=r.choice([10,20])
    if r.random()<.2: a['generated_by']=r.choice([{'backend':'b'},{},'x'])
    return a
def breakit(v):
    # replace one random nested value by junk
    spots=[]
    def walk(x):
        if isinstance(x,dict):
            for k in x: spots.append((x,k)); walk(x[k])
        elif isinstance(x,list):
            for i in range(len(x)): spots.append((x,i)); walk(x[i])
    walk(v)
    if spots: c,k=r.choice(spots); c[k]=copy.deepcopy(r.choice(JUNK))
    return v
def mb(v,p=.08): return breakit(v) if r.random()<p else v
def graph():
    ns=r.sample(POOL+(GEN if r.random()<.2 else []),r.randint(1,14))
    return {x:[r.choice(ns) if r.random()<.9 else name() for _ in range(r.choice([0,0,1,2,3]))] for x in ns}
def state():
    g=graph(); m={}
    for x in list(g)+[name() for _ in range(2)]:
        if r.random()<.85: m[x]=r.choice([{}, {'name':r.choice(['n1','agent','tools'])},{'edge_labels':[tgt() for _ in range(r.randint(0,2))]},{'a':1}])
    s=dict(graphdict=g,meta_data=m)
    if r.random()<.5: s['consolidated_into']={name():name() for _ in range(r.randint(0,5))}
    s['provider_detection']={'primary_provider':r.choice(['aws']*6+['azure','gcp'])}
    return s
AR='arn:aws:'
SET=['agent-sessions','alerts','agent-search','n1','1234','jwt','ab',AR+'iam::1:role/agent-role',AR+'iam::1:role/p/agent-role',AR+'sns:eu:1:alerts',AR+'lambda:eu:1:function:agent-search',AR+'kms:eu:1:key/abc',AR+'kms:eu:1:key/zzz',AR+'kms:eu:1:key/yyy','https://proj-tools-x.gateway.bedrock-agentcore.eu.amazonaws.com/mcp','https://q.gateway.bedrock-agentcore.eu/x','proj_chat-1','chat','eu.anthropic.claude-sonnet-4-5-v1:0','amazon.nova-pro-v1:0','anthropic.x','aws.browser.v1','aws.codeinterpreter.v1','docs',AR+'x:y:z:memory/chat-abc',AR+'x:y:z:gateway/tools-1',AR+'x:y:z:runtime/agent-1',None,5,'²³¹','True']
def sv(): return r.choice(SET)
NM=['agent','tools','chat','My Tool-1','helper','Ünï','İx','rules','judge','_','x.y',None,'',7]
def nm(): return r.choice(NM[:9]) if r.random()<.9 else r.choice(NM)
def opt(d): return {k:v for k,v in d.items() if r.random()<.7 or k=='name'}
def many(f,m=3): return [f() for _ in range(r.randint(0,m))]
URL=['https://mcp.example.com/v1/mcp?token=x','http://u:p@Host.Example.ORG:80/a','https://abc.lambda-url.eu.on.aws/','https://{h}/x','ftp://a','x','my s://h','//h/x','https://[::1]:80/','https://[::1/','https://[v1.a]/x','https://a@b@c/','https://','https:///x','  https://pad.com','https://a\tb.com','https://1.2.3.4','https://[1.2.3.4]/','https://x[::1]/','https://[fe80::1%Et]/','https://a\uff0fb/','https://BÜCHER.de','1https://x.com','https://amazonaws.com','http://h#://x','a:b://c',None,5,'https://h?x','https://İ.com','https://[::1]x/','://x','https://%41b/','https://[::ffff:1.2.3.4]/']
def cog(): return {'customJwtAuthorizer':r.choice([{'discoveryUrl':'https://cognito-idp.eu/x'},{'discoveryUrl':'https://o'},None,{}])}
SCH={'openapi.json':json.dumps({'servers':[{'url':'https://api.example.com/v1'}]}),'openapi.yaml':'servers:\n  - url: https://yaml.example.com/v1\n','bad.yaml':'a: [','date.yaml':'info: 2020-01-01\n','none.json':'{"servers":[]}','sub/x.json':'[1]'}
def target(): return opt(dict(name=nm(),targetType=r.choice(['lambdaFunctionArn','lambda','connector','mcpServer','passthrough','openApiSchema','smithyModel','httpRuntime',None]),lambdaFunctionArn=r.choice([{'lambdaArn':sv()},None]),toolDefinitions=[{'name':'t1'},'x',{}],connectorId=r.choice(['web-search','bedrock-knowledge-bases','other',None]),endpoint=r.choice(URL),protocolType=r.choice(['MCP','A2A',None]),schemaSource={'inline':{'path':r.choice(['openapi.json','openapi.yaml','bad.yaml','none.json','sub/x.json','../esc.json','sub/../openapi.json','nope',5,'/etc/hosts'])}},runtime=nm(),outboundAuth=r.choice([{'credentialName':nm()},None])))
def runtime(): return opt(dict(name=nm(),executionRoleArn=sv(),authorizerType='J',authorizerConfiguration=cog(),protocol=r.choice(['MCP','HTTP','A2A']),envVars=many(lambda:opt(dict(name=r.choice(['A','B',None]),value=sv())),6),endpoints={'b':1,'a':2},modelProvider=r.choice(['Bedrock','anthropic','OpenAI','Gemini','openresponses','Foo Bar',None,'',3]),lifecycleConfiguration={'maxLifetime':5},connections=many(lambda:{'to':opt(dict(type=r.choice(['memory','gateway','runtime','browser','codeInterpreter']),arn=sv()))})))
def project(): return opt(dict(runtimes=many(runtime),memories=many(lambda:opt(dict(name=nm(),eventExpiryDuration=3,strategies=[{'type':'S'}],executionRoleArn=sv(),encryptionKeyArn=sv()))),credentials=many(lambda:opt(dict(name=nm(),authorizerType=r.choice(['OAuthX','ApiKey',None])))),policyEngines=many(lambda:opt(dict(name=nm(),policies=[{'name':'p'}],encryptionKeyArn=sv()))),agentCoreGateways=many(lambda:opt(dict(name=nm(),protocolType='MCP',authorizerType='N',executionRoleArn=sv(),authorizerConfiguration=cog(),policyEngineConfiguration={'policyEngineName':nm()},targets=many(target,4))),2),unassignedTargets=many(target,2),mcpRuntimeTools=many(lambda:opt(dict(name=nm(),bindings=[{'runtimeName':nm()}]))),evaluators=many(lambda:opt(dict(name=nm(),level='L',config=opt(dict(llmAsAJudge=opt(dict(model=sv(),modelProvider=r.choice(['Bedrock','OpenAI',None]))),codeBased={'external':{'lambdaArn':sv()}}))))),onlineEvalConfigs=many(lambda:opt(dict(name=nm(),agent=nm(),evaluators=many(nm),samplingRate=5))),knowledgeBases=many(lambda:opt(dict(name=nm(),gateway=nm(),dataSources=many(lambda:opt(dict(type='S3',uri=r.choice(['s3://docs/x','s3://docs','http://x','s3://agent-docs/a/b']))))))),harnesses=many(lambda:dict(name=nm()),1),configBundles=many(lambda:opt(dict(name=nm(),components={'z':1,'a':2},kmsKeyArn=sv())),2)))
PLAN={'aws_iam_role.runtime':{'name':'agent-role'},'aws_lambda_function.search':{'function_name':'agent-search'},'aws_dynamodb_table.s':{'name':'agent-sessions'},'aws_sns_topic.a':{'name':'alerts'},'aws_sqs_queue.a':{'name':'alerts','queue_name':'alerts'},'aws_cognito_user_pool.u':{'name':'users'},'module.m.aws_cognito_user_pool.u2':{'name':'users2'},'aws_s3_bucket.docs':{'bucket':'docs'},'aws_s3_bucket_notification.docs':{'bucket':'docs'},'aws_kms_key.main':{'arn':AR+'kms:eu:1:key/abc'},'aws_bedrockagentcore_memory.main':{'name':'chat'},'module.z.aws_bedrockagentcore_agent_runtime.t':{'agent_runtime_name':'agent','protocol':'a2a'},'aws_x.y':{'name':True},'aws_x.z':None,'aws_x.t':{'name':'True','secret_name':'²³¹'}}
def plan():
    ks=r.sample(list(PLAN),r.randint(0,len(PLAN))); m={k:PLAN[k] for k in ks}
    s=dict(graphdict={k:[] for k in ks},meta_data=copy.deepcopy(m) if r.random()<.9 else {})
    if r.random()<.8: s['original_metadata']=copy.deepcopy(m)
    if r.random()<.5: s['node_list']=list(ks)
    if r.random()<.5: s['hidden']=['aws_s3_bucket_notification']
    if r.random()<.5: s['annotations']=r.choice([{},{'update':{'aws_bedrockagentcore_gateway_target.tools_agent':{'label':'mine'}}},{'title':'x'}])
    return s
def ents():
    s=plan()
    for i,(t,ms) in enumerate({'gateway':[{'protocol_type':r.choice(['MCP','mcp',None,'X'])}],'agent_runtime':[{'protocol':r.choice(['MCP','a2a','AGUI',None,True]),'mcp_tool':r.choice([True,False]),'protocol_configuration':r.choice([[{'server_protocol':'MCP'}],[],None,['x'],'s',[{'server_protocol':None}]])}],'gateway_target':[{'target_configuration':r.choice([[{'mcp':[{'mcp_server':[{'endpoint':r.choice(URL)}]}]}],{'endpoint':None,'x':1},None,'s'])}]}.items()):
        k='aws_bedrockagentcore_%s.n%d'%(t,i); s['graphdict'][k]=[]; s['meta_data'][k]=ms[0]
        if 'original_metadata' in s: s['original_metadata'][k]=ms[0]
    return s
WORDS=lambda: ''.join(r.choice('ab_.é') for _ in range(r.randint(0,30))) if r.random()<.5 else name(.5)
import yaml
def ygraph():
    a={k:v for k,v in ann(.5).items() if k not in('add','remove','disconnect') or r.random()<.05}
    if r.random()<.05: a['other']=1
    if r.random()<.7: a.pop('format',None)
    if r.random()<.7 and 'flows' in a: a['flows']={k:v for k,v in a['flows'].items() if v['steps'] and all(x.get('resource') for x in v['steps'])} or {'f':{'steps':[{'resource':name()}]}}
    if r.random()<.7 and 'update' in a: a['update']={k:v or {'label':'x'} for k,v in a['update'].items()} or {'x':{'k':1}}
    return a
G={
'merge':lambda:dict(ai=mb(ann()),user=r.choice([None,mb(ann())]),cli=r.choice([None,ann()])),
'add_annotations':lambda:dict(state={**state(),'annotations':mb(ann(listadd=.02),.05)}),
'apply_ai':lambda:dict(state={**state(),'annotations':r.choice([{},ann(listadd=0)])},ai=mb(ann(),.05)),
'resolve':lambda:dict(state=state(),annotations=mb(ann(.7))),
'modify':lambda:dict(state=state(),annotations=mb(ann(.6,.02),.15)),
'badges':lambda:dict(flows=mb(flows(),.2)),
'check_flows':lambda:dict(flows=mb(flows(),.4) if r.random()<.95 else r.choice(JUNK)),
'flow_warnings':lambda:dict(flows=mb(flows(),.1),state=dict(graphdict=graph())),
'edge_labels_to_connect':lambda:dict(labels=mb({(ref() if r.random()<.1 else name()+' -> '+name()):'l' for _ in range(r.randint(1,4))},.2)),
'apply_edge_labels':lambda:dict(state=state(),connect=mb(link(tgt),.2)),
'check_updates':lambda:dict(update=mb({name():attrs() or {'a':1} for _ in range(3)},.5),what=r.choice(['update','attributes'])),
'apply_updates':lambda:dict(state=state(),update=mb({pat():upattrs() or {'a':1} for _ in range(r.randint(0,4))},.15)),
'load':lambda:dict(text=yaml.safe_dump(mb(ygraph(),.1),sort_keys=False),state=dict(graphdict=graph())),
'closest':lambda:dict(name=typo(name()),nodes=[name() for _ in range(r.randint(0,12))]),
'ratio':lambda:dict(word=WORDS()*r.choice([1,1,1,9]),against=[WORDS()*r.choice([1,1,1,9]) for _ in range(5)]),
'host':lambda:dict(url=r.choice(URL)),
'inject':lambda:dict(state=plan(),files={'agentcore/agentcore.json':json.dumps(mb(project(),.05)) if r.random()<.98 else r.choice(['{','[]','null']),'../x':''} | SCH),
'enrich':lambda:dict(state=ents()),
}
def cases():
    if mode!='fuzz':
        seen=set()
        for l in open(os.environ['HARVEST']):
            c=json.loads(l); k=json.dumps([c['op'],c['args']])
            if k not in seen: seen.add(k); yield c
        for u in URL: yield dict(op='host',args=dict(url=u))
        for p in sorted(glob.glob(R+'/examples/graphs/*.annotations.yml')):
            g=json.load(open(p.replace('.annotations.yml','.tvg.json')))
            yield dict(op='load',args=dict(text=open(p).read(),state=dict(graphdict=g)))
        yield dict(op='load',args=dict(text=None,state=dict(graphdict={})))
        for t in ['','[]','a','a: [','x: 1','title: T\nfontsize: 3\n','flows: 1','update: {}','format: 7','format: "7"','add: {}\nremove: []','title: \x07']: yield dict(op='load',args=dict(text=t,state=dict(graphdict={})))
    for _ in range(n):
        for op,f in G.items():
            a=f()
            if op=='inject': a['files'].pop('../x',None)
            yield dict(op=op,args=a)
C=Counter()
with (gzip.GzipFile(out,'wb',mtime=0) if out.endswith('gz') else open(out,'wb')) as f:
    for c in cases():
        if not ok(c['args']): continue
        o=run(c['op'],c['args'])
        if not ok(o.get('out')): continue
        if "'NoneType' object has no attribute 'startswith'" in o.get('crash',''): C['skipped: node named ""']+=1; continue
        # a link target that is not a string: a Go graph cannot hold it
        def odd(a):
            c=(a or {}).get('connect') if isinstance(a,dict) else None
            return isinstance(c,dict) and any(not isinstance(t,(str,dict)) for v in c.values() if isinstance(v,(list,dict)) for t in v)
        if 'out' in o and c['op'] in('modify','add_annotations','apply_ai') and any(odd(x) for x in (c['args'].get('annotations'),c['args'].get('ai'),c['args']['state'].get('annotations'))): C['skipped odd',c['op']]+=1; continue
        C[c['op'],[k for k in('out','invalid','crash') if k in o][0]]+=1
        f.write((json.dumps({**c,**o})+'\n').encode())
for k,v in C.items(): print(k,v)
