package cbom

import (
	"github.com/Arhaan-Siddiquee/PQCPay/configs"
	"github.com/Arhaan-Siddiquee/PQCPay/internal/bench"
	"os"
	"reflect"
	"testing"
)

func TestAudit(t *testing.T) {
	r, e := Parse(configs.Rails)
	if e != nil {
		t.Fatal(e)
	}
	raw, err := os.ReadFile("../../configs/rails.yaml")
	if err != nil {
		t.Fatal(err)
	}
	y, e := Parse(raw)
	if e != nil || !reflect.DeepEqual(r, y) {
		t.Fatal(e)
	}
	a := Compare(r, nil)
	if len(a.Results) != 15 || a.Results[0].Status != "NO_BENCHMARK_DATA" {
		t.Fatal(a)
	}
	v := float64(r[0].Target)
	m := bench.Metric{Algorithm: r[0].Current, Success: 50, Signed: 100, Sustainable: &v}
	for _, status := range []string{"PASS", "WARN", "SLA_BREACH", "PAYLOAD_OVERFLOW"} {
		switch status {
		case "WARN":
			m.Sustainable = nil
		case "SLA_BREACH":
			m.Latency.P99 = 1000
		case "PAYLOAD_OVERFLOW":
			m.Signed = 50000
		}
		a = Compare(r, &bench.Report{Metrics: []bench.Metric{m}})
		if a.Results[0].Status != status {
			t.Fatal(a.Results[0])
		}
		if _, e = a.CSV(); e != nil {
			t.Fatal(e)
		}
	}
}
