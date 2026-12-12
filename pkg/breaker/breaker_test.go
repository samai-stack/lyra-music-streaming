package breaker

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"lyra/pkg/metrics"
)

var errDown = errors.New("down")

func fakeClock(b *Breaker) *time.Time {
	t := time.Unix(1_000_000, 0)
	b.now = func() time.Time { return t }
	return &t
}

func TestOpensAfterThresholdAndRecovers(t *testing.T) {
	b := New("test-recover")
	clock := fakeClock(b)
	ctx := context.Background()
	calls := 0
	failing := func(context.Context) error { calls++; return errDown }

	for i := 0; i < b.Threshold; i++ {
		if err := b.Do(ctx, failing); !errors.Is(err, errDown) {
			t.Fatalf("call %d: want errDown, got %v", i, err)
		}
	}
	if b.State() != "open" {
		t.Fatalf("want open after %d failures, got %s", b.Threshold, b.State())
	}
	// Открытый breaker не вызывает сервис.
	if err := b.Do(ctx, failing); !errors.Is(err, ErrOpen) || calls != b.Threshold {
		t.Fatalf("want ErrOpen without call, got %v, calls=%d", err, calls)
	}
	// После паузы — один пробный вызов; успех закрывает.
	*clock = clock.Add(b.Cooldown)
	if b.State() != "half-open" {
		t.Fatalf("want half-open, got %s", b.State())
	}
	if err := b.Do(ctx, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if b.State() != "closed" {
		t.Fatalf("want closed after successful trial, got %s", b.State())
	}
}

func TestFailedTrialReopens(t *testing.T) {
	b := New("test-reopen")
	clock := fakeClock(b)
	ctx := context.Background()
	for i := 0; i < b.Threshold; i++ {
		_ = b.Do(ctx, func(context.Context) error { return errDown })
	}
	*clock = clock.Add(b.Cooldown)
	_ = b.Do(ctx, func(context.Context) error { return errDown })
	if b.State() != "open" {
		t.Fatalf("failed trial must reopen, got %s", b.State())
	}
}

func TestSuccessResetsFailures(t *testing.T) {
	b := New("test-reset")
	ctx := context.Background()
	for i := 0; i < b.Threshold-1; i++ {
		_ = b.Do(ctx, func(context.Context) error { return errDown })
	}
	_ = b.Do(ctx, func(context.Context) error { return nil })
	_ = b.Do(ctx, func(context.Context) error { return errDown })
	if b.State() != "closed" {
		t.Fatalf("failures are counted in a row only, got %s", b.State())
	}
}

func TestTransportCounts5xxNot4xx(t *testing.T) {
	status := http.StatusNotFound
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
	defer srv.Close()
	b := New("test-http")
	c := &http.Client{Transport: b.Transport(nil)}

	for i := 0; i < 10; i++ {
		resp, err := c.Get(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	if b.State() != "closed" {
		t.Fatalf("4xx must not open breaker, got %s", b.State())
	}
	status = http.StatusServiceUnavailable
	for i := 0; i < b.Threshold; i++ {
		resp, err := c.Get(srv.URL)
		if err == nil {
			resp.Body.Close()
		}
	}
	if _, err := c.Get(srv.URL); !errors.Is(err, ErrOpen) {
		t.Fatalf("want ErrOpen after repeated 5xx, got %v", err)
	}
	if !strings.Contains(metrics.Text(), `lyra_breaker_state{target="test-http"} 1`) {
		t.Fatal("breaker state metric not exported")
	}
}
