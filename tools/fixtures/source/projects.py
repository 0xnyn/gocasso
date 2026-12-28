"""What the reference's read_tfsource makes of whole projects, and for golden
cases what the first two enrichment steps make of that. For the tests of
internal/ingest/source.

    tools/fixtures/run source/projects.py record              # testdata/hcl/projects.jsonl.gz
    tools/fixtures/run source/projects.py live OUT STORE DIR...  # every folder with .tf files below

Nothing is fetched. Every git repository is a copy of STORE/<its name>, or else
of the little module MODULE below; registries answer with the usual GitHub URL.
Folders are listed in the order of names, not of the file system.
"""

import contextlib
import copy
import gzip
import io
import json
import os
import pathlib
import shutil
import sys
import tempfile

ROOT = pathlib.Path.cwd()
REF = ROOT / "reference/terravision-0.60"
OUT = ROOT / "testdata/hcl/projects.jsonl.gz"
HOME = os.path.realpath(tempfile.mkdtemp())
os.environ["HOME"] = HOME
os.environ.pop("TF_DATA_DIR", None)
sys.path.insert(0, str(REF))

from modules import fileparser, gitlibs, interpreter  # noqa: E402

real_listdir = os.listdir
os.listdir = lambda *a: sorted(real_listdir(*a))
CACHE = gitlibs.MODULE_DIR
STORE = None

SUBMODULE = 'variable "name" {\n  default = "sub"\n}\nresource "aws_iam_user" "this" {\n  name = var.name\n}\n'
MODULE = {
    "main.tf": '# The network\nresource "aws_vpc" "this" {\n  cidr_block = var.cidr\n  tags = merge(var.tags, { Name = "${var.name}-vpc" })\n}\n\nmodule "inner" {\n  source = "./modules/inner"\n  name = var.name\n}\nmodule "far" {\n  source = "terraform-aws-modules/far/aws//modules/iam-user"\n  version = "~> 1.0"\n}\n',
    "variables.tf": 'variable "name" { default = "x" }\nvariable "cidr" {\n  type = string\n  default = "10.0.0.0/16"\n}\nvariable "tags" { default = {} }\n',
    "outputs.tf": 'output "vpc_id" { value = aws_vpc.this.id }\nlocals { a = 1 }\n',
    "modules/inner/main.tf": SUBMODULE,
    **{f"modules/{m}/main.tf": SUBMODULE.replace("sub", m) for m in ["iam-user", "iam-role", "iam-policy", "iam-group", "iam-account", "iam-read-only-policy", "notification"]},
}


class Response:
    status_code, reason, headers = 200, "OK", {}

    def __init__(self, body):
        self.body = body

    def json(self):
        return self.body

    def raise_for_status(self):
        pass


def get(url, **_):
    if url.endswith("/.well-known/terraform.json"):
        return Response({"modules.v1": "/v1/modules/"})
    path = url.split("/v1/modules/", 1)[1].split("/")
    if len(path) != 3:
        return Response({})
    return Response({"source": f"https://github.com/{path[0]}/terraform-{path[2]}-{path[1]}"})


def write(root, files):
    for name, content in files.items():
        p = pathlib.Path(root, name)
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_bytes(content.encode())


def clone(url, path, **_):
    name = url.rstrip("/").split("/")[-1].removesuffix(".git")
    if STORE and os.path.isdir(os.path.join(STORE, name)):
        shutil.copytree(os.path.join(STORE, name), path, dirs_exist_ok=True)
    else:
        write(path, MODULE)


gitlibs.requests.get = gitlibs.requests.head = get
gitlibs.git.Repo.clone_from = clone
gitlibs.CloneProgress = lambda: None


def tidy(value, root):
    """JSON with the paths of this machine replaced."""
    text = json.dumps(value)
    for path, name in ((CACHE, "<CACHE>"), (HOME, "<HOME>"), (root, "<ROOT>")):
        text = text.replace(json.dumps(path)[1:-1], name)
    return json.loads(text)


KEYS = ["module_source_dict", "varfile_list", "varfile_values", "annotations", "ai_annotations", "tf_comments", "tf_unattached_comments"]


