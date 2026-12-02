package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MARETU01/gothrough/internal/config"
	"github.com/MARETU01/gothrough/internal/logging"
	"github.com/quic-go/quic-go/http3"
)

func http3TestCertificate(t *testing.T) (config.TLSSettings, *x509.CertPool) {
	t.Helper()
	fixture := httptest.NewTLSServer(http.NotFoundHandler())
	certificate := fixture.TLS.Certificates[0]
	leaf := fixture.Certificate()
	fixture.Close()
	key, err := x509.MarshalPKCS8PrivateKey(certificate.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	settings := config.TLSSettings{Enabled: true, CertFile: filepath.Join(dir, "server.crt"), KeyFile: filepath.Join(dir, "server.key")}
	if err := os.WriteFile(settings.CertFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate.Certificate[0]}), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings.KeyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}), 0600); err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	return settings, roots
}

func TestHTTP3SharesHTTPSStateAndReleasesListeners(t *testing.T) {
	preserveLogger(t)
	certificate, roots := http3TestCertificate(t)
	const password = "http3-test-fixture"
	settings := &config.Settings{
		Server: config.ServerSettings{Host: "127.0.0.1", TLS: certificate,
			HTTP3: config.HTTP3Settings{Enabled: true, AdvertisedPort: 9443}},
		Storage: config.StorageSettings{DataDir: t.TempDir()},
		Auth:    config.AuthSettings{Password: password},
		Logging: config.DefaultLoggingSettings(),
	}
	settings.Logging.Format = "json"
	capture := &lifecycleCapture{started: make(chan string, 1)}
	logger, _, err := logging.New(settings.Logging, capture)
	if err != nil {
		t.Fatal(err)
	}
	slog.SetDefault(logger)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	var serveErr error
	go func() {
		defer close(done)
		serveErr = serve(ctx, settings)
	}()
	stop := func() {
		cancel()
		select {
		case <-done:
			if serveErr != nil {
				t.Fatal(serveErr)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("both listeners did not stop")
		}
	}
	t.Cleanup(stop)
	var address string
	select {
	case address = <-capture.started:
	case <-done:
		t.Fatalf("server stopped before startup: %v", serveErr)
	case <-time.After(5 * time.Second):
		t.Fatal("server did not start")
	}
	tcp := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}, ForceAttemptHTTP2: true}
	defer tcp.CloseIdleConnections()
	udp := &http3.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}}
	defer udp.Close()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	h2Client := &http.Client{Transport: tcp, Jar: jar, Timeout: 5 * time.Second}
	h3Client := &http.Client{Transport: udp, Jar: jar, Timeout: 5 * time.Second}
	origin := "https://" + address
	request := func(client *http.Client, method, target, body, contentType, byteRange string, wantStatus, wantProtocol int) (*http.Response, []byte) {
		t.Helper()
		req, err := http.NewRequest(method, origin+target, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if method == http.MethodPost {
			req.Header.Set("Origin", origin)
			req.Header.Set("Content-Type", contentType)
		}
		if byteRange != "" {
			req.Header.Set("Range", byteRange)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != wantStatus || res.ProtoMajor != wantProtocol {
			t.Fatalf("%s %s: got %s status %d, want HTTP/%d status %d, read error %v", method, req.URL.Path, res.Proto, res.StatusCode, wantProtocol, wantStatus, err)
		}
		return res, data
	}
	request(h3Client, http.MethodGet, "/api/files", "", "", "", http.StatusUnauthorized, 3)
	login, _ := request(h2Client, http.MethodPost, "/api/auth/login", `{"password":"`+password+`"}`, "application/json", "", http.StatusOK, 2)
	if header := login.Header.Get("Alt-Svc"); !strings.Contains(header, `h3=":9443"`) {
		t.Fatalf("TLS response advertised wrong UDP port: %q", header)
	}
	if cookies := login.Cookies(); len(cookies) != 2 || !cookies[0].Secure || !cookies[1].Secure {
		t.Fatal("HTTPS did not set secure session and upload-owner cookies")
	}
	const data = "test over both protocols"
	_, init := request(h3Client, http.MethodPost, "/api/upload/init", fmt.Sprintf(`{"filename":"transfer.txt","total_size":%d}`, len(data)), "application/json", "", http.StatusOK, 3)
	var session struct {
		ID string `json:"session_id"`
	}
	if err := json.Unmarshal(init, &session); err != nil || session.ID == "" {
		t.Fatal("HTTP/3 upload initialization returned no session")
	}
	request(h3Client, http.MethodPost, "/api/upload/chunk?session_id="+session.ID+"&chunk_index=0", data, "application/octet-stream", "", http.StatusOK, 3)
	request(h2Client, http.MethodPost, "/api/upload/complete", fmt.Sprintf(`{"session_id":%q}`, session.ID), "application/json", "", http.StatusOK, 2)
	_, downloaded := request(h3Client, http.MethodGet, "/api/files/transfer.txt", "", "", "", http.StatusOK, 3)
	_, partial := request(h3Client, http.MethodGet, "/api/files/transfer.txt", "", "", "bytes=0-3", http.StatusPartialContent, 3)
	if string(downloaded) != data || string(partial) != data[:4] {
		t.Fatal("HTTP/3 download differs from uploaded bytes")
	}

	stop()
	tcpListener, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatalf("TCP listener was not released: %v", err)
	}
	defer tcpListener.Close()
	udpListener, err := net.ListenPacket("udp", address)
	if err != nil {
		t.Fatalf("UDP listener was not released: %v", err)
	}
	defer udpListener.Close()
}

func TestHTTP3BindFailurePreservesTemporaryUploads(t *testing.T) {
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	certificate, _ := http3TestCertificate(t)
	dir := t.TempDir()
	settings := &config.Settings{
		Server: config.ServerSettings{Host: "127.0.0.1", Port: udp.LocalAddr().(*net.UDPAddr).Port, TLS: certificate,
			HTTP3: config.HTTP3Settings{Enabled: true}},
		Storage: config.StorageSettings{DataDir: dir},
		Logging: config.DefaultLoggingSettings(),
	}
	session := filepath.Join(dir, "temp_uploads", "active-session")
	if err := os.MkdirAll(session, 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := serve(ctx, settings); err == nil || !strings.Contains(err.Error(), "HTTP/3 UDP") {
		t.Fatalf("expected UDP bind failure, got %v", err)
	}
	if _, err := os.Stat(session); err != nil {
		t.Fatalf("UDP bind failure touched a temporary upload: %v", err)
	}
	tcp, err := net.Listen("tcp", settings.Server.Address())
	if err != nil {
		t.Fatalf("UDP bind failure left TCP open: %v", err)
	}
	defer tcp.Close()
}
