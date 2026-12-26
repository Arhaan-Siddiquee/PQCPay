package cbom

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"github.com/Arhaan-Siddiquee/PQCPay/internal/bench"
	c "github.com/Arhaan-Siddiquee/PQCPay/internal/crypto"
	"go.yaml.in/yaml/v3"
	"io"
	"slices"
	"strings"
)

type Rail struct {
	Name         string `json:"name" yaml:"name"`
	Current      string `json:"current" yaml:"current"`
	Target       int    `json:"targetTps" yaml:"targetTps"`
	Max          int    `json:"maxBytes" yaml:"maxBytes"`
	SLA          int    `json:"sla" yaml:"sla"`
	Profile      string `json:"profile" yaml:"profile"`
	Illustrative bool   `json:"illustrative" yaml:"illustrative"`
}

func Parse(raw []byte) ([]Rail, error) {
	var rails []Rail
	d := yaml.NewDecoder(bytes.NewReader(raw))
	d.KnownFields(true)
	if d.Decode(&rails) != nil || d.Decode(new(any)) != io.EOF || len(rails) == 0 {
		return nil, errors.New("invalid rail inventory")
	}
	seen := map[string]bool{}
	for _, r := range rails {
		if r.Name == "" || strings.ContainsAny(r.Name[:1], "=+@-\r\t") || seen[r.Name] || !slices.Contains([]string{c.RSA, c.Ed, c.EC}, r.Current) || r.Target <= 0 || r.Max <= 0 || r.SLA <= 0 || r.Profile == "" {
			return nil, errors.New("invalid rail definition")
		}
		seen[r.Name] = true
	}
	return rails, nil
}

type Result struct {
	Rail      string  `json:"rail"`
	Mode      string  `json:"mode"`
	Algorithm string  `json:"algorithm"`
	Status    string  `json:"status"`
	Note      string  `json:"note"`
	P99       float64 `json:"p99"`
	Bytes     int     `json:"bytes"`
	TPS       float64 `json:"tps"`
}
type Audit struct {
	Run     string   `json:"run"`
	Rails   []Rail   `json:"rails"`
	Results []Result `json:"results"`
}

func Compare(rails []Rail, report *bench.Report) Audit {
	a := Audit{Rails: rails}
	metrics := map[string]bench.Metric{}
	if report != nil {
		a.Run = report.ID
		for _, m := range report.Metrics {
			metrics[m.Algorithm] = m
		}
	}
	for _, r := range rails {
		for i, alg := range []string{r.Current, c.Dual, c.M65} {
			m := metrics[alg]
			x := Result{Rail: r.Name, Mode: []string{"Classical", "Hybrid", "PQC"}[i], Algorithm: alg, P99: m.Latency.P99, Bytes: m.Signed, TPS: m.TPS}
			switch {
			case m.Success == 0:
				x.Status = "NO_BENCHMARK_DATA"
				x.Note = "Run the benchmark matrix for this algorithm."
			case m.Signed > r.Max:
				x.Status = "PAYLOAD_OVERFLOW"
				x.Note = fmt.Sprintf("Allow %d more bytes or negotiate detached signatures.", m.Signed-r.Max)
			case x.P99 > float64(r.SLA):
				x.Status = "SLA_BREACH"
				x.Note = "Reduce queueing and retest on dedicated signing workers."
			case m.Failed+m.Drops > 0:
				x.Status = "WARN"
				x.Note = "Review failures and queue saturation before migration."
			case m.Sustainable == nil:
				x.Status = "WARN"
				x.Note = "Retest for at least 1 second with 30 or more successes under the SLA."
			case *m.Sustainable < float64(r.Target):
				x.Status = "WARN"
				x.Note = "Increase measured capacity and repeat at the target rate."
			default:
				x.Status = "PASS"
				x.Note = "Measured window fits this profile. Validate with a longer pilot."
			}
			a.Results = append(a.Results, x)
		}
	}
	return a
}
func (a Audit) CSV() ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.Write(strings.Split("run,rail,illustrative,current,target_tps,max_bytes,sla_ms,mode,algorithm,status,p99_ms,bytes,tps,remediation", ","))
	lookup := map[string]Rail{}
	for _, r := range a.Rails {
		lookup[r.Name] = r
	}
	for _, x := range a.Results {
		r := lookup[x.Rail]
		p, b, t := "", "", ""
		if x.Status != "NO_BENCHMARK_DATA" {
			p, b, t = fmt.Sprint(x.P99), fmt.Sprint(x.Bytes), fmt.Sprint(x.TPS)
		}
		w.Write([]string{a.Run, x.Rail, fmt.Sprint(r.Illustrative), r.Current, fmt.Sprint(r.Target), fmt.Sprint(r.Max), fmt.Sprint(r.SLA), x.Mode, x.Algorithm, x.Status, p, b, t, x.Note})
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}
