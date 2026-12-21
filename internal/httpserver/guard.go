package httpserver

import (
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

// Guard decides whether a browser-originated request may be served.
type Guard struct{ hosts, origins map[string]bool }

// NewGuard builds a guard for a listener address and extra allowed origins.
func NewGuard(listen string, extraOrigins []string) Guard {
	g := Guard{hosts: map[string]bool{}, origins: map[string]bool{}}
	host, port, err := net.SplitHostPort(listen)
	if err == nil && port != "" {
		for _, h := range []string{host, "127.0.0.1", "localhost", "::1"} {
			key := hostKey(h, port)
			g.hosts[key] = true
			g.origins["http://"+key] = true
			g.origins["ws://"+key] = true
		}
	}
	if len(extraOrigins) == 0 {
		for _, h := range []string{"127.0.0.1", "localhost", "::1"} {
			g.origins["http://"+hostKey(h, "8742")] = true
		}
	}
	for _, raw := range extraOrigins {
		if o, ok := normalizeOrigin(raw); ok {
			g.origins[o] = true
		}
	}
	return g
}

// Allow reports whether r may be served, and why not when it may not.
func (g Guard) Allow(r *http.Request) (bool, string) {
	if g.hosts == nil && g.origins == nil {
		return true, ""
	}
	key, ok := hostKeyOf(r.Host)
	if !ok || !g.hosts[key] {
		return false, "bad_host"
	}
	raw := r.Header.Get("Origin")
	if raw == "" {
		return true, ""
	}
	origin, ok := normalizeOrigin(raw)
	if !ok || !g.origins[origin] {
		return false, "bad_origin"
	}
	return true, ""
}

// OriginPatterns is the allowlist in the form github.com/coder/websocket wants.
func (g Guard) OriginPatterns() []string {
	if len(g.origins) == 0 {
		return nil
	}
	out := make([]string, 0, len(g.origins))
	for o := range g.origins {
		out = append(out, o)
	}
	sort.Strings(out)
	return out
}

// hostKey canonicalises a host and port for exact matching.
func hostKey(host, port string) string {
	h := strings.ToLower(host)
	if strings.Contains(h, ":") {
		h = "[" + h + "]"
	}
	return h + ":" + port
}

// hostKeyOf canonicalises a Host header; a missing port counts as 80.
func hostKeyOf(raw string) (string, bool) {
	if host, port, err := net.SplitHostPort(raw); err == nil {
		if port == "" {
			return "", false
		}
		return hostKey(host, port), true
	}
	host := strings.TrimSuffix(strings.TrimPrefix(raw, "["), "]")
	if host == "" {
		return "", false
	}
	return hostKey(host, "80"), true
}

// normalizeOrigin canonicalises an Origin header value.
func normalizeOrigin(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", false
	}
	host, port := u.Host, defaultPort(u.Scheme)
	if h, p, err := net.SplitHostPort(u.Host); err == nil {
		host, port = h, p
	} else {
		host = strings.TrimSuffix(strings.TrimPrefix(u.Host, "["), "]")
	}
	if port == "" {
		return "", false
	}
	return strings.ToLower(u.Scheme) + "://" + hostKey(host, port), true
}

// defaultPort is the port a scheme uses when an origin omits it.
func defaultPort(scheme string) string {
	switch strings.ToLower(scheme) {
	case "http", "ws":
		return "80"
	case "https", "wss":
		return "443"
	}
	return ""
}
