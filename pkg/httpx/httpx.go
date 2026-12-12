// Package httpx — общие HTTP-примитивы: единый формат ошибки (этап 8.1),
// request_id, разбор личности пользователя из заголовков Gateway, JSON-ответы.
package httpx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"lyra/pkg/metrics"
)

// Метрики HTTP каждого сервиса: по ним видны p95 API (NFR < 300 мс) и доля ошибок,
// в том числе ошибок выдачи ссылок на аудио (POST /v1/playback/sessions).
var (
	mRequests = metrics.NewCounter("lyra_http_requests_total", "HTTP-запросы по сервису, маршруту и классу ответа")
	mLatency  = metrics.NewHistogram("lyra_http_request_duration_ms", "Время ответа HTTP, мс",
		[]float64{5, 10, 25, 50, 100, 200, 300, 500, 1000, 2500, 5000})
)

// Error — ошибка API. Приложение принимает решение по Code.
type Error struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func E(status int, code, msg string) *Error { return &Error{Status: status, Code: code, Message: msg} }

var (
	ErrNotFound     = E(404, "NOT_FOUND", "Объект не найден")
	ErrUnauthorized = E(401, "UNAUTHORIZED", "Нужна авторизация")
	ErrForbidden    = E(403, "FORBIDDEN", "Недостаточно прав")
)

func BadRequest(msg string) *Error { return E(400, "BAD_REQUEST", msg) }

type ctxKey int

const (
	keyReqID ctxKey = iota
	keyIdentity
)

// Identity — то, что Gateway передаёт сервисам после проверки JWT:
// user_id, роль, тариф и страна (этап 8.1).
type Identity struct {
	UserID   string
	Role     string // listener | artist | label | admin
	Plan     string // free | premium
	Country  string
	ArtistID string
	LabelID  string
}

func (i Identity) IsPremium() bool { return i.Plan == "premium" }

func RequestID(ctx context.Context) string {
	if v, ok := ctx.Value(keyReqID).(string); ok {
		return v
	}
	return ""
}

func Who(r *http.Request) Identity {
	if v, ok := r.Context().Value(keyIdentity).(Identity); ok {
		return v
	}
	return Identity{}
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Base — стандартные middleware каждого сервиса.
func Base(service string) *chi.Mux {
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			id := req.Header.Get("X-Request-Id")
			if id == "" {
				id = newID()
			}
			w.Header().Set("X-Request-Id", id)
			ctx := context.WithValue(req.Context(), keyReqID, id)
			ident := Identity{
				UserID:   req.Header.Get("X-User-Id"),
				Role:     req.Header.Get("X-User-Role"),
				Plan:     req.Header.Get("X-User-Plan"),
				Country:  req.Header.Get("X-User-Country"),
				ArtistID: req.Header.Get("X-User-Artist"),
				LabelID:  req.Header.Get("X-User-Label"),
			}
			ctx = context.WithValue(ctx, keyIdentity, ident)
			next.ServeHTTP(w, req.WithContext(ctx))
		})
	})
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					slog.Error("panic", "err", rec, "stack", string(debug.Stack()))
					Fail(w, req, E(500, "INTERNAL", "Внутренняя ошибка"))
				}
			}()
			next.ServeHTTP(w, req)
		})
	})
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, req.ProtoMajor)
			next.ServeHTTP(ww, req)
			if req.URL.Path == "/healthz" || req.URL.Path == "/metrics" {
				return
			}
			ms := time.Since(start).Milliseconds()
			slog.Info("http", "svc", service, "method", req.Method, "path", req.URL.Path,
				"status", ww.Status(), "ms", ms, "rid", RequestID(req.Context()))
			// шаблон маршрута (/v1/tracks/{id}), а не сам путь — иначе меток будет бесконечно много
			route := "unmatched"
			if rc := chi.RouteContext(req.Context()); rc != nil && rc.RoutePattern() != "" {
				route = rc.RoutePattern()
			}
			status := ww.Status()
			if status == 0 {
				status = 200
			}
			class := strconv.Itoa(status/100) + "xx"
			mRequests.Inc("svc", service, "method", req.Method, "route", route, "code", class)
			if req.Method != http.MethodOptions && !strings.HasSuffix(route, "/stream") {
				mLatency.Observe(float64(ms), "svc", service, "route", route)
			}
		})
	})
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200); _, _ = w.Write([]byte("ok")) })
	// /metrics доступен только внутри сети: Gateway маршрутизирует наружу лишь /v1/...
	r.Method("GET", "/metrics", metrics.Handler())
	return r
}

// JSON пишет ответ с кодом.
func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

// Fail пишет ошибку в едином формате {"error":{code,message,request_id}}.
func Fail(w http.ResponseWriter, r *http.Request, err error) {
	var e *Error
	if !errors.As(err, &e) {
		slog.Error("unhandled", "err", err, "path", r.URL.Path, "rid", RequestID(r.Context()))
		e = E(500, "INTERNAL", "Внутренняя ошибка")
	}
	if e.Status == 429 && w.Header().Get("Retry-After") == "" {
		w.Header().Set("Retry-After", "60")
	}
	JSON(w, e.Status, map[string]any{"error": map[string]string{
		"code": e.Code, "message": e.Message, "request_id": RequestID(r.Context()),
	}})
}

// H — обработчик, который возвращает ошибку вместо ручной записи ответа.
type H func(w http.ResponseWriter, r *http.Request) error

func (h H) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if err := h(w, r); err != nil {
		Fail(w, r, err)
	}
}

// Decode читает JSON-тело запроса.
func Decode(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	if err := dec.Decode(v); err != nil {
		return BadRequest("Некорректное тело запроса: " + err.Error())
	}
	return nil
}

// Auth требует авторизованного пользователя (опционально — одну из ролей).
func Auth(roles ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := Who(r)
			if id.UserID == "" {
				Fail(w, r, ErrUnauthorized)
				return
			}
			if len(roles) > 0 {
				ok := false
				for _, role := range roles {
					if id.Role == role {
						ok = true
					}
				}
				if !ok {
					Fail(w, r, ErrForbidden)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Limit читает ?limit= с ограничением.
func Limit(r *http.Request, def, max int) int {
	n, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || n <= 0 {
		return def
	}
	if n > max {
		return max
	}
	return n
}

// Serve запускает HTTP-сервер.
func Serve(addr string, h http.Handler) {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	srv := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second}
	slog.Info("listening", "addr", addr)
	if err := srv.ListenAndServe(); err != nil {
		slog.Error("server stopped", "err", err)
		os.Exit(1)
	}
}
