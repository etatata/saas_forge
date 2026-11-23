package telemetry

import "context"

type Request struct{ Service, API, RequestID, TraceID, Method, Route string }
type requestKey struct{}

func WithRequest(ctx context.Context, request Request) context.Context {
	return context.WithValue(ctx, requestKey{}, request)
}
func RequestFrom(ctx context.Context) (Request, bool) {
	v, ok := ctx.Value(requestKey{}).(Request)
	return v, ok
}
