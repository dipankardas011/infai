package server

import (
	"net"
	"net/http"

	"github.com/dipankardas011/infai/pkg/agent/httpguard"
)

func (s *Server) handler(listenAddr net.Addr) http.Handler {
	// The extension authenticates these with its pairing token. Its side panel
	// calls other routes, which pass because Chrome marks an extension's requests
	// to a permitted host Sec-Fetch-Site: none.
	return httpguard.Wrap(listenAddr, s.routes(), "/v1/browser/")
}
