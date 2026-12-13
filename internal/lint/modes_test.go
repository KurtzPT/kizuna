package lint

import (
	"go/ast"
	"go/types"
	"testing"
)

const wrongMode = " a file or folder mode other than the full one. Kizuna creates files with 0o666 and folders " +
	"with 0o777, and the UMASK setting takes the bits away, so a narrower literal here overrides what the " +
	"user chose. Use 0o777 for os.Mkdir and os.MkdirAll, 0o666 for os.OpenFile and os.WriteFile. " +
	"A deliberate exception: `//lint:allow modes: <why>` on this line"

// modeArgs: for each function that creates a file or folder, the index of its
// mode argument and the literal it must be.
var modeArgs = map[string]struct {
	arg  int
	want string
}{
	"os.Mkdir": {1, "0o777"}, "os.MkdirAll": {1, "0o777"},
	"os.OpenFile": {2, "0o666"}, "os.WriteFile": {2, "0o666"},
}

// wrongModes: a call of one of modeArgs whose mode is not its literal.
func wrongModes(p *pkg) []string {
	var out []string
	for _, f := range p.files {
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			id := name(call.Fun)
			if id == nil {
				return true
			}
			fn, ok := p.info.Uses[id].(*types.Func)
			if !ok {
				return true
			}
			m, ok := modeArgs[fn.FullName()]
			if !ok || len(call.Args) <= m.arg {
				return true
			}
			if lit, ok := call.Args[m.arg].(*ast.BasicLit); ok && lit.Value == m.want {
				return true
			}
			if !p.allowed("modes", call) {
				out = append(out, p.at(call)+wrongMode)
			}
			return true
		})
	}
	return out
}

// TestRulesCatchModes runs the modes rule on the faulty shapes it exists for,
// and on the right ones.
func TestRulesCatchModes(t *testing.T) {
	for _, c := range []struct {
		name string
		want int
		src  string
	}{
		{"os.MkdirAll 0o755", 1, `func a() error { return os.MkdirAll("d", 0o755) }`},
		{"os.MkdirAll 0o777", 0, `func a() error { return os.MkdirAll("d", 0o777) }`},
		{"os.Mkdir 0o755", 1, `func a() error { return os.Mkdir("d", 0o755) }`},
		{"os.Mkdir 0o777", 0, `func a() error { return os.Mkdir("d", 0o777) }`},
		{"os.WriteFile 0o644", 1, `func a(b []byte) error { return os.WriteFile("s", b, 0o644) }`},
		{"os.WriteFile 0o666", 0, `func a(b []byte) error { return os.WriteFile("s", b, 0o666) }`},
		{"os.OpenFile 0o644", 1, `func a() { f, _ := os.OpenFile("s", os.O_RDONLY, 0o644); f.Close() }`},
		{"os.OpenFile 0o666", 0, `func a() { f, _ := os.OpenFile("s", os.O_RDONLY, 0o666); f.Close() }`},
		{"os.OpenFile through an alias", 1, `func a() { f, _ := osalias.OpenFile("s", os.O_RDONLY, 0o600); f.Close() }`},
		{"a mode in a variable", 1, `func a(m os.FileMode) error { return os.MkdirAll("d", m) }`},
		{"a mode in a constant", 1, `const m = 0o777; func a() error { return os.MkdirAll("d", m) }`},
		{"os.ReadFile", 0, `func a() { os.ReadFile("s") }`},
		{"allowed", 0, `func a() error { return os.MkdirAll("d", 0o700) //lint:allow modes: holds a key
		}`},
		{"allowed without a reason", 1, `func a() error { return os.MkdirAll("d", 0o700) //lint:allow modes:
		}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			const imports = `package x

import (
	"os"
	osalias "os"
)

var _, _ = os.Getpid, osalias.Getpid

`
			m := newModule("linux")
			if err := m.parse("x/x.go", []byte(imports+c.src+"\n")); err != nil {
				t.Fatal(err)
			}
			m.check(t)
			if got := rules["modes"](m.pkgs[modulePath+"/x"]); len(got) != c.want {
				t.Errorf("%d violations, want %d: %q", len(got), c.want, got)
			}
		})
	}
}
