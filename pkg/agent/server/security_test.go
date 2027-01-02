package server

import (
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testHandler(ip string) http.Handler {
	s := &Server{enableHealthz: true, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	return s.handler(&net.TCPAddr{IP: net.ParseIP(ip), Port: 7000})
}

func serve(h http.Handler, method, host, path string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader("{}"))
	req.Host = host
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// An invalid session id makes the handler answer 400 before it needs an engine,
// so a 400 proves the guard let the request through.
func TestCrossOriginProtection(t *testing.T) {
	h := testHandler("127.0.0.1")
	for _, tc := range []struct {
		name, method, path string
		headers            map[string]string
		want               int
	}{
		{"tui without origin", "POST", "/v1/sessions/x/cancel", nil, 400},
		{"same origin", "POST", "/v1/sessions/x/cancel", map[string]string{"Origin": "http://localhost:7000", "Sec-Fetch-Site": "same-origin"}, 400},
		{"same origin, no fetch metadata", "POST", "/v1/sessions/x/cancel", map[string]string{"Origin": "http://localhost:7000"}, 400},
		{"other site", "POST", "/v1/sessions/x/cancel", map[string]string{"Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site"}, 403},
		{"other site, no fetch metadata", "POST", "/v1/sessions/x/chat", map[string]string{"Origin": "https://evil.example"}, 403},
		{"other local port", "DELETE", "/v1/sessions/x", map[string]string{"Origin": "http://localhost:3000", "Sec-Fetch-Site": "same-site"}, 403},
		{"opaque origin", "POST", "/v1/sessions/x/cancel", map[string]string{"Origin": "null"}, 403},
		// The headers Chrome 159 sends from the extension's side panel.
		{"side panel", "POST", "/v1/sessions/x/cancel", map[string]string{"Origin": "chrome-extension://abc", "Sec-Fetch-Site": "none"}, 400},
	} {
		if got := serve(h, tc.method, "localhost:7000", tc.path, tc.headers).Code; got != tc.want {
			t.Errorf("%s: status %d, want %d", tc.name, got, tc.want)
		}
	}
}

// The browser routes carry their own token, so any extension origin reaches the
// handler; without an engine that handler panics, which proves it was reached.
func TestBrowserRoutesBypassCrossOriginProtection(t *testing.T) {
	h := testHandler("127.0.0.1")
	headers := map[string]string{"Origin": "chrome-extension://other", "Sec-Fetch-Site": "cross-site"}
	defer func() {
		if recover() == nil {
			t.Error("the screenshot handler was not reached")
		}
	}()
	serve(h, "POST", "localhost:7000", "/v1/browser/screenshot", headers)
}

func TestLoopbackHostCheck(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "::1"} {
		h := testHandler(ip)
		for _, host := range []string{"localhost", "localhost:7000", "LocalHost:1", "127.0.0.1", "127.0.0.1:9", "[::1]", "[::1]:7000"} {
			if got := serve(h, "GET", host, "/healthz", nil).Code; got != 200 {
				t.Errorf("bound %s, Host %q: status %d, want 200", ip, host, got)
			}
		}
		for _, host := range []string{"evil.example", "evil.example:7000", "localhost.evil.example", "127.0.0.1.nip.io:7000", "192.168.1.2:7000", ""} {
			for _, path := range []string{"/healthz", "/", "/v1/browser/status"} {
				if got := serve(h, "GET", host, path, nil).Code; got != 403 {
					t.Errorf("bound %s, Host %q %s: status %d, want 403", ip, host, path, got)
				}
			}
		}
	}
	// A server bound beyond loopback is reached by whatever name the network gives it.
	for _, ip := range []string{"0.0.0.0", "::", "192.168.1.2"} {
		if got := serve(testHandler(ip), "GET", "box.lan:7000", "/healthz", nil).Code; got != 200 {
			t.Errorf("bound %s: status %d, want 200", ip, got)
		}
	}
}

// The server is the API alone; the web UI is a client, like the TUI.
func TestServerServesNoUI(t *testing.T) {
	h := testHandler("127.0.0.1")
	for _, path := range []string{"/", "/index.html", "/sessions/x"} {
		if got := serve(h, "GET", "localhost", path, nil).Code; got != 404 {
			t.Errorf("GET %s: status %d, want 404", path, got)
		}
	}
}
