package server

import (
	"log/slog"
	"net/http"
	"net/netip"
	"time"

	"github.com/aruma256/nazobu/backend/internal/auth"
	"github.com/aruma256/nazobu/backend/internal/logging"
)

func withAccessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		var userIDRecorder auth.UserIDRecorder
		r = r.WithContext(auth.WithUserIDRecorder(r.Context(), &userIDRecorder))
		next.ServeHTTP(rec, r)

		attrs := []any{
			"method", r.Method,
			"route", r.Pattern,
			"status", rec.status,
			"duration_ms", time.Since(start).Milliseconds(),
		}
		if r.Pattern != "" && rec.status != http.StatusNotFound {
			attrs = append(attrs, "path", r.URL.Path)
		}
		if id := userIDRecorder.UserIDAfterHandler(); id != "" {
			attrs = append(attrs, logging.ID("user_id", id))
		}
		if ip, ok := clientIP(r.Header); ok {
			attrs = append(attrs, "client_ip", ip)
		}
		slog.InfoContext(r.Context(), "http request", attrs...)
	})
}

// 本番の入口は Cloudflare Tunnel だけなので、クライアントはこのヘッダーを偽装できない。
// RemoteAddr は常に frontend コンテナになるため使わない。
func clientIP(h http.Header) (string, bool) {
	addr, err := netip.ParseAddr(h.Get("CF-Connecting-IP"))
	if err != nil {
		return "", false
	}
	// zone には任意の文字列が入り得るので落とす。
	return addr.WithZone("").String(), true
}

type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (r *statusRecorder) WriteHeader(code int) {
	if !r.wroteHeader {
		r.status = code
		r.wroteHeader = true
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	r.wroteHeader = true
	return r.ResponseWriter.Write(b)
}

// MCP の Streamable HTTP（SSE）が http.Flusher を型アサーションで使うため明示的に委譲する。
func (r *statusRecorder) Flush() {
	r.wroteHeader = true
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// http.ResponseController が元の ResponseWriter に辿り着けるようにする。
func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}
