// Desktop WebSocket bridge — proxies the browser's noVNC (RFB.js) client
// through to the sandbox container's own websockify bridge using Go's standard
// httputil.ReverseProxy.
package api

import (
	"net/http"
	"net/http/httputil"
	"net/url"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/logging"
)

// HandleDesktopWSBridge reverse-proxies the browser's noVNC WebSocket to
// http://<desktopAddr>/ (sandbox's websockify bridge). Origin checks mirror
// wsUpgrader so disallowed cross-origin pages are rejected before proxying.
func HandleDesktopWSBridge(desktopAddr string) http.HandlerFunc {
	if desktopAddr == "" {
		return func(w http.ResponseWriter, _ *http.Request) {
			writeError(w, apperr.DesktopUnavailable, nil)
		}
	}
	target := &url.URL{Scheme: "http", Host: desktopAddr}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.URL.Path = "/"
			pr.Out.URL.RawPath = ""
			pr.Out.Host = target.Host
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			wrapped := apperr.Wrap(apperr.DesktopUnavailable, err, "dial %s", desktopAddr)
			logging.Failure("open sandbox desktop", wrapped)
			writeError(w, apperr.DesktopUnavailable, wrapped)
		},
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if !wsUpgrader.CheckOrigin(r) {
			http.Error(w, "origin not allowed", http.StatusForbidden)
			return
		}
		proxy.ServeHTTP(w, r)
	}
}
