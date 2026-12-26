package config

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func envMap(values map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) { value, ok := values[key]; return value, ok }
}

func putConfig(t *testing.T, dir, content string) string {
	t.Helper()
	path := filepath.Join(dir, "config", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSettingsDefaultsAndDiscovery(t *testing.T) {
	root := t.TempDir()
	exeDir := filepath.Join(root, "bin")
	cwd := filepath.Join(root, "work")
	cfg, err := loadSettings("", exeDir, cwd, envMap(nil))
	if err != nil ||
		cfg.Server.Address() != "0.0.0.0:9815" ||
		cfg.Server.TLS.Enabled ||
		!cfg.Server.OpenBrowser ||
		cfg.Server.HTTP3 != (HTTP3Settings{}) {
		t.Fatalf("defaults: %v %v", cfg, err)
	}
	cwdPath := putConfig(t, cwd, "server:\n  port: 9001\n")
	cfg, err = loadSettings("", exeDir, cwd, envMap(nil))
	if err != nil || cfg.Source != cwdPath || cfg.Server.Port != 9001 || !cfg.Server.OpenBrowser {
		t.Fatalf("cwd config: %v %v", cfg, err)
	}
	exePath := putConfig(t, exeDir, "server:\n  port: 9002\n")
	cfg, err = loadSettings("", exeDir, cwd, envMap(nil))
	if err != nil || cfg.Source != exePath || cfg.Server.Port != 9002 {
		t.Fatalf("exe config: %v %v", cfg, err)
	}
	cfg, err = loadSettings(cwdPath, exeDir, cwd, envMap(map[string]string{"GOTHROUGH_CONFIG": exePath}))
	if err != nil || cfg.Server.Port != 9001 {
		t.Fatalf("explicit config: %v %v", cfg, err)
	}
	cfg, err = loadSettings("", exeDir, cwd, envMap(map[string]string{"GOTHROUGH_CONFIG": cwdPath}))
	if err != nil || cfg.Server.Port != 9001 {
		t.Fatalf("environment config: %v %v", cfg, err)
	}
}

func TestEnvironmentOverridesFile(t *testing.T) {
	root := t.TempDir()
	path := putConfig(t, root, "server:\n  host: localhost\n  port: 8443\n  open_browser: false\n  tls:\n    enabled: true\n    cert_file: missing.crt\n    key_file: missing.key\n")
	cfg, err := loadSettings(path, root, root, envMap(map[string]string{
		"GOTHROUGH_HOST": "::1", "GOTHROUGH_PORT": "9090", "GOTHROUGH_TLS_ENABLED": "false",
		"GOTHROUGH_TLS_CERT_FILE": "certs/env.crt", "GOTHROUGH_TLS_KEY_FILE": "certs/env.key",
		"GOTHROUGH_OPEN_BROWSER": "true",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.Address() != "[::1]:9090" || cfg.Server.TLS.Enabled || !cfg.Server.OpenBrowser {
		t.Fatalf("environment not applied: %+v", cfg)
	}
	if cfg.Server.TLS.CertFile != filepath.Join(root, "config", "certs", "env.crt") {
		t.Fatal(cfg.Server.TLS.CertFile)
	}
	if cfg.Server.TLS.KeyFile != filepath.Join(root, "config", "certs", "env.key") {
		t.Fatal(cfg.Server.TLS.KeyFile)
	}
	cfg, err = loadSettings("", root, root, envMap(map[string]string{"GOTHROUGH_PORT": "8181", "GOTHROUGH_TLS_ENABLED": "false"}))
	if err != nil || cfg.Server.Port != 8181 {
		t.Fatalf("env only: %+v %v", cfg, err)
	}
}

func TestBrowserCanBeDisabledInYAML(t *testing.T) {
	root := t.TempDir()
	path := putConfig(t, root, "server:\n  open_browser: false\n")
	cfg, err := loadSettings(path, root, root, envMap(nil))
	if err != nil || cfg.Server.OpenBrowser {
		t.Fatalf("browser disabled by YAML: %+v %v", cfg, err)
	}
}

func TestDataDirectorySettings(t *testing.T) {
	root := t.TempDir()
	exeDir, cwd := filepath.Join(root, "bin"), filepath.Join(root, "work")
	cfg, err := loadSettings("", exeDir, cwd, envMap(nil))
	if err != nil || cfg.Storage.DataDir != exeDir {
		t.Fatalf("default root: %v %v", cfg, err)
	}
	path := putConfig(t, cwd, "storage:\n  data_dir: ../data\n")
	cfg, err = loadSettings(path, exeDir, cwd, envMap(nil))
	if err != nil || cfg.Storage.DataDir != filepath.Join(cwd, "data") {
		t.Fatalf("relative YAML root: %v %v", cfg, err)
	}
	cfg, err = loadSettings(path, exeDir, cwd, envMap(map[string]string{"GOTHROUGH_DATA_DIR": "../../data"}))
	if err != nil || cfg.Storage.DataDir != filepath.Join(root, "data") {
		t.Fatalf("env root: %v %v", cfg, err)
	}
	if _, err := os.Stat(cfg.Storage.DataDir); !os.IsNotExist(err) {
		t.Fatal("Load created data directory")
	}
	for _, value := range []string{"", "  "} {
		if _, err := loadSettings(path, exeDir, cwd, envMap(map[string]string{"GOTHROUGH_DATA_DIR": value})); err == nil {
			t.Fatal("accepted empty root override")
		}
	}
	putConfig(t, cwd, "storage:\n  data_dir: ''\n")
	if _, err := loadSettings(path, exeDir, cwd, envMap(nil)); err == nil {
		t.Fatal("accepted empty YAML root")
	}
}

func TestInvalidSettings(t *testing.T) {
	for name, values := range map[string]map[string]string{
		"port text": {"GOTHROUGH_PORT": "http"}, "port empty": {"GOTHROUGH_PORT": ""},
		"port zero": {"GOTHROUGH_PORT": "0"}, "port high": {"GOTHROUGH_PORT": "65536"},
		"port negative": {"GOTHROUGH_PORT": "-1"}, "bool invalid": {"GOTHROUGH_TLS_ENABLED": "yes"},
		"bool empty": {"GOTHROUGH_TLS_ENABLED": ""}, "host URL": {"GOTHROUGH_HOST": "http://localhost"},
		"host with port": {"GOTHROUGH_HOST": "localhost:9815"}, "host whitespace": {"GOTHROUGH_HOST": "local host"},
		"TLS missing files":    {"GOTHROUGH_TLS_ENABLED": "true"},
		"open browser invalid": {"GOTHROUGH_OPEN_BROWSER": "yes"},
		"HTTP/3 requires TLS":  {"GOTHROUGH_HTTP3_ENABLED": "true"},
		"HTTP/3 host URL":      {"GOTHROUGH_HTTP3_HOST": "https://localhost"},
		"HTTP/3 host port":     {"GOTHROUGH_HTTP3_HOST": "localhost:8443"},
		"HTTP/3 host brackets": {"GOTHROUGH_HTTP3_HOST": "[::1]"},
		"HTTP/3 host space":    {"GOTHROUGH_HTTP3_HOST": "local host"},
		"HTTP/3 invalid bool":  {"GOTHROUGH_HTTP3_ENABLED": "yes"},
		"HTTP/3 invalid port":  {"GOTHROUGH_HTTP3_ADVERTISED_PORT": "udp"},
		"HTTP/3 negative port": {"GOTHROUGH_HTTP3_ADVERTISED_PORT": "-1"},
		"HTTP/3 large port":    {"GOTHROUGH_HTTP3_ADVERTISED_PORT": "65536"},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if _, err := loadSettings("", root, root, envMap(values)); err == nil {
				t.Fatal("accepted invalid settings")
			}
		})
	}
	for name, content := range map[string]string{
		"unknown field": "server:\n  prot: 9000\n", "wrong type": "server:\n  port: nope\n",
		"multiple documents": "server:\n  port: 9815\n---\nserver:\n  port: 9000\n", "empty": "",
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			path := putConfig(t, root, content)
			if _, err := loadSettings(path, root, root, envMap(nil)); err == nil {
				t.Fatal("accepted invalid YAML")
			}
		})
	}
	root := t.TempDir()
	if _, err := loadSettings("missing.yaml", root, root, envMap(nil)); err == nil {
		t.Fatal("explicit missing file silently ignored")
	}
	if _, err := loadSettings("", root, root, envMap(map[string]string{"GOTHROUGH_CONFIG": "missing.yaml"})); err == nil {
		t.Fatal("environment missing file silently ignored")
	}
}

func TestHTTP3HostSettings(t *testing.T) {
	root := t.TempDir()
	path := putConfig(t, root, "server:\n  host: 127.0.0.1\n  http3:\n    host: udp.example.test\n")
	cfg, err := loadSettings(path, root, root, envMap(nil))
	if err != nil || cfg.Server.HTTP3.Host != "udp.example.test" {
		t.Fatalf("HTTP/3 YAML host: %v %v", cfg, err)
	}
	for _, host := range []string{"", "0.0.0.0", "::", "::1", "192.0.2.1"} {
		cfg, err := loadSettings(path, root, root, envMap(map[string]string{"GOTHROUGH_HTTP3_HOST": host}))
		if err != nil || cfg.Server.HTTP3.Host != host || cfg.Server.Host != "127.0.0.1" {
			t.Errorf("HTTP/3 host override %q: %v %v", host, cfg, err)
		}
	}
}

func TestTLSCertificates(t *testing.T) {
	root := t.TempDir()
	certPath, keyPath := filepath.Join(root, "server.crt"), filepath.Join(root, "server.key")
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	cert, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyData, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert}), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyData}), 0600); err != nil {
		t.Fatal(err)
	}
	path := putConfig(t, root, "server:\n  http3:\n    enabled: true\n    advertised_port: 443\n")
	values := map[string]string{
		"GOTHROUGH_TLS_ENABLED":   "true",
		"GOTHROUGH_TLS_CERT_FILE": certPath,
		"GOTHROUGH_TLS_KEY_FILE":  keyPath,
		"GOTHROUGH_PORT":          "8443",
	}
	cfg, err := loadSettings(path, root, root, envMap(values))
	if err != nil ||
		!cfg.Server.TLS.Enabled ||
		cfg.Server.Port != 8443 ||
		!cfg.Server.HTTP3.Enabled ||
		cfg.Server.HTTP3.AdvertisedPort != 443 {
		t.Fatalf("valid TLS: %v %v", cfg, err)
	}
	values["GOTHROUGH_HTTP3_ENABLED"], values["GOTHROUGH_HTTP3_ADVERTISED_PORT"] = "false", "0"
	overridden, err := loadSettings(path, root, root, envMap(values))
	if err != nil || overridden.Server.HTTP3 != (HTTP3Settings{}) {
		t.Fatalf("HTTP/3 environment override: %v %v", overridden, err)
	}
	pair, err := tls.LoadX509KeyPair(cfg.Server.TLS.CertFile, cfg.Server.TLS.KeyFile)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil {
			t.Error("request was not TLS")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}
	server.StartTLS()
	defer server.Close()
	response, err := server.Client().Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		t.Fatal(response.StatusCode)
	}
	values["GOTHROUGH_TLS_KEY_FILE"] = certPath
	if _, err := loadSettings("", root, root, envMap(values)); err == nil || !strings.Contains(err.Error(), "证书") {
		t.Fatalf("invalid key accepted: %v", err)
	}
}
