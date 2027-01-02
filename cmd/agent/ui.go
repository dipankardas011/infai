package main

import (
	"context"
	"errors"
	"fmt"
	"io"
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
		Short: "open the infaiw desktop window",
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

// runUI serves until interrupted or, when Chromium is available, until its
// window closes. The page handles a missing agent server itself, so the window
// can explain the failure instead of exiting silently.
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

	// Folders are the server's, so ours only means something on the same machine.
	cwdQuery := ""
	if httpguard.Loopback(serverHost) {
		// Resolved the way the TUI stores it, so projects match across both clients.
		cwd, err := os.Getwd()
		if err != nil {
			return fmt.Errorf("working directory: %w", err)
		}
		if resolved, err := filepath.EvalSymlinks(cwd); err == nil {
			cwd = resolved
		}
		cwdQuery = "?" + url.Values{"cwd": {cwd}}.Encode()
	}

	// Loopback only: whoever reaches this port drives the agent server.
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(uiPort)))
	if err != nil {
		// A second click can reuse the already-running UI proxy.
		existing := "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(uiPort)) + route + cwdQuery
		if isInfaiwUI(existing) {
			if openErr := openWindow(existing); openErr == nil {
				return nil
			}
		}
		return fmt.Errorf("web UI port %d is unavailable (is `infaiw ui` already running?), choose another with --ui-port: %w", uiPort, err)
	}
	target := "http://" + listener.Addr().String() + route + cwdQuery

	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ui := &http.Server{Handler: httpguard.Wrap(listener.Addr(), web.ClientHandler(server)), ReadHeaderTimeout: 10 * time.Second}
	// Event streams never finish on their own, so connections are cut, not drained.
	context.AfterFunc(ctx, func() { _ = ui.Close() })
	serveErr := make(chan error, 1)
	go func() { serveErr <- ui.Serve(listener) }()

	fmt.Fprintln(cmd.OutOrStdout(), target)
	fmt.Fprintf(cmd.ErrOrStderr(), "web UI for %s; Ctrl+C stops it\n", server)
	if !noOpen {
		// The URL is printed, so a window that will not open is not fatal.
		openDesktop(target, stop, cmd.ErrOrStderr())
	}
	if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func isInfaiwUI(target string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return false
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return err == nil && strings.Contains(string(body), "<title>infaiw</title>")
}

// openWindow opens a chromeless Chromium window, or falls back to the
// desktop's default browser.
func openWindow(target string) error {
	if browser := findChromium(); browser != "" {
		args := []string{"--app=" + target}
		if runtime.GOOS == "linux" {
			args = append(args, "--class=infaiw")
		}
		return startDetached(browser, args...)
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

var errNoChromium = errors.New("no Chromium-based browser found")

// openDesktop opens the app window. A dedicated Chromium profile keeps this
// window's process separate so closing it can stop the UI proxy. If Chromium
// is unavailable, fall back to the desktop's default browser.
func openDesktop(target string, stop context.CancelFunc, stderr io.Writer) {
	process, err := startDesktopWindow(target)
	if err == nil {
		go func() {
			_ = process.Wait()
			stop()
		}()
		return
	}
	if !errors.Is(err, errNoChromium) {
		fmt.Fprintln(stderr, err)
	}
	if err := openWindow(target); err != nil {
		fmt.Fprintln(stderr, err)
	}
}

func startDesktopWindow(target string) (*exec.Cmd, error) {
	browser := findChromium()
	if browser == "" {
		return nil, errNoChromium
	}
	configDir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	profile := filepath.Join(configDir, "infaiw", "desktop-browser")
	if err := os.MkdirAll(profile, 0o700); err != nil {
		return nil, err
	}
	args := []string{
		"--app=" + target,
		"--user-data-dir=" + profile,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-background-mode",
	}
	if runtime.GOOS == "linux" {
		args = append(args, "--class=infaiw")
	}
	process := exec.Command(browser, args...)
	if err := process.Start(); err != nil {
		return nil, err
	}
	return process, nil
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
