package graph

import (
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

const repoRoot = "../.."

// readFixture reads a recorded file of tools/parity/pyref below root.
func readFixture(t testing.TB, root, name string) []byte {
	t.Helper()
	packed, err := fs.ReadFile(os.DirFS(root), name)
	if err != nil {
		t.Fatal(err)
	}
	r, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func decodeFixture(t testing.TB, root, name string) *Dict {
	t.Helper()
	return mustDecode(t, readFixture(t, root, name)).(*Dict)
}

func mustDecode(t testing.TB, data []byte) Value {
	t.Helper()
	v, err := DecodeJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func glob(t testing.TB, pattern string, want int) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(repoRoot, pattern))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < want {
		t.Fatalf("%s: %d files, want at least %d", pattern, len(files), want)
	}
	return files
}

func read(t testing.TB, name string) []byte {
	t.Helper()
	data, err := fs.ReadFile(os.DirFS(filepath.Dir(name)), filepath.Base(name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}
