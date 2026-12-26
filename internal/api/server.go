package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Arhaan-Siddiquee/PQCPay/internal/bench"
	"github.com/Arhaan-Siddiquee/PQCPay/internal/cbom"
	c "github.com/Arhaan-Siddiquee/PQCPay/internal/crypto"
	iso "github.com/Arhaan-Siddiquee/PQCPay/internal/iso20022"
	pb "github.com/Arhaan-Siddiquee/PQCPay/proto"
	"golang.org/x/time/rate"
)

const MaxRequest = 256 << 10

type Repository interface {
	Ping(context.Context) error
	Record(ctx context.Context, id, op, key, format, algorithm string, size int, valid bool) error
	Begin(context.Context, string, string, bench.Config) error
	Finish(context.Context, bench.Report, []cbom.Result) error
	Fail(context.Context, string) error
	Latest(context.Context) (*bench.Report, error)
	ByID(context.Context, string) (*bench.Report, error)
	Rails(context.Context) ([]cbom.Rail, error)
}

var ErrDuplicate = errors.New("duplicate idempotency key")

type Server struct {
	pb.UnimplementedPaymentServer
	engine                          c.Provider
	db                              Repository
	origin                          string
	slots                           chan struct{}
	limit                           *rate.Limiter
	running                         atomic.Bool
	calls, failures, limited, drops atomic.Uint64
}

func New(e c.Provider, db Repository, origin string) *Server {
	return &Server{engine: e, db: db, origin: origin, slots: make(chan struct{}, max(4, min(16, runtime.GOMAXPROCS(0)*2))), limit: rate.NewLimiter(30, 60)}
}

type failure struct {
	code    int
	message string
}

func (f failure) Error() string { return f.message }
func bad(s string) error        { return failure{400, s} }
func classify(err error) failure {
	var f failure
	switch {
	case errors.As(err, &f):
		return f
	case errors.Is(err, ErrDuplicate):
		return failure{409, err.Error()}
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return failure{408, "request interrupted"}
	default:
		return failure{503, "service temporarily unavailable"}
	}
}

var idPattern = regexp.MustCompile("^[A-Za-z0-9_.:-]{8,128}$")

