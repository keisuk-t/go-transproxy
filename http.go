package transproxy

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"time"

	"github.com/elazarl/goproxy"
)

type HTTPProxy struct {
	HTTPProxyConfig
	exporter *Exporter
}

type HTTPProxyConfig struct {
	ListenAddress string
	NoProxy       NoProxy
	Verbose       bool
	Timeouts      ProxyTimeouts
}

func NewHTTPProxy(c HTTPProxyConfig, e *Exporter) *HTTPProxy {
	return &HTTPProxy{
		HTTPProxyConfig: c,
		exporter:        e,
	}
}

func (s HTTPProxy) Start() error {
	timeouts, err := s.Timeouts.withDefaults()
	if err != nil {
		return err
	}
	l, err := NewTCPListener(s.ListenAddress)
	if err != nil {
		return err
	}

	server := s.server(timeouts)
	log.Printf("info: Start listener on %s category='HTTP-Proxy'", s.ListenAddress)
	go func() {
		if err := server.Serve(idleTimeoutListener{l, timeouts.IdleTimeout}); err != nil && err != http.ErrServerClosed {
			log.Printf("error: HTTP listener stopped - %s", err.Error())
		}
	}()
	return nil
}

func (s HTTPProxy) server(timeouts ProxyTimeouts) *http.Server {
	proxy := goproxy.NewProxyHttpServer()
	proxy.Tr.Proxy = httpProxyFromRule(s.NoProxy)
	dialer := &net.Dialer{Timeout: timeouts.ConnectTimeout, KeepAlive: 3 * time.Minute, DualStack: true}
	proxy.Tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := dialer.DialContext(ctx, network, address)
		if err != nil {
			return nil, err
		}
		return withIdleTimeout(conn, timeouts.IdleTimeout), nil
	}
	proxy.Tr.ResponseHeaderTimeout = timeouts.HeaderTimeout
	proxy.Tr.TLSHandshakeTimeout = timeouts.HeaderTimeout
	proxy.Tr.IdleConnTimeout = timeouts.IdleTimeout
	proxy.Tr.MaxIdleConns = 100
	proxy.Verbose = s.Verbose

	proxy.NonproxyHandler = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		log.Printf("debug: Accept: %s, %s", req.Host, req.URL)
		if req.Host == "" {
			// TODO use origAddr from TCPCon
			fmt.Fprintln(w, "Cannot handle requests without Host header, e.g., HTTP 1.0")
			return
		}

		// Convert to proxy request (abs URL request) for passing goproxy handler
		req.URL.Scheme = "http"
		req.URL.Host = req.Host

		// access logging
		host, _, _ := net.SplitHostPort(req.RemoteAddr)
		log.Printf("info: category='HTTP-Proxy' remoteAddr='%s' method='%s' url='%s'", host, req.Method, req.URL)

		// proxy to real target
		proxy.ServeHTTP(flushingResponseWriter{w}, req)

		s.exporter.ProxyHttpTotal.With(s.exporter.Nodename).Inc()
	})

	return &http.Server{
		Handler:           proxy,
		ReadHeaderTimeout: timeouts.HeaderTimeout,
		IdleTimeout:       timeouts.IdleTimeout,
	}
}

type flushingResponseWriter struct {
	http.ResponseWriter
}

func (w flushingResponseWriter) Write(p []byte) (int, error) {
	n, err := w.ResponseWriter.Write(p)
	// Buffered heartbeats must reach the socket to keep an active stream alive.
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
	return n, err
}
