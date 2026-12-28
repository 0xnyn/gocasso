import sys, json, glob, os
ref, out = sys.argv[1:]
sys.path.insert(0, ref)
from modules import helpers, fileparser
import hcl2, click
click.echo = lambda *a, **k: None
root = "reference/terravision-0.60/tests/fixtures"
res = {}
for f in glob.glob(root + "/**/*.tf", recursive=True):
    try:
        text = open(f, encoding="utf8").read()
        import io
        if hasattr(helpers, "load_hcl"): d = helpers.load_hcl(io.StringIO(text))
        else: d = hcl2.load(io.StringIO(text))
        res[f] = json.loads(json.dumps(d))
    except Exception as e: res[f] = {"_error": repr(e)[:80]}
json.dump(res, open(out, "w"))
print(len(res), sum("_error" in r for r in res.values()))
