// Package breaker — circuit breaker для межсервисных вызовов (этап 7.3): отказ одного
// сервиса не должен тянуть за собой остальные.
//
// Закрыт (closed) — вызовы идут как обычно, подряд идущие сбои считаются.
// После Threshold сбоев подряд breaker открывается (open): вызовы сразу получают
// ErrOpen, не дожидаясь таймаута, — вызывающий сервис отвечает быстро или берёт
// запасной вариант, а упавший сервис не добивают повторами.
// Через Cooldown breaker становится полуоткрытым (half-open) и пропускает один
// пробный вызов: успех закрывает его, сбой снова открывает.
package breaker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"lyra/pkg/metrics"
)

// ErrOpen — breaker открыт, вызов не выполнялся.
var ErrOpen = errors.New("circuit breaker open")

type state int

const (
	closed state = iota
	open
	halfOpen
)

func (s state) String() string {
	return [...]string{"closed", "open", "half-open"}[s]
}

var (
	mState = metrics.NewGauge("lyra_breaker_state", "Состояние circuit breaker: 0 закрыт, 1 открыт, 0.5 полуоткрыт")
	mTrips = metrics.NewCounter("lyra_breaker_trips_total", "Сколько раз breaker открывался")
	mShort = metrics.NewCounter("lyra_breaker_rejected_total", "Вызовы, отклонённые открытым breaker без обращения к сервису")
)

// Breaker защищает вызовы одного зависимого сервиса.
type Breaker struct {
	Name      string
	Threshold int           // сбоев подряд до открытия
	Cooldown  time.Duration // сколько держать открытым до пробного вызова

	mu       sync.Mutex
	st       state
	fails    int
	openedAt time.Time
	trial    bool // в полуоткрытом состоянии уже идёт пробный вызов
	now      func() time.Time
}

// New — breaker с параметрами по умолчанию: 5 сбоев подряд, пауза 10 секунд.
func New(name string) *Breaker {
	b := &Breaker{Name: name, Threshold: 5, Cooldown: 10 * time.Second, now: time.Now}
	mState.Set(0, "target", name)
	return b
}

// State — текущее состояние (для логов и тестов).
func (b *Breaker) State() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.current().String()
}

// current пересчитывает open → half-open по истечении паузы. Вызывать под mu.
func (b *Breaker) current() state {
	if b.st == open && b.now().Sub(b.openedAt) >= b.Cooldown {
		b.setState(halfOpen)
	}
	return b.st
}

func (b *Breaker) setState(s state) {
	if b.st == s {
		return
	}
	slog.Warn("circuit breaker", "target", b.Name, "from", b.st.String(), "to", s.String())
	b.st = s
	mState.Set(map[state]float64{closed: 0, open: 1, halfOpen: 0.5}[s], "target", b.Name)
}

// allow решает, можно ли выполнять вызов сейчас.
func (b *Breaker) allow() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch b.current() {
	case open:
		mShort.Inc("target", b.Name)
		return fmt.Errorf("%s: %w", b.Name, ErrOpen)
	case halfOpen:
		if b.trial {
			mShort.Inc("target", b.Name)
			return fmt.Errorf("%s: %w", b.Name, ErrOpen)
		}
		b.trial = true
	}
	return nil
}

// record учитывает результат вызова.
func (b *Breaker) record(failed bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	wasTrial := b.st == halfOpen
	b.trial = false
	if !failed {
		b.fails = 0
		b.setState(closed)
		return
	}
	b.fails++
	if wasTrial || b.fails >= b.Threshold {
		b.openedAt = b.now()
		if b.st != open {
			mTrips.Inc("target", b.Name)
		}
		b.setState(open)
	}
}

// Do выполняет fn под защитой breaker. Отмена контекста вызывающей стороной
// (клиент ушёл) не считается сбоем зависимого сервиса.
func (b *Breaker) Do(ctx context.Context, fn func(ctx context.Context) error) error {
	if err := b.allow(); err != nil {
		return err
	}
	err := fn(ctx)
	b.record(err != nil && !errors.Is(ctx.Err(), context.Canceled))
	return err
}

// Transport оборачивает http.RoundTripper: сетевые ошибки и ответы 5xx считаются
// сбоями, 4xx — нормальными ответами (это ошибка запроса, а не сервиса).
func (b *Breaker) Transport(next http.RoundTripper) http.RoundTripper {
	if next == nil {
		next = http.DefaultTransport
	}
	return roundTripper{b: b, next: next}
}

type roundTripper struct {
	b    *Breaker
	next http.RoundTripper
}

func (rt roundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := rt.b.allow(); err != nil {
		return nil, err
	}
	resp, err := rt.next.RoundTrip(req)
	failed := err != nil || resp.StatusCode >= 500
	if err != nil && errors.Is(req.Context().Err(), context.Canceled) {
		failed = false
	}
	rt.b.record(failed)
	return resp, err
}

// Client — http.Client с таймаутом и breaker для вызовов сервиса name.
func Client(name string, timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: New(name).Transport(nil)}
}
