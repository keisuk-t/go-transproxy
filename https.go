package transproxy

import (
	"log"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/inconshreveable/go-vhost"
	"golang.org/x/net/proxy"
)

type HTTPSProxy struct {
	HTTPSProxyConfig
	exporter *Exporter
}

type HTTPSProxyConfig struct {
	ListenAddress string
	NoProxy       NoProxy
	Timeouts      ProxyTimeouts
}

func NewHTTPSProxy(c HTTPSProxyConfig, e *Exporter) *HTTPSProxy {
	return &HTTPSProxy{
		HTTPSProxyConfig: c,
		exporter:         e,
	}
}

func (s HTTPSProxy) Start() error {
	timeouts, err := s.Timeouts.withDefaults()
	if err != nil {
		return err
	}
	dialer := &net.Dialer{
		Timeout:   timeouts.ConnectTimeout,
		KeepAlive: 3 * time.Minute,
		DualStack: true,
	}
	u, err := url.Parse(os.Getenv("http_proxy"))
	if err != nil {
		return err
	}

	pdialer, err := proxy.FromURL(u, dialer)
	if err != nil {
		return err
	}

	l, err := NewTCPListener(s.ListenAddress)
	if err != nil {
		return err
	}

	log.Printf("info: Start listener on %s category='HTTPS-Proxy'", s.ListenAddress)

	go func() {
		if err := serveTCP(l, func(tc *TCPConn) {
			s.handleConnection(tc, pdialer, dialer, timeouts)
		}); err != nil {
			log.Printf("error: HTTPS listener stopped - %s", err.Error())
		}
	}()
	return nil
}

func (s HTTPSProxy) handleConnection(tc *TCPConn, pdialer, npdialer proxy.Dialer, timeouts ProxyTimeouts) {
	tc.SetReadDeadline(time.Now().Add(timeouts.HeaderTimeout))
	tlsConn, err := vhost.TLS(tc)
	if err != nil {
		log.Printf("error: Failed handling TLS connection - %s", err.Error())
		return
	}

	defer func() {
		tlsConn.Free()
	}()
	tc.SetReadDeadline(time.Time{})

	origServer := tlsConn.Host()
	if origServer == "" {
		log.Printf("warn: Cannot get SNI, so fallback using `SO_ORIGINAL_DST` or `IP6T_SO_ORIGINAL_DST`")
		origServer = tc.OrigAddr // IPAddress:Port

		// TODO getting domain from origAddr, then check whether we should use proxy or not
	} else {
		log.Printf("debug: SNI: %s", origServer)
		origServer = net.JoinHostPort(origServer, "443")
	}

	// access logging
	host, _, _ := net.SplitHostPort(tc.RemoteAddr().String())
	log.Printf("info: category='HTTPS-Proxy' remoteAddr='%s' method=CONNECT host='%s'", host, origServer)

	var destConn net.Conn
	if useProxy(s.NoProxy, strings.Split(origServer, ":")[0]) {

		destConn, err = pdialer.Dial("tcp", origServer)
	} else {
		destConn, err = npdialer.Dial("tcp", origServer)
	}

	if err != nil {
		log.Printf("warn: Failed to connect to destination - %s", err.Error())
		return
	}
	defer destConn.Close()

	// First, write ClientHello to real destination because we have already read it
	ch := tlsConn.ClientHelloMsg.Raw
	chSize := len(ch)
	chHeader := []byte{0x16, 0x03, 0x01, byte(chSize >> 8), byte(chSize)}
	chRecord := append(chHeader, ch...)
	destConn.SetWriteDeadline(time.Now().Add(timeouts.HeaderTimeout))
	if _, err := destConn.Write(chRecord); err != nil {
		log.Printf("warn: Failed forwarding ClientHello - %s", err.Error())
		return
	}
	destConn.SetDeadline(time.Time{})

	// Then, pipe the data
	Pipe(tc, withIdleTimeout(destConn, timeouts.IdleTimeout, tc))

	s.exporter.ProxyHttpsTotal.With(s.exporter.Nodename).Inc()
}
