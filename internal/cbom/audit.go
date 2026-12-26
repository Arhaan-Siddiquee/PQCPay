package cbom

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"

	"github.com/Arhaan-Siddiquee/PQCPay/internal/bench"
	c "github.com/Arhaan-Siddiquee/PQCPay/internal/crypto"
	"go.yaml.in/yaml/v3"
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
	if len(raw) > 65536 {
		return nil, errors.New("inventory exceeds 64 KiB")
	}
	var rails []Rail
	d := yaml.NewDecoder(bytes.NewReader(raw))
	d.KnownFields(true)
	if d.Decode(&rails) != nil || d.Decode(new(any)) != io.EOF {
		return nil, errors.New("expected one JSON or YAML list of rails")
	}
	return rails, Validate(rails)
}
func validText(s string, n int) bool {
	return s != "" && len(s) <= n && strings.TrimSpace(s) == s && !strings.ContainsAny(s[:1], "=+@-") && strings.IndexFunc(s, unicode.IsControl) < 0
}
func Validate(rails []Rail) error {
	if len(rails) == 0 || len(rails) > 50 {
		return errors.New("provide 1 to 50 rail definitions")
	}
	seen := map[string]bool{}
	for i, r := range rails {
		name := strings.ToLower(r.Name)
		switch {
		case !validText(r.Name, 100) || seen[name]:
			return fmt.Errorf("rail %d needs a unique, valid name", i+1)
		case !validText(r.Profile, 300):
			return fmt.Errorf("rail %d needs an operational profile", i+1)
		case !slices.Contains([]string{c.RSA, c.Ed, c.EC}, r.Current):
			return fmt.Errorf("rail %d must use Ed25519, ECDSA-P256 or RSA-2048/PSS as its current algorithm", i+1)
		case r.Target < 1 || r.Target > 1000000000 || r.Max < 1 || r.Max > 1<<30 || r.SLA < 1 || r.SLA > 3600000:
			return fmt.Errorf("invalid TPS, output size or latency limit on rail %d", i+1)
		}
		seen[name] = true
	}
	return nil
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
	Success   int     `json:"success"`
	Failed    int     `json:"failed"`
	Drops     int     `json:"drops"`
	WindowMS  float64 `json:"windowMs"`
}
type Audit struct {
	Run     string       `json:"run"`
	Source  string       `json:"source"`
	Format  string       `json:"format"`
	Config  bench.Config `json:"config"`
	Checks  []Result     `json:"checks"`
	Rails   []Rail       `json:"rails"`
	Results []Result     `json:"results"`
}

func evaluate(rail, mode, alg string, m bench.Metric, sla, target, maxBytes, offered int) Result {
	x := Result{Rail: rail, Mode: mode, Algorithm: alg, P99: m.Latency.P99, Bytes: m.Signed, TPS: m.TPS, Success: m.Success, Failed: m.Failed, Drops: m.Drops, WindowMS: m.WindowMS}
	switch {
	case m.Success == 0:
		x.Status = "NO_BENCHMARK_DATA"
		x.Note = "No successful operations. Rerun this algorithm."
	case maxBytes > 0 && m.Signed > maxBytes:
		x.Status = "PAYLOAD_OVERFLOW"
		x.Note = fmt.Sprintf("Output exceeds the limit by %d bytes. Review framing or transport size.", m.Signed-maxBytes)
	case sla > 0 && x.P99 > float64(sla):
		x.Status = "SLA_BREACH"
		x.Note = fmt.Sprintf("P99 exceeds the budget by %.3f ms. Check queueing and CPU capacity.", x.P99-float64(sla))
	case m.Failed+m.Drops > 0:
		x.Status = "WARN"
		x.Note = fmt.Sprintf("Inspect %d failed and %d dropped operations before migration.", m.Failed, m.Drops)
	case m.WindowMS < 1000 || m.Success < 30:
		x.Status = "WARN"
		x.Note = "Use a window of at least 1 second with 30 or more successes."
	case target > 0 && offered > 0 && offered < target:
		x.Status = "WARN"
		x.Note = fmt.Sprintf("The run offered %d TPS. Retest at the %d TPS target.", offered, target)
	case m.TPS < float64(target):
		x.Status = "WARN"
		x.Note = fmt.Sprintf("Observed %.2f TPS against a %d TPS target. Review capacity.", m.TPS, target)
	default:
		x.Status = "PASS"
		x.Note = "Met the configured limits during this window."
	}
	return x
}
func Compare(rails []Rail, report *bench.Report) Audit {
	a := Audit{Rails: append([]Rail{}, rails...), Checks: []Result{}, Results: []Result{}}
	metrics := map[string]bench.Metric{}
	if report != nil {
		a.Run = report.ID
		a.Config = report.Config
		a.Source = report.Source
		a.Format = report.Format
		if a.Source == "" {
			a.Source = "generated"
		}
		p := report.Config
		for _, m := range report.Metrics {
			metrics[m.Algorithm] = m
			mode := "Classical"
			switch m.Algorithm {
			case c.MLK, c.XMK:
				mode = "Envelope"
			case c.Dual:
				mode = "Hybrid"
			case c.M44, c.M65, c.M87:
				mode = "PQC"
			}
			a.Checks = append(a.Checks, evaluate("", mode, m.Algorithm, m, p.SLA, p.TargetTPS, p.MaxBytes, p.TargetTPS))
		}
	}
	for _, r := range rails {
		for i, alg := range []string{r.Current, c.Dual, c.M65} {
			a.Results = append(a.Results, evaluate(r.Name, []string{"Classical", "Hybrid", "PQC"}[i], alg, metrics[alg], r.SLA, r.Target, r.Max, a.Config.TargetTPS))
		}
	}
	return a
}
func (a Audit) CSV() ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.Write(strings.Split("run,source,format,raw_bytes,scope,rail,profile,illustrative,current,target_tps,max_bytes,sla_ms,mode,algorithm,status,p99_ms,bytes,tps,success,failed,drops,window_ms,remediation", ","))
	lookup := map[string]Rail{}
	for _, r := range a.Rails {
		lookup[r.Name] = r
	}
	for _, x := range slices.Concat(a.Checks, a.Results) {
		r := lookup[x.Rail]
		scope := "rail"
		if x.Rail == "" {
			scope = "run"
			r.Target = a.Config.TargetTPS
			r.Max = a.Config.MaxBytes
			r.SLA = a.Config.SLA
		}
		p, b, t := "", "", ""
		if x.Status != "NO_BENCHMARK_DATA" {
			p, b, t = fmt.Sprint(x.P99), fmt.Sprint(x.Bytes), fmt.Sprint(x.TPS)
		}
		w.Write([]string{a.Run, a.Source, a.Format, fmt.Sprint(a.Config.Payload), scope, x.Rail, r.Profile, fmt.Sprint(r.Illustrative), r.Current, fmt.Sprint(r.Target), fmt.Sprint(r.Max), fmt.Sprint(r.SLA), x.Mode, x.Algorithm, x.Status, p, b, t, fmt.Sprint(x.Success), fmt.Sprint(x.Failed), fmt.Sprint(x.Drops), fmt.Sprint(x.WindowMS), x.Note})
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}