def run(name, root, args, golden=None):
    """args: source (list), varfile, annotate, cwd, init_dir, data_dir, home (files)."""
    case = {"name": name, "args": args}
    if golden:
        case["golden"] = golden
    for p in (CACHE, os.path.join(HOME, ".terraform")):
        shutil.rmtree(p, ignore_errors=True)
    write(HOME, args.get("home", {}))
    os.makedirs(CACHE)
    fileparser.annotations, fileparser.ai_annotations = {}, {}
    fill = lambda s: s.replace("<ROOT>", root)
    start = os.getcwd()
    log = io.StringIO()
    try:
        os.chdir(os.path.join(root, args.get("cwd", ".")))
        if "data_dir" in args:
            os.environ["TF_DATA_DIR"] = fill(args["data_dir"])
        tfdata = {"terraform_init_dir": fill(args["init_dir"])} if "init_dir" in args else {}
        with contextlib.redirect_stdout(log), contextlib.redirect_stderr(log):
            fileparser.read_tfsource(
                [fill(s) for s in args.get("source", ["<ROOT>"])],
                [fill(v) for v in args.get("varfile", [])],
                fill(args.get("annotate", "")),
                tfdata,
            )
        # In the order of tfdata, without what was not there before.
        source = {k: v for k, v in tfdata.items() if k in KEYS or k.startswith("all_")}
        case["tfdata"] = tidy(source, root)
        case["warnings"] = sum("WARNING" in x or x.startswith("Could not read") for x in log.getvalue().splitlines())
        if golden:
            with contextlib.redirect_stdout(log), contextlib.redirect_stderr(log):
                case["after"] = tidy(downstream(golden, source, root), root)
    except (Exception, SystemExit) as e:
        case["error"] = f"{type(e).__name__}: {e}"[:200]
    finally:
        os.environ.pop("TF_DATA_DIR", None)
        os.chdir(start)
    return case


def downstream(golden, source, root):
    t = json.loads((ROOT / "testdata/golden" / golden / "input.tfdata.json").read_text())
    for key in [k for k in t if k in KEYS or k.startswith("all_")]:
        del t[key]
    t["graphdict"] = copy.deepcopy(t["original_graphdict"])
    t["meta_data"] = copy.deepcopy(t["original_metadata"])
    t["codepath"] = root
    t.update(source)
    interpreter.resolve_all_variables(interpreter.prefix_module_names(t), False, False)
    return {k: t[k] for k in ["graphdict", "meta_data", "variable_map", "variable_list", "all_locals", "all_module", "all_resource"] if k in t}


def in_folder(files, f):
    root = os.path.realpath(tempfile.mkdtemp())
    try:
        write(root, files)
        return f(root)
    finally:
        shutil.rmtree(root)


VPC = 'resource "aws_vpc" "v" { cidr_block = var.cidr }\n'
VAR = 'variable "cidr" { default = "10.0.0.0/8" }\n'


def modules_json(**dirs):
    return json.dumps({"Modules": [{"Key": "", "Source": "", "Dir": "."}] + [{"Key": k, "Source": "x", "Dir": d} for k, d in dirs.items()]})


