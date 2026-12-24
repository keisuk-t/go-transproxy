package transproxy

import (
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/cybozu-go/netutil"
	"github.com/cybozu-go/transocks"
)

type TCPListener struct {
	net.Listener
}

type TCPConn struct {
	*net.TCPConn
	OrigAddr string // ip:port
}

func NewTCPListener(listenAddress string) (*TCPListener, error) {
	l, err := net.Listen("tcp", listenAddress)
	if err != nil {
		return nil, err
	}
	return &TCPListener{
		Listener: l,
	}, nil
}

func (l *TCPListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		// Go 1.12 does not mark ENFILE temporary. Both http.Serve and
		// ListenTCP rely on Temporary to keep accepting after fd exhaustion.
		if isFDExhaustion(err) {
			return nil, &temporaryAcceptError{err}
		}
		return c, err
	}

	tc, ok := c.(*net.TCPConn)
	if !ok {
		c.Close()
		return nil, fmt.Errorf("Accepted non-TCP connection - %v", c)
	}

	origAddr, err := transocks.GetOriginalDST(tc)
	if err != nil {
		c.Close()
		return nil, &temporaryAcceptError{fmt.Errorf("GetOriginalDST failed - %s", err)}
	}

	log.Printf("debug: OriginalDST: %s", origAddr)
	log.Printf("debug: LocalAddr: %s", tc.LocalAddr().String())
	log.Printf("debug: RemoteAddr: %s", tc.RemoteAddr().String())

	return &TCPConn{tc, origAddr.String()}, nil
}

func isFDExhaustion(err error) bool {
	if op, ok := err.(*net.OpError); ok {
		err = op.Err
	}
	if sys, ok := err.(*os.SyscallError); ok {
		err = sys.Err
	}
	return err == syscall.EMFILE || err == syscall.ENFILE
}

type temporaryAcceptError struct{ error }

func (e *temporaryAcceptError) Unwrap() error   { return e.error }
func (e *temporaryAcceptError) Temporary() bool { return true }
func (e *temporaryAcceptError) Timeout() bool   { return false }

func ListenTCP(listenAddress string, handler func(tc *TCPConn)) {
	l, err := NewTCPListener(listenAddress)
	if err != nil {
		log.Fatalf("alert: Error listening for tcp connections - %s", err.Error())
	}

	defer l.Close()

	const initialDelay = 10 * time.Millisecond
	delay := initialDelay
	for {
		conn, err := l.Accept() // wait here
		if err != nil {
			if ne, ok := err.(net.Error); !ok || !(ne.Temporary() || ne.Timeout()) {
				log.Printf("error: Error accepting new connection - %s", err)
				return
			}
			log.Printf("warn: Accept failed: %s, retrying in %s", err, delay)
			time.Sleep(delay)
			delay *= 2
			if delay > 2*time.Second {
				delay = 2 * time.Second
			}
			continue
		}
		delay = initialDelay

		log.Printf("debug: Accepted new connection")

		go func(conn net.Conn) {
			defer func() {
				conn.Close()
			}()

			tc, _ := conn.(*TCPConn)

			handler(tc)
		}(conn)
	}
}

var pool = sync.Pool{
	New: func() interface{} {
		return make([]byte, 64<<10)
	},
}

const pipeIdleTimeout = 2 * time.Hour

// Wrap the reader so CopyBuffer observes activity even on one-way streams.
type pipeReader struct {
	net.Conn
	peer net.Conn
}

func (r pipeReader) refreshDeadline() error {
	deadline := time.Now().Add(pipeIdleTimeout)
	if err := r.SetDeadline(deadline); err != nil {
		return err
	}
	return r.peer.SetDeadline(deadline)
}

func (r pipeReader) Read(p []byte) (int, error) {
	n, err := r.Conn.Read(p)
	if n > 0 && err == nil {
		err = r.refreshDeadline()
	}
	return n, err
}

func Pipe(srcConn *TCPConn, destConn net.Conn) {
	defer destConn.Close()

	src := pipeReader{srcConn, destConn}
	dest := pipeReader{destConn, srcConn}
	if err := src.refreshDeadline(); err != nil {
		log.Printf("error: Failed to set pipe deadline - %s", err)
		return
	}

	log.Printf("debug: Start proxy")

	wg := &sync.WaitGroup{}

	wg.Add(1)
	go func() error {
		defer func() {
			wg.Done()
		}()

		buf := pool.Get().([]byte)
		_, err := io.CopyBuffer(destConn, src, buf)
		pool.Put(buf)
		if hc, ok := destConn.(netutil.HalfCloser); ok {
			hc.CloseWrite()
		}
		srcConn.CloseRead()
		return err
	}()

	wg.Add(1)
	go func() error {
		defer func() {
			wg.Done()
		}()

		buf := pool.Get().([]byte)
		_, err := io.CopyBuffer(srcConn, dest, buf)
		pool.Put(buf)
		srcConn.CloseWrite()
		if hc, ok := destConn.(netutil.HalfCloser); ok {
			hc.CloseRead()
		}
		return err
	}()

	wg.Wait()

	log.Printf("debug: End proxy")
}

type NoProxy struct {
	IPs     []string
	CIDRs   []*net.IPNet
	Domains []string
}

func httpProxyFromRule(noProxy NoProxy) func(*http.Request) (*url.URL, error) {
	return func(req *http.Request) (*url.URL, error) {
		if useProxy(noProxy, strings.Split(req.Host, ":")[0]) {

			return http.ProxyFromEnvironment(req)
		} else {
			return nil, nil
		}
	}
}

func useProxy(noProxy NoProxy, target string) bool {
	// TODO resolve target domain

	for _, d := range noProxy.Domains {
		if strings.HasSuffix(target, d) {
			log.Printf("debug: NO_PROXY: Matched no_proxy domain. Direct for %s", target)
			return false
		}
	}

	for _, ip := range noProxy.IPs {
		if ip == target {
			log.Printf("debug: NO_PROXY: Matched no_proxy ip. Direct for %s", target)
			return false
		}
	}

	for _, cidr := range noProxy.CIDRs {
		targetIP := net.ParseIP(target)
		if cidr.Contains(targetIP) {
			log.Printf("debug: NO_PROXY: Matched no_proxy cidr. Direct for %s", target)
			return false
		}
	}

	log.Printf("debug: Use proxy for %s", target)
	return true
}
