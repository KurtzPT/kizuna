package config

import (
	"strings"
	"testing"
)

func TestParseUmask(t *testing.T) {
	for in, want := range map[string]int{"002": 2, "0022": 0o22, "0000": 0, " 027 ": 0o27, "077": 0o77} {
		if got, err := parseUmask(in); err != nil || got != want {
			t.Errorf("parseUmask(%q) = %o, %v; want %o", in, got, err, want)
		}
	}
	for _, in := range []string{"8", "08", "1000", "0778", "abc", "", "22", "00022", "-022", "0o22", "777", "0777", "775", "664", "400", "100"} {
		if got, err := parseUmask(in); err == nil {
			t.Errorf("parseUmask(%q) = %o; want an error", in, got)
		}
	}
}

func TestUmask(t *testing.T) {
	for _, v := range []string{"", "  "} {
		t.Setenv("UMASK", v)
		if _, set, err := Umask(); set || err != nil {
			t.Errorf("UMASK=%q: set %v, err %v; want unset", v, set, err)
		}
	}
	t.Setenv("UMASK", "0027")
	if mask, set, err := Umask(); mask != 0o27 || !set || err != nil {
		t.Errorf("UMASK=0027: %o, %v, %v", mask, set, err)
	}
	t.Setenv("UMASK", "777")
	if _, set, err := Umask(); set || err == nil || !strings.Contains(err.Error(), "UMASK") {
		t.Errorf("UMASK=777: set %v, err %v; want an error naming UMASK", set, err)
	}
}
