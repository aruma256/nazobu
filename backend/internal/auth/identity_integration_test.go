package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/aruma256/nazobu/backend/internal/gen/queries"
	"github.com/aruma256/nazobu/backend/internal/testdb"
)

func TestIntegrationRegisterAndLogin(t *testing.T) {
	db := testdb.Open(t)
	ctx := context.Background()
	const subject = "123456789012345678"

	if _, err := LoginWithIdentity(ctx, db, ProviderDiscord, subject, UserProfile{DisplayName: "未登録"}); !errors.Is(err, ErrUserNotRegistered) {
		t.Fatalf("未登録ユーザーのログイン err = %v, want ErrUserNotRegistered", err)
	}

	registered, err := RegisterUser(ctx, db, ProviderDiscord, subject, UserProfile{DisplayName: "仮の名前"})
	if err != nil {
		t.Fatalf("RegisterUser に失敗: %v", err)
	}
	if registered.DisplayName != "仮の名前" || registered.Role != RoleMember || registered.AvatarURL.Valid {
		t.Errorf("registered = %+v", registered)
	}

	if _, err := RegisterUser(ctx, db, ProviderDiscord, subject, UserProfile{DisplayName: "二重登録"}); !errors.Is(err, ErrUserAlreadyRegistered) {
		t.Errorf("二重登録の err = %v, want ErrUserAlreadyRegistered", err)
	}

	q := queries.New(db)
	if err := q.UpdateUserRole(ctx, queries.UpdateUserRoleParams{Role: RoleAdmin, ID: registered.ID, Now: time.Now()}); err != nil {
		t.Fatal(err)
	}
	loggedIn, err := LoginWithIdentity(ctx, db, ProviderDiscord, subject, UserProfile{DisplayName: "Discord の名前", AvatarURL: "https://example.com/a.png"})
	if err != nil {
		t.Fatalf("LoginWithIdentity に失敗: %v", err)
	}
	if loggedIn.ID != registered.ID {
		t.Errorf("ログインしたユーザー = %q, want 登録済みの %q", loggedIn.ID, registered.ID)
	}

	token, err := CreateSession(ctx, db, loggedIn.ID)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := LookupOrExpireSession(ctx, db, token)
	if err != nil {
		t.Fatal(err)
	}
	if stored.DisplayName != "Discord の名前" || stored.AvatarURL.String != "https://example.com/a.png" {
		t.Errorf("Discord のプロフィールが反映されていない: %+v", stored)
	}
	if stored.Role != RoleAdmin {
		t.Errorf("ログインで role が変わった: %q", stored.Role)
	}

	users, err := q.ListUsers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 1 {
		t.Errorf("user = %d 人, want 1（失敗した登録やログインで増えている）", len(users))
	}
}
