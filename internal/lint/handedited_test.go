package lint

import (
	"go/ast"
	"go/token"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// noHandEditCheck is the failure for a file users edit by hand whose parser
// isn't run through handedit.Check.
const noHandEditCheck = " names a file users edit by hand in the data folder, and no test of this package " +
	"runs its parser through handedit.Check (internal/handedit): editors add a byte order mark or CRLF, " +
	"and a typo makes a number huge (imdb-custom.conf once hung the daily load on one). Add a test that " +
	"calls handedit.Check with a sample using every kind of line, and the parser. A name that isn't such " +
	"a file: `//lint:allow handedited: <why>` on this line"

// handEditedName: a file name users edit by hand, by the repository's
// convention: <name>.env, <name>.conf, or <name>-custom.<ext>.
var handEditedName = regexp.MustCompile(`^[^/\\]+(\.env|\.conf|-custom\.[a-z]+)$`)

// handEdited: a string constant in the package's code naming such a file,
// in a package none of whose tests calls handedit.Check. It catches
// imdb-custom.conf's parser before it had the test, and passes the env file
// and anime-list-custom.xml with theirs. A name built at run time, or kept in
// a variable, isn't seen.
func handEdited(p *pkg) []string {
	checked := false
	for _, f := range p.tests {
		name := ""
		for _, im := range f.Imports {
			if strings.Trim(im.Path.Value, `"`) == modulePath+"/internal/handedit" {
				name = "handedit"
				if im.Name != nil {
					name = im.Name.Name
				}
			}
		}
		if name == "" {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "Check" {
				if x, ok := sel.X.(*ast.Ident); ok && x.Name == name {
					checked = true
				}
			}
			return !checked
		})
	}
	if checked {
		return nil
	}
	var out []string
	for _, f := range p.files {
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || g.Tok != token.CONST {
				continue
			}
			for _, s := range g.Specs {
				for _, v := range s.(*ast.ValueSpec).Values {
					lit, ok := v.(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						continue
					}
					if name, err := strconv.Unquote(lit.Value); err == nil && handEditedName.MatchString(name) && !p.allowed("handedited", lit) {
						out = append(out, p.at(lit)+" "+strconv.Quote(name)+noHandEditCheck)
					}
				}
			}
		}
	}
	return out
}

// TestRulesCatchHandEdited runs the handedited rule on the faulty shapes it exists
// for, and on the right ones.
func TestRulesCatchHandEdited(t *testing.T) {
	check := func(t *testing.T, want int, src, test string) {
		t.Helper()
		m := newModule("linux")
		if err := m.parse("x/x.go", []byte("package x\n\n"+src+"\n")); err != nil {
			t.Fatal(err)
		}
		if test != "" {
			if err := m.parse("x/x_test.go", []byte("package x\n\n"+test+"\n")); err != nil {
				t.Fatal(err)
			}
		}
		m.check(t)
		if got := rules["handedited"](m.pkgs[modulePath+"/x"]); len(got) != want {
			t.Errorf("%d violations, want %d: %q", len(got), want, got)
		}
	}
	const checked = `import (
	"testing"

	"kizuna/internal/handedit"
)

func TestX(t *testing.T) { handedit.Check(t, nil, func([]byte) any { return nil }) }`
	for _, c := range []struct {
		name, src, test string
		want            int
	}{
		{"a .conf file, no test", `const f = "imdb-custom.conf"`, "", 1},
		{"a -custom file, no test", `const f = "anime-list-custom.xml"`, "", 1},
		{"a .env file, a test that doesn't call Check", `const f = "kizuna.env"`, `import "testing"; func TestX(t *testing.T) {}`, 1},
		{"in a const block", "const (\n\ta = 1\n\tf = \"x.conf\"\n)", "", 1},
		{"checked", `const f = "imdb-custom.conf"`, checked, 0},
		{"checked through an import name", `const f = "x.conf"`, `import (
	"testing"

	he "kizuna/internal/handedit"
)

func TestX(t *testing.T) { he.Check(t, nil, func([]byte) any { return nil }) }`, 0},
		{"a file Kizuna writes", `const f = "crew-photos.json"`, "", 0},
		{"a path, not a name", `const f = "/etc/x.conf"`, "", 0},
		{"a variable", `var f = "x.conf"`, "", 0},
		{"allowed", `const f = "x.conf" //lint:allow handedited: a name in a message`, "", 0},
	} {
		t.Run(c.name, func(t *testing.T) { check(t, c.want, c.src, c.test) })
	}
}
