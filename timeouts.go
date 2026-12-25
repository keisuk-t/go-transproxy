package transproxy

import (
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/cybozu-go/netutil"
)

type ProxyTimeouts struct {
	ConnectTimeout time.Duration
	HeaderTimeout  time.Duration
	IdleTimeout    time.Duration
}

func (t ProxyTimeouts) withDefaults() (ProxyTimeouts, error) {
	if t.ConnectTimeout < 0 || t.HeaderTimeout < 0 {
		return t, fmt.Errorf("proxy connect and header timeouts must not be negative")
	}
	if t.ConnectTimeout == 0 {
		t.ConnectTimeout = 10 * time.Second
	}
	if t.HeaderTimeout == 0 {
		t.HeaderTimeout = 10 * time.Second
	}
	if t.IdleTimeout == 0 {
		t.IdleTimeout = 5 * time.Minute
	}
	return t, nil
}

type connectionActivity struct {
	sync.Mutex
	timeout time.Duration
	last    time.Time
	conns   []*idleTimeoutConn
}

type idleTimeoutConn struct {
	net.Conn
	activity      *connectionActivity
	readDeadline  time.Time
	writeDeadline time.Time
}

func withIdleTimeout(conn net.Conn, timeout time.Duration, peers ...net.Conn) net.Conn {
	if timeout <= 0 {
		return conn
	}
	a := &connectionActivity{timeout: timeout, last: time.Now()}
	wrapped := &idleTimeoutConn{Conn: conn, activity: a}
	a.conns = append(a.conns, wrapped)
	for _, peer := range peers {
		a.conns = append(a.conns, &idleTimeoutConn{Conn: peer, activity: a})
	}
	a.touch()
	return wrapped
}

func earlierDeadline(idle, explicit time.Time) time.Time {
	if !explicit.IsZero() && explicit.Before(idle) {
		return explicit
	}
	return idle
}

func (c *idleTimeoutConn) applyDeadlines() error {
	idle := c.activity.last.Add(c.activity.timeout)
	err := c.Conn.SetReadDeadline(earlierDeadline(idle, c.readDeadline))
	writeErr := c.Conn.SetWriteDeadline(earlierDeadline(idle, c.writeDeadline))
	if err != nil {
		return err
	}
	return writeErr
}

func (a *connectionActivity) touch() {
	a.Lock()
	defer a.Unlock()
	a.last = time.Now()
	for _, c := range a.conns {
		c.applyDeadlines()
	}
}

func (c *idleTimeoutConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.activity.touch()
	}
	return n, err
}

func (c *idleTimeoutConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	if n > 0 {
		c.activity.touch()
	}
	return n, err
}

// net/http sets its own header deadlines; activity must not extend those.
func (c *idleTimeoutConn) SetReadDeadline(t time.Time) error {
	c.activity.Lock()
	defer c.activity.Unlock()
	c.readDeadline = t
	return c.applyDeadlines()
}

func (c *idleTimeoutConn) SetWriteDeadline(t time.Time) error {
	c.activity.Lock()
	defer c.activity.Unlock()
	c.writeDeadline = t
	return c.applyDeadlines()
}

func (c *idleTimeoutConn) SetDeadline(t time.Time) error {
	c.activity.Lock()
	defer c.activity.Unlock()
	c.readDeadline, c.writeDeadline = t, t
	return c.applyDeadlines()
}

func (c *idleTimeoutConn) CloseRead() error {
	if hc, ok := c.Conn.(netutil.HalfCloser); ok {
		return hc.CloseRead()
	}
	return nil
}

func (c *idleTimeoutConn) CloseWrite() error {
	if hc, ok := c.Conn.(netutil.HalfCloser); ok {
		return hc.CloseWrite()
	}
	return nil
}

type idleTimeoutListener struct {
	net.Listener
	timeout time.Duration
}

func (l idleTimeoutListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return withIdleTimeout(c, l.timeout), nil
}
