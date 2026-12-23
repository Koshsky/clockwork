package domain

import "context"

type actorContextKey struct{}

// WithActor carries the verified actor into a transactional business operation.
func WithActor(ctx context.Context, actor UserContext) context.Context {
	return context.WithValue(ctx, actorContextKey{}, actor)
}

func ActorFrom(ctx context.Context) (UserContext, bool) {
	actor, ok := ctx.Value(actorContextKey{}).(UserContext)
	return actor, ok
}
