package main

import (
	"bytes"
	"io/fs"
	"os"
	"testing"
)

// TestOutputIsCurrent fails if a committed file is not what the generator
// writes now.
func TestOutputIsCurrent(t *testing.T) {
	t.Parallel()
	const root = "../.."
	files, err := generate(root)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range files {
		got, err := fs.ReadFile(os.DirFS(root), name)
		if err != nil {
			t.Error(err)
		} else if !bytes.Equal(got, want) {
			t.Errorf("%s is out of date; run go generate ./internal/rules/...", name)
		}
	}
}
