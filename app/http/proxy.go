package http

import (
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
)

// Proxy mounts a reverse-proxy gateway under prefix forwarding requests to targetURL.
// The matched prefix is stripped before forwarding to upstream.
func (k *Kernel) Proxy(prefix, targetURL string) error {
	target, err := url.Parse(targetURL)
	if err != nil || target.Scheme == "" || target.Host == "" {
		return fmt.Errorf("http: invalid proxy target %q", targetURL)
	}
	cleanPrefix := strings.TrimSuffix(prefix, "/")
	if cleanPrefix == "" || !strings.HasPrefix(cleanPrefix, "/") {
		return fmt.Errorf("http: invalid proxy prefix %q", prefix)
	}

	proxy := httputil.NewSingleHostReverseProxy(target)
	origDirector := proxy.Director
	proxy.Director = func(req *http.Request) {
		origDirector(req)
		req.URL.Path = strings.TrimPrefix(req.URL.Path, cleanPrefix)
		if req.URL.Path == "" {
			req.URL.Path = "/"
		}
		req.Host = target.Host
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, _ error) {
		JSONError(w, http.StatusBadGateway, "upstream gateway error")
	}

	k.Router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if req.URL.Path == cleanPrefix || strings.HasPrefix(req.URL.Path, cleanPrefix+"/") {
				proxy.ServeHTTP(w, req)
				return
			}
			next.ServeHTTP(w, req)
		})
	})
	return nil
}