PROJECTS = {
    "empty": ({"README.md": "x"}, {}),
    "missing-local-module": ({"main.tf": 'module "m" { source = "./gone" }\n'}, {}),
    "module-without-files": ({"main.tf": 'module "m" { source = "./m" }\n', "m/x.json": "{}"}, {}),
    "module-without-source": ({"main.tf": 'module "m" {}\n'}, {}),
    "module-source-expression": ({"main.tf": 'module "m" { source = var.x }\n'}, {}),
    "brace-on-next-line": ({"main.tf": 'resource "a" "b"\n{\n}\n'}, {}),
    "other-files": ({"main.tf": VPC, "a.TF": VAR, "x.tf.json": "{}", "b.tofu": "bad", "main_override.tf": VPC, "sub/x.tf": VPC}, {}),
    "folder-called-tf": ({"main.tf": VPC, "dir.tf/x": ""}, {}),
    "broken-file": ({"bad.tf": "# lost\nresource {", "main.tf": VPC, "number.tf": "locals { a = [for x in y : 1] }\n", "bom.tf": "\ufeff" + VAR}, {}),
    "operator-lines": ({"main.tf": 'locals {\n  a = (b == 1\n    # why\n\n    && c)\n  d = <<EOT\nx\n  && y\nEOT\n}\n', "ok.tf": 'locals {\n  a = b\n    || c\n}\n', "blank.tf": "locals {\n a = b\n\n  || c\n}\n"}, {}),
    "line-ends": ({"main.tf": "# a\r\n# b\r\nresource \"aws_vpc\" \"v\" {\r\n  x = <<EOT\r\n1\r\n2\r\nEOT\r\n}\r\nlocals {}\rlocals { a = 1 }\r"}, {}),
    "comments": (
        {
            "a.tf": '#!shebang\n## Header ##\n\nlocals {\n  # in a local\n  a = 1 # not this\n}\n\n# one\n//two\n   #   three\n#\n\nresource "aws_vpc" "v" {\n  # inside\n}\nresource "aws_vpc" "none" {}\n# first\nresource   "aws_vpc"   "w"{}\n/* block */\n# after\n',
            "b.tf": '# late\nresource "aws_vpc" "w" {}\n# ' + "é" * 600 + '\nresource "aws_x" "long" {}\n# sep\u2028resource "aws_x" "y" {\nlocals { u = "\n# in a string\n" }\n#\u00a0nbsp\u3000\nresource\u00a0"aws_x" "z" {}\n',
            "x.auto.tfvars": "# in tfvars\na = 1\n",
        },
        {},
    ),
    "varfile-defaults": ({"main.tf": VAR + VPC, "vars.tf": 'variable "Two" {}\n'}, {}),
    "varfile-order": (
        {"main.tf": VAR + VPC, "terraform.tfvars": 'cidr = "auto"\nOnly = 1\n', "z.auto.tfvars": 'cidr = "z"\n', "a.auto.tfvars": "ONLY = 2\nnumber = 1.50\n", "terraform.tfvars.bak": "old = true\n", "prod.tfvars": 'cidr = "prod"\nmore = { a = [1, "b"] }\n', "x.AUTO.TFVARS": "upper = 1\n"},
        {"varfile": ["<ROOT>/prod.tfvars"]},
    ),
    "varfile-bad": ({"main.tf": VAR, "bad.tfvars": "a = = 1"}, {"varfile": ["<ROOT>/bad.tfvars", "<ROOT>/gone.tfvars"]}),
    "varfile-relative": ({"p/main.tf": VAR, "p/prod.tfvars": "a = 1"}, {"cwd": "p", "source": ["."], "varfile": ["prod.tfvars"]}),
    "varfile-in-module": ({"main.tf": 'module "m" { source = "./m" }\n', "m/main.tf": VAR, "m/m.auto.tfvars": 'cidr = "m"\n'}, {}),
    "nested-modules": (
        {
            "main.tf": 'module "a" {\n  source = "./modules/a"\n  x = 1\n}\nmodule "b" { source = "./modules/b/" }\nmodule "a2" { source = "./modules/a" }\n',
            "modules/a/main.tf": 'module "c" { source = "../c" }\n' + VPC,
            "modules/b/main.tf": 'module "c" { source = "./../a/../c" }\nmodule "a" { source = "../c" }\n',
            "modules/c/main.tf": VAR + VPC,
            "modules/c/out.tf": 'output "x" { value = 1 }\n',
        },
        {},
    ),
    "relative-source": ({"p/main.tf": 'module "a" { source = "./m" }\n', "p/m/main.tf": VPC}, {"cwd": "p", "source": ["."]}),
    "relative-source-2": ({"p/main.tf": 'module "a" { source = "../m" }\n', "m/main.tf": VPC}, {"source": ["p/"]}),
    "parent-source": ({"p/q/x": "", "p/main.tf": 'module "a" { source = "./m" }\n', "p/m/main.tf": VPC}, {"cwd": "p/q", "source": [".."]}),
    "module-relative-to-cwd": ({"main.tf": 'module "a" { source = "modules/a" }\n', "modules/a/main.tf": VPC}, {"cwd": ".", "source": ["."]}),
    "two-sources": ({"a/main.tf": 'module "m" { source = "./m" }\n', "a/m/main.tf": VAR, "a/terraform.tfvars": "a = 1", "b/main.tf": 'module "n" { source = "../a/m" }\n', "b/terraform.tfvars": "b = 1"}, {"source": ["<ROOT>/a", "<ROOT>/b"]}),
    "remote-modules": ({"main.tf": 'module "vpc" {\n  source = "terraform-aws-modules/vpc/aws"\n  version = "~> 5.0"\n}\nmodule "u" { source = "git::https://github.com/o/r.git//modules/iam-user?ref=v1" }\nmodule "u" { source = "github.com/o/r//modules/iam-role" }\n'}, {}),
    "git-source": ({"x": ""}, {"source": ["https://github.com/o/infra"]}),
    "git-source-subfolder": ({"x": ""}, {"source": ["https://github.com/o/infra//modules/inner"]}),
    "users-modules-json": (
        {"main.tf": 'module "vpc" { source = "o/vpc/aws" }\nmodule "sub" { source = "o/sub/aws//modules/x" }\nmodule "gone" { source = "o/gone/aws" }\n', ".terraform/modules/modules.json": modules_json(vpc=".terraform/modules/vpc", sub=".terraform/modules/sub/modules/x", gone=".terraform/modules/gone"), ".terraform/modules/vpc/main.tf": VPC, ".terraform/modules/sub/modules/x/main.tf": VAR},
        {},
    ),
    "own-modules-json": (
        {"p/main.tf": 'module "vpc" { source = "o/vpc/aws" }\n', "p/.terraform/modules/modules.json": modules_json(vpc="old"), "p/old/main.tf": VAR, "data/modules/modules.json": modules_json(vpc=".terraform/modules/vpc"), "data/modules/vpc/main.tf": VPC},
        {"source": ["<ROOT>/p"], "init_dir": "<ROOT>/data", "data_dir": "<ROOT>/data"},
    ),
    "own-modules-json-empty": (
        {"p/main.tf": 'module "vpc" { source = "o/vpc/aws" }\n', "p/.terraform/modules/modules.json": modules_json(vpc="old"), "p/old/main.tf": VAR, "data/x": ""},
        {"source": ["<ROOT>/p"], "init_dir": "<ROOT>/data", "data_dir": "<ROOT>/data"},
    ),
    "modules-json-in-source": ({"main.tf": 'module "vpc" { source = "o/vpc/aws" }\n', "modules/modules.json": modules_json(vpc=".terraform/v"), "v/main.tf": VPC}, {}),
    "modules-json-broken": ({"main.tf": 'module "vpc" { source = "o/vpc/aws" }\n', ".terraform/modules/modules.json": "{"}, {}),
    "modules-json-nested-name": (
        {"main.tf": 'module "kms" { source = "o/kms/aws" }\nmodule "eks" { source = "./eks" }\n', "eks/main.tf": 'module "kms" { source = "o/other/aws" }\n', ".terraform/modules/modules.json": json.dumps({"Modules": [{"Key": "kms", "Dir": "k1"}, {"Key": "eks", "Dir": "eks"}, {"Key": "eks.kms", "Dir": "k2"}]}), "k1/main.tf": VPC, "k2/main.tf": VAR},
        {},
    ),
    "home-modules": ({"main.tf": 'module "vpc" { source = "o/vpc/aws" }\nmodule "l" { source = "./l" }\n', "l/main.tf": VAR}, {"home": {".terraform/modules/vpc/main.tf": VPC, ".terraform/modules/l/main.tf": VPC}}),
    "annotations": (
        {"main.tf": VPC + 'module "m" { source = "./m" }\n', "terravision.yml": "format: 0.2\ntitle: root\nconnect:\n  aws_vpc.v:\n    - a: b\n", "terravision.ai.yml": "generated_by: { model: x }\nflag: no\n", "m/main.tf": VPC},
        {},
    ),
    "annotations-of-module-win": ({"main.tf": 'module "m" { source = "./m" }\n', "mine.yml": "title: option\n", "terravision.yml": "title: root\n", "m/main.tf": VPC, "m/terravision.yml": "title: module\n", "m/terravision.ai.yml": "a: 1\n"}, {"annotate": "<ROOT>/mine.yml"}),
    "annotations-option": ({"main.tf": VPC, "mine.yml": "title: option\n", "terravision.yml": "title: root\n"}, {"annotate": "<ROOT>/mine.yml"}),
    "annotations-suffix": ({"main.tf": VPC, "A-Terravision.yml": "title: a\n", "old-terravision.yml": "title: old\n", "x-terravision.ai.yml": "a: 1\n", "y.terravision.ai.yml": "a: 2\n", "terravision.yaml": "title: no\n"}, {}),
    "annotations-empty": ({"main.tf": VPC, "terravision.yml": "", "terravision.ai.yml": "# nothing\n"}, {}),
    "annotations-broken": ({"main.tf": VPC, "terravision.yml": "a: [\n"}, {}),
    "annotations-option-gone": ({"main.tf": VPC}, {"annotate": "<ROOT>/gone.yml"}),
    "ai-in-cwd": ({"p/main.tf": VPC, "terravision.ai.yml": "a: cwd\n"}, {"source": ["p"]}),
    "ai-in-cwd-and-source": ({"p/main.tf": VPC, "terravision.ai.yml": "a: cwd\n", "p/terravision.ai.yml": "a: p\n"}, {"source": ["p"]}),
    "ai-in-cwd-broken": ({"p/main.tf": VPC, "terravision.ai.yml": "a: [\n"}, {"source": ["p"]}),
    "all-sections": ({"main.tf": 'terraform {}\nprovider "aws" {}\ndata "a" "b" {}\nresource "a" "b" {}\nlocals {}\nvariable "v" {}\noutput "o" { value = 1 }\ncheck "c" {}\nmoved {\n from = a.b\n to = a.c\n}\nimport {\n to = a.b\n id = "x"\n}\n'}, {}),
}


