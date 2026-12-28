"""Records what TerraVision's gitlibs makes of module sources, for
internal/ingest/source/getter. Nothing leaves the machine: HTTP answers come
from the table below, and git only notes how it was called.

    tools/fixtures/run source/getter.py
"""

import json
import os
import pathlib
import shutil
import sys
import tempfile

home = tempfile.mkdtemp()
os.environ["HOME"] = home
sys.path.insert(0, str(pathlib.Path("reference/terravision-0.60").resolve()))
from modules import gitlibs  # noqa: E402

gitlibs.click.echo = lambda *a, **k: None
OUT = pathlib.Path("internal/ingest/source/getter/testdata/gitlibs.json")
REG = "https://registry.terraform.io/v1/modules/"
CORP = "https://tf.corp.io/api/v1/"
GH = "https://github.com/"

PUBLIC = {"source": GH + "tam/terraform-aws-vpc", "versions": ["4.0.0", "5.0.0", "5.1.2", "5.1.10", "6.0.0", "7.0.0-beta1"]}
VERSIONS = {"modules": [{"versions": [{"version": v} for v in ["1.0.0", "1.2.0", "2.0.0-rc1"]]}]}

# method and URL -> status, headers, JSON (None: not JSON). Others fail to connect.
WEB = {
    "GET " + REG + "tam/vpc/aws": [200, {}, PUBLIC],
    **{"GET " + REG + "tam/vpc/aws/" + v: [200, {}, {"tag": "v" + v}] for v in PUBLIC["versions"]},
    "GET " + REG + "tam/notag/aws": [200, {}, PUBLIC],
    "GET " + REG + "tam/notag/aws/6.0.0": [200, {}, {}],
    "GET " + REG + "tam/archive/aws": [200, {}, {"source": "https://dl.example.com/m.zip", "versions": []}],
    "GET " + REG + "tam/gone/aws": [404, {}, {"errors": ["Not Found"]}],
    "GET " + REG + "tam/html/aws": [200, {}, None],
    "GET https://tf.corp.io/.well-known/terraform.json": [200, {}, {"modules.v1": "/api/v1/"}],
    "GET https://other.corp.io/.well-known/terraform.json": [200, {}, {"modules.v1": CORP}],
    "GET https://plain.corp.io/.well-known/terraform.json": [200, {}, {"modules.v1": "http://plain.corp.io/v1"}],
    "GET http://plain.corp.io/v1/o/a/aws": [200, {}, {"source": GH + "o/a"}],
    "GET https://empty.corp.io/.well-known/terraform.json": [200, {}, {}],
    "GET https://broken.corp.io/.well-known/terraform.json": [500, {}, {"modules.v1": "/x/"}],
    "GET " + CORP + "o/full/aws": [200, {}, {"source": "https://git.corp.io/o/full.git", "versions": ["1.0.0"]}],
    "GET " + CORP + "o/full/aws/1.0.0": [200, {}, {"tag": "1.0.0"}],
    "GET " + CORP + "o/art/aws": [404, {}, None],
    "GET " + CORP + "o/art/aws/versions": [200, {}, VERSIONS],
    "HEAD " + CORP + "o/art/aws/1.2.0/download": [204, {"X-Terraform-Get": "https://dl.corp.io/art-1.2.0.tgz"}, None],
    "HEAD " + CORP + "o/art/aws/1.0.0/download": [302, {"Location": "https://dl.corp.io/art-1.0.0.zip?sig=1"}, None],
    "GET " + CORP + "o/get/aws": [404, {}, None],
    "GET " + CORP + "o/get/aws/versions": [200, {}, {"versions": ["0.1.0", "0.2.0"]}],
    "GET " + CORP + "o/get/aws/0.2.0/download": [200, {}, {"download_url": "https://dl.corp.io/get.tar.gz"}],
    "GET " + CORP + "o/git/aws": [404, {}, None],
    "GET " + CORP + "o/git/aws/versions": [200, {}, {"versions": ["1.0.0"]}],
    "HEAD " + CORP + "o/git/aws/1.0.0/download": [204, {"X-Terraform-Get": "git::https://git.corp.io/o/git.git?ref=v1"}, None],
    "GET " + CORP + "o/none/aws": [200, {}, {}],
    "GET " + CORP + "o/none/aws/versions": [200, {}, {"versions": []}],
}

