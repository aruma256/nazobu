package server

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"

	"connectrpc.com/connect"

	"github.com/aruma256/nazobu/backend/internal/auth"
	nazobuv1 "github.com/aruma256/nazobu/backend/internal/gen/nazobu/v1"
	"github.com/aruma256/nazobu/backend/internal/gen/queries"
	"github.com/aruma256/nazobu/backend/internal/id"
	"github.com/aruma256/nazobu/backend/internal/testdb"
)

func TestParseDiscordChannel(t *testing.T) {
	const channelID, guildID = "123456789012345678", "234567890123456789"
	for _, tt := range []struct{ raw, wantGuild string }{
		{channelID, ""},
		{" " + channelID + " ", ""},
		{"https://discord.com/channels/" + guildID + "/" + channelID, guildID},
		{"https://discord.com/channels/" + guildID + "/" + channelID + "/", guildID},
	} {
		channel, guild, err := parseDiscordChannel(tt.raw)
		if err != nil || channel != channelID || guild != tt.wantGuild {
			t.Errorf("parseDiscordChannel(%q) = %q, %q, %v", tt.raw, channel, guild, err)
		}
	}
	for _, raw := range []string{
		"", "0", "-1", "+123", "0123", "18446744073709551616",
		"http://discord.com/channels/1/2",
		"https://evil.test/channels/1/2",
		"https://user@discord.com/channels/1/2",
		"https://discord.com/channels/@me/2",
		"https://discord.com/channels/1/2/3",
		"https://discord.com/channels/1/2?x=1",
		"https://discord.com/channels/1/%32",
	} {
		if _, _, err := parseDiscordChannel(raw); err == nil {
			t.Errorf("%q を受け付けた", raw)
		}
	}
}

func newEventServiceWithDiscord(db *sql.DB, manager existingDiscordChannelManager) *eventService {
	return &eventService{db: db, q: queries.New(db), spoilerChannelManager: manager}
}

func linkedChannel(t *testing.T, db *sql.DB, eventID string) string {
	t.Helper()
	event, err := queries.New(db).GetEventByID(context.Background(), eventID)
	if err != nil {
		t.Fatal(err)
	}
	return event.DiscordSpoilerChannelID.String
}

func TestIntegrationLinkEventSpoilerChannel(t *testing.T) {
	db := testdb.OpenTruncated(t)
	admin := createTestUser(t, db, "admin", auth.RoleAdmin)
	member := createTestUser(t, db, "member", auth.RoleMember)
	event := createTestEvent(t, db, "公演")
	manager := &fakeDiscordSpoilerChannelManager{configured: true}
	svc := newEventServiceWithDiscord(db, manager)
	link := func(actorID, eventID, channel string) error {
		_, err := call(t, db, actorID, svc.LinkEventSpoilerChannel, &nazobuv1.LinkEventSpoilerChannelRequest{EventId: eventID, DiscordChannel: channel})
		return err
	}

	for _, tt := range []struct {
		name, actorID, eventID, channel string
		want                            connect.Code
	}{
		{"admin でない", member, event, "456", connect.CodePermissionDenied},
		{"event_id なし", admin, " ", "456", connect.CodeInvalidArgument},
		{"不正なチャンネル", admin, event, "bad", connect.CodeInvalidArgument},
		{"別サーバーのチャンネル", admin, event, "https://discord.com/channels/999/456", connect.CodeInvalidArgument},
		{"存在しない公演", admin, id.New(), "456", connect.CodeNotFound},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assertConnectCode(t, link(tt.actorID, tt.eventID, tt.channel), tt.want)
		})
	}
	manager.configured = false
	assertConnectCode(t, link(admin, event, "456"), connect.CodeFailedPrecondition)
	manager.configured = true
	manager.validationErr = errors.New("チャンネル取得失敗")
	assertConnectCode(t, link(admin, event, "456"), connect.CodeFailedPrecondition)
	manager.validationErr = nil
	if got := linkedChannel(t, db, event); got != "" {
		t.Fatalf("失敗したのに %q が保存された", got)
	}

	for _, channel := range []string{"https://discord.com/channels/123/456", "456"} {
		if err := link(admin, event, channel); err != nil {
			t.Fatalf("%q の紐づけに失敗: %v", channel, err)
		}
	}
	assertConnectCode(t, link(admin, event, "789"), connect.CodeAlreadyExists)
	if got := linkedChannel(t, db, event); got != "456" {
		t.Errorf("紐づいたチャンネル = %q, want 456", got)
	}

	anotherEvent := createTestEvent(t, db, "競合する公演")
	manager.onValidate = func() {
		if _, err := db.Exec("UPDATE events SET discord_spoiler_channel_id = '789' WHERE id = ?", anotherEvent); err != nil {
			t.Fatal(err)
		}
	}
	assertConnectCode(t, link(admin, anotherEvent, "1011"), connect.CodeAborted)
	if got := linkedChannel(t, db, anotherEvent); got != "789" {
		t.Errorf("競合時に %q で上書きした", got)
	}

	if len(manager.created)+len(manager.grants)+len(manager.deletedIDs) != 0 {
		t.Error("紐づけるだけなのに Discord を変更した")
	}
}

