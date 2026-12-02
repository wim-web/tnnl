//go:build !darwin && !linux

package input

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestTemplateForcePortableFallback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "template.json")
	if err := MakeInputFile("original", path, true); err != nil {
		t.Fatal(err)
	}
	if err := MakeInputFile("new", path, false); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("create over existing template = %v", err)
	}
	if err := MakeInputFile("new", path, true); err != nil {
		t.Fatalf("replace template = %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "\"new\"\n" {
		t.Fatalf("replacement = %q, %v", got, err)
	}
}
