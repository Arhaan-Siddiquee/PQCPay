package api

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Arhaan-Siddiquee/PQCPay/internal/bench"
	"github.com/Arhaan-Siddiquee/PQCPay/internal/cbom"
	iso "github.com/Arhaan-Siddiquee/PQCPay/internal/iso20022"
)

type runStore struct {
	Repository
	starts int
	cfg    bench.Config
	saved  bench.Report
}

func (s *runStore) Begin(_ context.Context, _, _ string, cfg bench.Config) error {
	s.starts++
	s.cfg = cfg
	return nil
}
func (s *runStore) Finish(_ context.Context, r bench.Report, _ []cbom.Result) error {
	s.saved = r
	return nil
}
func (s *runStore) ByID(_ context.Context, id string) (*bench.Report, error) {
	if id != s.saved.ID {
		return nil, nil
	}
	return &s.saved, nil
}
func (s *runStore) Rails(context.Context) ([]cbom.Rail, error) { return []cbom.Rail{}, nil }

func TestSubmittedWorkloadAndPinnedAudit(t *testing.T) {
	server, raw := fixture(t)
	db := &runStore{}
	server.db = db
	handler := server.Handler()
	call := func(path string, body any, want int) []byte {
		t.Helper()
		method := "GET"
		if body != nil {
			method = "POST"
		}
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, "/api/v1/"+path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s got %d, want %d: %.150s", path, w.Code, want, w.Body.String())
		}
		return w.Body.Bytes()
	}
	cfg := bench.Default()
	cfg.Requests = 3
	cfg.Payload = 9999
	cfg.MaxBytes = 4096
	input := struct {
		bench.Config
		XML    string `json:"xml"`
		Source string `json:"source"`
	}{cfg, "", "file"}
	for _, x := range []string{"", "<Document/>", "<!DOCTYPE invalid>" + raw, strings.Repeat("x", 65537)} {
		input.XML = x
		call("benchmark/run", input, 400)
	}
	input.XML = raw
	input.Source = "generated"
	call("benchmark/run", input, 400)
	if db.starts != 0 {
		t.Fatal("invalid input reached database")
	}
	msg := iso.Default()
	msg.Debtor = "Private Œuvre"
	xml, err := iso.Generate(msg)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := iso.Validate(xml)
	if err != nil {
		t.Fatal(err)
	}
	input.XML = xml
	input.Source = "file"
	out := call("benchmark/run", input, 200)
	r := db.saved
	if bytes.Contains(out, []byte("Private")) || bytes.Contains(out, []byte("Document")) || r.Source != "file" || r.Format != msg.Format || r.CanonicalBytes != len(doc.Canonical) || db.cfg.Payload != len(xml) || len(r.Metrics) != 9 {
		t.Fatal("wrong payload, metadata or disclosure of raw data")
	}
	for _, m := range r.Metrics {
		if m.Success != cfg.Requests || m.Raw != len(xml) || m.Signed == 0 || m.Latency.P99 <= 0 {
			t.Fatal(m)
		}
	}
	call("benchmark/results?run=invalid", nil, 400)
	call("cbom?run=", nil, 400)
	call("cbom?run="+r.ID+"&run="+r.ID, nil, 400)
	call("cbom?run="+strings.Repeat("0", 32), nil, 404)
	call("benchmark/results?run="+r.ID, nil, 200)
	var audit cbom.Audit
	if err := json.Unmarshal(call("cbom?run="+r.ID, nil, 200), &audit); err != nil || audit.Run != r.ID || len(audit.Rails) != 0 || len(audit.Results) != 0 || len(audit.Checks) != 9 {
		t.Fatal("unexpected global audit", err)
	}
	for i, check := range audit.Checks {
		if check.TPS != r.Metrics[i].TPS || check.Bytes != r.Metrics[i].Signed || check.P99 != r.Metrics[i].Latency.P99 {
			t.Fatal("wrong run data")
		}
	}
	custom := map[string]any{"run": r.ID, "inventory": "- {name: Queue, profile: Batch, current: Ed25519, targetTps: 50, maxBytes: 4000, sla: 25}"}
	if err := json.Unmarshal(call("cbom", custom, 200), &audit); err != nil || len(audit.Results) != 3 || audit.Results[1].Status != "PAYLOAD_OVERFLOW" || audit.Results[0].Status != "WARN" {
		t.Fatal("wrong rail assessment", err)
	}
	rows, err := csv.NewReader(bytes.NewReader(call("cbom?format=csv", custom, 200))).ReadAll()
	if err != nil || len(rows) != 13 || rows[12][0] != r.ID {
		t.Fatal("wrong CSV", err)
	}
	custom["metrics"] = r.Metrics
	call("cbom", custom, 400)
	delete(custom, "metrics")
	custom["inventory"] = "[]"
	call("cbom", custom, 400)
}