SOURCES = """
github.com/o/r
github.com/o/r/
github.com/o/r.git
github.com/o/r/a/b
github.com/o/r//a/b
github.com/o/r//a/b?ref=v1
github.com/o/r?ref=v1
github.com/o/r?ref=v1&depth=1
github.com/o/r?depth=1&ref=v1
github.com/o/r//a//b
https://github.com/o/r
https://github.com/o/r.git
https://github.com/o/r/tree/main
https://github.com/o/r/a/b?ref=v1
https://github.com/o/r//a/b?ref=v1
https://github.com/o/r//a?x=1
http://gitlab.com/o/r//a
bitbucket.org/o/r//a
gitlab.com/g/s/r
https://github.com/o/r/archive/v1.zip
https://github.com/o/r/archive/v1.tar.gz//r-1/sub
git::https://github.com/o/r.git
git::https://github.com/o/r.git?ref=v1
git::https://github.com/o/r.git//a/b
git::https://github.com/o/r.git//a/b?ref=v1
git::https://github.com/o/r.git//a/b/?ref=feature/x
git::https://github.com/o/r.git//a//b?ref=v1
git::https://user@bitbucket.org/o/r.git?ref=v1
git::http://git.example.com/r.git//a
git::ssh://git@github.com/o/r.git
git::ssh://git@github.com/o/r.git//a?ref=v1
git::ssh://git@git.example.com:22/o/r.git//a
git::git@github.com:o/r.git
git::git@github.com/o/r.git//a?ref=v1
git::git@gitlab.com/o/r.git?ref=v1
git@github.com:o/r.git
git@github.com:o/r.git//a
git@github.com:o/r.git//a?ref=v1
git@github.com:o/r.git?ref=v1
git@gitlab.com/o/r.git
git::https://github.com/o/r.git//../x
git::https://github.com/o/r.git//a/../../x
git::https://github.com/o/r.git//./a/../b
git::https://github.com/o/r.git//.
git::https://github.com/o/r.git///etc
git::https://github.com/o/r.git?ref=--upload-pack=x
git::https://github.com/o/r.git?ref=v1 --x
https://dl.example.com/m.zip
https://dl.example.com/m.zip?x=1
https://dl.example.com/m.zip//sub
https://dl.example.com/m.tgz//sub?archive=tgz
http://dl.example.com/m.tar.xz
s3::https://s3.amazonaws.com/b/m.zip
s3::https://s3.amazonaws.com/b/m.zip//sub
gcs::https://www.googleapis.com/storage/v1/b/m.tar.gz//sub
s3::https://s3.amazonaws.com/b/m
dl.example.com/m.zip
tam/vpc/aws
tam/vpc/aws//modules/x
tam/vpc/aws//../x
tam/vpc/aws @5.0.0
tam/vpc/aws @= 5.0.0
tam/vpc/aws @~> 5.0
tam/vpc/aws @~> 5.1.0
tam/vpc/aws @~> 5
tam/vpc/aws @>= 4.0, < 6.0.0
tam/vpc/aws @>= 4.0,<5.1.10
tam/vpc/aws @> 5.1.10
tam/vpc/aws @<= 5.0.0
tam/vpc/aws @!= 7.0.0
tam/vpc/aws @5.0
tam/vpc/aws @~> 9.0
tam/vpc/aws @7.0.0-beta1
tam/vpc/aws @nonsense
tam/vpc/aws//modules/x @~> 5.0
tam/notag/aws @6.0.0
tam/archive/aws
tam/gone/aws
tam/html/aws
tam/unknown/aws
tf.corp.io/o/full/aws
tf.corp.io/o/full/aws @1.0.0
tf.corp.io/o/art/aws
tf.corp.io/o/art/aws @1.0.0
tf.corp.io/o/art/aws @~> 1.1
tf.corp.io/o/art/aws @3.0.0
tf.corp.io/o/get/aws
tf.corp.io/o/none/aws
other.corp.io/o/full/aws
plain.corp.io/o/a/aws
empty.corp.io/o/full/aws
broken.corp.io/o/full/aws
down.corp.io/o/full/aws
tf.corp.io/o/full/aws//sub
tf.corp.io/o/git/aws
git::https://git.corp.internal/o/r.git//a?ref=v1
""".strip().splitlines()

log = {}


class Response:
    def __init__(self, status, headers, body):
        self.status_code, self.reason, self.headers, self.body = status, "status", headers, body

    def json(self):
        if self.body is None:
            raise ValueError("no JSON")
        return self.body

    def raise_for_status(self):
        if self.status_code >= 400:
            raise gitlibs.requests.HTTPError(str(self.status_code))


def request(method):
    def call(url, headers=None, **_):
        if (headers or {}).get("Authorization"):
            log["token_to"] = sorted({*log.get("token_to", []), url.split("/")[2]})
        if f"{method} {url}" not in WEB:
            raise gitlibs.requests.ConnectionError(url)
        return Response(*WEB[f"{method} {url}"])

    return call


def clone(url, path, progress=None, branch=""):
    if "::" in url:  # as GitPython does
        raise gitlibs.git.exc.UnsafeProtocolError(url)
    log.update(clone=url, ref=branch)


def download(url, destination):
    log["download"] = url.split("?")[0]
    os.makedirs(destination)


gitlibs.requests.get, gitlibs.requests.head = request("GET"), request("HEAD")
gitlibs.git.Repo.clone_from = clone
gitlibs._download_and_extract_archive = download
for host in ("tf_corp_io", "other_corp_io", "plain_corp_io"):
    os.environ["TF_TOKEN_" + host] = "secret"

cases = []
for line in SOURCES:
    source, _, version = line.partition(" @")
    log.clear()
    shutil.rmtree(gitlibs.MODULE_DIR, ignore_errors=True)
    os.makedirs(gitlibs.MODULE_DIR)
    case = {"source": source, "version": version}
    try:
        path = gitlibs.clone_files(source, home, "call", version)
        case["path"] = os.path.normpath(os.path.relpath(path, gitlibs.MODULE_DIR))
    except SystemExit:
        case["exit"] = True
        log.pop("clone", None), log.pop("ref", None)
    except Exception as e:
        case["exit"], case["raises"] = True, type(e).__name__
    cases.append(case | log)
shutil.rmtree(home)
OUT.parent.mkdir(parents=True, exist_ok=True)
OUT.write_text(json.dumps({"web": WEB, "cases": cases}, indent=1) + "\n")
print(len(cases), "cases,", sum("exit" in c for c in cases), "of them end the program")
