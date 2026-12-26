package integration

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/Arhaan-Siddiquee/PQCPay/internal/api"
	"github.com/Arhaan-Siddiquee/PQCPay/internal/bench"
	"github.com/Arhaan-Siddiquee/PQCPay/internal/cbom"
	c "github.com/Arhaan-Siddiquee/PQCPay/internal/crypto"
	iso "github.com/Arhaan-Siddiquee/PQCPay/internal/iso20022"
	pb "github.com/Arhaan-Siddiquee/PQCPay/proto"
)

func TestDeployedGateway(t *testing.T) {
	endpoint := os.Getenv("PQCPAY_TEST_API")
	origin := os.Getenv("PQCPAY_TEST_WEB")
	if endpoint == "" || origin == "" {
		t.Skip("set PQCPAY_TEST_API and PQCPAY_TEST_WEB for the opt-in HTTPS test")
	}
	if !strings.HasPrefix(endpoint, "https://") || !strings.HasPrefix(origin, "https://") {
		t.Fatal("HTTPS required")
	}
	client := &http.Client{Timeout: 100 * time.Second}
	site, err := client.Get(origin)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(io.LimitReader(site.Body, 1<<20))
	site.Body.Close()
	if err != nil || site.StatusCode != 200 || !bytes.Contains(b, []byte("PQCPay")) {
		t.Fatal("frontend unavailable")
	}
	call := func(path string, in, out any, want int) {
		t.Helper()
		method := "GET"
		var body io.Reader
		if in != nil {
			method = "POST"
			raw, e := json.Marshal(in)
			if e != nil {
				t.Fatal(e)
			}
			body = bytes.NewReader(raw)
		}
		req, e := http.NewRequestWithContext(t.Context(), method, endpoint+"/api/v1/"+path, body)
		if e != nil {
			t.Fatal(e)
		}
		req.Header.Set("Origin", origin)
		if in != nil {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Idempotency-Key", c.ID())
		}
		res, e := client.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		if res.StatusCode != want || res.Header.Get("Access-Control-Allow-Origin") != origin || res.Header.Get("X-Request-ID") == "" {
			t.Fatalf("%s: unexpected status or CORS headers (%d)", path, res.StatusCode)
		}
		if out != nil {
			if e = json.NewDecoder(res.Body).Decode(out); e != nil {
				t.Fatal(e)
			}
		} else {
			io.Copy(io.Discard, res.Body)
		}
	}
	var health map[string]string
	call("health", nil, &health, 200)
	if health["database"] != "connected" {
		t.Fatal("database unavailable")
	}
	var result struct{ XML string }
	call("payment/generate", iso.Default(), &result, 200)
	if _, e := iso.Validate(result.XML); e != nil {
		t.Fatal(e)
	}
	input := api.Input{XML: result.XML, Algorithm: c.Dual}
	var signed api.Signed
	call("payment/sign", input, &signed, 200)
	if signed.SignatureBytes != 3373 || signed.SignedBytes != len(signed.XML) || len(signed.Proof.Signatures) != 2 {
		t.Fatal("unexpected dual signature")
	}
	input.Proof = signed.Proof
	var verified struct{ Valid bool }
	call("payment/verify", input, &verified, 200)
	if !verified.Valid {
		t.Fatal("signature unverified")
	}
	for _, sig := range input.Proof.Signatures {
		sig[0] ^= 1
		call("payment/verify", input, nil, 422)
		sig[0] ^= 1
	}
	var enc struct{ Envelope c.Envelope }
	call("payment/encrypt", api.Input{XML: result.XML, Algorithm: c.MLK}, &enc, 200)
	var opened struct{ XML string }
	call("payment/decrypt", enc, &opened, 200)
	if opened.XML != result.XML {
		t.Fatal("KEM envelope round trip")
	}
	signer := connect.NewClient[pb.SignRequest, pb.SignResponse](client, endpoint+pb.Payment_Sign_FullMethodName, connect.WithGRPCWeb())
	verifier := connect.NewClient[pb.VerifyRequest, pb.VerifyResponse](client, endpoint+pb.Payment_Verify_FullMethodName, connect.WithGRPCWeb())
	sig, e := signer.CallUnary(t.Context(), connect.NewRequest(&pb.SignRequest{Algorithm: c.Dual, Xml: result.XML, IdempotencyKey: c.ID()}))
	if e != nil {
		t.Fatal(e)
	}
	check, e := verifier.CallUnary(t.Context(), connect.NewRequest(&pb.VerifyRequest{Algorithm: c.Dual, Xml: result.XML, Proof: sig.Msg.Proof}))
	if e != nil || !check.Msg.Valid {
		t.Fatal("gRPC-Web verification", e)
	}
	var report *bench.Report
	call("benchmark/results", nil, &report, 200)
	var audit cbom.Audit
	path := "cbom"
	if report != nil {
		path += "?run=" + report.ID
	}
	call(path, nil, &audit, 200)
	for _, rail := range audit.Rails {
		if rail.Illustrative {
			t.Fatal("unexpected illustrative profile")
		}
	}
	if len(audit.Results) != 3*len(audit.Rails) {
		t.Fatal("incomplete rail coverage")
	}
	if report != nil && (len(report.Metrics) != len(c.Algorithms) || audit.Run != report.ID || len(audit.Checks) != len(c.Algorithms)) {
		t.Fatal("incomplete results")
	}
}
