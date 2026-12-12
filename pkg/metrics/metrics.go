// Package metrics — минимальные метрики в текстовом формате Prometheus без внешних
// зависимостей: счётчики, гистограммы и «датчики» (gauge) с метками. Каждый сервис
// отдаёт их на /metrics (подключается в httpx.Base), Prometheus собирает раз в 15 с.
// Здесь живут метрики из NFR (этап 7.3): время до первого звука, доля буферизации,
// ошибки выдачи ссылок, состояние circuit breaker.
package metrics

import (
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

type metric interface {
	write(b *strings.Builder)
}

var (
	mu       sync.Mutex
	registry = map[string]metric{}
)

func register(name string, m metric) metric {
	mu.Lock()
	defer mu.Unlock()
	if old, ok := registry[name]; ok {
		return old
	}
	registry[name] = m
	return m
}

// labelKey превращает пары "ключ", "значение" в строку меток {k="v",...}.
func labelKey(kv []string) string {
	if len(kv) == 0 {
		return ""
	}
	parts := make([]string, 0, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		v := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(kv[i+1])
		parts = append(parts, fmt.Sprintf(`%s="%s"`, kv[i], v))
	}
	return "{" + strings.Join(parts, ",") + "}"
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ───────────── Counter ─────────────

// CounterVec — монотонный счётчик с метками.
type CounterVec struct {
	name, help string
	mu         sync.Mutex
	vals       map[string]*atomic.Int64
}

func NewCounter(name, help string) *CounterVec {
	return register(name, &CounterVec{name: name, help: help, vals: map[string]*atomic.Int64{}}).(*CounterVec)
}

// Add увеличивает счётчик с метками kv ("ключ", "значение", ...).
func (c *CounterVec) Add(n int64, kv ...string) {
	k := labelKey(kv)
	c.mu.Lock()
	v, ok := c.vals[k]
	if !ok {
		v = new(atomic.Int64)
		c.vals[k] = v
	}
	c.mu.Unlock()
	v.Add(n)
}

func (c *CounterVec) Inc(kv ...string) { c.Add(1, kv...) }

func (c *CounterVec) write(b *strings.Builder) {
	fmt.Fprintf(b, "# HELP %s %s\n# TYPE %s counter\n", c.name, c.help, c.name)
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, k := range sortedKeys(c.vals) {
		fmt.Fprintf(b, "%s%s %d\n", c.name, k, c.vals[k].Load())
	}
}

// ───────────── Gauge ─────────────

// GaugeVec — значение, которое может расти и падать (например, breaker открыт = 1).
type GaugeVec struct {
	name, help string
	mu         sync.Mutex
	vals       map[string]float64
}

func NewGauge(name, help string) *GaugeVec {
	return register(name, &GaugeVec{name: name, help: help, vals: map[string]float64{}}).(*GaugeVec)
}

func (g *GaugeVec) Set(v float64, kv ...string) {
	g.mu.Lock()
	g.vals[labelKey(kv)] = v
	g.mu.Unlock()
}

func (g *GaugeVec) write(b *strings.Builder) {
	fmt.Fprintf(b, "# HELP %s %s\n# TYPE %s gauge\n", g.name, g.help, g.name)
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, k := range sortedKeys(g.vals) {
		fmt.Fprintf(b, "%s%s %g\n", g.name, k, g.vals[k])
	}
}

// ───────────── Histogram ─────────────

type hist struct {
	counts []int64 // по корзинам, не накопительно
	sum    float64
	n      int64
}

// HistogramVec — распределение значений по корзинам: из него Prometheus считает p95
// функцией histogram_quantile.
type HistogramVec struct {
	name, help string
	buckets    []float64
	mu         sync.Mutex
	vals       map[string]*hist
}

func NewHistogram(name, help string, buckets []float64) *HistogramVec {
	return register(name, &HistogramVec{name: name, help: help, buckets: buckets, vals: map[string]*hist{}}).(*HistogramVec)
}

func (h *HistogramVec) Observe(v float64, kv ...string) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return
	}
	k := labelKey(kv)
	h.mu.Lock()
	defer h.mu.Unlock()
	s, ok := h.vals[k]
	if !ok {
		s = &hist{counts: make([]int64, len(h.buckets))}
		h.vals[k] = s
	}
	for i, ub := range h.buckets {
		if v <= ub {
			s.counts[i]++
			break
		}
	}
	s.sum += v
	s.n++
}

func (h *HistogramVec) write(b *strings.Builder) {
	fmt.Fprintf(b, "# HELP %s %s\n# TYPE %s histogram\n", h.name, h.help, h.name)
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, k := range sortedKeys(h.vals) {
		s := h.vals[k]
		inner := strings.TrimSuffix(strings.TrimPrefix(k, "{"), "}")
		sep := ""
		if inner != "" {
			sep = ","
		}
		var cum int64
		for i, ub := range h.buckets {
			cum += s.counts[i]
			fmt.Fprintf(b, "%s_bucket{%s%sle=\"%g\"} %d\n", h.name, inner, sep, ub, cum)
		}
		fmt.Fprintf(b, "%s_bucket{%s%sle=\"+Inf\"} %d\n", h.name, inner, sep, s.n)
		fmt.Fprintf(b, "%s_sum%s %g\n", h.name, k, s.sum)
		fmt.Fprintf(b, "%s_count%s %d\n", h.name, k, s.n)
	}
}

// ───────────── Выдача ─────────────

// Handler отдаёт все зарегистрированные метрики.
func Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = w.Write([]byte(Text()))
	})
}

// Text — все метрики одним текстом (удобно для тестов).
func Text() string {
	mu.Lock()
	names := sortedKeys(registry)
	ms := make([]metric, len(names))
	for i, n := range names {
		ms[i] = registry[n]
	}
	mu.Unlock()
	var b strings.Builder
	for _, m := range ms {
		m.write(&b)
	}
	return b.String()
}
