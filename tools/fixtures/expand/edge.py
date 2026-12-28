import json,gzip,sys
from gen import run
def S(g,m=None,p="aws",**k):
    return {"graphdict":g,"meta_data":{n:{"module":"main"} for n in g} if m is None else m,"original_metadata":{},"provider_detection":{"primary_provider":p},**k}
def res(t,n,**a): return {"main.tf":[{t:{n:a}}]}
subs=lambda n,*l:{f"aws_subnet.s{i:02d}":list(l) for i in range(n)}
C=[]
def c(id,op,st,*a,max_nodes=None): C.append((id,op,list(a),st,max_nodes))
sg="aws_security_group."
# reference tests
c("suffix/removed-twice","suffix",S({sg+"sg":["aws_instance.web"],"aws_instance.web~1":[],"aws_instance.web~2":[],"aws_instance.web":[]},{n:{"count":2} for n in (sg+"sg","aws_instance.web","aws_instance.web~1","aws_instance.web~2")}),1,sg+"sg")
c("sg/subnets-updated","extend_sg",S({"aws_subnet.private_a":[sg+"ecs_sg"],"aws_subnet.private_b":[sg+"ecs_sg"],sg+"ecs_sg":["aws_fargate.ecs~1"],"aws_fargate.ecs~1":[]}))
c("sg/instances-across-subnets","extend_sg",S({"aws_subnet.a":[sg+"web_sg"],"aws_subnet.b":[sg+"web_sg"],sg+"web_sg":["aws_instance.web~1","aws_instance.web~2"],"aws_instance.web~1":[],"aws_instance.web~2":[]}))
c("sg/shared-without-copies","extend_sg",S({"aws_subnet.a":[sg+"efs"],"aws_subnet.b":[sg+"efs"],sg+"efs":["aws_efs_mount_target.mt","aws_security_group_rule.efs_rule"],"aws_efs_mount_target.mt":[],"aws_security_group_rule.efs_rule":[]}))
c("sg/single-subnet","extend_sg",S({"aws_subnet.a":[sg+"admin_sg"],sg+"admin_sg":["aws_instance.bastion"],"aws_instance.bastion":[]}))
B={f"aws_s3_bucket.b{i}":[] for i in range(3)}
c("limit/runaway","create",S(B,{n:{"count":150} for n in B}),max_nodes=100)
c("limit/at-limit","create",S(B,{n:{"count":2} for n in B}),max_nodes=9)
c("limit/one-over","create",S(B,{n:{"count":2} for n in B}),max_nodes=8)
c("limit/off","create",S(B,{n:{"count":40} for n in B}),max_nodes=0)
c("limit/top-five","create",S({f"aws_s3_bucket.b{i}":[] for i in range(7)},{f"aws_s3_bucket.b{i}":{"count":5+i%3} for i in range(7)}),max_nodes=10)
c("limit/bigint","create",S(B,{n:{"count":"9"*25} for n in B}))
SP={"aws_subnet.a[0]~1":[],"aws_subnet.a[1]~2":[],"aws_subnet.b":[]}
c("refs/splat","count_refs",S(SP),2,"${aws_subnet.a[*].id}")
c("refs/one","count_refs",S(SP),2,["${aws_subnet.b.id}"])
c("refs/other-type","count_refs",S(SP),2,{"subnet_ids":"${aws_subnet.a[*].id}","vpc_id":"${aws_vpc.v.id}"})
APP={f'module.net.aws_subnet.app["{k}"]':[] for k in "abc"}
c("refs/for-expression","count_refs",S(APP),2,"${[for subnet in aws_subnet.app : subnet.id]}")
c("refs/attr-splat","count_refs",S(APP),2,"${aws_subnet.app.*.id}")
CI="module.sandbox.aws_bedrockagentcore_code_interpreter.vpc"
ci={"network_configuration":[{"vpc_config":[{"subnets":"${[for s in aws_subnet.sandbox : s.id]}"}]}]}
Z={CI:[],'module.sandbox.aws_subnet.sandbox["az1"]':[],'module.sandbox.aws_subnet.sandbox["az2"]':[]}
for op in("detect","pipeline"):
    c("zones/module-for-"+op,op,S(Z,all_resource=res("aws_bedrockagentcore_code_interpreter",CI,**ci)))
    c("zones/count-kept-"+op,op,S(Z,{CI:{"count":5}},all_resource=res("aws_bedrockagentcore_code_interpreter",CI,**ci)))
    c("zones/module-node-gone-"+op,op,S({**{k:v for k,v in Z.items() if k!=CI},"module.other.aws_instance.x":[],"aws_instance.y":[]},all_resource=res("aws_bedrockagentcore_code_interpreter",CI,**ci)))
    two=["${aws_subnet.a.id}","${aws_subnet.b.id}"]
    L={"aws_subnet.a":["aws_alb.elb"],"aws_subnet.b":["aws_alb.elb"],"aws_alb.elb":[sg+"web"],"aws_nlb.other":[],sg+"web":[],sg+"web_db":[],"aws_security_group_rule.eb":[],"module.m."+sg+"web":[],"aws_vpc.main":["aws_subnet.a","aws_subnet.b"]}
    c("lb/renamed-and-associated-"+op,op,S(L,all_resource=res("aws_lb","main",subnets=two,security_groups=["${aws_security_group.web.id}"])))
    c("lb/longer-associated-"+op,op,S(L,all_resource=res("aws_lb","main",subnets=two,security_groups=["${aws_security_group.web_db_x.id}"])))
    c("lb/no-metadata-"+op,op,S(L,{},all_resource=res("aws_lb","main",subnets=two)))
    c("lb/metadata-none-"+op,op,S(L,{**{n:{} for n in L},"aws_alb.elb":None},all_resource=res("aws_lb","main",subnets=two)))
    c("azure/zones-"+op,op,S({"azurerm_public_ip.p":[],"azurerm_subnet.s":["azurerm_linux_virtual_machine_scale_set.v"],"azurerm_linux_virtual_machine_scale_set.v":["azurerm_public_ip.p"]},p="azure",all_resource=res("azurerm_linux_virtual_machine_scale_set","v",zones=["1","2\n","a\nb","3",4])))
    c("gcp/quoted-zones-"+op,op,S({"google_compute_instance_group_manager.m":[]},p="gcp",all_resource=res("google_compute_instance_group_manager","m",zones='["a", "b", "c"]',target_pools=['"x" "y"'])))
