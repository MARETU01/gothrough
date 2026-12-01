package main

import (
	"net/http"
	"time"

	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
)

func configureHTTP3(tcp *http.Server, advertisedPort int) *http3.Server {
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
		// The library advertises only after registering its UDP listener.
		_ = h3.SetQUICHeaders(w.Header())
		router.ServeHTTP(w, r)
	})
	return h3
}
