//go:build embedweb

package main

import (
	"context"
	"log/slog"
	"net"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strconv"
)

func browserURL(protocol, host string, port int) string {
	if host == "" || net.ParseIP(host).IsUnspecified() {
		host = "localhost"
	}
	address := url.URL{Scheme: protocol, Host: net.JoinHostPort(host, strconv.Itoa(port))}
	return address.String()
}

func openBrowser(ctx context.Context, protocol, host string, port int) {
	address := browserURL(protocol, host, port)
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.CommandContext(ctx, "rundll32.exe", "url.dll,FileProtocolHandler", address)
	case "darwin":
		cmd = exec.CommandContext(ctx, "open", address)
	case "linux":
		if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
			return
		}
		cmd = exec.CommandContext(ctx, "xdg-open", address)
	default:
		return
	}
	if err := cmd.Start(); err != nil {
		slog.Warn("无法自动打开浏览器",
			"event", "server.browser_open_failed",
			"url", address,
			"error", err,
		)
		return
	}
	go func() { _ = cmd.Wait() }()
}
