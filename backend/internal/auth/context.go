package auth

import "context"

type userContextKey struct{}

func WithUser(ctx context.Context, user *User) context.Context {
	recordUserID(ctx, user.ID)
	return context.WithValue(ctx, userContextKey{}, user)
}

// UserFromContext は WithUser で注入されたユーザーを取り出す。無ければ nil。
func UserFromContext(ctx context.Context) *User {
	v, _ := ctx.Value(userContextKey{}).(*User)
	return v
}

type userIDRecorderKey struct{}

// WithUserIDRecorder は、下流の認証で判明したユーザー ID を上流のアクセスログから読めるようにする。
// 返す関数はハンドラの完了後に呼ぶ。認証されなかった場合は空文字を返す。
func WithUserIDRecorder(ctx context.Context) (context.Context, func() string) {
	var userID string
	return context.WithValue(ctx, userIDRecorderKey{}, &userID), func() string { return userID }
}

func recordUserID(ctx context.Context, userID string) {
	if p, ok := ctx.Value(userIDRecorderKey{}).(*string); ok {
		*p = userID
	}
}
