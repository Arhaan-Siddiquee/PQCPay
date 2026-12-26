package api

import (
	"context"
	c "github.com/Arhaan-Siddiquee/PQCPay/internal/crypto"
	pb "github.com/Arhaan-Siddiquee/PQCPay/proto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"time"
)

type requestID struct{}

func (s *Server) GRPC() *grpc.Server {
	server := grpc.NewServer(grpc.MaxRecvMsgSize(MaxRequest), grpc.MaxConcurrentStreams(16), grpc.ConnectionTimeout(5*time.Second), grpc.UnaryInterceptor(func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		s.calls.Add(1)
		id := c.ID()
		grpc.SetHeader(ctx, metadata.Pairs("x-request-id", id))
		ctx, cancel := context.WithTimeout(context.WithValue(ctx, requestID{}, id), 10*time.Second)
		defer cancel()
		if err := s.admit(ctx); err != nil {
			return nil, status.Error(codes.ResourceExhausted, "capacity exceeded")
		}
		defer s.release()
		out, err := handler(ctx, req)
		if err != nil {
			s.failures.Add(1)
			f := classify(err)
			code := map[int]codes.Code{400: codes.InvalidArgument, 408: codes.DeadlineExceeded, 409: codes.AlreadyExists, 422: codes.FailedPrecondition, 503: codes.Unavailable}[f.code]
			if code == codes.OK {
				code = codes.Internal
			}
			return nil, status.Error(code, f.message)
		}
		return out, nil
	}))
	pb.RegisterPaymentServer(server, s)
	return server
}
func (s *Server) Sign(ctx context.Context, in *pb.SignRequest) (*pb.SignResponse, error) {
	v, err := s.payment(ctx, ctx.Value(requestID{}).(string), in.IdempotencyKey, "sign", Input{XML: in.Xml, Algorithm: in.Algorithm})
	if err != nil {
		return nil, err
	}
	signed := v.(Signed)
	p := signed.Proof
	h := p.Header
	return &pb.SignResponse{SignedXml: signed.XML, Proof: &pb.Proof{Algorithm: h.Algorithm, Canonicalization: h.Canonicalization, KeyIds: h.KeyIDs, Oids: h.OIDs, Timestamp: h.Timestamp, Nonce: h.Nonce, Sha256: h.SHA256, Signatures: p.Signatures}}, nil
}
func (s *Server) Verify(ctx context.Context, in *pb.VerifyRequest) (*pb.VerifyResponse, error) {
	p := in.Proof
	if p == nil {
		return nil, bad("missing proof")
	}
	proof := c.Proof{Header: c.Header{Algorithm: p.Algorithm, Canonicalization: p.Canonicalization, KeyIDs: p.KeyIds, OIDs: p.Oids, Timestamp: p.Timestamp, Nonce: p.Nonce, SHA256: p.Sha256}, Signatures: p.Signatures}
	_, err := s.payment(ctx, ctx.Value(requestID{}).(string), "", "verify", Input{XML: in.Xml, Algorithm: in.Algorithm, Proof: proof})
	if err != nil {
		return nil, err
	}
	return &pb.VerifyResponse{Valid: true}, nil
}
