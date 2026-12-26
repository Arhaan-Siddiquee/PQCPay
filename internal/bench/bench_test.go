package bench

import (
	"bytes"
	"context"
	"testing"
)

func TestMeasure(t *testing.T) {
	cfg := Default()
	cfg.Requests = 16
	cfg.Concurrency = 4
	r, e := Run(t.Context(), "test", cfg)
	if e != nil {
		t.Fatal(e)
	}
	if len(r.Metrics) != 9 {
		t.Fatal(len(r.Metrics))
	}
	for _, m := range r.Metrics {
		if m.Success+m.Drops != 16 || m.Success == 0 || m.TPS <= 0 || m.Sustainable != nil || m.Signed <= m.Raw || m.Latency.P99 < m.Latency.P50 {
			t.Fatal(m)
		}
	}
	csv, err := r.CSV()
	if err != nil || bytes.Count(csv, []byte("\n")) != 10 {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = Run(ctx, "x", cfg); err == nil {
		t.Fatal("ignored cancellation")
	}
	cfg.Queue = 1
	cfg.Concurrency = 64
	cfg.Workers = 1
	cfg.Requests = 300
	r, e = Run(t.Context(), "test", cfg)
	if e != nil || r.Metrics[1].Drops == 0 {
		t.Fatal("backpressure", e)
	}
}
