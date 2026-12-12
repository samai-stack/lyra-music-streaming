package metrics

import (
	"strings"
	"testing"
)

func TestHistogramIsCumulative(t *testing.T) {
	h := NewHistogram("test_latency_ms", "test", []float64{100, 500, 1000})
	for _, v := range []float64{50, 300, 300, 2000} {
		h.Observe(v, "kind", "a")
	}
	out := Text()
	for _, want := range []string{
		`test_latency_ms_bucket{kind="a",le="100"} 1`,
		`test_latency_ms_bucket{kind="a",le="500"} 3`,
		`test_latency_ms_bucket{kind="a",le="1000"} 3`,
		`test_latency_ms_bucket{kind="a",le="+Inf"} 4`,
		`test_latency_ms_sum{kind="a"} 2650`,
		`test_latency_ms_count{kind="a"} 4`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
}

func TestCounterLabelsEscaped(t *testing.T) {
	c := NewCounter("test_total", "test")
	c.Add(2, "path", `a"b`)
	c.Inc("path", `a"b`)
	if !strings.Contains(Text(), `test_total{path="a\"b"} 3`) {
		t.Fatal(Text())
	}
}

func TestRegisterIsIdempotent(t *testing.T) {
	a := NewCounter("test_same_total", "x")
	b := NewCounter("test_same_total", "x")
	if a != b {
		t.Fatal("same name must return the same metric")
	}
}
