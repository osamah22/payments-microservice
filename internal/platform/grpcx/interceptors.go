package grpcx

import (
	"context"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/osamah22/payments-microservice/internal/platform/httpx"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// requestIDKey. Note: this name is shared between grpcx and
// httpx packages, change carefully.
const requestIDKey = "x-request-id"

// NewServer returns a gRPC server.
func NewServer(logger *slog.Logger, interceptors ...grpc.UnaryServerInterceptor) *grpc.Server {
	chain := append([]grpc.UnaryServerInterceptor{
		RequestID, Log(logger), Recover(logger),
	}, interceptors...)
	return grpc.NewServer(grpc.ChainUnaryInterceptor(chain...))
}

func RequestID(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	var sent string
	if v := metadata.ValueFromIncomingContext(ctx, requestIDKey); len(v) > 0 {
		sent = v[0]
	}
	ctx, id := httpx.WithRequestID(ctx, sent)
	grpc.SetHeader(ctx, metadata.Pairs(requestIDKey, id))
	return handler(ctx, req)
}

func Log(logger *slog.Logger) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp any, err error) {
		start := time.Now()
		resp, err = handler(ctx, req)
		code := status.Code(err)
		level := slog.LevelInfo
		if code == codes.Internal || code == codes.Unknown {
			level = slog.LevelError
		}
		logger.LogAttrs(ctx, level, "rpc",
			slog.String("method", info.FullMethod),
			slog.String("code", code.String()),
			slog.Duration("duration", time.Since(start)),
		)
		return resp, err
	}
}

// Recover turns a panic in a handler into an Internal error.
// It also logs the error.
func Recover(logger *slog.Logger) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp any, err error) {
		defer func() {
			if v := recover(); v != nil {
				logger.ErrorContext(ctx, "panic recovered",
					"method", info.FullMethod,
					"panic", v,
					"stack", string(debug.Stack()),
				)
				err = status.Error(codes.Internal, "internal error")
			}
		}()
		return handler(ctx, req)
	}
}

func Errors(
	ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler,
) (any, error) {
	resp, err := handler(ctx, req)
	if err == nil {
		return resp, nil
	}
	s := ToStatus(err)
	if s.Code() == codes.Internal {
		slog.ErrorContext(ctx, "rpc failed", "err", err)
	}
	return nil, s.Err()
}

// Shutdown stops gracefully. It stops coming request and finish the running ones.
func Shutdown(ctx context.Context, s *grpc.Server) {
	done := make(chan struct{})
	go func() {
		s.GracefulStop()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		s.Stop()
	}
}

// PropagateRequestID is a client interceptor that sends the request ID in ctx
// along with every RPC, so one ID follows a request across services.
func PropagateRequestID(
	ctx context.Context, method string, req, reply any,
	cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption,
) error {
	if id := httpx.RequestIDFrom(ctx); id != "" {
		ctx = metadata.AppendToOutgoingContext(ctx, requestIDKey, id)
	}
	return invoker(ctx, method, req, reply, cc, opts...)
}
