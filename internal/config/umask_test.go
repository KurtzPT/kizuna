package config

import "testing"

func TestParseUmask(t *testing.T) {
	for in, want := range map[string]int{"002": 2, "0022": 0o22, "777": 0o777, "0000": 0, " 027 ": 0o27} {
		if got, err := ParseUmask(in); err != nil || got != want {
			t.Errorf("ParseUmask(%q) = %o, %v; want %o", in, got, err, want)
		}
	}
	for _, in := range []string{"8", "08", "1000", "0778", "abc", "", "22", "00022", "-022", "0o22"} {
		if got, err := ParseUmask(in); err == nil {
			t.Errorf("ParseUmask(%q) = %o; want an error", in, got)
		}
	}
}

// Empty or unset is not set: the inherited umask stays. A bad value is an
// error naming UMASK.
func TestSetUmaskUnsetAndBad(t *testing.T) {
	for _, v := range []string{"", "  "} {
		t.Setenv("UMASK", v)
		if _, set, err := SetUmask(); set || err != nil {
			t.Errorf("UMASK=%q: set %v, err %v; want unset", v, set, err)
		}
	}
	t.Setenv("UMASK", "1000")
	if _, set, err := SetUmask(); set || err == nil {
		t.Errorf("UMASK=1000: set %v, err %v; want an error", set, err)
	}
}
