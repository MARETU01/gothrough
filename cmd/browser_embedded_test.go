//go:build embedweb

package main

import "testing"

func TestBrowserURL(t *testing.T) {
	for _, test := range []struct {
		protocol string
		host     string
		port     int
		want     string
	}{
		{"http", "0.0.0.0", 9815, "http://localhost:9815"},
		{"http", "::", 9000, "http://localhost:9000"},
		{"http", "", 9000, "http://localhost:9000"},
		{"https", "::1", 8443, "https://[::1]:8443"},
		{"https", "share.example.test", 8443, "https://share.example.test:8443"},
	} {
		if got := browserURL(test.protocol, test.host, test.port); got != test.want {
			t.Errorf("browserURL(%q, %q, %d) = %q, want %q", test.protocol, test.host, test.port, got, test.want)
		}
	}
}
