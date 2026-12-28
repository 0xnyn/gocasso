package ai

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/annot"
	"github.com/0xnyn/gocasso/internal/graph"
)

// FileName is the file that suggestions are saved in.
const FileName = "gocasso.ai.yml"

// FileNames are the names that saved suggestions are found under, the first
// that exists wins. The second is TerraVision's.
func FileNames() []string { return []string{FileName, "terravision.ai.yml"} }

// maxFile is the largest file of suggestions that is read.
const maxFile = 4 << 20

// Save writes the suggestion to FileName in a folder, for later runs without a
// model, and returns the path. TerraVision reads the file too, once it is
// renamed.
func (s Suggestion) Save(dir string) (path string, err error) {
	path = filepath.Join(dir, FileName)
	// Not in place: whoever reads the file meanwhile gets the old one.
	f, err := os.CreateTemp(dir, FileName+".*")
	if err != nil {
		return path, fmt.Errorf("save AI suggestions: %w", err)
	}
	defer func() {
		if err != nil {
			_ = os.Remove(f.Name())
		}
	}()
	_, err = f.Write(s.YAML())
	if err := errors.Join(err, f.Chmod(0o644), f.Close()); err != nil {
		return path, fmt.Errorf("save AI suggestions: %w", err)
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return path, fmt.Errorf("save AI suggestions: %w", err)
	}
	return path, nil
}

// YAML returns the suggestion as an annotation file.
func (s Suggestion) YAML() []byte {
	var b strings.Builder
	b.WriteString("# Suggestions by a language model. Written anew by --ai-annotate; put your own\n" +
		"# annotations in another file, they win over these.\n")
	writeYAML(&b, s.Annotations(), "")
	return []byte(b.String())
}

// plainKey matches node names that need no quotes in YAML. The dot excludes
// words with a meaning, such as yes and null.
var plainKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_-]*)+$`)

// writeYAML writes the shapes that Annotations makes: dicts, lists of dicts and
// texts, and texts.
func writeYAML(b *strings.Builder, d *graph.Dict, indent string) {
	first := true
	for key, v := range d.All() {
		if !first {
			b.WriteString(indent)
		}
		first = false
		if indent != "" && !plainKey.MatchString(key) && !isAttribute(key) {
			key = quote(key)
		}
		b.WriteString(key + ":")
		switch v := v.(type) {
		case *graph.Dict:
			if v.Len() == 0 {
				b.WriteString(" {}\n")
				continue
			}
			b.WriteString("\n" + indent + "  ")
			writeYAML(b, v, indent+"  ")
		case *graph.List:
			b.WriteString("\n")
			for _, item := range v.Items {
				b.WriteString(indent + "  - ")
				if item, ok := item.(*graph.Dict); ok {
					writeYAML(b, item, indent+"    ")
				} else {
					b.WriteString(quote(graph.PyStr(item)) + "\n")
				}
			}
		default:
			b.WriteString(" " + quote(graph.PyStr(v)) + "\n")
		}
	}
}

// isAttribute reports whether a key is one that Annotations itself uses.
func isAttribute(key string) bool {
	switch key {
	case "label", "description", "color", "steps", "resource", "xlabel", "detail", "backend", "model", "timestamp":
		return true
	}
	return false
}

// quote writes a text in double quotes. Go's escapes all mean the same in YAML.
func quote(s string) string { return strconv.Quote(strings.ToValidUTF8(s, "\uFFFD")) }

// Load looks for saved suggestions in the folders, in turn, and returns what of
// them still fits the graph of st. path is "" if there are none. TerraVision
// applies such a file as it is (KW-44).
func Load(st *enrich.State, dirs ...string) (s Suggestion, path string, dropped []Dropped, err error) {
	return load(st, nil, dirs...)
}

// load is Load for a file that may have the names of another view; see [Options].Real.
func load(st *enrich.State, rename func(string) string, dirs ...string) (s Suggestion, path string, dropped []Dropped, err error) {
	for _, dir := range dirs {
		for _, name := range FileNames() {
			path := filepath.Join(dir, name)
			data, err := readFile(path)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return Suggestion{}, path, nil, fmt.Errorf("read saved AI suggestions: %w", err)
			}
			if rename != nil {
				data = []byte(rename(string(data)))
			}
			s, dropped, err := parseFile(data, st)
			if err != nil {
				return Suggestion{}, path, nil, fmt.Errorf("%s: %w", path, err)
			}
			return s, path, dropped, nil
		}
	}
	return Suggestion{}, "", nil, nil
}

func readFile(path string) ([]byte, error) {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err == nil && len(data) > maxFile {
		err = fmt.Errorf("%s is larger than %d bytes", path, maxFile)
	}
	return data, err
}

func parseFile(data []byte, st *enrich.State) (Suggestion, []Dropped, error) {
	scope, err := newScope(st)
	if err != nil {
		return Suggestion{}, nil, err
	}
	v, err := annot.DecodeYAML(data)
	if err != nil {
		return Suggestion{}, nil, err
	}
	if v == nil {
		return Suggestion{}, nil, nil
	}
	d, ok := v.(*graph.Dict)
	if !ok {
		return Suggestion{}, nil, errors.New("not an annotation file")
	}
	c := checker{scope: scope}
	return c.check(c.read(d)), c.dropped, nil
}
