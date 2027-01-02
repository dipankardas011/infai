package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"

	"github.com/dipankardas011/infai/pkg/agent/glue"
)

// ClientHandler is the whole web client: the built UI, and a relay of its /v1
// calls to the agent server, which may be on another machine. The page stays
// same-origin, so the server needs no CORS.
func ClientHandler(server *url.URL) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/v1/", relay(server))
	mux.Handle("/", files())
	return mux
}

// relay streams server-sent events through as they arrive.
func relay(server *url.URL) http.Handler {
	return &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(server)
			// The browser's request has been judged here. The server gets a plain
			// client, as from the TUI; our origin would read to it as another site.
			for _, header := range []string{"Origin", "Referer", "Cookie", "Sec-Fetch-Site", "Sec-Fetch-Mode", "Sec-Fetch-Dest"} {
				r.Out.Header.Del(header)
			}
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(glue.ErrorResponse{Error: fmt.Sprintf("cannot reach the agent server at %s: %v", server, err)})
		},
	}
}
