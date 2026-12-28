def scenarios():
    import test_module_output_resolution as TMO, test_module_calls_metadata as TMC
    out = []
    def add(name, fn, *a, **k): out.append(call(name, fn, *a, **k))
    # interpreter_unit_test.py
    vf = {"all_variable": {"variables.tf": [{"region": {"default": "us-east-1"}}, {"vpc_config": {}}]},
          "varfile_list": ["C:\\Users\\other\\terraform.tfvars"],
          "varfile_values": {"region": "uksouth", "vpc_config": {"cidr": "10.0.0.0/16"}}}
    add("overrides_applied_on_replay", "get_variable_values", vf, True)
    add("overrides_applied_on_normal_run_without_disk_access", "get_variable_values", vf, False)
    old = {k: v for k, v in vf.items() if k != "varfile_values"}
    add("old_dump_without_varfile_values_keeps_defaults", "get_variable_values", old, True)
    nv = {"variable_map": {"main": {"region": "uksouth"}}, "variable_list": {"vpc_config": {"cidr": "10.0.0.0/16"}}}
    add("dict_variable_followed_by_second_var_does_not_crash", "replace_var_values", nv, ["var.vpc_config", "var.region"], [], "var.vpc_config var.region", "main")
    add("single_dict_variable_returns_raw_value", "replace_var_values", nv, ["var.vpc_config"], [], "var.vpc_config", "main")
    add("find_replace_values_with_dict_and_local", "find_replace_values", {**nv, "all_locals": {"main": {"env": "prod"}}}, "var.vpc_config local.env", "main")
    def mv(v): return {"all_output": {"outputs.tf;vpc;": [{"vpc_info": {"value": v}}]}, "module_source_dict": {}, "meta_data": {}}
    for n, v in [("object", {"id": "vpc-123", "cidr": "10.0.0.0/16"}), ("list", ["subnet-1", "subnet-2"]), ("string", "vpc-123")]:
        add(f"{n}_output_value", "handle_module_vars", mv(v), "module.vpc.vpc_info ")
    add("extract_locals_empty", "extract_locals", {})
    add("extract_locals_main_module", "extract_locals", {"all_locals": {"file.tf": [{"var1": "value1"}]}})
    add("extract_locals_with_module", "extract_locals", {"all_locals": {"file.tf;mymodule;": [{"var1": "value1"}]}})
    add("find_replace_values_no_vars", "find_replace_values", {"variable_map": {"main": {}}, "all_locals": {}}, "simple_string", "main")
    add("find_replace_values_with_var", "find_replace_values", {"variable_map": {"main": {"test": "value"}}, "all_locals": {}}, "var.test", "main")
    add("replace_data_values_empty", "replace_data_values", [], "test_value")
    add("replace_data_values_with_match", "replace_data_values", ["data.aws_availability_zones_names"], "${data.aws_availability_zones_names}")
    add("replace_local_values_found", "replace_local_values", {"all_locals": {"main": {"test": "value"}}}, ["local.test"], "local.test", "main")
    add("replace_local_values_not_found", "replace_local_values", {"all_locals": {"main": {}}}, ["local.missing"], "local.missing", "main")
    e = {"node_list": [], "graphdict": {}}
    add("implied_resources_iam_policy", "handle_implied_resources", e, {"aws_iam_policy": {"test": {"policy": ["logs:CreateLogGroup"]}}}, "aws_iam_policy", "test")
    add("implied_resources_other_type", "handle_implied_resources", e, {"aws_s3_bucket": {"test": {}}}, "aws_s3_bucket", "test")
    add("numbered_nodes_basic", "handle_numbered_nodes", {"node_list": ["resource[0]", "resource[1]"]}, "resource[0]", {"resource[0]": {"attr": "value"}})
    add("numbered_nodes_single", "handle_numbered_nodes", {"node_list": ["resource[0]"]}, "resource[0]", {"resource[0]": {"attr": "value"}})
    # interpreter_perf_unit_test.py
    add("normal_local_resolution_unchanged", "find_replace_values", {"all_locals": {"main": {"foo": "bar"}}}, "${local.foo}", "main")
    n = 10
    outputs = [{f"o{i}": {"value": "${var.unset} " + " ".join("${module.m1.o%d}" % j for j in range(n) if j != i)}} for i in range(n)]
    add("deeply_referential_attribute_is_bounded", "handle_metadata_vars", {
        "meta_data": {"aws_thing.x": {"module": "main", "config": " ".join("${module.m1.o%d}" % i for i in range(n))}},
        "all_output": {";m1;/outputs.tf": outputs}, "all_locals": {"main": {}}, "variable_map": {"main": {}}, "module_source_dict": {}})
    # The one above fails to find any output, as names end at the digit. This is what it means to test.
    names = "abcdefgh"
    outputs = [{f"o{i}": {"value": "${var.unset} " + " ".join("${module.m1.o%s}" % j for j in names if j != i)}} for i in names]
    add("deeply_referential_attribute_with_names_that_are_found", "handle_metadata_vars", {
        "meta_data": {"aws_thing.x": {"module": "main", "config": " ".join("${module.m1.o%s}" % i for i in names)}},
        "all_output": {";m1;/outputs.tf": outputs}, "all_locals": {"main": {}}, "variable_map": {"main": {}, "m1": {}}, "variable_list": {}, "module_source_dict": {}})
    # test_module_output_resolution.py
    make = TMO.TestModuleOutputResolutionLocalPaths()._make_tfdata_with_local_module_outputs
    for name, mod in [("keyvault", "keyvault_private_endpoint"), ("resource_group", "sql_server"), ("recoveryservicesvault", "recoveryservicesvault_private_endpoint")]:
        add(f"local_module_{name}_name_resolves", "replace_module_vars", make(), [f"module.{name}.name"], f"module.{name}.name", mod)
    t = make()
    t["all_output"]["/home/user/.terravision/module_cache/some_repo;keyvault;/outputs.tf"] = [{"name": {"description": "The name of the keyvault", "value": "kv-remote-prod"}}]
    del t["all_output"]["/home/user/infra/modules/keyvault/outputs.tf"]; del t["module_source_dict"]["keyvault"]
    add("remote_module_output_still_resolves", "replace_module_vars", t, ["module.keyvault.name"], "module.keyvault.name", "keyvault_private_endpoint")
    t = make(); t["module_source_dict"]["keyvault_extra"] = "/home/user/infra/modules/keyvault_extra"; t["variable_map"]["keyvault_extra"] = {}
    add("no_false_match_on_similar_module_names", "replace_module_vars", t, ["module.keyvault_extra.name"], "module.keyvault_extra.name", "some_consumer")
    t = make(); del t["module_source_dict"]
    add("no_module_source_dict_falls_back_gracefully", "replace_module_vars", t, ["module.keyvault.name"], "module.keyvault.name", "keyvault_private_endpoint")
    add("inject_local_modules", "inject_module_variables", make())
    # test_module_calls_metadata.py
    D, FI = TMC.MODULE_DIR, TMC.MODULE_FILE
    two = TMC._tfdata({"shared": D, "per_team": D})
    add("every_call_of_a_module_folder_gets_its_own_copy", "prefix_module_names", two)
    twice = I.prefix_module_names(copy.deepcopy(two))
    add("running_twice_does_not_duplicate", "prefix_module_names", twice)
    src = {"bucket": D, "bucket_logs": D + "_logs", "inner": D + "/inner"}
    add("most_specific_module_folder", "module_calls_for_file", FI, src)
    add("most_specific_module_folder_inner", "module_calls_for_file", D + "/inner/main.tf", src)
    for node in ['module.per_team["a"].aws_s3_bucket.this', 'module.per_team["a.b"].aws_s3_bucket.this[0]', "module.app[0].module.db.aws_db_instance.this", 'aws_s3_bucket.this["a"]']:
        add("without_module_keys", "without_module_keys", node)
    for node in ['module.per_team["a"].aws_s3_bucket_lifecycle_configuration.rule[0]~1', 'module.per_team["a.b"].aws_s3_bucket.this', 'aws_s3_bucket.this["x.y"]~2', "module.app[0].module.db.aws_db_instance.this[1]"]:
        add("without_own_index_keeps_module_keys", "without_own_index", node)
    lc = 'module.per_team["a"].aws_s3_bucket_lifecycle_configuration.rule[0]'
    add("count_copies_stay_inside_their_resource", "handle_numbered_nodes", {"node_list": [lc, 'module.per_team["a"].aws_s3_bucket.this', 'module.per_team["a"].aws_dynamodb_table.lock', 'module.per_team["b"].aws_s3_bucket.this', 'module.per_team["b"].aws_s3_bucket_lifecycle_configuration.rule[0]']},
        lc, {lc: {"bucket": "${aws_s3_bucket.this.id}", "count": 1}, 'module.per_team["a"].aws_dynamodb_table.lock': {"name": "lock"}})
    # The hacks of appendix A, section 3.4
    def frv(name, text, mod="main", **t):
        add(name, "find_replace_values", {"variable_map": {"main": {}}, "variable_list": {}, "all_locals": {}, "all_output": {}, **t}, text, mod)
    frv("conditional_is_not_evaluated", '${var.on ? "a" : "b"}', variable_map={"main": {"on": True}})
    frv("functions_are_not_evaluated", "${cidrsubnet(var.c,8,1)}", variable_map={"main": {"c": '"10.0.0.0/16"'}})
    frv("module_input_reaches_the_resource", "${var.vpc_id}", "vpc", variable_map={"main": {}, "vpc": {"vpc_id": "${aws_vpc.main.id}"}})
    frv("substring_data", "mydata.example.com")
    frv("substring_local_without_locals_exits", "db.local.example.com")
    frv("name_is_var_name", "${var.name}", "m", variable_map={"main": {"name": "x"}, "m": {"name": "${var.name}"}})
    frv("other_module_by_substring_gives_none", "${var.name}", "a", variable_map={"a": {}, "b": {"name_prefix": "x"}})
    frv("other_modules_value", "${var.name}", "a", variable_map={"a": {}, "b": {"name": "x"}})
    frv("root_variable_with_capitals", "${var.VpcName}", variable_map={"main": {"VpcName": "x"}}, variable_list={"vpcname": "y"})
    frv("availability_zones", "${data.aws_availability_zones.available.names}")
    frv("subnet_ids", "${data.aws_subnet_ids.all.ids}")
    frv("empty_variable_exits", "${var.a}", variable_list={"a": ""})
    frv("aws_resource_in_module", "${module.my-net.aws_vpc.main.id}")
    frv("gcp_resource_in_module", "${module.net.google_compute_network.main.id}")
    add("injection_damages_lists", "inject_module_variables", {"all_module": {"main.tf": [{"m": {"source": "./m", "subnets": ["${aws_subnet.a.id}", "${var.s}"]}}]}, "variable_map": {"main": {"s": "x"}, "m": {}}, "all_output": {}})
    add("tf_var_in_the_environment", "replace_variables", "${var.region}-x", "main.tf", {"region": "a"}, env={"TF_VAR_region": "b"})
    add("value_notfound_exits", "replace_variables", "${var.region}-x", "/a/b/main.tf", {"region": "NOTFOUND"})
    add("value_notfound_and_no_file_name", "replace_variables", "${var.region}-x", 5, {"region": "NOTFOUND"})
    add("splat_over_ids_raises", "handle_module_vars", mv("${aws_subnet.a.*.id}"), "module.vpc.vpc_info.*.id")
    add("index_into_splat", "handle_module_vars", mv("${aws_subnet.a.*.id}"), "${module.vpc.vpc_info[ 1_0 ]}")
    add("index_not_a_number", "handle_module_vars", mv("${aws_subnet.a.*.id}"), "${module.vpc.vpc_info[count.index]}")
    # merge_metadata's joins
    res = lambda *r: {"main.tf": [{t: {n: a}} for t, n, a in r]}
    def merge(name, nodes, resources, **t):
        add(name, "merge_metadata", {"node_list": nodes, "original_metadata": {n: {"module": "main", "id": True, "tags": {}, "size": 0, "off": False} for n in nodes}, "all_resource": resources, "graphdict": {n: [] for n in nodes}, "meta_data": {"old": {}}, **t})
    merge("joined_to_another_name", ["module.a.aws_vpc.x"], res(("aws_vpc", "module.a.aws_vpc.y", {"cidr": "${var.c}"})))
    merge("joined_by_first_key_as_substring", ["aws_vpc.main_b"], res(("aws_vpc", "main", {"cidr": "1"})))
    merge("nested_module_gets_nothing", ["module.a.module.b.aws_vpc.v"], res(("aws_vpc", "v", {"cidr": "1"})))
    merge("count_is_copied_to_instances", ["aws_vpc.v[0]", "aws_vpc.v[1]", "aws_vpc.w"], res(("aws_vpc", "v", {"count": "${var.n}"}), ("aws_vpc", "w", {"count": 0})))
    merge("implied_node_is_visited_too", ["aws_iam_policy.p", "aws_vpc.v"], res(("aws_iam_policy", "p", {"policy": ["logs:x"]}), ("aws_vpc", "v", {}), ("aws_cloudwatch_log_group", "logs", {"a": 1})))
    merge("policy_as_text", ["aws_iam_policy.p"], res(("aws_iam_policy", "p", {"policy": "logs:x"})))
    merge("empty_policy_raises", ["aws_iam_policy.p"], res(("aws_iam_policy", "p", {"policy": ""})))
    merge("no_block_anywhere_keeps_old_metadata", ["aws_vpc.v"], res(("aws_x", "v", {})))
    merge("no_resources", ["aws_vpc.v"], {})
    frv("second_data_source_waits_for_the_next_pass", "${data.aws_ami.a.id} ${data.aws_ami.b.id}")
    frv("unknown_data_source_after_a_known_one", "${data.aws_vpc_ids.a} ${data.aws_ami.b.id}")
    for m in ["a-b", "ab"]:
        frv(f"output_named_like_a_resource_in_{m}", "${module.%s.aws_net}" % m, all_output={f";{m};": [{"aws_net": {"value": "module.x.y"}}]})
    add("scoped_already", "replace_module_vars", {"all_output": {";m;": [{"ids": {"value": "x"}}]}}, ["module.m.ids"], "module.m.module.m.ids", "main")
    frv("module_name_ending_in_module", "${module.my_module.ids}", all_output={";my_module;": [{"ids": {"value": "x"}}], ";my_;": [{"ids": {"value": "y"}}]})
    frv("two_modules_in_one_text", "${module.a.ids} ${module.b.ids}", all_output={";a;": [{"ids": {"value": "x"}}], ";b;": [{"ids": {"value": "y"}}]})
    frv("output_name_with_a_digit", "${module.a.subnet1_id}", all_output={";a;": [{"subnet1_id": {"value": "x"}}, {"subnet": {"value": "wrong"}}]})
    # Data of the wrong shape
    merge("policy_is_a_number", ["aws_iam_policy.p"], res(("aws_iam_policy", "p", {"policy": 5})))
    merge("policy_is_an_object", ["aws_iam_policy.p"], res(("aws_iam_policy", "p", {"policy": {"a": 1}})))
    merge("policy_missing", ["aws_iam_policy.p"], res(("aws_iam_policy", "p", {})))
    merge("policy_list_of_numbers", ["aws_iam_policy.p"], res(("aws_iam_policy", "p", {"policy": [1]})))
    merge("type_without_resources", ["aws_vpc.v"], {"main.tf": [{"aws_vpc": {}}]})
    merge("block_is_a_list", ["aws_vpc.v"], {"main.tf": [{"aws_vpc": ["v"]}]})
    merge("elements_are_texts", ["aws_vpc.v"], {"main.tf": ["x"]})
    add("variable_definition_is_a_list", "get_variable_values", {"all_variable": {"v.tf": [{"a": ["x"]}]}}, True)
    add("variable_definition_is_none", "get_variable_values", {"all_variable": {"v.tf": [{"a": None}]}}, True)
    add("module_source_is_not_a_text", "get_variable_values", {"all_variable": {"v.tf": [{"a": {}}]}, "module_source_dict": {"m": 5}}, True)
    add("no_all_module", "get_variable_values", {"module_source_dict": {"m": "x"}}, True)
    add("variables_with_two_module_folders", "get_variable_values", {"all_variable": {"/p/modules/bucket_logs/v.tf": [{"Name": {"default": "x"}}]}, "module_source_dict": {"a": "/p/modules/bucket", "b": "/p/modules/bucket_logs"}, "all_module": {}}, True)
    add("locals_twice", "extract_locals", {"all_locals": {"main": {"a": 1}}})
    add("locals_twice_with_two_keys", "extract_locals", {"all_locals": {"main": {"a": 1, "b": 2}}})
    add("no_module_attribute", "handle_metadata_vars", {"meta_data": {"aws_x.y": {"a": "var.b"}}})
    add("no_metadata", "handle_metadata_vars", {})
    add("module_without_source", "inject_module_variables", {"all_module": {"f": [{"m": {"a": 1}}]}, "variable_map": {}})
    add("module_not_in_variable_map", "inject_module_variables", {"all_module": {"f": [{"m": {"source": "x", "a": 1}}]}, "variable_map": {}})
    add("whole_run_with_debug", "resolve_all_variables", {"all_variable": {"v.tf": [{"a": {"default": "x"}}]}, "all_module": {}, "node_list": [], "all_resource": {}}, True, True)
    add("resources_without_module_folders", "prefix_module_names", {"all_resource": {"/p/m/a.tf": [{"aws_x": ["y"]}]}, "module_source_dict": {"m": "/p/m"}})
    add("no_resources_at_all", "prefix_module_names", {})
    # plan_resolver.py
    plan = {"configuration": {"root_module": {"module_calls": {"a": {"module": {
        "outputs": {"c": {"expression": {"constant_value": 5}}, "n": {"expression": {"constant_value": None}}, "e": {"expression": {}},
                    "v": {"expression": {"references": ["aws_vpc.v.cidr", "aws_vpc.v"]}}, "z": {"expression": {"references": ["var.z"]}},
                    "short": {"expression": {"references": ["path", "aws_x.y"]}},
                    "loop": {"expression": {"references": ["module.b.loop"]}}, "in": {"expression": {"references": ["module.b.w"]}}},
        "module_calls": {"b": {"module": {"outputs": {"w": {"expression": {"references": ["aws_vpc.w.id"]}}, "loop": {"expression": {"references": ["module.b.loop"]}}}}}}}}}}},
        "planned_values": {"root_module": {"child_modules": [{"address": "module.a", "resources": [{"address": "module.a.aws_vpc.v", "values": {"cidr": None, "arn": None, "name": "nm"}}],
            "child_modules": [{"address": "module.a.module.b", "resources": [{"address": "module.a.module.b.aws_vpc.w", "values": {"id": 7}}]}]}]}}}
    for r in ["module.a.c", "module.a.n", "module.a.e", "module.a.v", "module.a[0].v", "module.a.v[0]", "module.a.z", "module.a.short", "module.a.loop", "module.a.in", "module.a.b.w", "module.x.y", "module.a", "a.b.c"]:
        add("plan " + r, "plan_address", r, plan); add("plan " + r, "plan_value", r, plan)
    for r in ["module.a.tomap", "module.a[0].for[x]", "module.a.vpc", "flatten"]:
        add("function " + r, "is_hcl_function_suffix", r)
    for p in ["", "/", "//", "///a", "//a/b", "a/../..", "/../a", "a/./b//c", "./a", "../a/..", "a/b/", ".", "..", "/a/../..//b"]:
        add("path " + p, "normpath", p); add("path " + p, "parent", p); add("path " + p, "message_path", p)
    for s in ["ABC", "İX", "ΑΣ", "ΑΣ Σ", "ΣΑ", "ΑΣ'Β", "ΑΣ.", "ẞ", "Å", "Ǆ"]:
        add("lower " + s, "lower", s)
    return out
