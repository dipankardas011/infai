package web

import (
	"bufio"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func client(t *testing.T, server string) *httptest.Server {
	target, err := url.Parse(server)
	if err != nil {
		t.Fatal(err)
	}
	ui := httptest.NewServer(ClientHandler(target))
	t.Cleanup(ui.Close)
	return ui
}

func TestRelayActsAsPlainClient(t *testing.T) {
	agent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_, _ = io.WriteString(w, strings.Join([]string{r.Method, r.URL.RequestURI(), string(body), r.Header.Get("Origin"), r.Header.Get("Sec-Fetch-Site")}, "|"))
	}))
	defer agent.Close()
	ui := client(t, agent.URL)

	req, err := http.NewRequest(http.MethodPost, ui.URL+"/v1/sessions/x/chat?a=1", strings.NewReader("hi"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", ui.URL)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if got, _ := io.ReadAll(resp.Body); string(got) != "POST|/v1/sessions/x/chat?a=1|hi||" {
		t.Errorf("the server received %q", got)
	}
}

// A token must reach the page while the turn is still running.
func TestRelayStreams(t *testing.T) {
	release := make(chan struct{})
	agent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: one\n")
		w.(http.Flusher).Flush()
		<-release
	}))
	defer agent.Close()
	defer close(release)
	ui := client(t, agent.URL)

	httpClient := &http.Client{Timeout: 5 * time.Second}
	resp, err := httpClient.Get(ui.URL + "/v1/sessions/x/join-stream")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if line, err := bufio.NewReader(resp.Body).ReadString('\n'); line != "data: one\n" {
		t.Errorf("first event %q, %v", line, err)
	}
}

func TestRelayWithoutServer(t *testing.T) {
	agent := httptest.NewServer(http.NotFoundHandler())
	agent.Close()
	resp, err := http.Get(client(t, agent.URL).URL + "/v1/sessions")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusBadGateway || !strings.Contains(string(body), "cannot reach the agent server") {
		t.Errorf("status %d, body %q", resp.StatusCode, body)
	}
}

func TestUIFiles(t *testing.T) {
	if !Built() {
		t.Skip("web UI not built")
	}
	h := files()
	for _, path := range []string{"/", "/index.html", "/sessions/01a114d7-0234-7b1a-b629-c877f0e15a24", "/assets/missing.js"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), `<div id="root">`) {
			t.Errorf("GET %s: status %d, body %.80q", path, rec.Code, rec.Body.String())
		}
	}
}
