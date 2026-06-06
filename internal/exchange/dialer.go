package exchange

import (
	"crypto/tls"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

// proxyEnvVars lists environment variables checked for proxy configuration,
// in priority order. SCRAPER_PROXY takes precedence, then HTTPS_PROXY, then HTTP_PROXY.
var proxyEnvVars = []string{"SCRAPER_PROXY", "HTTPS_PROXY", "HTTP_PROXY"}

// resolveProxy returns the proxy URL configured via environment variables, or nil.
func resolveProxy() *url.URL {
	for _, env := range proxyEnvVars {
		s := strings.TrimSpace(os.Getenv(env))
		if s == "" {
			continue
		}
		pu, err := url.Parse(s)
		if err != nil {
			log.Printf("[exchange] invalid proxy %s=%s: %v", env, s, err)
			continue
		}
		log.Printf("[exchange] using proxy: %s=%s", env, s)
		return pu
	}
	return nil
}

// NewDialer creates a gorilla/websocket Dialer with proxy support.
// Proxies are resolved from: SCRAPER_PROXY > HTTPS_PROXY > HTTP_PROXY.
// Falls back to http.ProxyFromEnvironment if none are set.
func NewDialer() *websocket.Dialer {
	d := &websocket.Dialer{
		Proxy:            http.ProxyFromEnvironment,
		HandshakeTimeout: 15 * time.Second,
		TLSClientConfig:  &tls.Config{InsecureSkipVerify: true},
	}

	if pu := resolveProxy(); pu != nil {
		proxyURL := pu
		d.Proxy = func(*http.Request) (*url.URL, error) {
			return proxyURL, nil
		}
	}

	return d
}
