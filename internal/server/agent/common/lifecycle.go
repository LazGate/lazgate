package common

import "context"

type resumeContextKey struct{}

func ResumeContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, resumeContextKey{}, true)
}
func IsResumeContext(ctx context.Context) bool {
	v, _ := ctx.Value(resumeContextKey{}).(bool)
	return v
}
