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

var update = flag.Bool("update", false, "rewrite covered.sum's hashes from today's code, once each change was walked against the model")

func TestCovered(t *testing.T) {
	lines, err := readSum("covered.sum")
	if err != nil {
		t.Fatal(err)
	}
	pkgs := map[string]map[string]string{}
	var changed []string
	entries := 0
	for i, l := range lines {
		if l.pkg == "" {
			continue
		}
		entries++
		if pkgs[l.pkg] == nil {
			if pkgs[l.pkg], err = declHashes(filepath.Join("..", l.pkg)); err != nil {
				t.Fatal(err)
			}
		}
		got, ok := pkgs[l.pkg][l.name]
		switch {
		case !ok:
			t.Errorf("%s %s: not found (renamed? rename it in covered.sum and the model's comments)", l.pkg, l.name)
		case got == "":
			t.Errorf("%s %s: declared more than once (build tags?), so it can't be hashed", l.pkg, l.name)
		case got != l.hash:
			changed = append(changed, l.pkg+" "+l.name)
			lines[i].hash = got
		}
	}
	if entries == 0 {
		t.Fatal("covered.sum lists nothing")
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
		"Walk each change against model/AniDBCalls.tla and run bash scripts/model.sh,\n"+
		"then: go test ./model -run TestCovered -update",
		strings.Join(changed, ", "))
}

// sumLine is one line of covered.sum: an entry, or (pkg empty) a comment or
// blank line, kept as text so -update rewrites the file around it.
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
			return nil, fmt.Errorf("%s: want <package dir> <name> <hash>, got %q", path, s)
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

// declHashes hashes every top-level declaration of the package in dir, test
// files left out: each func or method (Recv.Name), and each const, var and
// type spec by its name. A name declared twice maps to "".
func declHashes(dir string) (map[string]string, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	hashes := map[string]string{}
	add := func(name string, code []byte) {
		if _, dup := hashes[name]; dup {
			hashes[name] = ""
			return
		}
		sum := sha256.Sum256(tokens(code))
		hashes[name] = hex.EncodeToString(sum[:8])
	}
	fset := token.NewFileSet()
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		f, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		code := func(n ast.Node) []byte {
			return src[fset.Position(n.Pos()).Offset:fset.Position(n.End()).Offset]
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				add(funcName(d), code(d))
			case *ast.GenDecl:
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *ast.TypeSpec:
						add(s.Name.Name, code(s))
					case *ast.ValueSpec:
						for _, n := range s.Names {
							add(n.Name, code(s))
						}
					}
				}
			}
		}
	}
	return hashes, nil
}

// tokens is src's tokens, comments left out. go/scanner gives a semicolon
// it inserted at a line's end the literal "\n" and a written one ";": both
// are hashed as ";".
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

// funcName is fn's name, Recv.Name for a method, generic receivers
// (Memo[K, V]) included.
func funcName(fn *ast.FuncDecl) string {
	if fn.Recv == nil {
		return fn.Name.Name
	}
	typ := fn.Recv.List[0].Type
	for {
		switch t := typ.(type) {
		case *ast.StarExpr:
			typ = t.X
		case *ast.ParenExpr:
			typ = t.X
		case *ast.IndexExpr:
			typ = t.X
		case *ast.IndexListExpr:
			typ = t.X
		case *ast.Ident:
			return t.Name + "." + fn.Name.Name
		default:
			return "?." + fn.Name.Name
		}
	}
}
