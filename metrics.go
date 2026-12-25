package transproxy

import (
	"os"

	"github.com/prometheus/client_golang/prometheus"
)

var (
	defaultListenPort = ":3134"
)

type Exporter struct {
	Nodename          prometheus.Labels
	ProxyHTTPTotal    *prometheus.CounterVec
	ProxyHTTPSTotal   *prometheus.CounterVec
	NoProxyHTTPTotal  *prometheus.CounterVec
	NoProxyHTTPSTotal *prometheus.CounterVec
}

func NewExporter() (*Exporter, error) {
	transproxyLabels := []string{"nodename"}

	hostname, err := os.Hostname()
	if err != nil {
		hostname = "unknown"
	}

	return &Exporter{
		Nodename: prometheus.Labels{
			"nodename": hostname,
		},
		ProxyHTTPTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "transproxy_proxy_http_total",
			Help: "transproxy counter of forwarded http packets",
		}, transproxyLabels),
		ProxyHTTPSTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "transproxy_proxy_https_total",
			Help: "transproxy counter of forwarded https packets",
		}, transproxyLabels),
		NoProxyHTTPTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "transproxy_noproxy_http_total",
			Help: "transproxy counter of not forwarded http packets",
		}, transproxyLabels),
		NoProxyHTTPSTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "transproxy_noproxy_https_total",
			Help: "transproxy counter of not forwarded https packets",
		}, transproxyLabels),
	}, nil
}

func (e *Exporter) Describe(ch chan<- *prometheus.Desc) {
	e.ProxyHTTPTotal.Describe(ch)
	e.ProxyHTTPSTotal.Describe(ch)
	e.NoProxyHTTPTotal.Describe(ch)
	e.NoProxyHTTPSTotal.Describe(ch)
}
func (e *Exporter) Collect(ch chan<- prometheus.Metric) {
	e.ProxyHTTPTotal.Collect(ch)
	e.ProxyHTTPSTotal.Collect(ch)
	e.NoProxyHTTPTotal.Collect(ch)
	e.NoProxyHTTPSTotal.Collect(ch)
}