func validateKey(k string) error {
	if k != "" && !idPattern.MatchString(k) {
		return bad("invalid idempotency key")
	}
	return nil
}
func (s *Server) admit(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !s.limit.Allow() {
		s.limited.Add(1)
		return failure{429, "request rate exceeded"}
	}
	select {
	case s.slots <- struct{}{}:
		return nil
	default:
		s.drops.Add(1)
		return failure{503, "worker capacity reached"}
	}
}
func (s *Server) release() { <-s.slots }
func (s *Server) serve(w http.ResponseWriter, r *http.Request, rpc http.Handler) {
	start := time.Now()
	id := c.ID()
	s.calls.Add(1)
	h := w.Header()
	h.Set("X-Request-ID", id)
	h.Set("Content-Type", "application/json")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	h.Set("Strict-Transport-Security", "max-age=31536000")
	h.Set("Vary", "Origin")
	endpoint := strings.TrimPrefix(r.URL.Path, "/api/v1/")
	code := 200
	send := func(err error) {
		f := classify(err)
		code = f.code
		s.failures.Add(1)
		if code == 429 {
			h.Set("Retry-After", "2")
		}
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(map[string]any{"error": f.message, "status": code, "requestId": id})
	}
	defer func() {
		if recover() != nil {
			send(failure{500, "internal service error"})
		}
		if endpoint != "health" || code != 200 {
			slog.Info("http", "id", id, "method", r.Method, "status", code, "elapsed_ms", time.Since(start).Milliseconds())
		}
	}()
	if o := r.Header.Get("Origin"); o != "" {
		if o != s.origin {
			send(failure{403, "origin denied"})
			return
		}
		h.Set("Access-Control-Allow-Origin", o)
		h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		h.Set("Access-Control-Allow-Headers", "Content-Type, Idempotency-Key, X-Grpc-Web, X-User-Agent, Grpc-Timeout, Connect-Protocol-Version, Connect-Timeout-Ms")
		h.Set("Access-Control-Expose-Headers", "X-Request-ID, Grpc-Status, Grpc-Message")
	}
	if r.Method == "OPTIONS" {
		code = 204
		w.WriteHeader(code)
		return
	}
	if endpoint == r.URL.Path && !strings.HasPrefix(r.URL.Path, "/pqcpay.v1.Payment/") {
		send(failure{404, "unknown route"})
		return
	}
	if endpoint != "health" {
		if err := s.admit(r.Context()); err != nil {
			send(err)
			return
		}
		defer s.release()
	}
	timeout := 10 * time.Second
	if endpoint == "benchmark/run" {
		timeout = 45 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	if strings.HasPrefix(r.URL.Path, "/pqcpay.v1.Payment/") {
		h.Del("Content-Type")
		rpc.ServeHTTP(w, r.WithContext(context.WithValue(ctx, requestID{}, id)))
		return
	}
	var data any
	var err error
	switch r.Method {
	case "GET":
		q := r.URL.Query()
		if ids, ok := q["run"]; ok && (len(ids) != 1 || ids[0] == "") {
			send(bad("provide one valid run ID"))
			return
		}
		data, err = s.get(ctx, endpoint, q.Get("run"))
	case "POST":
		if !strings.EqualFold(strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]), "application/json") {
			send(failure{415, "JSON body required"})
			return
		}
		key := r.Header.Get("Idempotency-Key")
		if err = validateKey(key); err != nil {
			send(err)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, MaxRequest)
		d := json.NewDecoder(r.Body)
		d.DisallowUnknownFields()
		decode := func(v any) error {
			err := d.Decode(v)
			var large *http.MaxBytesError
			if errors.As(err, &large) {
				return failure{413, "request too large"}
			}
			if err != nil || d.Decode(new(any)) != io.EOF {
				return bad("invalid JSON fields or body")
			}
			return nil
		}
		switch endpoint {
		case "benchmark/run":
			var input struct {
				bench.Config
				XML    string `json:"xml"`
				Source string `json:"source"`
			}
			if err = decode(&input); err == nil {
				var work *bench.Workload
				work, err = bench.Prepare(input.Config, input.XML, input.Source, true)
				if err != nil {
					err = bad(err.Error())
				} else {
					data, err = s.run(ctx, id, key, work)
				}
			}
		case "cbom":
			var input struct {
				Run       string      `json:"run"`
				Rails     []cbom.Rail `json:"rails"`
				Inventory string      `json:"inventory"`
			}
			if err = decode(&input); err == nil {
				if input.Run == "" {
					err = bad("select a completed run")
					break
				}
				if input.Inventory != "" {
					if input.Rails != nil {
						err = bad("provide rails or inventory, not both")
						break
					}
					input.Rails, err = cbom.Parse([]byte(input.Inventory))
				} else {
					err = cbom.Validate(input.Rails)
				}
				if err != nil {
					err = bad(err.Error())
					break
				}
				var report *bench.Report
				report, err = s.report(ctx, input.Run)
				if err == nil {
					data = cbom.Compare(input.Rails, report)
				}
			}
		case "payment/generate":
			var input iso.Payment
			if err = decode(&input); err == nil {
				raw, e := iso.Generate(input)
				if e != nil {
					err = bad(e.Error())
					break
				}
				err = s.db.Record(ctx, id, "generate", key, input.Format, "", len(raw), true)
				data = map[string]any{"xml": raw, "rawBytes": len(raw)}
			}
		case "payment/sign", "payment/verify", "payment/encrypt", "payment/decrypt":
			var in Input
			if err = decode(&in); err == nil {
				data, err = s.payment(ctx, id, key, strings.TrimPrefix(endpoint, "payment/"), in)
			}
		default:
			err = failure{404, "unknown route"}
		}
	default:
		err = failure{405, "unsupported method"}
	}
	if err != nil {
		send(err)
		return
	}
	if r.URL.Query().Get("format") == "csv" {
		var csv []byte
		switch v := data.(type) {
		case *bench.Report:
			if v != nil {
				csv, err = v.CSV()
			}
		case cbom.Audit:
			csv, err = v.CSV()
		}
		if err != nil || len(csv) == 0 {
			send(failure{404, "no CSV available"})
			return
		}
		h.Set("Content-Type", "text/csv")
		h.Set("Content-Disposition", "attachment; filename=pqcpay.csv")
		w.Write(csv)
		return
	}
	if err = json.NewEncoder(w).Encode(data); err != nil {
		s.failures.Add(1)
	}
}

var runID = regexp.MustCompile("^[a-f0-9]{32}$")

