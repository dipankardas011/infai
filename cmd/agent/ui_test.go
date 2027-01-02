package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestIsInfaiwUI(t *testing.T) {
	ui := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<!doctype html><title>infaiw</title>"))
	}))
	defer ui.Close()
	if !isInfaiwUI(ui.URL) {
		t.Error("infaiw page was not recognised")
	}

	other := httptest.NewServer(http.NotFoundHandler())
	defer other.Close()
	if isInfaiwUI(other.URL) {
		t.Error("unrelated server was recognised as infaiw UI")
	}
}

func TestStartDesktopWindowArgs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell fake browser")
	}
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	browser := filepath.Join(dir, "chromium")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$ARGS_FILE\"\n"
	if err := os.WriteFile(browser, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("ARGS_FILE", argsFile)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	process, err := startDesktopWindow("http://127.0.0.1:7001/")
	if err != nil {
		t.Fatal(err)
	}
	if err := process.Wait(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	args := string(raw)
	for _, want := range []string{"--app=http://127.0.0.1:7001/", "--user-data-dir=", "--disable-background-mode"} {
		if !strings.Contains(args, want) {
			t.Errorf("missing %q in %q", want, args)
		}
	}
	if runtime.GOOS == "linux" && !strings.Contains(args, "--class=infaiw") {
		t.Errorf("missing --class=infaiw in %q", args)
	}
}
