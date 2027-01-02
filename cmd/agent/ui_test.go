package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCheckAgentServer(t *testing.T) {
	check := func(url string) error { return checkAgentServer(context.Background(), url) }

	agent := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer agent.Close()
	if err := check(agent.URL); err != nil {
		t.Errorf("agent server: %v", err)
	}

	other := httptest.NewServer(http.NotFoundHandler())
	if err := check(other.URL); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("some other server: %v", err)
	}

	other.Close()
	if err := check(other.URL); err == nil || !strings.Contains(err.Error(), "infaiw server") {
		t.Errorf("no server: %v", err)
	}
}
