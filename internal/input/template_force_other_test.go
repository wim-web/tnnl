//go:build !darwin && !linux

package input

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

const supportsTemplateReplacement = false

func TestTemplateForcePortableFallback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "template.json")
	if err := MakeInputFile("original", path, true); err != nil {
		t.Fatal(err)
	}
	if err := MakeInputFile("new", path, false); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("create over existing template = %v", err)
	}
	if err := MakeInputFile("new", path, true); !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("force on platform without access-control support = %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "\"original\"\n" {
		t.Fatalf("original after refusal = %q, %v", got, err)
	}
}
