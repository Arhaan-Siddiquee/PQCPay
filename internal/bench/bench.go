package bench

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	c "github.com/Arhaan-Siddiquee/PQCPay/internal/crypto"
	iso "github.com/Arhaan-Siddiquee/PQCPay/internal/iso20022"
)

type Config struct {
	Concurrency int `json:"concurrency"`
	Workers     int `json:"workers"`
	Requests    int `json:"requests"`
	DurationMS  int `json:"durationMs"`
	Payload     int `json:"payload"`
	TargetTPS   int `json:"targetTps"`
	SLA         int `json:"sla"`
	Queue       int `json:"queue"`
	MaxBytes    int `json:"maxBytes,omitempty"`
}

func Default() Config { return Config{4, 2, 100, 2000, 2048, 0, 25, 32, 0} }
func (cfg Config) Validate(public bool) error {
	if cfg.Workers < 1 || cfg.Workers > 128 || cfg.Concurrency < 1 || cfg.Concurrency > 4096 || cfg.Requests < 1 || cfg.Requests > 250000 || cfg.DurationMS < 1 || cfg.DurationMS > 3600000 || cfg.Payload < 1 || cfg.MaxBytes < 0 || cfg.MaxBytes > 1<<30 || cfg.Payload > iso.MaxXML || cfg.TargetTPS < 0 || cfg.TargetTPS > 100000 || !slices.Contains([]int{10, 25, 50, 200}, cfg.SLA) || cfg.Queue < 1 || cfg.Queue > 8192 {
		return errors.New("invalid benchmark parameters")
	}
	if public && (cfg.Requests > 500 || cfg.DurationMS > 2500 || cfg.Workers > 4 || cfg.Concurrency > 64 || cfg.Queue > 128) {
		return errors.New("public limit: 500 requests, 2500 ms, 4 workers, 64 concurrent, 128 queue")
	}
	return nil
}

type Stats struct {
	Mean float64 `json:"mean"`
	P50  float64 `json:"p50"`
	P95  float64 `json:"p95"`
	P99  float64 `json:"p99"`
	Max  float64 `json:"max"`
}

func stats(values []float64) Stats {
	n := len(values)
	if n == 0 {
		return Stats{}
	}
	sort.Float64s(values)
	sum := 0.0
	for _, v := range values {
		sum += v
	}
	at := func(p float64) float64 { return values[int(math.Ceil(p*float64(n)))-1] }
	return Stats{sum / float64(n), at(.50), at(.95), at(.99), values[n-1]}
}

