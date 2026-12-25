package transproxy

import (
	"errors"
	"io"
	"net"
	"syscall"
	"testing"
	"time"
)

type acceptResult struct {
	conn net.Conn
	err  error
}

type scriptedListener struct {
	results []acceptResult
	closed  bool
}

func (l *scriptedListener) Accept() (net.Conn, error) {
	if len(l.results) == 0 {
		return nil, errors.New("listener stopped")
	}
	result := l.results[0]
	l.results = l.results[1:]
	return result.conn, result.err
}

func (l *scriptedListener) Close() error   { l.closed = true; return nil }
func (l *scriptedListener) Addr() net.Addr { return &net.TCPAddr{} }

func tcpPair(t *testing.T) (*net.TCPConn, *net.TCPConn) {
	t.Helper()
	l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	client, err := net.DialTCP("tcp4", nil, l.Addr().(*net.TCPAddr))
	if err != nil {
		t.Fatal(err)
	}
	server, err := l.AcceptTCP()
	if err != nil {
		client.Close()
		t.Fatal(err)
	}
	return server, client
}

func TestTCPListenerClosesRejectedConnection(t *testing.T) {
	server, client := net.Pipe()
	defer client.Close()
	l := &TCPListener{&scriptedListener{results: []acceptResult{{conn: server}}}}
	conn, err := l.Accept()
	if conn != nil || err == nil {
		t.Fatalf("Accept() = %v, %v; want nil, error", conn, err)
	}
	if e, ok := err.(net.Error); !ok || !e.Temporary() {
		t.Fatalf("connection-local error is not retryable: %v", err)
	}
	client.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := client.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("rejected connection was not closed: %v", err)
	}
}

func TestTCPListenerOriginalDestinationFailureIsRetryable(t *testing.T) {
	server, client := tcpPair(t)
	defer client.Close()
	server.Close()
	l := &TCPListener{&scriptedListener{results: []acceptResult{{conn: server}}}}
	conn, err := l.Accept()
	if conn != nil || err == nil {
		t.Fatalf("Accept() = %v, %v; want nil, error", conn, err)
	}
	if e, ok := err.(net.Error); !ok || !e.Temporary() {
		t.Fatalf("original destination failure is not retryable: %v", err)
	}
}

func TestServeTCPRecoversFromTemporaryErrors(t *testing.T) {
	server, client := tcpPair(t)
	defer client.Close()
	stopped := errors.New("listener stopped")
	l := &scriptedListener{results: []acceptResult{
		{err: &net.OpError{Op: "accept", Net: "tcp", Err: syscall.EMFILE}},
		{err: connectionAcceptError{errors.New("original destination lookup failed")}},
		{conn: &TCPConn{TCPConn: server}},
		{err: stopped},
	}}
	handled := make(chan struct{})
	err := serveTCP(l, func(conn *TCPConn) {
		conn.Write([]byte("ok"))
		close(handled)
	})
	if err != stopped || !l.closed {
		t.Fatalf("serveTCP() = %v, listener closed = %v", err, l.closed)
	}
	client.SetReadDeadline(time.Now().Add(time.Second))
	data := make([]byte, 2)
	if _, err := io.ReadFull(client, data); err != nil || string(data) != "ok" {
		t.Fatalf("connection after recovery: %q, %v", data, err)
	}
	select {
	case <-handled:
	case <-time.After(time.Second):
		t.Fatal("connection was not handled")
	}
}
