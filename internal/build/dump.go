package build

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/plan"
)

// DumpName is the file that --debug writes, in the working directory.
const DumpName = "tfdata.json"

// dumpMode: even without secrets a plan says much about a system.
const dumpMode fs.FileMode = 0o600

// TFData returns the state as the reference's tfdata dict after ingestion, with
// the keys in the reference's order.
func TFData(st *enrich.State) *graph.Dict {
	d := st.Dict()
	out := &graph.Dict{}
	order := []string{
		"codepath", "workdir", "terraform_init_dir", "plandata", "mockcreds", "tf_resources_created", "tfgraph",
		"graphdict", "meta_data", "all_output", "node_list", "hidden", "annotations", "is_terragrunt",
		"original_graphdict", "original_metadata",
	}
	if d.Has("is_terragrunt") { // tg_initplan builds the dict in another order
		order = []string{
			"codepath", "workdir", "terraform_init_dir", "plandata", "tf_resources_created", "tfgraph", "graphdict",
			"meta_data", "node_list", "annotations", "all_output", "hidden", "is_terragrunt",
			"original_graphdict", "original_metadata",
		}
	}
	for _, key := range order {
		if v, ok := d.Lookup(key); ok {
			out.Set(key, v)
		}
	}
	for key, v := range d.All() {
		out.Set(key, v)
	}
	return out
}

// EncodeDump is the content of tfdata.json as export_tfdata writes it. Sets, of
// which there are none before enrichment, become text, as in the reference.
//
// redact hides the secrets in it (KW-78). If it is nil, the dump has all values
// in clear, as the reference writes it.
func EncodeDump(st *enrich.State, redact plan.Redactor) []byte {
	d := TFData(st)
	if redact != nil {
		d = redact.Redact(d)
	}
	return graph.EncodeJSON(setsToText(d), graph.JSONFormat{Indent: 4})
}

// setsToText is default=str of json.dump: containers are copied only as far as
// needed.
func setsToText(v graph.Value) graph.Value {
	switch v := v.(type) {
	case *graph.Set:
		return graph.Str(graph.PyStr(v))
	case *graph.List:
		out := graph.NewList()
		for _, item := range v.Items {
			out.Append(setsToText(item))
		}
		return out
	case *graph.Dict:
		out := &graph.Dict{}
		for key, item := range v.All() {
			out.Set(key, setsToText(item))
		}
		return out
	default:
		return v
	}
}

// DebugDump writes tfdata.json into a folder, readable by the user alone, and
// returns its path. An existing file is replaced, whatever its mode was.
func DebugDump(st *enrich.State, dir string, redact plan.Redactor) (string, error) {
	path := filepath.Join(dir, DumpName)
	f, err := os.CreateTemp(dir, "."+DumpName+"-*") // has mode 0600
	if err != nil {
		return "", fmt.Errorf("write debug dump: %w", err)
	}
	_, err = f.Write(EncodeDump(st, redact))
	if err == nil {
		err = f.Chmod(dumpMode)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return "", fmt.Errorf("write debug dump: %w", err)
	}
	return path, nil
}