c("detect/link-exists-once","detect",S({'aws_subnet.p["a"]':["aws_vpc_endpoint.e"],'aws_subnet.p["b"]':[],"aws_vpc_endpoint.e":[]},all_resource=res("aws_vpc_endpoint","e",subnet_ids="${aws_subnet.p[*].id}")))
c("detect/first-trigger-wins","detect",S({"aws_directory_service_directory.d":[]},all_resource=res("aws_directory_service_directory","d",vpc_settings=["${aws_subnet.a.id}","${aws_subnet.b.id}"],connect_settings=["${aws_subnet.a.id}","${aws_subnet.b.id}","${aws_subnet.c.id}"])))
c("detect/block-not-dict","detect",S({},all_resource={"f":["x"]}))
c("detect/attributes-not-dict","detect",S({},all_resource={"f":[{"aws_lb":{"x":[1]}}]}))
c("detect/no-source","detect",S({"aws_lb.x":[]}))
# sg groups
c("sg/dangling-child-fewer-variants","extend_sg",S({**subs(4,sg+"g"),sg+"g":["aws_instance.web","aws_instance.gone"],"aws_instance.web~1":[],"aws_instance.web~2":[]}))
c("sg/longer-name-subnets","extend_sg",S({**subs(2,sg+"web_db"),sg+"web":["aws_instance.a"],sg+"web_db":["aws_instance.b"],"aws_vpc.v":[sg+"web"]}))
c("sg/twelve","extend_sg",S({**subs(12,sg+"g"),sg+"g":[f"aws_instance.w~{i}" for i in range(1,13)]}))
c("sg/gaps","extend_sg",S({**subs(3,sg+"g"),sg+"g":["aws_instance.w~2","aws_instance.w~7","aws_instance.z~7","aws_instance.plain"]}))
c("sg/further-copies","extend_sg",S({"aws_eks.n~1":[sg+"g"],"aws_eks.n~2":[],"aws_eks.n~3":[],"aws_eks.n~10":[],sg+"g":["aws_instance.w~1","aws_instance.w~2","aws_instance.w~3"]}))
c("sg/redundant","extend_sg",S({"aws_subnet.a":[sg+"x",sg+"y",sg+"x"],sg+"x":["aws_instance.i"],sg+"y":["aws_instance.i","aws_instance.j"],"module.m."+sg+"z":["aws_instance.j","aws_instance.j"]}))
# counts
n12={**subs(12,"aws_instance.w"),"aws_instance.w":[]}
c("create/twelve-subnets","create",S(n12,{**{k:{} for k in n12},"aws_instance.w":{"count":12}}))
c("create/fewer-copies-than-subnets","create",S(n12,{**{k:{} for k in n12},"aws_instance.w":{"count":2}}))
for i,v in enumerate([0.5,True,"0",-1,"${var.n}",["a","b"],{"a":1,"b":2}]):
    c(f"create/count-{i}","create",S({"aws_vpc.v":["aws_instance.w"],"aws_instance.w":["aws_ebs_volume.e"],"aws_ebs_volume.e":[]},{"aws_vpc.v":{},"aws_instance.w":{"count":v},"aws_ebs_volume.e":{}}))
