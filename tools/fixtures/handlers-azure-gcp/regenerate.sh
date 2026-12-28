#!/bin/sh
# Records the fixtures of internal/enrich/steps/handlers/{azure,gcp} and of
# graph.PyInt again, from the pinned reference. Same output every time.
#
#   regenerate.sh              the files in the tree
#   regenerate.sh SEED N DIR   larger random files, DIR/{azure,gcp}.jsonl.gz,
#                              for $GOCASSO_CASES_AZURE and $GOCASSO_CASES_GCP
set -eu
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../../.." && pwd)
export PYTHONWARNINGS=ignore UV_PROJECT_ENVIRONMENT="$root/.tools/oracle-060" PYTHONDONTWRITEBYTECODE=1 PYTHONHASHSEED=0
py() { uv run --quiet --frozen --project "$root/tools/oracle" --extra ref-060 python "$@"; }
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
steps="$root/internal/enrich/steps/handlers"
for p in azure gcp; do
	if [ $# -eq 3 ]; then
		py "$here/gen.py" "$p" "$1" "$2" >"$tmp/cases"
		py "$here/record.py" "$p" "$tmp/cases" "$3/$p.jsonl.gz"
		continue
	fi
	mkdir -p "$steps/$p/testdata"
	py "$here/hand.py" "$p" >"$tmp/cases"
	py "$here/record.py" "$p" "$tmp/cases" "$steps/$p/testdata/cases.jsonl.gz"
	py "$here/gen.py" "$p" 1 "$([ $p = azure ] && echo 40 || echo 50)" >"$tmp/cases"
	py "$here/record.py" "$p" "$tmp/cases" "$steps/$p/testdata/random.jsonl.gz"
done
if [ $# -ne 3 ]; then
	py "$here/ints.py" >"$tmp/cases"
	py "$here/record.py" azure "$tmp/cases" "$root/internal/graph/testdata/x_handlers_int.jsonl.gz"
fi
