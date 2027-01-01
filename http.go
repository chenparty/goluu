package goluu

import (
	"context"
	"net/http"
	"time"
)

// registerHealthRoutes 注册存活与就绪探针。
func (a *App) registerHealthRoutes() {
	a.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	a.mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := a.Ready(ctx); err != nil {
			writeError(w, r, http.StatusServiceUnavailable, CodeNotReady, err.Error(), nil)
			return
		}
		JSON(w, http.StatusOK, map[string]string{"status": "ready"})
	})
}

// httpHandler 按「trace → logger → requestID → accessLog → recover → timeout → throttle → 自定义中间件 → mux」组装中间件链。
func (a *App) httpHandler() http.Handler {
	var h http.Handler = jsonErrorFallback(a.mux)
	for i := len(a.middlewares) - 1; i >= 0; i-- {
		h = a.middlewares[i](h)
	}
	if a.cfg.HTTP != nil {
		if limit := a.cfg.HTTP.MaxConcurrentRequests; limit > 0 {
			h = throttle(limit)(h)
		}
		h = timeoutMiddleware(a.cfg.HTTP.RequestTimeout)(h)
	}
	h = recoverer(a.logger)(h)
	h = accessLog(a.logger)(h)
	h = requestIDMiddleware(h)
	h = withLogger(a.logger)(h)
	h = TraceMiddleware(h)
	return h
}