for a in("for_each","target_size","min_capacity"):
    c("create/"+a,"create",S({"aws_dynamodb_table.t":[]},{"aws_dynamodb_table.t":{a:3,"desired_count":5}}))
c("create/order-of-attributes","instances",S({}),{"desired_count":5,"max_capacity":10,"min_capacity":2})
c("create/shared-service","create",S({"aws_kms_key.k":[],"module.m.aws_kms_key.k":[],"aws_instance.i":["aws_kms_key.k","module.m.aws_kms_key.k"]},{"aws_kms_key.k":{"count":2},"module.m.aws_kms_key.k":{"count":2},"aws_instance.i":{}}))
c("create/tilde-key","create",S({"aws_lb.elb":['aws_instance.w["a~b"]'],'aws_instance.w["a~b"]':[]}))
c("create/no-metadata-key","create",{k:v for k,v in S({"aws_instance.a":[]}).items() if k!="meta_data"})
K={"aws_vpc.v":["aws_instance.w~1x"],"aws_autoscaling_group.g":["aws_instance.w"],"aws_instance.w":[],"aws_instance.w~1":[],"aws_eip.lost":["aws_instance.w~1"]}
c("create/parent-without-metadata","create",S(K,{"aws_autoscaling_group.g":{"count":2},"aws_instance.w":{}}))
c("create/no-original-metadata","create",{k:v for k,v in S({"aws_autoscaling_group.g":[sg+"s"],sg+"s~1":[]},{"aws_autoscaling_group.g":{"count":1},sg+"s~1":{}}).items() if k!="original_metadata"})
c("singular/three-further","singular",S({"aws_sns_topic.sns":["aws_instance.w~1"],**{f"aws_instance.w~{i}":[] for i in range(1,9)}}))
c("singular/skipped","singular",S({"aws_sns_topic.sns":["aws_eks_node_group.w~1"],"aws_eks_node_group.w~2":[]}))
c("singular/large","singular",S({"aws_sns_topic.sns":["aws_instance.w~900000"],"aws_instance.w~2":[],"aws_instance.w~10":[],"aws_instance.w~01":[]}))
# cleanup
X={"aws_subnet.a":["aws_elasticache.r~1","aws_group.g"],"aws_subnet.b":["aws_elasticache.r~2","aws_lambda_function.f","aws_group.g2"],"aws_elasticache.r~1":["aws_lambda_function.f","aws_lambda_function.free","aws_group.g2","aws_elasticache.r~2","aws_lambda_function.f"],"aws_elasticache.r~2":["aws_lambda_function.f"],"aws_elasticache.r":["aws_lambda_function.f"]}
c("cleanup/other-subnet","cleanup",S(X)); c("cleanup/shared-subnet","cleanup",S({**X,"aws_subnet.b":X["aws_subnet.b"]+["aws_elasticache.r~1"]}))
# needs
def P(v): return S({"aws_vpc.p":["aws_instance.w"],"aws_instance.w":[]},{"aws_vpc.p":v,"aws_instance.w":{"count":2}})
for i,v in enumerate([{},{"count":"2"},{"count":2},{"for_each":{"a":1}},{"max_capacity":0},{"max_capacity":False},{"count":0,"max_capacity":None},{"count":True},{"count":"x","max_capacity":3}]):
    c(f"parents/{i}","parent_count",P(v),"aws_instance.w"); c(f"needs/parent-{i}","needs",P(v),"aws_instance.w","aws_vpc.p")
