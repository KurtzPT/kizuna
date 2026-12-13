package config

import (
	"testing"

	"kizuna/internal/handedit"
)

// kizuna.env as users edit it: a byte order mark, CRLF, huge numbers, a
// file cut short.
func TestEnvFileHandEdited(t *testing.T) {
	sample := "# comment\n\nPORT=32600\nexport B = spaced value \nC=\"double # not a comment\"  # comment\nD='single'\n" +
		"E=value # comment\nF=\nno equals sign\n1BAD=x\nH=\"unclosed\nKIZUNA_CONFIG=/elsewhere\n"
	handedit.Check(t, []byte(sample), func(data []byte) any {
		settings, problems := parseEnvFile(data)
		return [2]any{settings, problems}
	})
}
