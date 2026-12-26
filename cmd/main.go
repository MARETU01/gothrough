package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/MARETU01/gothrough/internal/app"
	"github.com/MARETU01/gothrough/internal/config"
	"github.com/MARETU01/gothrough/internal/handler"
	"github.com/MARETU01/gothrough/internal/logging"
	"github.com/MARETU01/gothrough/internal/router"
	"github.com/MARETU01/gothrough/internal/service"
	"github.com/quic-go/quic-go/http3"
)

func main() {
	if err := run(); err != nil {
		os.Exit(1)
	}
}

func run() (runErr error) {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, nil)))
	var closer io.Closer
	defer func() {
		if runErr != nil {
			slog.Error("服务启动或运行失败", "event", "server.failed", "error", runErr)
		}
		if closer != nil {
			runErr = errors.Join(runErr, closer.Close())
		}
	}()
	configPath := flag.String("config", "", "YAML config path (or GOTHROUGH_CONFIG)")
	open := flag.Bool("open", false, "override server.open_browser for builds with an embedded frontend")
	flag.Parse()
	settings, err := config.Load(*configPath)
	if err != nil {
		return err
	}
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "open" {
			settings.Server.OpenBrowser = *open
		}
	})
	logger, closer, err := logging.New(settings.Logging, os.Stdout)
	if err != nil {
		return err
	}
	slog.SetDefault(logger)
	printStartupBanner(os.Stdout, settings.Logging)
	slog.Info("配置已加载", "event", "config.loaded", "source", settings.Source)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return serve(ctx, settings)
}

func serve(ctx context.Context, settings *config.Settings) error {
	address := settings.Server.Address()
	server := &http.Server{
		Addr:              address,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       10 * time.Minute,
		IdleTimeout:       90 * time.Second,
		ErrorLog:          slog.NewLogLogger(slog.Default().With("event", "server.http_error").Handler(), slog.LevelError),
	}

	protocol := "http"
	if settings.Server.TLS.Enabled {
		certificate, err := settings.Server.TLS.LoadCertificate()
		if err != nil {
			return err
		}
		server.TLSConfig = &tls.Config{Certificates: []tls.Certificate{certificate}}
		protocol = "https"
	}

	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	defer listener.Close()

	var udp net.PacketConn
	if settings.Server.HTTP3.Enabled {
		udp, err = listenHTTP3(listener.Addr().(*net.TCPAddr), settings.Server.HTTP3.Host)
		if err != nil {
			return err
		}
		defer udp.Close()
	}

	paths, err := app.PrepareStorage(settings.Storage.DataDir)
	if err != nil {
		return err
	}
	defer paths.Close()

	var clipboardService *service.ClipboardService
	clipboardRoot, err := paths.OpenClipboardRoot()
	if err == nil {
		defer clipboardRoot.Close()
		clipboardService, err = service.NewClipboardServiceWithRoot(clipboardRoot, settings.Clipboard.Image)
	}
	if err != nil {
		slog.Error("剪贴板存储不可用", "event", "clipboard.unavailable", "error", err)
	}

	files := service.NewFileServiceWithRoots(paths.UploadRoot, paths.TempRoot)
	defer files.Close()

	uploadHandler := handler.NewUploadHandler(files)
	clipboardHandler := handler.NewClipboardHandler(clipboardService)
	routes := router.SetupRouter(
		uploadHandler,
		handler.NewFileHandler(files),
		clipboardHandler,
		settings.Logging,
		settings.Auth,
	)
	server.Handler = routes

	cleanupCtx, stopCleanup := context.WithCancel(ctx)
	cleanupDone := make(chan struct{})
	go func() {
		defer close(cleanupDone)
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case now := <-ticker.C:
				routes.ExpireAuth(now)
				files.ExpireIdle(24 * time.Hour)
			case <-cleanupCtx.Done():
				return
			}
		}
	}()
	defer func() {
		stopCleanup()
		<-cleanupDone
	}()

	errorsCh := make(chan error, 2)
	remaining := 1
	fields := []any{"event", "server.started", "protocol", protocol, "address", listener.Addr().String()}

	var h3 *http3.Server
	if udp != nil {
		var udpIP net.IP
		if settings.Server.HTTP3.Host != "" {
			udpIP = udp.LocalAddr().(*net.UDPAddr).IP
		}
		h3 = configureHTTP3(server, settings.Server.HTTP3.AdvertisedPort, udpIP)
		remaining++
		go func() {
			errorsCh <- fmt.Errorf("HTTP/3 UDP: %w", h3.Serve(udp))
		}()
		fields = append(fields, "http3_address", udp.LocalAddr().String())
	}

	slog.Info("服务已开始监听", fields...)
	go func() {
		if server.TLSConfig != nil {
			errorsCh <- server.ServeTLS(listener, "", "")
		} else {
			errorsCh <- server.Serve(listener)
		}
	}()

	if settings.Server.OpenBrowser && ctx.Err() == nil {
		openBrowser(ctx, protocol, settings.Server.Host, listener.Addr().(*net.TCPAddr).Port)
	}

	var serveErr error
	select {
	case err := <-errorsCh:
		remaining--
		if !errors.Is(err, http.ErrServerClosed) {
			serveErr = err
		}
	case <-ctx.Done():
	}

	slog.Info("服务开始关闭", "event", "server.stopping", "grace_period_seconds", 30)
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var shutdown sync.WaitGroup
	if h3 != nil {
		shutdown.Go(func() { shutdownServer(shutdownCtx, "h3", h3) })
	}
	shutdownServer(shutdownCtx, protocol, server)
	shutdown.Wait()

	for range remaining {
		if err := <-errorsCh; !errors.Is(err, http.ErrServerClosed) {
			serveErr = errors.Join(serveErr, err)
		}
	}
	slog.Info("HTTP 服务已停止", "event", "server.stopped")
	return serveErr
}

type gracefulServer interface {
	Shutdown(context.Context) error
	Close() error
}

func shutdownServer(ctx context.Context, protocol string, server gracefulServer) {
	if err := server.Shutdown(ctx); err != nil {
		slog.Warn("优雅关闭未完成，正在强制关闭连接",
			"event", "server.shutdown_timeout",
			"protocol", protocol,
			"error", err,
		)
		if closeErr := server.Close(); closeErr != nil {
			slog.Error("关闭 HTTP 连接失败",
				"event", "server.close_failed",
				"protocol", protocol,
				"error", closeErr,
			)
		}
	}
}
