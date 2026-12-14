package lint

import (
	"fmt"
	"strings"
	"testing"
)

const maxLines = 1000

const tooLong = " lines, over 1,000: move a self-contained part (a type with its methods, one feature's " +
	"functions) into a file of its own in the same package. A deliberate exception: " +
	"`//lint:allow filelength: <why>` on the package line"

func fileLength(p *pkg) []string {
	var out []string
	for _, f := range p.files {
		n := p.fset.File(f.Pos()).LineCount()
		if n > maxLines && !p.allowed("filelength", f.Name) {
			out = append(out, fmt.Sprintf("%s %d%s", p.at(f.Name), n, tooLong))
		}
	}
	return out
}

func TestRulesCatchFileLength(t *testing.T) {
	for _, c := range []struct {
		name, file, pkgLine string
		lines, want         int
	}{
		{"1,001 lines", "x/x.go", "package x", 1001, 1},
		{"1,000 lines", "x/x.go", "package x", 1000, 0},
		{"allowed", "x/x.go", "package x //lint:allow filelength: one generated table", 1001, 0},
		{"allowed without a reason", "x/x.go", "package x //lint:allow filelength:", 1001, 1},
		{"a test file", "x/x_test.go", "package x", 1001, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newModule("linux")
			if err := m.parse(c.file, []byte(c.pkgLine+strings.Repeat("\n", c.lines))); err != nil {
				t.Fatal(err)
			}
			m.check(t)
			got := rules["filelength"](m.pkgs[modulePath+"/x"])
			if len(got) != c.want {
				t.Fatalf("%d violations, want %d: %q", len(got), c.want, got)
			}
			if want := fmt.Sprintf("x/x.go:1: %d%s", c.lines, tooLong); c.want == 1 && got[0] != want {
				t.Errorf("got %q, want %q", got[0], want)
			}
		})
	}
}
