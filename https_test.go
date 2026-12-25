package transproxy

import (
	"bufio"
	"crypto/tls"
	"io"
	"io/ioutil"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

type testDialer func(string, string) (net.Conn, error)

func (d testDialer) Dial(network, address string) (net.Conn, error) {
	return d(network, address)
}

func startHTTPSConnection(t *testing.T, proxy *HTTPSProxy, proxied, direct testDialer, timeouts ProxyTimeouts) (net.Conn, <-chan struct{}) {
	t.Helper()
	server, client := tcpPair(t)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer server.Close()
		proxy.handleConnection(&TCPConn{TCPConn: server}, proxied, direct, timeouts)
	}()
	return client, done
}

func waitForHTTPSConnection(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("HTTPS connection handler did not release its resources")
	}
}

func TestHTTPSStartReturnsListenError(t *testing.T) {
	old, present := os.LookupEnv("http_proxy")
	os.Setenv("http_proxy", "http://127.0.0.1:9")
	defer func() {
		if present {
			os.Setenv("http_proxy", old)
		} else {
			os.Unsetenv("http_proxy")
		}
	}()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	proxy := NewHTTPSProxy(HTTPSProxyConfig{ListenAddress: l.Addr().String()}, nil)
	if err := proxy.Start(); err == nil {
		t.Fatal("Start succeeded on an occupied address")
	}
}

func TestHTTPSClientHelloTimeout(t *testing.T) {
	proxy := NewHTTPSProxy(HTTPSProxyConfig{}, nil)
	client, done := startHTTPSConnection(t, proxy, nil, nil,
		ProxyTimeouts{HeaderTimeout: 100 * time.Millisecond})
	defer client.Close()
	client.SetDeadline(time.Now().Add(time.Second))
	if _, err := client.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("idle ClientHello connection was not closed: %v", err)
	}
	waitForHTTPSConnection(t, done)
}

func TestHTTPSClientHelloWriteTimeoutClosesDestination(t *testing.T) {
	server, peer := net.Pipe()
	defer peer.Close()
	dialer := testDialer(func(string, string) (net.Conn, error) { return server, nil })
	proxy := NewHTTPSProxy(HTTPSProxyConfig{}, nil)
	client, done := startHTTPSConnection(t, proxy, dialer, nil,
		ProxyTimeouts{HeaderTimeout: 100 * time.Millisecond})
	defer client.Close()
	client.SetDeadline(time.Now().Add(time.Second))
	tlsClient := tls.Client(client, &tls.Config{ServerName: "example.test", InsecureSkipVerify: true})
	if err := tlsClient.Handshake(); err == nil {
		t.Fatal("handshake unexpectedly succeeded with a blocked destination")
	}
	waitForHTTPSConnection(t, done)
	peer.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := peer.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("failed ClientHello write left destination open: %v", err)
	}
}

func TestHTTPSForwardingAndActiveStreaming(t *testing.T) {
	for _, direct := range []bool{false, true} {
		name := "upstream-proxy"
		if direct {
			name = "no-proxy"
		}
		t.Run(name, func(t *testing.T) {
			origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				for i := 0; i < 8; i++ {
					io.WriteString(w, "x")
					w.(http.Flusher).Flush()
					time.Sleep(50 * time.Millisecond)
				}
			}))
			defer origin.Close()
			target, _ := url.Parse(origin.URL)
			addresses := make(chan string, 1)
			dialer := testDialer(func(network, address string) (net.Conn, error) {
				addresses <- address
				return net.DialTimeout(network, target.Host, time.Second)
			})
			unexpected := testDialer(func(string, string) (net.Conn, error) {
				t.Error("selected the wrong proxy route")
				return nil, io.ErrUnexpectedEOF
			})
			config := HTTPSProxyConfig{}
			proxied, bypass := dialer, unexpected
			if direct {
				config.NoProxy.Domains = []string{"example.test"}
				proxied, bypass = unexpected, dialer
			}
			exporter, _ := NewExporter()
			proxy := NewHTTPSProxy(config, exporter)
			client, done := startHTTPSConnection(t, proxy, proxied, bypass,
				ProxyTimeouts{HeaderTimeout: time.Second, IdleTimeout: 200 * time.Millisecond})
			defer client.Close()
			client.SetDeadline(time.Now().Add(3 * time.Second))
			tlsClient := tls.Client(client, &tls.Config{ServerName: "example.test", InsecureSkipVerify: true})
			if err := tlsClient.Handshake(); err != nil {
				t.Fatal(err)
			}
			if address := <-addresses; address != "example.test:443" {
				t.Fatalf("SNI destination = %q", address)
			}
			io.WriteString(tlsClient, "GET / HTTP/1.1\r\nHost: example.test\r\nConnection: close\r\n\r\n")
			resp, err := http.ReadResponse(bufio.NewReader(tlsClient), nil)
			if err != nil {
				t.Fatal(err)
			}
			body, err := ioutil.ReadAll(resp.Body)
			resp.Body.Close()
			tlsClient.Close()
			if err != nil || string(body) != strings.Repeat("x", 8) {
				t.Fatalf("active TLS stream was interrupted: %q, %v", body, err)
			}
			waitForHTTPSConnection(t, done)
		})
	}
}

func TestHTTPSIdlePipeReleasesHalfClosedConnection(t *testing.T) {
	source, client := tcpPair(t)
	defer source.Close()
	defer client.Close()
	dest, peer := tcpPair(t)
	defer dest.Close()
	defer peer.Close()
	done := make(chan struct{})
	go func() {
		Pipe(&TCPConn{TCPConn: source}, withIdleTimeout(dest, 100*time.Millisecond, source))
		close(done)
	}()
	client.CloseWrite()
	waitForHTTPSConnection(t, done)
	peer.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := peer.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("idle upstream connection was not closed: %v", err)
	}
}

func TestHTTPSPipePreservesHalfCloseResponse(t *testing.T) {
	source, client := tcpPair(t)
	defer source.Close()
	defer client.Close()
	dest, peer := tcpPair(t)
	defer dest.Close()
	defer peer.Close()
	done := make(chan struct{})
	go func() {
		Pipe(&TCPConn{TCPConn: source}, withIdleTimeout(dest, time.Second, source))
		close(done)
	}()
	client.SetDeadline(time.Now().Add(2 * time.Second))
	peer.SetDeadline(time.Now().Add(2 * time.Second))
	io.WriteString(client, "request")
	client.CloseWrite()
	request, err := ioutil.ReadAll(peer)
	if err != nil || string(request) != "request" {
		t.Fatalf("half-closed request: %q, %v", request, err)
	}
	io.WriteString(peer, "response")
	peer.CloseWrite()
	reply, err := ioutil.ReadAll(client)
	if err != nil || string(reply) != "response" {
		t.Fatalf("half-closed response: %q, %v", reply, err)
	}
	waitForHTTPSConnection(t, done)
}
