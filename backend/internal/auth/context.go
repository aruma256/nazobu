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

type UserIDRecorder struct {
	userID string
}

func (r *UserIDRecorder) UserIDAfterHandler() string {
	return r.userID
}

func WithUserIDRecorder(ctx context.Context, recorder *UserIDRecorder) context.Context {
	return context.WithValue(ctx, userIDRecorderKey{}, recorder)
}

func recordUserID(ctx context.Context, userID string) {
	if recorder, ok := ctx.Value(userIDRecorderKey{}).(*UserIDRecorder); ok {
		recorder.userID = userID
	}
}
