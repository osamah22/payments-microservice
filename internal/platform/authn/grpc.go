package authn

import (
	"context"
	"log/slog"
	"slices"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

// UnaryInterceptor verifies coming grpc requests is
// authenticated with a token.
func (v *Verifier) UnaryInterceptor(public ...string) grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler,
	) (resp any, err error) {
		service, _, _ := strings.Cut(strings.TrimPrefix(info.FullMethod, "/"), "/")
		if slices.Contains(public, service) {
			return handler(ctx, req)
		}
		values := metadata.ValueFromIncomingContext(ctx, "authorization")
		if len(values) != 1 || bearer(values[0]) == "" {
			return nil, ErrMissingToken
		}
		id, err := v.Verify(values[0])
		if err != nil {
			slog.InfoContext(ctx, "access token refused", "err", err)
			return nil, ErrInvalidToken
		}
		return handler(withUser(ctx, id), req)
	}
}

// WithToken returns a copy of the context with token added.
// This is helpful service-to-service communication.
func WithToken(ctx context.Context, token string) context.Context {
	return metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token)
}
