package server

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/aruma256/nazobu/backend/internal/auth"
	nazobuv1 "github.com/aruma256/nazobu/backend/internal/gen/nazobu/v1"
	"github.com/aruma256/nazobu/backend/internal/id"
	"github.com/aruma256/nazobu/backend/internal/testdb"
)

type createdChannel struct {
	name, topic string
	members     []string
}

type channelGrant struct {
	channelID string
	members   []string
}

type fakeDiscordSpoilerChannelManager struct {
	configured    bool
	createErr     error
	grantErr      error
	validationErr error
	onCreate      func()
	onValidate    func()
	created       []createdChannel
	grants        []channelGrant
	deletedIDs    []string
}

const createdSpoilerChannelID = "1000"

func (f *fakeDiscordSpoilerChannelManager) Configured() bool { return f.configured }

func (f *fakeDiscordSpoilerChannelManager) ChannelURL(channelID string) string {
	return "https://discord.com/channels/123/" + channelID
}

func (f *fakeDiscordSpoilerChannelManager) ValidateSpoilerChannel(context.Context, string) error {
	if f.onValidate != nil {
		f.onValidate()
	}
	return f.validationErr
}

func (f *fakeDiscordSpoilerChannelManager) CreateSpoilerChannel(_ context.Context, name, topic string, memberIDs []string) (string, error) {
	if f.createErr != nil {
		return "", f.createErr
	}
	if f.onCreate != nil {
		f.onCreate()
	}
	f.created = append(f.created, createdChannel{name, topic, slices.Clone(memberIDs)})
	return createdSpoilerChannelID, nil
}

func (f *fakeDiscordSpoilerChannelManager) GrantMembersView(_ context.Context, channelID string, memberIDs []string) error {
	if f.grantErr != nil {
		return f.grantErr
	}
	f.grants = append(f.grants, channelGrant{channelID, slices.Clone(memberIDs)})
	return nil
}

func (f *fakeDiscordSpoilerChannelManager) DeleteChannel(_ context.Context, channelID string) error {
	f.deletedIDs = append(f.deletedIDs, channelID)
	return nil
}

func TestIntegrationGrantTicketSpoilerChannelAccess(t *testing.T) {
	db := testdb.OpenTruncated(t)
	manager := &fakeDiscordSpoilerChannelManager{configured: true}
	svc := newTicketServiceWithDiscord(db, manager)
	admin := createTestUser(t, db, "admin", auth.RoleAdmin)
	alice := createTestUser(t, db, "alice", auth.RoleMember)
	bob := createTestUser(t, db, "bob", auth.RoleMember)
	createTestDiscordIdentity(t, db, admin, "discord-admin")
	createTestDiscordIdentity(t, db, alice, "discord-alice")
	createTestDiscordIdentity(t, db, bob, "discord-bob")
	event := createTestEvent(t, db, "テスト / 公演")
	first := createTestTicket(t, db, event, admin, "2026-08-30T00:00:00+09:00", admin, alice)
	second := createTestTicket(t, db, event, admin, "2026-09-15T19:00:00+09:00", bob)

	channelURL := manager.ChannelURL(createdSpoilerChannelID)
	created := mustCall(t, db, admin, svc.GrantTicketSpoilerChannelAccess, &nazobuv1.GrantTicketSpoilerChannelAccessRequest{TicketId: first})
	if !created.ChannelCreated || created.DiscordChannelUrl != channelURL {
		t.Errorf("作成時の応答 = %+v", created)
	}
	if len(manager.created) != 1 || len(manager.grants) != 0 {
		t.Fatalf("created = %+v, grants = %+v, want 作成 1 回のみ", manager.created, manager.grants)
	}
	if got := manager.created[0]; got.name != "20260830-テスト-公演" || got.topic != "nazobu event_id="+event || !slices.Equal(got.members, []string{"discord-admin", "discord-alice"}) {
		t.Errorf("作成したチャンネル = %+v", got)
	}

	synced := mustCall(t, db, admin, svc.GrantTicketSpoilerChannelAccess, &nazobuv1.GrantTicketSpoilerChannelAccessRequest{TicketId: second})
	if synced.ChannelCreated || synced.DiscordChannelUrl != channelURL || len(manager.created) != 1 {
		t.Errorf("同じ公演の 2 枚目の応答 = %+v, created = %+v, want 既存チャンネルを使う", synced, manager.created)
	}
	if len(manager.grants) != 1 || manager.grants[0].channelID != createdSpoilerChannelID || !slices.Equal(manager.grants[0].members, []string{"discord-bob"}) {
		t.Errorf("grants = %+v", manager.grants)
	}

	if got := mustCall(t, db, alice, svc.GetTicket, &nazobuv1.GetTicketRequest{TicketId: second}).DiscordSpoilerChannelUrl; got != channelURL {
		t.Errorf("GetTicket の URL = %q, want %q", got, channelURL)
	}
	manager.configured = false
	if got := mustCall(t, db, alice, svc.GetTicket, &nazobuv1.GetTicketRequest{TicketId: second}).DiscordSpoilerChannelUrl; got != "" {
		t.Errorf("Discord 未設定時の URL = %q, want 空", got)
	}
}

