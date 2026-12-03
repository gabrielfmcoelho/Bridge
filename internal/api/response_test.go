package api

import "testing"

func TestScrubPath(t *testing.T) {
	cases := map[string]string{
		"/api/share/abc123":              "/api/share/[REDACTED]",
		"/api/share/longer-token-here":   "/api/share/[REDACTED]",
		"/api/share/":                    "/api/share/[REDACTED]",
		"/api/secrets/123":               "/api/secrets/123",
		"/api/secrets/123/share-links":   "/api/secrets/123/share-links",
		"/api/share-anything-else/no":    "/api/share-anything-else/no", // prefix must match exactly
		"":                               "",
		"/api/share/with/extra/segments": "/api/share/[REDACTED]",
		// The bundle route carries the token too; what follows it is not secret.
		"/api/share-bundle/abc123":             "/api/share-bundle/[REDACTED]",
		"/api/share-bundle/abc123/files/7":     "/api/share-bundle/[REDACTED]/files/7",
		"/api/share-bundle/abc123/submissions": "/api/share-bundle/[REDACTED]/submissions",
		"/api/share-bundles/12/submissions":    "/api/share-bundles/12/submissions", // owner route: an id, no token
	}
	for in, want := range cases {
		if got := scrubPath(in); got != want {
			t.Errorf("scrubPath(%q) = %q, want %q", in, got, want)
		}
	}
}
