package auth

import (
	"context"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"

	"github.com/labstack/echo/v4"
)

// actorSink is a per-request, middleware-writable holder for the authenticated
// username. An OUTER logging middleware installs it before RequireAuth runs;
// RequireAuth writes into it once the user is resolved. Because the sink is a
// pointer carried in the context, the logging middleware sees the value even
// though RequireAuth sets the user on a *downstream* context it can't read back.
type actorSink struct {
	mu   sync.Mutex
	name string
}

type actorSinkKey struct{}

// WithActorSink installs a writable actor holder and returns the derived context
// plus a getter for the recorded username ("" until RequireAuth records one).
func WithActorSink(ctx context.Context) (context.Context, func() string) {
	s := &actorSink{}
	ctx = context.WithValue(ctx, actorSinkKey{}, s)
	return ctx, func() string {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.name
	}
}

// recordActor writes name into the request's actor sink if one is present;
// otherwise it's a silent no-op (e.g. routes invoked without the middleware).
func recordActor(ctx context.Context, name string) {
	if s, ok := ctx.Value(actorSinkKey{}).(*actorSink); ok {
		s.mu.Lock()
		s.name = name
		s.mu.Unlock()
	}
}

// auditAuthFailure emits one structured log line for a denied request so failed
// auth attempts are visible in ops logs. The session token lives in a cookie/
// header (never the path), so logging method+path+remote leaks no secret.
func auditAuthFailure(r *http.Request, reason string) {
	log.Printf("[auth-audit] denied method=%s path=%s reason=%q remote=%s",
		r.Method, r.URL.Path, reason, clientIP(r))
}

// ClientIP is the exported form of clientIP, reused by handlers that record a
// best-effort caller IP (e.g. the anonymous share-bundle access log).
func ClientIP(r *http.Request) string { return clientIP(r) }

// clientIP returns the caller's address: the nearest X-Forwarded-For hop that
// is not a trusted proxy, and the header counts only when the request itself
// came from one. A caller that reaches Bridge directly can't name its own
// address, and behind the proxy a hop the client typed in front is ignored.
func clientIP(r *http.Request) string { return extractIP()(r) }

var extractIP = sync.OnceValue(func() echo.IPExtractor {
	return xffExtractor(os.Getenv("SSHCM_TRUSTED_PROXIES"))
})

// xffExtractor builds the extractor for a comma-separated list of proxy CIDRs
// (SSHCM_TRUSTED_PROXIES). With a list, only those ranges and loopback are
// proxies. Without one, every loopback, link-local and private address is.
//
// shortcut: the default can't tell an intranet caller from a proxy, so a
// caller on a private network can still forge the hop in front of its own;
// set SSHCM_TRUSTED_PROXIES to the ingress's range where that matters.
func xffExtractor(cidrs string) echo.IPExtractor {
	if strings.TrimSpace(cidrs) == "" {
		log.Printf("[auth] SSHCM_TRUSTED_PROXIES is not set: every private address counts as a proxy for X-Forwarded-For; set it to the ingress's range so a caller on the internal network can't name its own address")
		return echo.ExtractIPFromXFFHeader()
	}
	opts := []echo.TrustOption{echo.TrustLinkLocal(false), echo.TrustPrivateNet(false)}
	for _, c := range strings.Split(cidrs, ",") {
		_, ipnet, err := net.ParseCIDR(strings.TrimSpace(c))
		if err != nil {
			log.Printf("[auth] SSHCM_TRUSTED_PROXIES: skipping %q: %v", c, err)
			continue
		}
		opts = append(opts, echo.TrustIPRange(ipnet))
	}
	return echo.ExtractIPFromXFFHeader(opts...)
}