func TestIntegrationGrantTicketSpoilerChannelAccessRejected(t *testing.T) {
	db := testdb.OpenTruncated(t)
	manager := &fakeDiscordSpoilerChannelManager{configured: true}
	svc := newTicketServiceWithDiscord(db, manager)
	admin := createTestUser(t, db, "admin", auth.RoleAdmin)
	member := createTestUser(t, db, "member", auth.RoleMember)
	unlinked := createTestUser(t, db, "Discord 未連携の人", auth.RoleMember)
	createTestDiscordIdentity(t, db, member, "discord-member")
	event := createTestEvent(t, db, "公演")
	const startAt = "2026-08-30T14:00:00+09:00"
	valid := createTestTicket(t, db, event, member, startAt, member)

	for _, tt := range []struct {
		name, actorID, ticketID string
		want                    connect.Code
	}{
		{"admin でない", member, valid, connect.CodePermissionDenied},
		{"ticket_id なし", admin, " ", connect.CodeInvalidArgument},
		{"存在しない ticket", admin, id.New(), connect.CodeNotFound},
		{"連携開始前の ticket", admin, createTestTicket(t, db, event, member, "2026-08-29T23:59:59+09:00", member), connect.CodeFailedPrecondition},
		{"参加者がいない", admin, createTestTicket(t, db, event, member, startAt), connect.CodeFailedPrecondition},
		{"Discord 未連携の参加者がいる", admin, createTestTicket(t, db, event, member, startAt, member, unlinked), connect.CodeFailedPrecondition},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := call(t, db, tt.actorID, svc.GrantTicketSpoilerChannelAccess, &nazobuv1.GrantTicketSpoilerChannelAccessRequest{TicketId: tt.ticketID})
			assertConnectCode(t, err, tt.want)
		})
	}

	t.Run("Discord 未設定", func(t *testing.T) {
		for _, unconfigured := range []*ticketService{newTicketService(db), newTicketServiceWithDiscord(db, &fakeDiscordSpoilerChannelManager{})} {
			_, err := call(t, db, admin, unconfigured.GrantTicketSpoilerChannelAccess, &nazobuv1.GrantTicketSpoilerChannelAccessRequest{TicketId: valid})
			assertConnectCode(t, err, connect.CodeFailedPrecondition)
		}
	})

	if len(manager.created)+len(manager.grants) != 0 {
		t.Errorf("拒否したのに Discord を操作した: %+v, %+v", manager.created, manager.grants)
	}
}

