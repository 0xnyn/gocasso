"""Makes the plans in this folder from the plans of golden cases.

    python3 testdata/overlay/plans/edit.py

No golden case plans a delete or a replacement, so these are golden plans with
edits, in the shape that Terraform 1.13 writes. README.md in the folder above
says what each is for. All values that a deployed resource would have, but a
plan to create it does not know, are made up: "<name>-<index>-<attribute>".
"""

import copy
import json
import pathlib

HERE = pathlib.Path(__file__).parent
GOLDEN = HERE.parent.parent / "golden"


def marked(unknown):
    if isinstance(unknown, dict):
        return any(marked(v) for v in unknown.values())
    if isinstance(unknown, list):
        return any(marked(v) for v in unknown)
    return unknown is True


# Attributes that decide the picture. A made-up value would draw a zone for it.
NOT_MADE_UP = {"availability_zone", "availability_zone_id", "subnet_ids", "subnet_id", "subnets", "zone", "region"}


def made_up(rc, key):
    index = f"-{rc['index']}" if "index" in rc else ""
    return f"{rc['name']}{index}-{key}"


class Plan:
    def __init__(self, case):
        self.doc = json.loads((GOLDEN / case / "plan.json").read_text())
        self.doc.pop("prior_state", None)
        self.doc.pop("planned_values", None)
        self.at = {}
        for rc in self.doc["resource_changes"]:
            self.at[rc["address"]] = rc
            # Take out what TerraVision put into the golden plans.
            change = rc["change"]
            after, unknown = change["after"], change["after_unknown"]
            after.pop("module", None)
            for key, mark in unknown.items():
                if mark is True or (marked(mark) and after.get(key) == mark):
                    after.pop(key, None)
            # All is deployed as planned, until an edit below says otherwise.
            before = copy.deepcopy(after)
            for key, mark in unknown.items():
                if mark is True:
                    before[key] = None if key in NOT_MADE_UP else made_up(rc, key)
            change.update(actions=["no-op"], before=before, after=copy.deepcopy(before),
                          after_unknown={}, before_sensitive={}, after_sensitive={})

    def set(self, address, actions, before=None, after=None, unknown=(), **more):
        rc = self.at[address]
        change = rc["change"]
        change["actions"] = actions
        change["before"].update(before or {})
        if actions == ["create"]:
            change["before"] = None
        if actions == ["delete"]:
            change["after"] = None
        else:
            change["after"].update(after or {})
            for key in unknown:
                change["after"].pop(key, None)
                change["after_unknown"][key] = True
        for key, value in more.items():
            if key in ("action_reason", "previous_address"):
                rc[key] = value
            else:
                change[key] = value

    def write(self, name):
        text = json.dumps(self.doc, separators=(",", ":"))
        (HERE / name).write_text(text + "\n")


def mixed():
    p = Plan("aws/s3-notification-lambda")
    secret = {"environment": [{"variables": {"API_KEY": True}}]}
    p.set("aws_lambda_function.image_processor", ["update"],
          before={"environment": [{"variables": {"API_KEY": "old-key-value-1", "LEVEL": "info"}}]},
          after={"memory_size": 256, "environment": [{"variables": {"API_KEY": "new-key-value-2", "LEVEL": "debug"}}]},
          unknown=["last_modified"], before_sensitive=secret, after_sensitive=secret)
    p.set("aws_s3_bucket.uploads", ["delete", "create"], before={"bucket": "old-uploads-bucket"},
          unknown=["arn", "id"], replace_paths=[["bucket"]], action_reason="replace_because_cannot_update")
    p.set("aws_lambda_permission.allow_s3", ["create", "delete"], before={"statement_id": "OldS3Invoke"},
          unknown=["id"], replace_paths=[["statement_id"]], action_reason="replace_because_cannot_update")
    p.set("aws_s3_bucket_notification.upload_notification", ["create"], unknown=["id", "bucket"])
    p.doc["resource_changes"].append({
        "address": "aws_sqs_queue.retired", "mode": "managed", "type": "aws_sqs_queue", "name": "retired",
        "provider_name": "registry.terraform.io/hashicorp/aws",
        "change": {"actions": ["delete"], "before": {"id": "retired-id", "name": "retired", "delay_seconds": 5},
                   "after": None, "after_unknown": {}, "before_sensitive": {}, "after_sensitive": False},
        "action_reason": "delete_because_no_resource_config"})
    p.write("mixed.json")
    drifted_state(p)


def drifted_state(plan):
    """What is deployed, for the plan of mixed(): its "before", with drift."""
    resources = []

    def add(address, values, sensitive=None):
        kind, name = address.split(".")
        resources.append({"address": address, "mode": "managed", "type": kind, "name": name,
                          "values": values, "sensitive_values": sensitive or {}})

    for address, rc in plan.at.items():
        if rc["change"]["before"] is not None:
            add(address, copy.deepcopy(rc["change"]["before"]), rc["change"]["before_sensitive"])
    by_address = {r["address"]: r["values"] for r in resources}
    by_address["aws_lambda_function.image_processor"]["memory_size"] = 512  # changed by hand
    add("aws_sqs_queue.retired", {"id": "retired-id", "name": "retired"})  # the plan deletes it
    add("aws_dynamodb_table.by_hand", {"id": "by_hand-id"})  # the plan does not know it
    state = {"format_version": "1.0", "terraform_version": "1.13.3", "values": {"root_module": {"resources": resources}}}
    (HERE / "mixed-state.json").write_text(json.dumps(state, separators=(",", ":")) + "\n")


def destroy():
    p = Plan("aws/s3-notification-lambda")
    for address in p.at:
        p.set(address, ["delete"])
    p.write("destroy.json")


def count():
    p = Plan("aws/eks-basic")
    for address in ("aws_subnet.private[1]", "aws_route_table_association.private[1]"):
        p.set(address, ["delete"], action_reason="delete_because_count_index")
    p.set("aws_eks_node_group.main", ["update"], before={"instance_types": ["t3.small"]},
          after={"instance_types": ["t3.medium"]})
    p.set("aws_eip.nat", ["update"], before={"tags": {"Name": "old"}})
    deposed = copy.deepcopy(p.at["aws_nat_gateway.main"])
    deposed["deposed"] = "a1b2c3d4"
    deposed["change"].update(actions=["delete"], after=None)
    p.doc["resource_changes"].append(deposed)
    p.write("count.json")


def merged():
    p = Plan("aws/waf-alb")
    p.set("aws_lb_listener.http", ["update"], before={"port": 8080})
    p.set("aws_lb_target_group.main", ["delete", "create"], before={"port": 8080}, unknown=["arn", "id"],
          replace_paths=[["port"]], action_reason="replace_because_cannot_update")
    p.set("aws_security_group.alb", ["update"], before={"tags": {"Name": "old"}})
    p.set("aws_wafv2_web_acl.alb", ["create"], unknown=["arn", "id"])
    p.write("merged.json")


def foreach():
    p = Plan("gcp/gcp-us10-lb-http")
    m = "module.gce-lb-http."
    p.set(m + 'google_compute_backend_service.default["default"]', ["update"], before={"timeout_sec": 5},
          previous_address=m + 'google_compute_backend_service.default["main"]')
    p.set(m + 'google_compute_health_check.default["default"]', ["delete"], action_reason="delete_because_each_key")
    p.set(m + "google_compute_global_address.default[0]", ["delete", "create"], before={"name": "old-address"},
          unknown=["address", "id"], replace_paths=[["name"]], action_reason="replace_because_cannot_update")
    p.write("foreach.json")


mixed()
destroy()
count()
merged()
foreach()
