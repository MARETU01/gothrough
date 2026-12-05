package main

import (
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
)

func listenHTTP3(tcpAddr *net.TCPAddr, host string) (net.PacketConn, error) {
	network, address := "udp", tcpAddr.String()
	if host != "" {
		address = net.JoinHostPort(host, strconv.Itoa(tcpAddr.Port))
		// An explicit IP wildcard selects its own address family on every platform.
		if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
			network = "udp6"
			if ip.To4() != nil {
				network = "udp4"
			}
		}
	}
	conn, err := net.ListenPacket(network, address)
	if err != nil {
		return nil, fmt.Errorf("监听 HTTP/3 UDP %s 失败: %w", address, err)
	}
	return conn, nil
}

func configureHTTP3(tcp *http.Server, advertisedPort int, udpIP net.IP) *http3.Server {
	router := tcp.Handler
	h3 := &http3.Server{
		Port:              advertisedPort,
		TLSConfig:         tcp.TLSConfig.Clone(),
		QUICConfig:        &quic.Config{MaxIdleTimeout: tcp.IdleTimeout, Allow0RTT: false},
		ReadHeaderTimeout: tcp.ReadHeaderTimeout,
		IdleTimeout:       tcp.IdleTimeout,
		MaxHeaderBytes:    tcp.MaxHeaderBytes,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// HTTP/3 exposes request deadlines on the stream, not on the server.
			_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(tcp.ReadTimeout))
			router.ServeHTTP(w, r)
		}),
	}
	tcp.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if udpIP == nil || canAdvertiseHTTP3(r, udpIP) {
			// The library advertises only after registering its UDP listener.
			_ = h3.SetQUICHeaders(w.Header())
		}
		router.ServeHTTP(w, r)
	})
	return h3
}

func canAdvertiseHTTP3(r *http.Request, udpIP net.IP) bool {
	local, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	if !ok || !coversHTTP3IP(udpIP, local.IP) {
		return false
	}
	// Alt-Svc keeps the origin's host. For IP origins also check that address.
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = strings.Trim(r.Host, "[]")
	}
	ip := net.ParseIP(host)
	return ip == nil || coversHTTP3IP(udpIP, ip)
}

func coversHTTP3IP(udpIP, ip net.IP) bool {
	if udpIP.IsUnspecified() {
		return ip != nil && (udpIP.To4() != nil) == (ip.To4() != nil)
	}
	return udpIP.Equal(ip)
}