def texts(root):
    return {str(p.relative_to(root)): p.read_text(encoding="utf8") for p in sorted(root.rglob("*")) if p.is_file() and p.suffix in {".tf", ".tfvars", ".yml", ".json"} and "plan" not in p.name and p.stat().st_size < 200_000}


def record():
    golden = {}
    for f in sorted((ROOT / "testdata/golden").glob("*/*/case.yaml")):
        for line in f.read_text().splitlines():
            if "terraform_source: tests" in line:
                golden[line.split(": ")[1].strip()] = f"{f.parent.parent.name}/{f.parent.name}"
    fixtures = REF / "tests/fixtures"
    roots = sorted({p.parent for p in fixtures.rglob("*.tf") if "/modules/" not in str(p)})
    cases = [{"name": "module", "files": MODULE}]
    for root in roots:
        files = texts(root)
        name = "tests/fixtures/" + str(root.relative_to(fixtures))
        case = in_folder(files, lambda tmp: run(name, tmp, {}, golden.get(name)))
        cases.append(case | {"files": files})
    for name, (files, args) in PROJECTS.items():
        cases.append(in_folder(files, lambda tmp: run(name, tmp, args)) | {"files": files})
    with open(OUT, "wb") as raw, gzip.GzipFile("", "wb", 9, raw, mtime=0) as z:
        for case in cases:
            z.write((json.dumps(case) + "\n").encode())
    missing = set(golden) - {c["name"] for c in cases}
    failed = [c["name"] + ": " + c["error"] for c in cases if "error" in c]
    print(len(cases) - 1, "projects,", len(golden), "golden; not found:", missing, "\nfail:\n ", "\n  ".join(failed))


def live(out, store, *dirs):
    global STORE
    STORE = os.path.realpath(store) if store else None
    folders = sorted({p.parent for d in dirs for p in pathlib.Path(os.path.realpath(d)).rglob("*.tf")})
    with gzip.open(out, "wt", compresslevel=1, encoding="utf8") as z:
        for p in folders:
            z.write(json.dumps(run(str(p), str(p), {}) | {"dir": str(p)}) + "\n")


try:
    record() if sys.argv[1] == "record" else live(*sys.argv[2:])
finally:
    shutil.rmtree(HOME)
