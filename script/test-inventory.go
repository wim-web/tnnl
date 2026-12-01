//go:build ignore

// Read a successful go test -json run on stdin. Run via test-inventory.sh.
package main

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type row struct {
	kind, path string
	line       int
	value      string
}

// A package directory scopes both a runtime name and its source declaration.
// Internal and external test packages can declare the same function name.
type testFunction struct{ dir, name string }

func goTestFiles() (map[string]string, map[string]bool, error) {
	cmd := exec.Command("go", "list", "-race", "-json=Dir,Root,ImportPath,TestGoFiles,XTestGoFiles", "./...")
	cmd.Stderr = os.Stderr
	listing, err := cmd.Output()
	if err != nil {
		return nil, nil, err
	}
	dirs := make(map[string]string)
	files := make(map[string]bool)
	packages := json.NewDecoder(bytes.NewReader(listing))
	for {
		var pkg struct {
			Dir, Root, ImportPath     string
			TestGoFiles, XTestGoFiles []string
		}
		if err := packages.Decode(&pkg); err == io.EOF {
			return dirs, files, nil
		} else if err != nil {
			return nil, nil, err
		}
		dir, err := filepath.Rel(pkg.Root, pkg.Dir)
		if err != nil {
			return nil, nil, err
		}
		dirs[pkg.ImportPath] = dir
		for _, file := range append(pkg.TestGoFiles, pkg.XTestGoFiles...) {
			files[filepath.Join(dir, file)] = true
		}
	}
}

func goCases(input io.Reader, dirs map[string]string) ([]row, map[testFunction]bool, error) {
	var rows []row
	functions := make(map[testFunction]bool)
	events := json.NewDecoder(input)
	for {
		var event struct{ Action, Package, Test string }
		err := events.Decode(&event)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, err
		}
		if event.Action == "fail" || event.Action == "build-fail" {
			return nil, nil, fmt.Errorf("failed test run for %s", event.Package)
		}
		if event.Test == "" || (event.Action != "pass" && event.Action != "skip") {
			continue
		}
		dir, ok := dirs[event.Package]
		if !ok {
			return nil, nil, fmt.Errorf("unknown test package %q", event.Package)
		}
		name, _, _ := strings.Cut(event.Test, "/")
		functions[testFunction{dir, name}] = false
		rows = append(rows, row{"go-case", dir, 0, event.Test})
	}
	return rows, functions, nil
}

var (
	shellCase     = regexp.MustCompile(`^\s*expect_(?:success|failure)\s+("[^"$\\\x60]+"|'[^']+')(?:\s|$)`)
	rubyCase      = regexp.MustCompile(`^\s*def (test_[A-Za-z0-9_]+)\b`)
	terraformCase = regexp.MustCompile(`^\s*run\s+"([^"]+)"\s*\{`)
	stepName      = regexp.MustCompile(`^\s*- name:\s+(.+)$`)
)

func suiteCases(path string, src []byte) []row {
	var pattern *regexp.Regexp
	var kind, suite string
	switch {
	case strings.HasSuffix(path, "_test.sh"):
		pattern, kind, suite = shellCase, "shell-case", "shell-suite"
	case strings.HasSuffix(path, "_test.rb"):
		pattern, kind, suite = rubyCase, "ruby-case", "ruby-suite"
	case strings.HasSuffix(path, ".tftest.hcl"):
		pattern, kind, suite = terraformCase, "terraform-case", "terraform-suite"
	case strings.HasPrefix(path, ".github/workflows/"):
		pattern, kind = stepName, "ci-step"
	default:
		return nil
	}
	var rows []row
	if suite != "" {
		rows = append(rows, row{suite, path, 0, filepath.Base(path)})
	}
	for i, line := range bytes.Split(src, []byte("\n")) {
		if match := pattern.FindSubmatch(line); match != nil {
			name := string(match[1])
			if kind == "shell-case" {
				name = name[1 : len(name)-1]
			}
			rows = append(rows, row{kind, path, i + 1, name})
		}
	}
	return rows
}

func inventory() ([]row, error) {
	dirs, testFiles, err := goTestFiles()
	if err != nil {
		return nil, err
	}
	rows, functions, err := goCases(os.Stdin, dirs)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command("git", "ls-files", "--cached", "--others", "--exclude-standard",
		"-z", "--", "*.go", "script/*.sh", "script/*.rb", ".github/workflows/*.yml",
		"terraform/*.tf", "terraform/tests/*.tftest.hcl")
	cmd.Stderr = os.Stderr
	files, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	for _, path := range strings.Split(string(files), "\x00") {
		if path == "" {
			continue
		}
		src, err := os.ReadFile(path)
		if os.IsNotExist(err) { // An unstaged deletion still appears in the index.
			continue
		}
		if err != nil {
			return nil, err
		}
		rows = append(rows, row{"sha256", path, 0, fmt.Sprintf("%x", sha256.Sum256(src))})
		if testFiles[path] {
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
			if err != nil {
				return nil, err
			}
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Recv != nil {
					continue
				}
				key := testFunction{filepath.Dir(path), fn.Name.Name}
				if _, ran := functions[key]; ran {
					rows = append(rows, row{"go-declaration", path, fset.PositionFor(fn.Pos(), false).Line, fn.Name.Name})
					functions[key] = true
				}
			}
		} else {
			rows = append(rows, suiteCases(path, src)...)
		}
	}
	for fn, found := range functions {
		if !found {
			return nil, fmt.Errorf("no test declaration for %s in %s", fn.name, fn.dir)
		}
	}
	slices.SortFunc(rows, func(a, b row) int {
		return cmp.Or(strings.Compare(a.kind, b.kind), strings.Compare(a.path, b.path),
			cmp.Compare(a.line, b.line), strings.Compare(a.value, b.value))
	})
	return rows, nil
}

func run() error {
	rows, err := inventory()
	if err != nil {
		return err
	}
	w := csv.NewWriter(os.Stdout)
	if err := w.Write([]string{"kind", "path", "line", "name_or_sha256"}); err != nil {
		return err
	}
	for _, r := range rows {
		line := ""
		if r.line != 0 {
			line = strconv.Itoa(r.line)
		}
		if err := w.Write([]string{r.kind, r.path, line, r.value}); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