func TestIntegrationJoinEventSpoilerChannel(t *testing.T) {
	db := testdb.OpenTruncated(t)
	member := createTestUser(t, db, "公演に参加していない人", auth.RoleMember)
	unlinked := createTestUser(t, db, "Discord 未連携の人", auth.RoleMember)
	createTestDiscordIdentity(t, db, member, "discord-self")
	event := createTestEvent(t, db, "公演")
	eventWithoutChannel := createTestEvent(t, db, "チャンネルの無い公演")
	if _, err := db.Exec("UPDATE events SET discord_spoiler_channel_id = '456' WHERE id = ?", event); err != nil {
		t.Fatal(err)
	}
	manager := &fakeDiscordSpoilerChannelManager{configured: true}
	svc := newEventServiceWithDiscord(db, manager)
	join := func(actorID, eventID string) error {
		_, err := call(t, db, actorID, svc.JoinEventSpoilerChannel, &nazobuv1.JoinEventSpoilerChannelRequest{EventId: eventID})
		return err
	}

	assertConnectCode(t, join(member, " "), connect.CodeInvalidArgument)
	assertConnectCode(t, join(member, id.New()), connect.CodeNotFound)
	assertConnectCode(t, join(member, eventWithoutChannel), connect.CodeFailedPrecondition)
	assertConnectCode(t, join(unlinked, event), connect.CodeFailedPrecondition)
	manager.configured = false
	assertConnectCode(t, join(member, event), connect.CodeFailedPrecondition)
	manager.configured = true
	manager.grantErr = errors.New("Discord API failure")
	assertConnectCode(t, join(member, event), connect.CodeUnavailable)
	manager.grantErr = nil

	res := mustCall(t, db, member, svc.JoinEventSpoilerChannel, &nazobuv1.JoinEventSpoilerChannelRequest{EventId: event})
	if res.DiscordChannelUrl != manager.ChannelURL("456") {
		t.Errorf("URL = %q", res.DiscordChannelUrl)
	}
	if len(manager.grants) != 1 || manager.grants[0].channelID != "456" || !slices.Equal(manager.grants[0].members, []string{"discord-self"}) {
		t.Errorf("grants = %+v, want 本人だけ", manager.grants)
	}

	for _, e := range mustCall(t, db, member, svc.ListEvents, &nazobuv1.ListEventsRequest{}).Events {
		if want := e.Id == event; e.HasSpoilerChannel != want {
			t.Errorf("%s の HasSpoilerChannel = %v, want %v", e.Title, e.HasSpoilerChannel, want)
		}
	}
}
