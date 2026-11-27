package httpapi

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/go-chi/chi/v5/middleware"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/applog"
)

// reqInfo — изменяемые сведения о запросе (заполняются по ходу обработки).
type reqInfo struct {
	uid *int64
}

const reqInfoKey ctxKey = 2

func requestInfo(r *http.Request) *reqInfo {
	ri, _ := r.Context().Value(reqInfoKey).(*reqInfo)
	return ri
}

// statusWriter запоминает HTTP-код и ошибку, которую обработчик хочет отразить в журнале.
type statusWriter struct {
	http.ResponseWriter
	status    int
	wrote     bool
	err       error
	errModule string
}

func (w *statusWriter) WriteHeader(code int) {
	if !w.wrote {
		w.status, w.wrote = code, true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if !w.wrote {
		w.status, w.wrote = http.StatusOK, true
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// noteErr прикрепляет ошибку к ответу: при коде ≥ 500 она попадёт в журнал с указанным модулем.
func noteErr(w http.ResponseWriter, module string, err error) {
	if sw, ok := w.(*statusWriter); ok {
		sw.err, sw.errModule = err, module
	}
}

// observe — журналирование ответов 5xx и перехват паник (замена middleware.Recoverer).
func (s *Server) observe(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ri := &reqInfo{}
		r = r.WithContext(context.WithValue(r.Context(), reqInfoKey, ri))
		sw := &statusWriter{ResponseWriter: w}
		start := time.Now()
		defer func() {
			rec := recover()
			if rec == http.ErrAbortHandler {
				panic(rec)
			}
			base := applog.Entry{Module: "http", RequestID: middleware.GetReqID(r.Context()), UserID: ri.uid, Path: r.URL.Path}
			if rec != nil {
				base.Level = applog.LevelCritical
				base.Message = fmt.Sprintf("паника при обработке запроса: %v", rec)
				base.Status = http.StatusInternalServerError
				base.Details = map[string]any{"method": r.Method, "stack": string(debug.Stack())}
				applog.Write(base)
				if !sw.wrote {
					writeErr(sw, http.StatusInternalServerError, "internal_error")
				}
				return
			}
			if sw.status >= 500 {
				base.Level = applog.LevelError
				base.Status = sw.status
				base.Message = fmt.Sprintf("%s %s → HTTP %d", r.Method, r.URL.Path, sw.status)
				base.Details = map[string]any{"method": r.Method, "duration_ms": time.Since(start).Milliseconds()}
				if sw.err != nil {
					base.Module = sw.errModule
					base.Details["error"] = sw.err
				}
				applog.Write(base)
			}
		}()
		next.ServeHTTP(sw, r)
	})
}

// clientIP — IP клиента (после middleware.RealIP), без порта.
func clientIP(r *http.Request) string {
	h := r.RemoteAddr
	if host, _, err := net.SplitHostPort(h); err == nil {
		return host
	}
	return strings.TrimSpace(h)
}

// uidPtr — ID текущего пользователя (или nil).
func uidPtr(r *http.Request) *int64 {
	if c := claims(r); c != nil {
		v := c.UID
		return &v
	}
	return nil
}

// audit — запись важного действия администратора в журнал (модуль admin).
func (s *Server) audit(r *http.Request, msg string, kv ...any) {
	d := applog.KV(kv...)
	if d == nil {
		d = map[string]any{}
	}
	if c := claims(r); c != nil {
		d["by"] = c.Subject
	}
	d["ip"] = clientIP(r)
	applog.Write(applog.Entry{Level: applog.LevelInfo, Module: "admin", Message: msg, Details: d,
		RequestID: middleware.GetReqID(r.Context()), UserID: uidPtr(r), Path: r.URL.Path})
}