type Metric struct {
	Algorithm   string   `json:"algorithm"`
	Keygen      Stats    `json:"keygen"`
	Sign        Stats    `json:"sign"`
	Verify      Stats    `json:"verify"`
	Latency     Stats    `json:"latency"`
	Success     int      `json:"success"`
	Failed      int      `json:"failed"`
	Drops       int      `json:"drops"`
	Depth       int      `json:"depth"`
	TPS         float64  `json:"tps"`
	Sustainable *float64 `json:"sustainableTps"`
	WindowMS    float64  `json:"windowMs"`
	Signature   int      `json:"signatureBytes"`
	PublicKey   int      `json:"publicKeyBytes"`
	Raw         int      `json:"rawBytes"`
	Signed      int      `json:"signedBytes"`
	Overhead    int      `json:"overhead"`
	Expansion   float64  `json:"expansion"`
	Allocs      uint64   `json:"allocations"`
	AllocBytes  uint64   `json:"allocatedBytes"`
}
type Report struct {
	Source         string    `json:"source"`
	Format         string    `json:"format"`
	CanonicalBytes int       `json:"canonicalBytes"`
	ID             string    `json:"id"`
	Started        time.Time `json:"started"`
	Go             string    `json:"go"`
	OS             string    `json:"os"`
	CPU            string    `json:"cpu"`
	Cores          int       `json:"cores"`
	Procs          int       `json:"procs"`
	Config         Config    `json:"config"`
	Metrics        []Metric  `json:"metrics"`
}
type sample struct {
	sign, verify, total float64
	size, sig           int
	ok                  bool
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
func measure(e *c.Engine, a string, raw string, canonical []byte, queued time.Time) sample {
	start := time.Now()
	var x sample
	if c.IsKEM(a) {
		env, err := e.Encrypt(a, []byte(raw))
		x.sign = ms(time.Since(start))
		if err != nil {
			return x
		}
		b, err := json.Marshal(env)
		if err != nil {
			return x
		}
		x.size = len(b)
		x.sig = len(env.Signature)
		v := time.Now()
		plain, err := e.Decrypt(env)
		x.verify = ms(time.Since(v))
		x.ok = err == nil && bytes.Equal(plain, []byte(raw))
	} else {
		p, err := e.Sign(a, canonical)
		x.sign = ms(time.Since(start))
		if err != nil {
			return x
		}
		x.size = len(iso.SignedXML(canonical, p))
		x.sig = p.Size()
		v := time.Now()
		x.ok = e.Verify(a, canonical, p) == nil
		x.verify = ms(time.Since(v))
	}
	x.total = ms(time.Since(queued))
	return x
}

type Workload struct {
	cfg      Config
	xml      string
	document iso.Document
	source   string
}

func Prepare(cfg Config, raw, source string, public bool) (*Workload, error) {
	if source == "" {
		source = "xml"
	}
	if !slices.Contains([]string{"lab", "xml", "file"}, source) {
		return nil, errors.New("select a payment XML file, pasted XML or a lab message")
	}
	if len(raw) == 0 || len(raw) > iso.MaxXML {
		return nil, errors.New("provide a single ISO 20022 XML document of up to 64 KiB")
	}
	cfg.Payload = len(raw)
	if err := cfg.Validate(public); err != nil {
		return nil, err
	}
	doc, err := iso.Validate(raw)
	if err != nil {
		return nil, err
	}
	return &Workload{cfg: cfg, xml: raw, document: doc, source: source}, nil
}
func (w *Workload) Config() Config { return w.cfg }

// Run is the CLI's explicit size-controlled fixture mode.
func Run(ctx context.Context, id string, cfg Config) (Report, error) {
	var r Report
	if err := cfg.Validate(false); err != nil {
		return r, err
	}
	raw, err := iso.Generate(iso.Default())
	if err != nil {
		return r, err
	}
	if len(raw) > cfg.Payload {
		return r, errors.New("payload smaller than fixture")
	}
	raw = strings.Replace(raw, "</Document>", strings.Repeat(" ", cfg.Payload-len(raw))+"</Document>", 1)
	doc, err := iso.Validate(raw)
	if err != nil {
		return r, err
	}

	w := Workload{cfg: cfg, xml: raw, document: doc, source: "generated"}
	return w.Run(ctx, id)
}

func (w *Workload) Run(ctx context.Context, id string) (Report, error) {
	cfg, raw, doc := w.cfg, w.xml, w.document
	var r Report
	if err := cfg.Validate(false); err != nil {
		return r, err
	}
	if err := ctx.Err(); err != nil {
		return r, err
	}
	r = Report{ID: id, Started: time.Now().UTC(), Go: runtime.Version(), OS: runtime.GOOS + "/" + runtime.GOARCH, CPU: runtime.GOARCH, Cores: runtime.NumCPU(), Procs: runtime.GOMAXPROCS(0), Config: cfg}
	if info, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		for line := range strings.SplitSeq(string(info), "\n") {
			if strings.HasPrefix(line, "model name") {
				_, m, _ := strings.Cut(line, ":")
				r.CPU = strings.TrimSpace(m)
				break
			}
		}
	}
	r.Source = w.source
	r.Format = doc.Format
	r.CanonicalBytes = len(doc.Canonical)
	e, err := c.Local()
	if err != nil {
		return r, err
	}
	for _, a := range c.Algorithms {
		m, err := runOne(ctx, e, a, raw, doc.Canonical, cfg)
		if err != nil {
			return r, err
		}
		r.Metrics = append(r.Metrics, m)
	}
	return r, nil
}
func runOne(ctx context.Context, e *c.Engine, a, raw string, canonical []byte, cfg Config) (Metric, error) {
	m := Metric{Algorithm: a, Raw: len(raw), PublicKey: e.PublicBytes(a)}
	keys := []float64{}
	for range min(3, cfg.Requests) {
		if err := ctx.Err(); err != nil {
			return m, err
		}
		start := time.Now()
		if err := c.Keygen(a); err != nil {
			return m, err
		}
		keys = append(keys, ms(time.Since(start)))
	}
	m.Keygen = stats(keys)
	jobs := make(chan time.Time, cfg.Queue)
	tokens := make(chan struct{}, cfg.Concurrency)
	results := make([][]sample, cfg.Workers)
	var wg sync.WaitGroup
	for i := range cfg.Workers {
		results[i] = make([]sample, 0, cfg.Requests/cfg.Workers+1)
		wg.Go(func() {
			for queued := range jobs {
				if ctx.Err() == nil {
					results[i] = append(results[i], measure(e, a, raw, canonical, queued))
				}
				<-tokens
			}
		})
	}
	var pre, post runtime.MemStats
	runtime.ReadMemStats(&pre)
	start := time.Now()
	until := start.Add(time.Duration(cfg.DurationMS) * time.Millisecond)
	window, cancel := context.WithDeadline(ctx, until)
	defer cancel()
loop:
	for i := range cfg.Requests {
		if cfg.TargetTPS > 0 {
			due := start.Add(time.Duration(i) * time.Second / time.Duration(cfg.TargetTPS))
			if delta := time.Until(due); delta > 0 {
				select {
				case <-time.After(delta):
				case <-window.Done():
					break loop
				}
			}
		}
		if time.Now().After(until) || ctx.Err() != nil {
			break
		}
		select {
		case tokens <- struct{}{}:
		case <-window.Done():
			break loop
		}
		select {
		case jobs <- time.Now():
			m.Depth = max(m.Depth, len(jobs))
		default:
			<-tokens
			m.Drops++
		}
	}
	close(jobs)
	wg.Wait()
	elapsed := time.Since(start)
	runtime.ReadMemStats(&post)
	if ctx.Err() != nil {
		return m, ctx.Err()
	}
	m.Allocs = post.Mallocs - pre.Mallocs
	m.AllocBytes = post.TotalAlloc - pre.TotalAlloc
	m.WindowMS = ms(elapsed)
	var lat, sign, verify []float64
	for _, samples := range results {
		for _, x := range samples {
			if !x.ok {
				m.Failed++
				continue
			}
			m.Success++
			m.Signature = max(m.Signature, x.sig)
			m.Signed = max(m.Signed, x.size)
			lat = append(lat, x.total)
			sign = append(sign, x.sign)
			verify = append(verify, x.verify)
		}
	}
	m.Latency = stats(lat)
	m.Sign = stats(sign)
	m.Verify = stats(verify)
	m.TPS = float64(m.Success) / elapsed.Seconds()
	if m.Success > 0 {
		m.Overhead = m.Signed - m.Raw
		m.Expansion = float64(m.Signed) / float64(m.Raw)
	}
	if m.WindowMS >= 1000 && m.Success >= 30 && m.Latency.P99 <= float64(cfg.SLA) && (m.Drops+m.Failed)*1000 <= m.Success+m.Drops+m.Failed {
		v := m.TPS
		m.Sustainable = &v
	}
	return m, nil
}
func (r Report) CSV() ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	cols := strings.Split("run,source,format,canonical_bytes,max_bytes,started,go,os,cpu,cores,procs,workers,concurrency,requests,duration_ms,payload,target_tps,sla_ms,queue,algorithm,success,failed,drops,max_depth,tps,sustainable_tps,window_ms,signature_bytes,public_key_bytes,raw_bytes,signed_bytes,overhead,expansion,allocations,allocated_bytes", ",")
	for _, op := range []string{"keygen", "sign_seal", "verify_open", "roundtrip"} {
		for _, k := range []string{"mean", "p50", "p95", "p99", "max"} {
			cols = append(cols, op+"_"+k+"_ms")
		}
	}
	w.Write(cols)
	p := r.Config
	for _, m := range r.Metrics {
		sustainable := ""
		if m.Sustainable != nil {
			sustainable = fmt.Sprint(*m.Sustainable)
		}
		var row []string
		for _, v := range []any{r.ID, r.Source, r.Format, r.CanonicalBytes, r.Config.MaxBytes, r.Started.Format(time.RFC3339Nano), r.Go, r.OS, r.CPU, r.Cores, r.Procs, p.Workers, p.Concurrency, p.Requests, p.DurationMS, p.Payload, p.TargetTPS, p.SLA, p.Queue, m.Algorithm, m.Success, m.Failed, m.Drops, m.Depth, m.TPS, sustainable, m.WindowMS, m.Signature, m.PublicKey, m.Raw, m.Signed, m.Overhead, m.Expansion, m.Allocs, m.AllocBytes} {
			row = append(row, fmt.Sprint(v))
		}
		for _, s := range []Stats{m.Keygen, m.Sign, m.Verify, m.Latency} {
			for _, v := range []float64{s.Mean, s.P50, s.P95, s.P99, s.Max} {
				row = append(row, fmt.Sprint(v))
			}
		}
		w.Write(row)
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}
