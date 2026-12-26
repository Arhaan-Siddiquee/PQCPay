package api

import (
	"connectrpc.com/connect"
	"context"
	pb "github.com/Arhaan-Siddiquee/PQCPay/proto"
	"net/http"
)

func adapt[Req, Resp any](fn func(context.Context, *Req) (*Resp, error)) func(context.Context, *connect.Request[Req]) (*connect.Response[Resp], error) {
	return func(ctx context.Context, r *connect.Request[Req]) (*connect.Response[Resp], error) {
		v, err := fn(ctx, r.Msg)
		if err != nil {
			f := classify(err)
			code := map[int]connect.Code{400: connect.CodeInvalidArgument, 409: connect.CodeAlreadyExists, 422: connect.CodeFailedPrecondition, 503: connect.CodeUnavailable}[f.code]
			return nil, connect.NewError(code, f)
		}
		return connect.NewResponse(v), nil
	}
}
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle(pb.Payment_Sign_FullMethodName, connect.NewUnaryHandler(pb.Payment_Sign_FullMethodName, adapt(s.Sign), connect.WithReadMaxBytes(MaxRequest)))
	mux.Handle(pb.Payment_Verify_FullMethodName, connect.NewUnaryHandler(pb.Payment_Verify_FullMethodName, adapt(s.Verify), connect.WithReadMaxBytes(MaxRequest)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { s.serve(w, r, mux) })
}
