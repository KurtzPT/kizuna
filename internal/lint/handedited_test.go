package lint

import (
	"go/ast"
	"go/token"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

const noHandEditCheck = " names a file users edit by hand in the data folder (<name>.env, <name>.conf or " +
	"<name>-custom.<ext>), and the tests of this package call handedit.Check fewer times than it names such " +
	"files: editors add a byte order mark or CRLF, and a typo makes a number huge (imdb-custom.conf once hung " +
	"the daily load on one). Add a test that calls handedit.Check with the file's parser and a sample using " +
	"every kind of line. A string that isn't such a file: `//lint:allow handedited: <why>` on this line"

// handEditedName: the repository's naming convention for a file users edit
// by hand. A name has no space, so a message that ends in one isn't one.
var handEditedName = regexp.MustCompile(`^[^/\\\s]+(\.env|\.conf|-custom\.[a-z]+)$`)

// handEdited: the string literals in the package's code (constants, calls,
// anywhere) naming such a file, when its tests name handedit.Check fewer
// times than there are such names. A name built at run time isn't seen.
func handEdited(p *pkg) []string {
	checks := 0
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
					checks++
				}
			}
			return true
		})
	}
	var found []*ast.BasicLit
	names := map[string]bool{}
	for _, f := range p.files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.ImportSpec:
				return false
			case *ast.BasicLit:
				if name, err := strconv.Unquote(n.Value); n.Kind == token.STRING && err == nil &&
					handEditedName.MatchString(name) && !p.allowed("handedited", n) {
					found = append(found, n)
					names[name] = true
				}
			}
			return true
		})
	}
	if checks >= len(names) {
		return nil
	}
	var out []string
	for _, lit := range found {
		out = append(out, p.at(lit)+" "+lit.Value+noHandEditCheck)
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
		{"a const in a function", "func a() string { const f = \"x.conf\"; return f }", "", 1},
		{"a literal in a call", "func a(f func(string)) { f(\"overrides.conf\") }", "", 1},
		{"a variable", `var f = "x.conf"`, "", 1},
		{"two names, one Check", "const (\n\ta = \"a.conf\"\n\tb = \"b-custom.xml\"\n)", checked, 2},
		{"one name twice, one Check", "const a = \"a.conf\"\nfunc b(f func(string)) { f(\"a.conf\") }", checked, 0},
		{"a message ending in a name", `const m = "set in imdb-custom.conf"`, "", 0},
		{"checked", `const f = "imdb-custom.conf"`, checked, 0},
		{"checked through an import name", `const f = "x.conf"`, `import (
	"testing"

	he "kizuna/internal/handedit"
)

func TestX(t *testing.T) { he.Check(t, nil, func([]byte) any { return nil }) }`, 0},
		{"a file Kizuna writes", `const f = "crew-photos.json"`, "", 0},
		{"a path, not a name", `const f = "/etc/x.conf"`, "", 0},
		{"allowed", `const f = "x.conf" //lint:allow handedited: a name in a message`, "", 0},
	} {
		t.Run(c.name, func(t *testing.T) { check(t, c.want, c.src, c.test) })
	}
}
