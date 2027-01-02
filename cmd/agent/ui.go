package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/dipankardas011/infai/pkg/agent/httpguard"
	"github.com/dipankardas011/infai/pkg/agent/web"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

// The agent server's default is 7000. A fixed port keeps bookmarks and the
// page's saved view, which the browser files under its origin.
const defaultUIPort = 7001

func newUICmd() *cobra.Command {
	var noOpen bool
	var uiPort int
	cmd := &cobra.Command{
		Use:   "ui",
		Short: "run the web UI as a client of an agent server",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runUI(cmd, uiPort, noOpen)
		},
	}
	addServerFlags(cmd)
	cmd.Flags().IntVar(&uiPort, "ui-port", defaultUIPort, "local port the web UI listens on")
	cmd.Flags().StringVar(&sessionID, "session", "", "open a saved session by uuid")
	cmd.Flags().BoolVar(&noOpen, "no-open", false, "serve without opening a window")
	return cmd
}

// runUI serves until interrupted; closing the window does not stop it.
func runUI(cmd *cobra.Command, uiPort int, noOpen bool) error {
	if !web.Built() {
		return errors.New("this binary has no web UI: run `make web-build`, then rebuild infaiw")
	}
	route := "/"
	if sessionID != "" {
		id, err := uuid.Parse(sessionID)
		if err != nil {
			return fmt.Errorf("invalid --session uuid: %w", err)
		}
		route = "/sessions/" + id.String()
	}
	serverHost := strings.Trim(host, "[]")
	server := &url.URL{Scheme: "http", Host: net.JoinHostPort(serverHost, strconv.Itoa(port))}
	if err := checkAgentServer(cmd.Context(), server.String()); err != nil {
		return err
	}

	// Loopback only: whoever reaches this port drives the agent server.
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(uiPort)))
	if err != nil {
		return fmt.Errorf("web UI port %d is unavailable (is `infaiw ui` already running?), choose another with --ui-port: %w", uiPort, err)
	}
	target := "http://" + listener.Addr().String() + route
	// Folders are the server's, so ours only means something on the same machine.
	if httpguard.Loopback(serverHost) {
		// Resolved the way the TUI stores it, so projects match across both clients.
		cwd, err := os.Getwd()
		if err != nil {
			return fmt.Errorf("working directory: %w", err)
		}
		if resolved, err := filepath.EvalSymlinks(cwd); err == nil {
			cwd = resolved
		}
		target += "?" + url.Values{"cwd": {cwd}}.Encode()
	}

	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ui := &http.Server{Handler: httpguard.Wrap(listener.Addr(), web.ClientHandler(server)), ReadHeaderTimeout: 10 * time.Second}
	// Event streams never finish on their own, so connections are cut, not drained.
	context.AfterFunc(ctx, func() { _ = ui.Close() })

	fmt.Fprintln(cmd.OutOrStdout(), target)
	fmt.Fprintf(cmd.ErrOrStderr(), "web UI for %s; Ctrl+C stops it\n", server)
	if !noOpen {
		// The URL is printed, so a window that will not open is not fatal.
		if err := openWindow(target); err != nil {
			fmt.Fprintln(cmd.ErrOrStderr(), err)
		}
	}
	if err := ui.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func checkAgentServer(ctx context.Context, base string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/projects", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("no agent server at %s (start one with `infaiw server`): %w", base, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s does not answer as an agent server (status %d)", base, resp.StatusCode)
	}
	return nil
}

// openWindow prefers a chromeless Chromium window and falls back to the
// desktop's default browser.
func openWindow(target string) error {
	if browser := findChromium(); browser != "" {
		return startDetached(browser, "--app="+target)
	}
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	if err := startDetached(opener, target); err != nil {
		return fmt.Errorf("open a browser (the URL above works in any): %w", err)
	}
	return nil
}

func findChromium() string {
	for _, name := range []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable", "brave-browser", "brave", "microsoft-edge"} {
		if found, err := exec.LookPath(name); err == nil {
			return found
		}
	}
	if runtime.GOOS != "darwin" {
		return ""
	}
	roots := []string{"/Applications"}
	if home, err := os.UserHomeDir(); err == nil {
		roots = append(roots, filepath.Join(home, "Applications"))
	}
	for _, app := range []string{"Chromium", "Google Chrome", "Brave Browser", "Microsoft Edge"} {
		for _, root := range roots {
			if found, err := exec.LookPath(filepath.Join(root, app+".app", "Contents", "MacOS", app)); err == nil {
				return found
			}
		}
	}
	return ""
}

// startDetached does not wait: a browser outlives this command.
func startDetached(name string, args ...string) error {
	process := exec.Command(name, args...)
	if err := process.Start(); err != nil {
		return err
	}
	return process.Process.Release()
}