func (s *Server) report(ctx context.Context, id string) (*bench.Report, error) {
	var r *bench.Report
	var err error
	if id == "" {
		r, err = s.db.Latest(ctx)
	} else {
		if !runID.MatchString(id) {
			return nil, bad("invalid benchmark ID")
		}
		r, err = s.db.ByID(ctx, id)
		if err == nil && r == nil {
			return nil, failure{404, "completed run not found"}
		}
	}
	if r != nil && r.Source == "" {
		r.Source = "generated"
	}
	return r, err
}
func (s *Server) get(ctx context.Context, op, run string) (any, error) {
	switch op {
	case "health":
		if err := s.db.Ping(ctx); err != nil {
			return nil, err
		}
		return map[string]string{"status": "ok", "database": "connected", "service": "PQCPay"}, nil
	case "metrics":
		return map[string]any{"requests": s.calls.Load(), "errors": s.failures.Load(), "rateLimited": s.limited.Load(), "backpressure": s.drops.Load(), "active": len(s.slots), "capacity": cap(s.slots), "benchmarkRunning": s.running.Load(), "goroutines": runtime.NumGoroutine(), "go": runtime.Version()}, nil
	case "algorithms":
		return map[string]any{"signing": c.Signers, "kem": []string{c.MLK, c.XMK}, "keys": s.engine.Registry(), "precision": iso.Precision}, nil
	case "benchmark/results":
		return s.report(ctx, run)
	case "cbom":
		rails, err := s.db.Rails(ctx)
		if err != nil {
			return nil, err
		}
		r, err := s.report(ctx, run)
		if err != nil {
			return nil, err
		}
		return cbom.Compare(rails, r), nil
	}
	return nil, failure{404, "unknown route"}
}
func (s *Server) run(ctx context.Context, id, key string, work *bench.Workload) (any, error) {
	cfg := work.Config()
	if !s.running.CompareAndSwap(false, true) {
		return nil, failure{429, "benchmark already running"}
	}
	defer s.running.Store(false)
	rails, err := s.db.Rails(ctx)
	if err != nil {
		return nil, err
	}
	if err = s.db.Begin(ctx, id, key, cfg); err != nil {
		return nil, err
	}
	r, err := work.Run(ctx, id)
	if err == nil {
		err = s.db.Finish(ctx, r, cbom.Compare(rails, &r).Results)
	}
	if err != nil {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if s.db.Fail(cleanup, id) != nil {
			slog.Error("could not record interrupted run", "id", id)
		}
		return nil, err
	}
	return r, nil
}

type Input struct {
	XML       string     `json:"xml"`
	Algorithm string     `json:"algorithm"`
	Proof     c.Proof    `json:"proof"`
	Envelope  c.Envelope `json:"envelope"`
}
type Signed struct {
	Proof          c.Proof `json:"proof"`
	XML            string  `json:"signedXml"`
	RawBytes       int     `json:"rawBytes"`
	SignedBytes    int     `json:"signedBytes"`
	SignatureBytes int     `json:"signatureBytes"`
	Overhead       int     `json:"overhead"`
}

func (s *Server) payment(ctx context.Context, id, key, op string, in Input) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validateKey(key); err != nil {
		return nil, err
	}
	if op == "decrypt" {
		b, e := s.engine.Decrypt(in.Envelope)
		if e != nil {
			return nil, failure{422, "envelope rejected"}
		}
		in.XML = string(b)
		in.Algorithm = in.Envelope.Body.Metadata.Suite
	}
	doc, err := iso.Validate(in.XML)
	if err != nil {
		return nil, bad(err.Error())
	}
	var out any
	valid := true
	switch op {
	case "sign":
		p, e := s.engine.Sign(in.Algorithm, doc.Canonical)
		if e != nil {
			return nil, bad("signature request rejected")
		}
		raw := iso.SignedXML(doc.Canonical, p)
		out = Signed{p, raw, len(in.XML), len(raw), p.Size(), len(raw) - len(in.XML)}
	case "verify":
		valid = s.engine.Verify(in.Algorithm, doc.Canonical, in.Proof) == nil
		out = map[string]bool{"valid": valid}
	case "encrypt":
		v, e := s.engine.Encrypt(in.Algorithm, []byte(in.XML))
		if e != nil {
			return nil, bad("invalid KEM request")
		}
		b, _ := json.Marshal(v)
		out = map[string]any{"envelope": v, "envelopeBytes": len(b), "overhead": len(b) - len(in.XML)}
	case "decrypt":
		out = map[string]any{"xml": in.XML, "rawBytes": len(in.XML)}
	default:
		return nil, bad("unsupported operation")
	}
	if err = s.db.Record(ctx, id, op, key, doc.Format, in.Algorithm, len(in.XML), valid); err != nil {
		return nil, err
	}
	if !valid {
		return nil, failure{422, "signature verification failed"}
	}
	return out, nil
}
