// Package model holds the TLA+ model of AniDB's calls (AniDBCalls.tla) and
// the test that ties it to the Go code it stands for.
package model

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite covered.sum's hashes from today's code, once each changed function was walked against the model")

// TestCovered: every function in covered.sum still has the code the model was
// checked against. A change to one of them fails here, in the pull request
// that makes it, so the model is walked against the change before it merges.
// The hash leaves out comments and formatting.
func TestCovered(t *testing.T) {
	lines, err := readSum("covered.sum")
	if err != nil {
		t.Fatal(err)
	}
	var changed []string
	for i, l := range lines {
		if l.pkg == "" {
			continue
		}
		got, err := funcHash(filepath.Join("..", l.pkg), l.name)
		if err != nil {
			t.Errorf("%s %s: %v (renamed? rename it in covered.sum and the model's comments)", l.pkg, l.name, err)
			continue
		}
		if got != l.hash {
			changed = append(changed, l.pkg+" "+l.name)
			lines[i].hash = got
		}
	}
	if len(changed) == 0 || t.Failed() {
		return
	}
	if *update {
		if err := writeSum("covered.sum", lines); err != nil {
			t.Fatal(err)
		}
		t.Logf("covered.sum updated: %s", strings.Join(changed, ", "))
		return
	}
	t.Errorf("code the AniDB model stands for changed: %s.\n"+
		"Walk each change against model/AniDBCalls.tla and run bash scripts/model.sh\n"+
		"(the anidb-fair-use steps), then: go test ./model -run TestCovered -update",
		strings.Join(changed, ", "))
}

// sumLine is one line of covered.sum: a comment or blank line (pkg empty,
// kept as text), or "<package dir> <func> <hash>", the func written as
// Recv.Name for a method.
type sumLine struct {
	text, pkg, name, hash string
}

func readSum(path string) ([]sumLine, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var lines []sumLine
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		s := sc.Text()
		fields := strings.Fields(s)
		switch {
		case len(fields) == 0 || strings.HasPrefix(fields[0], "#"):
			lines = append(lines, sumLine{text: s})
		case len(fields) == 3:
			lines = append(lines, sumLine{pkg: fields[0], name: fields[1], hash: fields[2]})
		default:
			return nil, fmt.Errorf("%s: want <package dir> <func> <hash>, got %q", path, s)
		}
	}
	return lines, sc.Err()
}

func writeSum(path string, lines []sumLine) error {
	var b strings.Builder
	for _, l := range lines {
		if l.pkg == "" {
			b.WriteString(l.text + "\n")
		} else {
			fmt.Fprintf(&b, "%s %s %s\n", l.pkg, l.name, l.hash)
		}
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

// funcHash hashes the tokens of name (Recv.Name for a method) in the
// package in dir, test files left out: a comment or a line break inside
// it doesn't change the hash.
func funcHash(dir, name string) (string, error) {
	fset := token.NewFileSet()
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return "", err
	}
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return "", err
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || declName(fn) != name {
				continue
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return "", err
			}
			from, to := fset.Position(fn.Pos()).Offset, fset.Position(fn.End()).Offset
			sum := sha256.Sum256(tokens(src[from:to]))
			return hex.EncodeToString(sum[:8]), nil
		}
	}
	return "", fmt.Errorf("not found in %s", dir)
}

// tokens is src's tokens, one per line, comments left out. A semicolon Go
// puts at a line's end is written as one, so a line break matters only
// where it ends a statement.
func tokens(src []byte) []byte {
	fset := token.NewFileSet()
	var sc scanner.Scanner
	sc.Init(fset.AddFile("", -1, len(src)), src, nil, 0)
	var b bytes.Buffer
	for {
		_, tok, lit := sc.Scan()
		if tok == token.EOF {
			return b.Bytes()
		}
		if tok == token.SEMICOLON || lit == "" {
			lit = tok.String()
		}
		b.WriteString(lit + "\n")
	}
}

func declName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return fn.Name.Name
	}
	typ := fn.Recv.List[0].Type
	if star, ok := typ.(*ast.StarExpr); ok {
		typ = star.X
	}
	if id, ok := typ.(*ast.Ident); ok {
		return id.Name + "." + fn.Name.Name
	}
	return fn.Name.Name
}