for r in ("aws_subnet.s",sg+"s","aws_route_table.r","aws_kms_key.k","aws_lambda_function.f","aws_lb.l","aws_ecs_service.e","aws_instance.w~1","aws_eks_cluster.c","module.m."+sg+"s"):
    for cv in (None,2,"0"):
        for par in ({},{"count":2}):
            st=S({"aws_vpc.p":[r],r:[]},{"aws_vpc.p":par,r:{"count":cv,"launch_type":"FARGATE"},"aws_lb.elb":{"count":1}})
            st["original_metadata"]={"aws_vpc.p":par}
            c(f"needs/{r}/{cv}/{len(par)}","needs",st,r,"aws_vpc.p")
for i,m in enumerate([{"compute_config":True},{"compute_config":False},{"compute_config":[]},{"compute_config":1},{"compute_config":[{}]},{"x":{"compute_config":""}},{"a":["compute_config"]},None,"compute_config"]):
    c(f"variant/eks-{i}","variant",S({}),"aws_eks_cluster.c",m)
for i,m in enumerate([{},{"load_balancer_type":True},{"load_balancer_type":' "Network" '},{"load_balancer_type":"${var.x}"},{"load_balancer_type":"other"},{"plan":{"load_balancer_type":"gateway"},"hcl":{"load_balancer_type":"network"}},{"plan":{"load_balancer_type":""},"hcl":{"load_balancer_type":"'network'"}},"network"]):
    for r in("aws_lb.x","module.m.aws_lb.x","aws_lb_listener.x"): c(f"variant/{r}-{i}","variant",S({}),r,m)
c("variant/aurora-first","variant",S({}),"aws_db_instance.d",{"engine":"aurora-mysql"}); c("variant/module","variant",S({}),"module.m.aws_db_instance.d",{"engine":"mysql"})
for i,v in enumerate(["1_0","_1","1_","1__0","+3"," -4 ",'"5"',"٣٤","𝟗𝟟","",None,1e20,1.99,-1.5,10**30,"1"*4300,"1"*4301,"0x10","1.0","- 1"]): c(f"parse/{i}","parse",S({}),v)
with gzip.GzipFile(sys.argv[1],"wb",9,mtime=0) as f:
    for id,op,a,st,m in C:
        b=json.dumps(st); a0=json.dumps(a); st=json.loads(b); r=run(op,a,st,m)
        rec={"id":id,"op":op,"args":json.loads(a0),"max_nodes":m,"in":json.loads(b),**r}
        if "error" not in r:
            rec["changed"]=json.dumps(st)!=b
            if rec["changed"]: rec["graphdict"]=st["graphdict"]; rec["meta_data"]=st["meta_data"]
        else: print(id,r["error"],r["detail"][:90])
        f.write((json.dumps(rec,separators=(",",":"))+"\n").encode())
print(len(C))
