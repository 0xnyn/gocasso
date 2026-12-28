"""Record what the reference makes of the inputs in this folder.

    PYTHONHASHSEED=0 UV_PROJECT_ENVIRONMENT=.tools/oracle-060 uv run --quiet --frozen \
        --project tools/oracle --extra ref-060 python testdata/corrections/record.py [KW-10 ...]

Each <id>/input.json is a small tfdata.json, written by hand. This replays it
through all steps of TerraVision 0.60 and writes the exported graph to
<id>/upstream.json, or {"error": ...} if the reference stops. With "simplified" in
case.json it is the graph of --simplified. One process: each
replay runs in a fork, since the reference keeps state in its modules.
"""

import contextlib
import io
import json
import os
import sys
import tempfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parents[1] / "tools" / "oracle"))
import oracle  # noqa: E402


def replay(cli, case):
    with tempfile.TemporaryDirectory() as scratch:
        os.chdir(scratch)
        source = Path(scratch) / "x-tfdata.json"
        source.write_text((case / "input.json").read_text())
        log = io.StringIO()
        with contextlib.redirect_stdout(log), contextlib.redirect_stderr(log):
            try:
                result = cli.compile_tfdata(str(source), [], "default", True)
                if json.loads((case / "case.json").read_text()).get("simplified"):
                    cli.graphmaker.simplify_graphdict(result)
                result = cli.graphmaker.innermost_listings(result)
            except (Exception, SystemExit) as err:  # noqa: BLE001
                cause = err.__cause__ or err
                result = {"error": f"{type(cause).__name__}: {cause}"}
        os.chdir("/")
    (case / "upstream.json").write_text(json.dumps(result, indent=4, sort_keys=True) + "\n")


def main():
    for name in [n for n in os.environ if n.startswith(("TV_", "TF_VAR_"))]:
        del os.environ[name]
    cli = oracle.import_reference(oracle.DEFAULT_REFERENCE)
    names = sys.argv[1:] or sorted(p.parent.name for p in HERE.glob("*/input.json"))
    failed = False
    for name in names:
        pid = os.fork()
        if pid == 0:
            status = 1
            try:
                replay(cli, HERE / name)
                status = 0
            finally:
                os._exit(status)
        failed |= os.waitpid(pid, 0)[1] != 0
    sys.exit(failed)


if __name__ == "__main__":
    main()
