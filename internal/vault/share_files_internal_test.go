package vault

import (
	"strings"
	"testing"
)

func TestCleanFileName(t *testing.T) {
	long := strings.Repeat("á", 150) + ".xlsx" // 300 bytes of name
	cases := map[string]string{
		"2-pessoas.xlsx":               "2-pessoas.xlsx",
		`C:\Users\ana\2-pessoas.xlsx`:  "2-pessoas.xlsx",
		"../../etc/passwd":             "passwd",
		"/var/tmp/planilha final.xlsx": "planilha final.xlsx",
		"  espaços.xlsx  ":             "espaços.xlsx",
		"quebra\r\nde-linha\x00.xlsx":  "quebrade-linha.xlsx",
		"":                             "",
		"/":                            "",
		"..":                           "",
		`pasta\`:                       "pasta",
		"sem-extensao":                 "sem-extensao",
		"a.b.c.xlsx":                   "a.b.c.xlsx",
		"x." + strings.Repeat("e", 40): "x." + strings.Repeat("e", 40), // not an extension worth keeping
		long:                           strings.Repeat("á", 97) + ".xlsx",
	}
	for in, want := range cases {
		got := cleanFileName(in)
		if got != want {
			t.Errorf("cleanFileName(%q) = %q, want %q", in, got, want)
		}
		if len(got) > 200 {
			t.Errorf("cleanFileName(%q) is %d bytes", in, len(got))
		}
	}
}
