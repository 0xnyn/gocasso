#!/bin/sh
# Records the fixtures of the enrichment steps again, from the pinned reference.
#
#   tools/fixtures/regenerate.sh check [group...]   compare with the committed ones
#   tools/fixtures/regenerate.sh write [group...]   replace them
#
# Groups: annot expand handlers interp pipeline relations shaping; all by
# default. handlers-azure-gcp has a script of its own. The seeds are those the
# committed files were made with; the output is the same every time.
# shellcheck disable=SC2329 # the functions are called by name, at the end
set -eu
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
mode=${1:-}
case $mode in check | write) shift ;; *)
	sed -n '2,10s/^# \{0,1\}//p' "$0" >&2
	exit 2
	;;
esac
steps=$root/internal/enrich/steps
tmp=$(mktemp -d)
touch "$tmp/log"
# Not "group || ...": that would switch off "set -e" inside the function
finish() {
	code=$?
	[ "$code" -eq 0 ] || [ "$failed" -eq 1 ] || cat "$tmp/log" >&2
	rm -rf "$tmp"
	exit "$code"
}
trap finish EXIT
export PYTHONWARNINGS=ignore
run=$here/run
failed=0

# done_with NEW COMMITTED compares or replaces, whatever the compression.
done_with() {
	name=${2#"$root"/}
	case $2 in
	*.gz) gzip -dc "$1" >"$tmp/new" && gzip -dc "$2" >"$tmp/old" ;;
	*) cp "$1" "$tmp/new" && cp "$2" "$tmp/old" ;;
	esac
	if cmp -s "$tmp/new" "$tmp/old"; then
		echo "same     $name"
	elif [ "$mode" = write ]; then
		cp "$1" "$2"
		echo "WRITTEN  $name"
	else
		echo "DIFFERS  $name"
		failed=1
	fi
}

annot() {
	# The calls that the reference's own tests make are part of the inputs.
	export UV_PROJECT_ENVIRONMENT="$root/.tools/oracle-060" PYTHONDONTWRITEBYTECODE=1 HARVEST="$tmp/harvest.jsonl"
	(cd "$root/reference/terravision-0.60" && PYTHONPATH=".:$here/annot" PYTHONHASHSEED=0 \
		uv run --quiet --frozen --project "$root/tools/oracle" --extra ref-060 --with pytest --with pillow \
		python -m pytest -p harvest -p no:cacheprovider -q \
		tests/annotations_unit_test.py tests/test_agentcore.py tests/test_ai_annotations.py \
		tests/test_annotation_merge.py tests/test_annotation_name_resolution.py \
		tests/test_edge_label_targets.py tests/test_flow_badges.py \
		tests/test_graph_annotation_attributes.py tests/test_graph_flows.py) >"$tmp/log"
	"$run" annot/rec.py 1 60 full "$tmp/cases.jsonl.gz" >"$tmp/log"
	"$run" annot/yamlrec.py 1 3000 full "$tmp/yaml.jsonl.gz" >"$tmp/log"
	done_with "$tmp/cases.jsonl.gz" "$steps/annot/testdata/cases.jsonl.gz"
	done_with "$tmp/yaml.jsonl.gz" "$steps/annot/testdata/yaml.jsonl.gz"
}

expand() {
	"$run" expand/edge.py "$tmp/edge.jsonl.gz" >"$tmp/log"
	"$run" expand/gen.py "$tmp/calls.jsonl.gz" 1 1200 >"$tmp/log"
	done_with "$tmp/edge.jsonl.gz" "$steps/expand/testdata/edge.jsonl.gz"
	done_with "$tmp/calls.jsonl.gz" "$steps/expand/testdata/calls.jsonl.gz"
}

handlers() {
	data=$steps/handlers/aws/testdata
	"$run" handlers/hand.py >"$tmp/hand"
	grep -v '"literal_eval"' "$tmp/hand" >"$tmp/cases"
	"$run" handlers/record.py "$tmp/cases" "$tmp/cases.gz" >"$tmp/log"
	done_with "$tmp/cases.gz" "$data/cases.jsonl.gz"
	"$run" handlers/gen.py 5 24 >"$tmp/cases"
	"$run" handlers/record.py "$tmp/cases" "$tmp/random.gz" >"$tmp/log"
	done_with "$tmp/random.gz" "$data/random.jsonl.gz"
	grep '"literal_eval"' "$tmp/hand" >"$tmp/cases"
	"$run" handlers/lit2.py >>"$tmp/cases"
	"$run" handlers/record.py "$tmp/cases" "$tmp/literal.gz" >"$tmp/log" 2>&1
	done_with "$tmp/literal.gz" "$root/internal/graph/testdata/x_handlers_literal.jsonl.gz"
}

interp() {
	mkdir -p "$tmp/interp"
	"$run" interp/gen.py "$tmp/interp" 800 7 >"$tmp/log"
	done_with "$tmp/interp/scenarios.json" "$steps/interp/testdata/scenarios.json"
	done_with "$tmp/interp/random.json.gz" "$steps/interp/testdata/random.json.gz"
}

pipeline() {
	"$run" pipeline/record.py "$tmp/variants.jsonl.gz" >"$tmp/log"
	done_with "$tmp/variants.jsonl.gz" "$steps/pipeline/testdata/variants.jsonl.gz"
}

relations() {
	mkdir -p "$tmp/relations"
	"$run" relations/rerecord.py "$steps/relations/testdata" "$tmp/relations" >"$tmp/log"
	done_with "$tmp/relations/reference.jsonl.gz" "$steps/relations/testdata/reference.jsonl.gz"
	done_with "$tmp/relations/cidr.json" "$steps/relations/testdata/cidr.json"
}

shaping() {
	"$run" shaping/record.py 60 1 "$tmp/shaping.gz" >"$tmp/log"
	done_with "$tmp/shaping.gz" "$steps/shaping/testdata/reference.json.gz"
}

[ $# -gt 0 ] || set -- annot expand handlers interp pipeline relations shaping
for group; do
	case $group in
	annot | expand | handlers | interp | pipeline | relations | shaping) "$group" ;;
	*)
		echo "unknown group $group" >&2
		exit 2
		;;
	esac
done
exit $failed
