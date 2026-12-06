package service

import "testing"

func TestCleanDomain(t *testing.T) {
	for in, want := range map[string]string{
		"Bridge.10.99.0.91.sslip.io":     "bridge.10.99.0.91.sslip.io",
		"https://App.Example:8443/x?y=1": "app.example",
		" gateway.sead.pi.gov.br ":       "gateway.sead.pi.gov.br",
		"a,b.example":                    "",
		"":                               "",
	} {
		if got := CleanDomain(in); got != want {
			t.Errorf("CleanDomain(%q) = %q, want %q", in, got, want)
		}
	}
}
