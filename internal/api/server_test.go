package api

import (
	"bytes"
	"connectrpc.com/connect"
	"context"
	"encoding/json"
	"errors"
	c "github.com/Arhaan-Siddiquee/PQCPay/internal/crypto"
	iso "github.com/Arhaan-Siddiquee/PQCPay/internal/iso20022"
	pb "github.com/Arhaan-Siddiquee/PQCPay/proto"
	"golang.org/x/time/rate"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

type testStore struct {
	Repository
	fail bool
	keys sync.Map
}

func (d *testStore) Ping(context.Context) error {
	if d.fail {
		return errors.New("connection string must never be returned")
	}
	return nil
}
func (d *testStore) Record(ctx context.Context, id, op, key, format, algorithm string, size int, ok bool) error {
	if key != "" {
		if _, exists := d.keys.LoadOrStore(key, true); exists {
			return ErrDuplicate
		}
	}
	return d.Ping(ctx)
}
func fixture(t *testing.T) (*Server, string) {
	t.Helper()
	e, err := c.Local()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := iso.Generate(iso.Default())
	if err != nil {
		t.Fatal(err)
	}
	return New(e, &testStore{}, "https://app.example"), raw
}
func request(s *Server, path string, v any, key string) *httptest.ResponseRecorder {
	b, _ := json.Marshal(v)
	r := httptest.NewRequest("POST", "/api/v1/payment/"+path, bytes.NewReader(b))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Idempotency-Key", key)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}
func TestREST(t *testing.T) {
	s, raw := fixture(t)
	in := Input{XML: raw, Algorithm: c.Dual}
	w := request(s, "sign", in, "idempotent1")
	var signed Signed
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &signed) != nil || signed.SignedBytes != len(signed.XML) || signed.SignatureBytes != 3373 {
		returnFailure(t, w)
	}
	if request(s, "sign", in, "idempotent1").Code != 409 {
		t.Fatal("duplicate key")
	}
	in.Proof = signed.Proof
	if w = request(s, "verify", in, ""); w.Code != 200 {
		returnFailure(t, w)
	}
	in.Proof.Signatures[1][0] ^= 1
	if request(s, "verify", in, "").Code != 422 {
		t.Fatal("forged signature")
	}
	for _, a := range []string{c.MLK, c.XMK} {
		w = request(s, "encrypt", Input{XML: raw, Algorithm: a}, "")
		var encrypted struct{ Envelope c.Envelope }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &encrypted) != nil {
			returnFailure(t, w)
		}
		if request(s, "decrypt", Input{Envelope: encrypted.Envelope}, "").Code != 200 {
			t.Fatal("decrypt")
		}
		encrypted.Envelope.Signature[0] ^= 1
		if request(s, "decrypt", Input{Envelope: encrypted.Envelope}, "").Code != 422 {
			t.Fatal("tamper")
		}
	}
	if request(s, "generate", iso.Default(), "").Code != 200 {
		t.Fatal("generate")
	}
	if request(s, "sign", Input{XML: string(bytes.Repeat([]byte("X"), MaxRequest+2))}, "").Code != 413 {
		t.Fatal("body limit")
	}
}
func returnFailure(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	t.Fatal(w.Code, w.Body.String()[:min(100, w.Body.Len())])
}
func TestConcurrency(t *testing.T) {
	s, raw := fixture(t)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 5 {
				in := Input{XML: raw, Algorithm: c.Dual}
				w := request(s, "sign", in, "")
				var sig Signed
				if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &sig) != nil {
					t.Error("sign")
					return
				}
				in.Proof = sig.Proof
				if request(s, "verify", in, "").Code != 200 {
					t.Error("verify")
					return
				}
			}
		})
	}
	wg.Wait()
}
func TestLimitsAndFailure(t *testing.T) {
	s, raw := fixture(t)
	in := Input{XML: raw, Algorithm: c.Ed}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.payment(ctx, "", "", "sign", in); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation")
	}
	r := httptest.NewRequest("GET", "/api/v1/health", nil)
	r.Header.Set("Origin", "https://not-approved.test")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("CORS")
	}
	s.db = &testStore{fail: true}
	w = request(s, "sign", in, "")
	if w.Code != 503 || bytes.Contains(w.Body.Bytes(), []byte("connection string")) {
		t.Fatal("database failure")
	}
	for range cap(s.slots) {
		s.slots <- struct{}{}
	}
	if request(s, "sign", in, "").Code != 503 || s.drops.Load() != 1 {
		t.Fatal("backpressure")
	}
	s.limit = rate.NewLimiter(0, 0)
	if request(s, "sign", in, "").Code != 429 {
		t.Fatal("rate limit")
	}
}
func TestGRPC(t *testing.T) {
	s, raw := fixture(t)
	l := bufconn.Listen(1 << 20)
	srv := s.GRPC()
	go srv.Serve(l)
	defer srv.GracefulStop()
	conn, err := grpc.NewClient("passthrough:///test", grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return l.Dial() }))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	client := pb.NewPaymentClient(conn)
	in := &pb.SignRequest{Xml: raw, Algorithm: c.Dual}
	signed, err := client.Sign(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	v := &pb.VerifyRequest{Xml: raw, Algorithm: c.Dual, Proof: signed.Proof}
	if r, e := client.Verify(t.Context(), v); e != nil || !r.Valid {
		t.Fatal(e)
	}
	v.Proof.Signatures[0][1] ^= 1
	if _, e := client.Verify(t.Context(), v); e == nil {
		t.Fatal("invalid proof")
	}
	httpServer := httptest.NewServer(s.Handler())
	defer httpServer.Close()
	signer := connect.NewClient[pb.SignRequest, pb.SignResponse](httpServer.Client(), httpServer.URL+pb.Payment_Sign_FullMethodName, connect.WithGRPCWeb())
	checker := connect.NewClient[pb.VerifyRequest, pb.VerifyResponse](httpServer.Client(), httpServer.URL+pb.Payment_Verify_FullMethodName, connect.WithGRPCWeb())
	result, err := signer.CallUnary(t.Context(), connect.NewRequest(in))
	if err != nil {
		t.Fatal(err)
	}
	v.Proof = result.Msg.Proof
	if r, e := checker.CallUnary(t.Context(), connect.NewRequest(v)); e != nil || !r.Msg.Valid {
		t.Fatal(e)
	}
}
func TestGracefulShutdown(t *testing.T) {
	s, _ := fixture(t)
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	server := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: time.Second}
	done := make(chan error, 1)
	go func() { done <- server.Serve(l) }()
	r, e := http.Get("http://" + l.Addr().String() + "/api/v1/health")
	if e != nil {
		t.Fatal(e)
	}
	r.Body.Close()
	if e = server.Shutdown(t.Context()); e != nil || !errors.Is(<-done, http.ErrServerClosed) {
		t.Fatal(e)
	}
}
