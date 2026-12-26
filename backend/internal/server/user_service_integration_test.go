package server

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"

	"github.com/aruma256/nazobu/backend/internal/auth"
	nazobuv1 "github.com/aruma256/nazobu/backend/internal/gen/nazobu/v1"
	"github.com/aruma256/nazobu/backend/internal/testdb"
)

func TestIntegrationGetMe(t *testing.T) {
	db := testdb.OpenTruncated(t)
	svc := newUserService(db)
	for role, want := range map[string]nazobuv1.Role{
		auth.RoleAdmin:  nazobuv1.Role_ROLE_ADMIN,
		auth.RoleMember: nazobuv1.Role_ROLE_MEMBER,
	} {
		userID := createTestUser(t, db, role+"-user", role)
		me := mustCall(t, db, userID, svc.GetMe, &nazobuv1.GetMeRequest{})
		if me.Id != userID || me.DisplayName != role+"-user" || me.Role != want {
			t.Errorf("%s: me = %+v", role, me)
		}
	}
}

func TestIntegrationListUsers(t *testing.T) {
	db := testdb.OpenTruncated(t)
	bobID := createTestUser(t, db, "bob", auth.RoleAdmin)
	aliceID := createTestUser(t, db, "alice", auth.RoleMember)

	users := mustCall(t, db, aliceID, newUserService(db).ListUsers, &nazobuv1.ListUsersRequest{}).Users
	if len(users) != 2 || users[0].Id != aliceID || users[0].DisplayName != "alice" || users[1].Id != bobID {
		t.Errorf("users = %v, want 表示名順", users)
	}
}

func TestIntegrationRegisterUser(t *testing.T) {
	db := testdb.OpenTruncated(t)
	svc := newUserService(db)
	adminID := createTestUser(t, db, "admin", auth.RoleAdmin)
	memberID := createTestUser(t, db, "member", auth.RoleMember)
	const discordUserID = "123456789012345678"

	_, err := call(t, db, memberID, svc.RegisterUser, &nazobuv1.RegisterUserRequest{DiscordUserId: discordUserID, DisplayName: "招待メンバー"})
	assertConnectCode(t, err, connect.CodePermissionDenied)

	for name, msg := range map[string]*nazobuv1.RegisterUserRequest{
		"Snowflake でない ID": {DiscordUserId: "aruma256", DisplayName: "招待メンバー"},
		"空の ID":            {DisplayName: "招待メンバー"},
		"空の表示名":            {DiscordUserId: discordUserID, DisplayName: "  "},
		"長すぎる表示名":          {DiscordUserId: discordUserID, DisplayName: strings.Repeat("あ", maxDisplayNameLength+1)},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := call(t, db, adminID, svc.RegisterUser, msg)
			assertConnectCode(t, err, connect.CodeInvalidArgument)
		})
	}
	if n := countRows(t, db, "users"); n != 2 {
		t.Fatalf("拒否したのにユーザーが増えた: %d 人", n)
	}

	longestName := strings.Repeat("あ", maxDisplayNameLength)
	registered := mustCall(t, db, adminID, svc.RegisterUser, &nazobuv1.RegisterUserRequest{
		DiscordUserId: " " + discordUserID + " ", DisplayName: " " + longestName + " ",
	}).User
	if registered.DisplayName != longestName {
		t.Errorf("display_name = %q", registered.DisplayName)
	}
	loggedIn, err := auth.LoginWithIdentity(context.Background(), db, auth.ProviderDiscord, discordUserID, auth.UserProfile{DisplayName: "本人"})
	if err != nil || loggedIn.ID != registered.Id {
		t.Errorf("登録したユーザーでログインできない: %+v, %v", loggedIn, err)
	}

	_, err = call(t, db, adminID, svc.RegisterUser, &nazobuv1.RegisterUserRequest{DiscordUserId: discordUserID, DisplayName: "二重登録"})
	assertConnectCode(t, err, connect.CodeAlreadyExists)
}
