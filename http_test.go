package transproxy

import (
	"bufio"
	"io"
	"io/ioutil"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func startHTTPTestProxy(t *testing.T, timeouts ProxyTimeouts, listener net.Listener) (string, func()) {
	t.Helper()
	exporter, err := NewExporter()
	if err != nil {
		t.Fatal(err)
	}
	if listener == nil {
		listener, err = net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
	}
	proxy := NewHTTPProxy(HTTPProxyConfig{NoProxy: NoProxy{Domains: []string{"127.0.0.1"}}}, exporter)
	server := proxy.server(timeouts)
	done := make(chan error, 1)
	go func() { done <- server.Serve(idleTimeoutListener{listener, timeouts.IdleTimeout}) }()
	return listener.Addr().String(), func() {
		server.Close()
		<-done
	}
}

func getThroughHTTPProxy(t *testing.T, address, origin string) (*http.Response, error) {
	t.Helper()
	target, err := url.Parse(origin)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest("GET", "http://"+address+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = target.Host
	req.Close = true
	return (&http.Client{Timeout: 3 * time.Second}).Do(req)
}

func TestHTTPStartReturnsListenError(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	proxy := NewHTTPProxy(HTTPProxyConfig{ListenAddress: l.Addr().String()}, nil)
	if err := proxy.Start(); err == nil {
		t.Fatal("Start succeeded on an occupied address")
	}
}

type temporaryErrorListener struct {
	net.Listener
	failed bool
}

func (l *temporaryErrorListener) Accept() (net.Conn, error) {
	if !l.failed {
		l.failed = true
		return nil, connectionAcceptError{io.ErrUnexpectedEOF}
	}
	return l.Listener.Accept()
}

func TestHTTPRecoversFromConnectionAcceptError(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "ok")
	}))
	defer origin.Close()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address, stop := startHTTPTestProxy(t, ProxyTimeouts{ConnectTimeout: time.Second, HeaderTimeout: time.Second, IdleTimeout: time.Second},
		&temporaryErrorListener{Listener: l})
	defer stop()
	for i := 0; i < 2; i++ {
		resp, err := getThroughHTTPProxy(t, address, origin.URL)
		if err != nil {
			t.Fatal(err)
		}
		body, err := ioutil.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 || string(body) != "ok" {
			t.Fatalf("response after accept recovery: %q, %v, status %d", body, err, resp.StatusCode)
		}
	}
}

func TestHTTPHeaderTimeout(t *testing.T) {
	address, stop := startHTTPTestProxy(t, ProxyTimeouts{ConnectTimeout: time.Second, HeaderTimeout: 100 * time.Millisecond, IdleTimeout: time.Second}, nil)
	defer stop()
	conn, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(2 * time.Second))
	conn.Write([]byte("GET / HTTP/1.1\r\nHost:"))
	start := time.Now()
	_, err = bufio.NewReader(conn).ReadString('\n')
	if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatal("incomplete request headers were not timed out")
	}
	if elapsed := time.Since(start); elapsed > 800*time.Millisecond {
		t.Fatalf("header timeout took %s", elapsed)
	}
}

func TestHTTPUpstreamHeaderTimeout(t *testing.T) {
	release := make(chan struct{})
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
	}))
	defer origin.Close()
	defer close(release)
	address, stop := startHTTPTestProxy(t, ProxyTimeouts{ConnectTimeout: time.Second, HeaderTimeout: 100 * time.Millisecond, IdleTimeout: time.Second}, nil)
	defer stop()
	start := time.Now()
	resp, err := getThroughHTTPProxy(t, address, origin.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusInternalServerError || time.Since(start) > 800*time.Millisecond {
		t.Fatalf("stalled upstream: status %d after %s", resp.StatusCode, time.Since(start))
	}
}

func TestHTTPIdleRequestBodyTimeout(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ioutil.ReadAll(r.Body)
	}))
	defer origin.Close()
	address, stop := startHTTPTestProxy(t, ProxyTimeouts{ConnectTimeout: time.Second, HeaderTimeout: time.Second, IdleTimeout: 100 * time.Millisecond}, nil)
	defer stop()
	target, _ := url.Parse(origin.URL)
	conn, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(time.Second))
	io.WriteString(conn, "POST / HTTP/1.1\r\nHost: "+target.Host+"\r\nContent-Length: 10\r\n\r\nx")
	data, err := ioutil.ReadAll(conn)
	if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatalf("idle request body retained connection: %q, %v", data, err)
	}
}

func TestHTTPActiveStreamingSurvivesIdleTimeout(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for i := 0; i < 8; i++ {
			io.WriteString(w, "x")
			w.(http.Flusher).Flush()
			time.Sleep(50 * time.Millisecond)
		}
	}))
	defer origin.Close()
	address, stop := startHTTPTestProxy(t, ProxyTimeouts{ConnectTimeout: time.Second, HeaderTimeout: time.Second, IdleTimeout: 200 * time.Millisecond}, nil)
	defer stop()
	resp, err := getThroughHTTPProxy(t, address, origin.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := ioutil.ReadAll(resp.Body)
	if err != nil || string(body) != strings.Repeat("x", 8) {
		t.Fatalf("active stream was interrupted: %q, %v", body, err)
	}
}
