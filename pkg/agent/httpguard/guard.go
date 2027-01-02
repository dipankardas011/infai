// Package httpguard protects a local HTTP service that has no credentials of its
// own from other websites open in the user's browser.
package httpguard

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"

	"github.com/dipankardas011/infai/pkg/agent/glue"
)

// Wrap rejects cross-origin state-changing requests, except on the bypass
// patterns, and on a loopback listener any Host that is not a loopback name.
func Wrap(listenAddr net.Addr, next http.Handler, bypass ...string) http.Handler {
	protection := http.NewCrossOriginProtection()
	for _, pattern := range bypass {
		protection.AddInsecureBypassPattern(pattern)
	}
	protection.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		forbid(w, "cross-origin request rejected")
	}))
	guarded := protection.Handler(next)

	if tcp, ok := listenAddr.(*net.TCPAddr); !ok || !tcp.IP.IsLoopback() {
		return guarded
	}
	// A hostile DNS name rebound to 127.0.0.1 is same-origin to the browser, and
	// only its Host header gives it away.
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !Loopback(r.Host) {
			forbid(w, "host is not a loopback name")
			return
		}
		guarded.ServeHTTP(w, r)
	})
}

func forbid(w http.ResponseWriter, reason string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	_ = json.NewEncoder(w).Encode(glue.ErrorResponse{Error: reason})
}

// Loopback accepts localhost and loopback IP literals, with or without a port. A
// literal address cannot be rebound.
func Loopback(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = strings.TrimSuffix(strings.TrimPrefix(hostport, "["), "]")
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