func TestIntegrationGrantTicketSpoilerChannelAccessDiscordFailure(t *testing.T) {
	db := testdb.OpenTruncated(t)
	admin := createTestUser(t, db, "admin", auth.RoleAdmin)
	createTestDiscordIdentity(t, db, admin, "discord-admin")
	linkTo := func(t *testing.T, eventID, channelID string) {
		t.Helper()
		if _, err := db.Exec("UPDATE events SET discord_spoiler_channel_id = ? WHERE id = ?", channelID, eventID); err != nil {
			t.Fatal(err)
		}
	}
	grant := func(t *testing.T, manager *fakeDiscordSpoilerChannelManager, eventID string) error {
		t.Helper()
		ticketID := createTestTicket(t, db, eventID, admin, "2026-08-30T14:00:00+09:00", admin)
		_, err := call(t, db, admin, newTicketServiceWithDiscord(db, manager).GrantTicketSpoilerChannelAccess, &nazobuv1.GrantTicketSpoilerChannelAccessRequest{TicketId: ticketID})
		return err
	}
	assertLinkedChannel := func(t *testing.T, eventID, want string) {
		t.Helper()
		var got string
		if err := db.QueryRow("SELECT COALESCE(discord_spoiler_channel_id, '') FROM events WHERE id = ?", eventID).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("紐づいたチャンネル = %q, want %q", got, want)
		}
	}

	t.Run("作成に失敗したら紐づけない", func(t *testing.T) {
		event := createTestEvent(t, db, "公演")
		err := grant(t, &fakeDiscordSpoilerChannelManager{configured: true, createErr: errors.New("403")}, event)
		assertConnectCode(t, err, connect.CodeUnavailable)
		assertLinkedChannel(t, event, "")
	})

	t.Run("既存チャンネルへの権限付与に失敗", func(t *testing.T) {
		event := createTestEvent(t, db, "公演")
		linkTo(t, event, "2000")
		err := grant(t, &fakeDiscordSpoilerChannelManager{configured: true, grantErr: errors.New("403")}, event)
		assertConnectCode(t, err, connect.CodeUnavailable)
	})

	t.Run("作成中に別のチャンネルが紐づいたら、作ったチャンネルを消す", func(t *testing.T) {
		event := createTestEvent(t, db, "公演")
		manager := &fakeDiscordSpoilerChannelManager{configured: true, onCreate: func() { linkTo(t, event, "3000") }}
		assertConnectCode(t, grant(t, manager, event), connect.CodeAborted)
		if !slices.Equal(manager.deletedIDs, []string{createdSpoilerChannelID}) {
			t.Errorf("削除したチャンネル = %v", manager.deletedIDs)
		}
		assertLinkedChannel(t, event, "3000")
	})

	t.Run("紐づけの保存に失敗したら、作ったチャンネルを消す", func(t *testing.T) {
		linkTo(t, createTestEvent(t, db, "同じチャンネル ID を持つ公演"), createdSpoilerChannelID)
		event := createTestEvent(t, db, "公演")
		manager := &fakeDiscordSpoilerChannelManager{configured: true}
		assertConnectCode(t, grant(t, manager, event), connect.CodeInternal)
		if !slices.Equal(manager.deletedIDs, []string{createdSpoilerChannelID}) {
			t.Errorf("削除したチャンネル = %v", manager.deletedIDs)
		}
		assertLinkedChannel(t, event, "")
	})
}

func TestDiscordSpoilerChannelName(t *testing.T) {
	startAt := time.Date(2026, 8, 29, 15, 0, 0, 0, time.UTC)
	const eventID = "019c1234-0000-7000-8000-abcdef123456"
	for _, tt := range []struct{ name, title, want string }{
		{"日本語と emoji は保ち、区切り文字を正規化する", "  謎の / 部屋:#1\n🧩  ", "20260830-謎の-部屋-1-🧩"},
		{"100 文字に切り詰める", strings.Repeat("謎", 200), "20260830-" + strings.Repeat("謎", 91)},
		{"切り詰めた末尾に区切り文字を残さない", strings.Repeat("謎", 90) + " 部屋", "20260830-" + strings.Repeat("謎", 90)},
		{"公演名が空になるなら event id を使う", " / # : ", "20260830-nazobu-ef123456"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := discordSpoilerChannelName(startAt, tt.title, eventID); got != tt.want {
				t.Errorf("discordSpoilerChannelName = %q, want %q", got, tt.want)
			}
		})
	}
}
