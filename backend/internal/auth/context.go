package auth

import "context"

type userContextKey struct{}

func WithUser(ctx context.Context, user *User) context.Context {
	recordUserID(ctx, user.ID)
	return context.WithValue(ctx, userContextKey{}, user)
}

func UserFromContext(ctx context.Context) *User {
	v, _ := ctx.Value(userContextKey{}).(*User)
	return v
}

type userIDRecorderKey struct{}

func WithUserIDRecorder(ctx context.Context) (context.Context, func() string) {
	var userID string
	return context.WithValue(ctx, userIDRecorderKey{}, &userID), func() string { return userID }
}

func recordUserID(ctx context.Context, userID string) {
	if p, ok := ctx.Value(userIDRecorderKey{}).(*string); ok {
		*p = userID
	}
}
