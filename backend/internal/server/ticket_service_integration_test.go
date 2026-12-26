package server

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect"

	"github.com/aruma256/nazobu/backend/internal/auth"
	nazobuv1 "github.com/aruma256/nazobu/backend/internal/gen/nazobu/v1"
	"github.com/aruma256/nazobu/backend/internal/gen/queries"
	"github.com/aruma256/nazobu/backend/internal/id"
	"github.com/aruma256/nazobu/backend/internal/testdb"
)

type fakeDiscordSpoilerChannelManager struct {
	grantErr      error
	configured    bool
	createdID     string
	createNames   []string
	createTopics  []string
	createMembers [][]string
	grantChannels []string
	grantMembers  [][]string
	deletedIDs    []string
}

func (f *fakeDiscordSpoilerChannelManager) Configured() bool { return f.configured }
func (f *fakeDiscordSpoilerChannelManager) ChannelURL(channelID string) string {
	return "https://discord.example/channels/" + channelID
}
func (f *fakeDiscordSpoilerChannelManager) CreateSpoilerChannel(_ context.Context, name, topic string, memberIDs []string) (string, error) {
	f.createNames = append(f.createNames, name)
	f.createTopics = append(f.createTopics, topic)
	f.createMembers = append(f.createMembers, slices.Clone(memberIDs))
	return f.createdID, nil
}
func (f *fakeDiscordSpoilerChannelManager) GrantMembersView(_ context.Context, channelID string, memberIDs []string) error {
	f.grantChannels = append(f.grantChannels, channelID)
	f.grantMembers = append(f.grantMembers, slices.Clone(memberIDs))
	return f.grantErr
}
func (f *fakeDiscordSpoilerChannelManager) DeleteChannel(_ context.Context, channelID string) error {
	f.deletedIDs = append(f.deletedIDs, channelID)
	return nil
}

func createTestUser(t *testing.T, db *sql.DB, displayName, role string) string {
	t.Helper()
	ctx := context.Background()
	q := queries.New(db)
	userID := id.New()
	if err := q.CreateUser(ctx, queries.CreateUserParams{
		ID:          userID,
		DisplayName: displayName,
	}); err != nil {
		t.Fatalf("user 作成に失敗: %v", err)
	}
	if role != auth.RoleMember {
		if err := q.UpdateUserRole(ctx, queries.UpdateUserRoleParams{Role: role, ID: userID}); err != nil {
			t.Fatalf("role 更新に失敗: %v", err)
		}
	}
	return userID
}

func createTestDiscordIdentity(t *testing.T, db *sql.DB, userID, subject string) {
	t.Helper()
	if err := queries.New(db).CreateUserIdentity(context.Background(), queries.CreateUserIdentityParams{
		UserID: userID, Provider: auth.ProviderDiscord, Subject: subject,
	}); err != nil {
		t.Fatalf("Discord identity 作成に失敗: %v", err)
	}
}

func createTestEvent(t *testing.T, db *sql.DB, title string) string {
	t.Helper()
	eventID := id.New()
	if err := queries.New(db).CreateEvent(context.Background(), queries.CreateEventParams{
		ID:                      eventID,
		Title:                   title,
		Url:                     "https://example.com/events/" + eventID,
		ExpectedDurationMinutes: 120,
	}); err != nil {
		t.Fatalf("event 作成に失敗: %v", err)
	}
	return eventID
}

func setSessionCookie[T any](t *testing.T, db *sql.DB, req *connect.Request[T], userID string) {
	t.Helper()
	token, err := auth.CreateSession(context.Background(), db, userID)
	if err != nil {
		t.Fatalf("session 作成に失敗: %v", err)
	}
	req.Header().Set("Cookie", auth.SessionCookieName+"="+token)
}

func connectCode(t *testing.T, err error) connect.Code {
	t.Helper()
	var cerr *connect.Error
	if !errors.As(err, &cerr) {
		t.Fatalf("connect.Error を期待したが %v (%T)", err, err)
	}
	return cerr.Code()
}

func TestIntegrationCreateAndGetTicket(t *testing.T) {
	db := testdb.OpenTruncated(t)
	ctx := context.Background()
	svc := newTicketService(db)

	adminID := createTestUser(t, db, "admin-user", auth.RoleAdmin)
	memberID := createTestUser(t, db, "member-user", auth.RoleMember)
	eventID := createTestEvent(t, db, "テスト公演")

	createReq := connect.NewRequest(&nazobuv1.CreateTicketRequest{
		EventId:            eventID,
		StartAt:            "2026-08-01T14:00:00+09:00",
		MeetingAt:          "2026-08-01T13:30:00+09:00",
		PricePerPerson:     3500,
		MaxParticipants:    2,
		MeetingPlace:       "会場前",
		ParticipantUserIds: []string{adminID, memberID},
	})
	setSessionCookie(t, db, createReq, adminID)
	createRes, err := svc.CreateTicket(ctx, createReq)
	if err != nil {
		t.Fatalf("CreateTicket に失敗: %v", err)
	}
	ticketID := createRes.Msg.Ticket.Id
	if ticketID == "" {
		t.Fatal("作成された ticket の ID が空")
	}

	getReq := connect.NewRequest(&nazobuv1.GetTicketRequest{TicketId: ticketID})
	setSessionCookie(t, db, getReq, memberID)
	getRes, err := svc.GetTicket(ctx, getReq)
	if err != nil {
		t.Fatalf("GetTicket に失敗: %v", err)
	}
	ticket := getRes.Msg.Ticket
	if ticket.EventId != eventID {
		t.Errorf("EventId = %q, want %q", ticket.EventId, eventID)
	}
	if ticket.EventTitle != "テスト公演" {
		t.Errorf("EventTitle = %q, want %q", ticket.EventTitle, "テスト公演")
	}
	if ticket.StartAt != "2026-08-01T14:00:00+09:00" {
		t.Errorf("StartAt = %q, DB 往復で JST 表現が保たれていない", ticket.StartAt)
	}
	if ticket.PricePerPerson != 3500 {
		t.Errorf("PricePerPerson = %d, want 3500", ticket.PricePerPerson)
	}

	participants := getRes.Msg.Participants
	if len(participants) != 2 {
		t.Fatalf("参加者数 = %d, want 2", len(participants))
	}
	names := []string{participants[0].Name, participants[1].Name}
	for _, want := range []string{"admin-user", "member-user"} {
		if !slices.Contains(names, want) {
			t.Errorf("参加者に %q がいない: %v", want, names)
		}
	}
	for _, p := range participants {
		if got, want := p.IsPurchaser, p.UserId == adminID; got != want {
			t.Errorf("IsPurchaser(%s) = %v, want %v", p.Name, got, want)
		}
	}

	if getRes.Msg.CanEdit {
		t.Error("非 admin・非立替者の CanEdit が true になっている")
	}
}

func TestIntegrationCreateTicketAuthorization(t *testing.T) {
	db := testdb.OpenTruncated(t)
	ctx := context.Background()
	svc := newTicketService(db)

	memberID := createTestUser(t, db, "member-user", auth.RoleMember)
	eventID := createTestEvent(t, db, "テスト公演")

	newCreateReq := func() *connect.Request[nazobuv1.CreateTicketRequest] {
		return connect.NewRequest(&nazobuv1.CreateTicketRequest{
			EventId:            eventID,
			StartAt:            "2026-08-01T14:00:00+09:00",
			PricePerPerson:     1000,
			MaxParticipants:    1,
			ParticipantUserIds: []string{memberID},
		})
	}

	t.Run("session cookie なしは Unauthenticated", func(t *testing.T) {
		_, err := svc.CreateTicket(ctx, newCreateReq())
		if got := connectCode(t, err); got != connect.CodeUnauthenticated {
			t.Errorf("code = %v, want %v", got, connect.CodeUnauthenticated)
		}
	})

	t.Run("member も登録でき、立替者は member 本人になる", func(t *testing.T) {
		req := newCreateReq()
		setSessionCookie(t, db, req, memberID)
		res, err := svc.CreateTicket(ctx, req)
		if err != nil {
			t.Fatalf("CreateTicket に失敗: %v", err)
		}
		row, err := queries.New(db).GetTicketByID(ctx, res.Msg.Ticket.Id)
		if err != nil {
			t.Fatalf("ticket の取得に失敗: %v", err)
		}
		if row.PurchasedBy != memberID {
			t.Errorf("purchased_by = %q, want %q", row.PurchasedBy, memberID)
		}
	})
}

func TestIntegrationTicketMemo(t *testing.T) {
	db := testdb.OpenTruncated(t)
	ctx := context.Background()
	svc := newTicketService(db)

	adminID := createTestUser(t, db, "admin-user", auth.RoleAdmin)
	memberID := createTestUser(t, db, "member-user", auth.RoleMember)
	eventID := createTestEvent(t, db, "テスト公演")

	createReq := connect.NewRequest(&nazobuv1.CreateTicketRequest{
		EventId:            eventID,
		StartAt:            "2026-08-01T14:00:00+09:00",
		PricePerPerson:     3000,
		MaxParticipants:    2,
		ParticipantUserIds: []string{adminID, memberID},
		Memo:               "  持ち物: ペン\n集合は改札前  ",
	})
	setSessionCookie(t, db, createReq, adminID)
	createRes, err := svc.CreateTicket(ctx, createReq)
	if err != nil {
		t.Fatalf("CreateTicket に失敗: %v", err)
	}
	const wantMemo = "持ち物: ペン\n集合は改札前"
	if got := createRes.Msg.Ticket.Memo; got != wantMemo {
		t.Errorf("CreateTicket の memo = %q, want %q", got, wantMemo)
	}
	ticketID := createRes.Msg.Ticket.Id

	getReq := connect.NewRequest(&nazobuv1.GetTicketRequest{TicketId: ticketID})
	setSessionCookie(t, db, getReq, memberID)
	getRes, err := svc.GetTicket(ctx, getReq)
	if err != nil {
		t.Fatalf("GetTicket に失敗: %v", err)
	}
	if got := getRes.Msg.Ticket.Memo; got != wantMemo {
		t.Errorf("GetTicket の memo = %q, want %q", got, wantMemo)
	}

	listReq := connect.NewRequest(&nazobuv1.ListTicketsRequest{})
	setSessionCookie(t, db, listReq, memberID)
	listRes, err := svc.ListTickets(ctx, listReq)
	if err != nil {
		t.Fatalf("ListTickets に失敗: %v", err)
	}
	if got := listRes.Msg.Tickets[0].Memo; got != wantMemo {
		t.Errorf("ListTickets の memo = %q, want %q", got, wantMemo)
	}

	updateRequest := func(memo string) *nazobuv1.UpdateTicketWithEventRequest {
		return &nazobuv1.UpdateTicketWithEventRequest{
			TicketId:                     ticketID,
			EventTitle:                   "テスト公演",
			EventUrl:                     "https://example.com/event",
			EventExpectedDurationMinutes: 60,
			StartAt:                      "2026-08-01T14:00:00+09:00",
			PricePerPerson:               3000,
			MaxParticipants:              2,
			PurchasedByUserId:            adminID,
			Memo:                         memo,
		}
	}

	forbiddenReq := connect.NewRequest(updateRequest("書き換え"))
	setSessionCookie(t, db, forbiddenReq, memberID)
	_, err = svc.UpdateTicketWithEvent(ctx, forbiddenReq)
	if got := connectCode(t, err); got != connect.CodePermissionDenied {
		t.Errorf("code = %v, want %v", got, connect.CodePermissionDenied)
	}

	tooLongReq := connect.NewRequest(updateRequest(strings.Repeat("謎", ticketMemoMaxChars+1)))
	setSessionCookie(t, db, tooLongReq, adminID)
	_, err = svc.UpdateTicketWithEvent(ctx, tooLongReq)
	if got := connectCode(t, err); got != connect.CodeInvalidArgument {
		t.Errorf("code = %v, want %v", got, connect.CodeInvalidArgument)
	}

	maxMemo := strings.Repeat("謎", ticketMemoMaxChars)
	maxReq := connect.NewRequest(updateRequest(maxMemo))
	setSessionCookie(t, db, maxReq, adminID)
	maxRes, err := svc.UpdateTicketWithEvent(ctx, maxReq)
	if err != nil {
		t.Fatalf("上限ちょうどの UpdateTicketWithEvent に失敗: %v", err)
	}
	if got := maxRes.Msg.Ticket.Memo; got != maxMemo {
		t.Errorf("UpdateTicketWithEvent 後の memo の文字数 = %d, want %d", utf8.RuneCountInString(got), ticketMemoMaxChars)
	}

	clearReq := connect.NewRequest(updateRequest(""))
	setSessionCookie(t, db, clearReq, adminID)
	clearRes, err := svc.UpdateTicketWithEvent(ctx, clearReq)
	if err != nil {
		t.Fatalf("空文字の UpdateTicketWithEvent に失敗: %v", err)
	}
	if got := clearRes.Msg.Ticket.Memo; got != "" {
		t.Errorf("memo = %q, want 空", got)
	}
}

func TestIntegrationUpdateTicketMaxParticipantsLowerBound(t *testing.T) {
	db := testdb.OpenTruncated(t)
	ctx := context.Background()
	svc := newTicketService(db)

	adminID := createTestUser(t, db, "admin-user", auth.RoleAdmin)
	memberID := createTestUser(t, db, "member-user", auth.RoleMember)
	eventID := createTestEvent(t, db, "テスト公演")

	createReq := connect.NewRequest(&nazobuv1.CreateTicketRequest{
		EventId:            eventID,
		StartAt:            "2026-08-01T14:00:00+09:00",
		PricePerPerson:     3000,
		MaxParticipants:    2,
		ParticipantUserIds: []string{adminID, memberID},
	})
	setSessionCookie(t, db, createReq, adminID)
	createRes, err := svc.CreateTicket(ctx, createReq)
	if err != nil {
		t.Fatalf("CreateTicket に失敗: %v", err)
	}
	ticketID := createRes.Msg.Ticket.Id

	updateReq := connect.NewRequest(&nazobuv1.UpdateTicketWithEventRequest{
		TicketId:                     ticketID,
		EventTitle:                   "テスト公演",
		EventUrl:                     "https://example.com/event",
		EventExpectedDurationMinutes: 60,
		StartAt:                      "2026-08-01T14:00:00+09:00",
		PricePerPerson:               3000,
		MaxParticipants:              1,
		PurchasedByUserId:            adminID,
	})
	setSessionCookie(t, db, updateReq, adminID)
	_, err = svc.UpdateTicketWithEvent(ctx, updateReq)
	if got := connectCode(t, err); got != connect.CodeFailedPrecondition {
		t.Errorf("code = %v, want %v", got, connect.CodeFailedPrecondition)
	}
}

func TestIntegrationUnregisteredParticipants(t *testing.T) {
	db := testdb.OpenTruncated(t)
	ctx := context.Background()
	svc := newTicketService(db)

	adminID := createTestUser(t, db, "admin-user", auth.RoleAdmin)
	memberID := createTestUser(t, db, "member-user", auth.RoleMember)
	eventID := createTestEvent(t, db, "テスト公演")

	createReq := connect.NewRequest(&nazobuv1.CreateTicketRequest{
		EventId:                       eventID,
		StartAt:                       "2026-08-01T14:00:00+09:00",
		PricePerPerson:                3000,
		MaxParticipants:               4,
		ParticipantUserIds:            []string{adminID, memberID},
		UnregisteredParticipantsCount: 2,
	})
	setSessionCookie(t, db, createReq, adminID)
	createRes, err := svc.CreateTicket(ctx, createReq)
	if err != nil {
		t.Fatalf("CreateTicket に失敗: %v", err)
	}
	ticketID := createRes.Msg.Ticket.Id
	if got := createRes.Msg.Ticket.UnregisteredParticipantsCount; got != 2 {
		t.Errorf("作成直後の UnregisteredParticipantsCount = %d, want 2", got)
	}

	getReq := connect.NewRequest(&nazobuv1.GetTicketRequest{TicketId: ticketID})
	setSessionCookie(t, db, getReq, memberID)
	getRes, err := svc.GetTicket(ctx, getReq)
	if err != nil {
		t.Fatalf("GetTicket に失敗: %v", err)
	}
	if got := getRes.Msg.Ticket.UnregisteredParticipantsCount; got != 2 {
		t.Errorf("UnregisteredParticipantsCount = %d, want 2", got)
	}

	otherID := createTestUser(t, db, "other-user", auth.RoleMember)
	addReq := connect.NewRequest(&nazobuv1.AddTicketParticipantsRequest{
		TicketId: ticketID,
		UserIds:  []string{otherID},
	})
	setSessionCookie(t, db, addReq, adminID)
	_, err = svc.AddTicketParticipants(ctx, addReq)
	if got := connectCode(t, err); got != connect.CodeFailedPrecondition {
		t.Errorf("満席時の追加 code = %v, want %v", got, connect.CodeFailedPrecondition)
	}

	updateReq := connect.NewRequest(&nazobuv1.UpdateTicketWithEventRequest{
		TicketId:                      ticketID,
		EventTitle:                    "テスト公演",
		EventUrl:                      "https://example.com/event",
		EventExpectedDurationMinutes:  60,
		StartAt:                       "2026-08-01T14:00:00+09:00",
		PricePerPerson:                3000,
		MaxParticipants:               3,
		PurchasedByUserId:             adminID,
		UnregisteredParticipantsCount: 2,
	})
	setSessionCookie(t, db, updateReq, adminID)
	_, err = svc.UpdateTicketWithEvent(ctx, updateReq)
	if got := connectCode(t, err); got != connect.CodeFailedPrecondition {
		t.Errorf("max 減少 code = %v, want %v", got, connect.CodeFailedPrecondition)
	}

	updateReq = connect.NewRequest(&nazobuv1.UpdateTicketWithEventRequest{
		TicketId:                      ticketID,
		EventTitle:                    "テスト公演",
		EventUrl:                      "https://example.com/event",
		EventExpectedDurationMinutes:  60,
		StartAt:                       "2026-08-01T14:00:00+09:00",
		PricePerPerson:                3000,
		MaxParticipants:               4,
		PurchasedByUserId:             adminID,
		UnregisteredParticipantsCount: 1,
	})
	setSessionCookie(t, db, updateReq, adminID)
	updateRes, err := svc.UpdateTicketWithEvent(ctx, updateReq)
	if err != nil {
		t.Fatalf("UpdateTicketWithEvent に失敗: %v", err)
	}
	if got := updateRes.Msg.Ticket.UnregisteredParticipantsCount; got != 1 {
		t.Errorf("更新後の UnregisteredParticipantsCount = %d, want 1", got)
	}

	addReq = connect.NewRequest(&nazobuv1.AddTicketParticipantsRequest{
		TicketId: ticketID,
		UserIds:  []string{otherID},
	})
	setSessionCookie(t, db, addReq, adminID)
	if _, err := svc.AddTicketParticipants(ctx, addReq); err != nil {
		t.Fatalf("空きありでの追加に失敗: %v", err)
	}
}

func TestIntegrationCreateTicketUnregisteredValidation(t *testing.T) {
	db := testdb.OpenTruncated(t)
	ctx := context.Background()
	svc := newTicketService(db)

	adminID := createTestUser(t, db, "admin-user", auth.RoleAdmin)
	eventID := createTestEvent(t, db, "テスト公演")

	newCreateReq := func(maxParticipants, unregistered int32) *connect.Request[nazobuv1.CreateTicketRequest] {
		req := connect.NewRequest(&nazobuv1.CreateTicketRequest{
			EventId:                       eventID,
			StartAt:                       "2026-08-01T14:00:00+09:00",
			PricePerPerson:                1000,
			MaxParticipants:               maxParticipants,
			ParticipantUserIds:            []string{adminID},
			UnregisteredParticipantsCount: unregistered,
		})
		setSessionCookie(t, db, req, adminID)
		return req
	}

	t.Run("負の未登録人数は InvalidArgument", func(t *testing.T) {
		_, err := svc.CreateTicket(ctx, newCreateReq(2, -1))
		if got := connectCode(t, err); got != connect.CodeInvalidArgument {
			t.Errorf("code = %v, want %v", got, connect.CodeInvalidArgument)
		}
	})

	t.Run("登録ユーザー + 未登録人数が定員超過なら InvalidArgument", func(t *testing.T) {
		_, err := svc.CreateTicket(ctx, newCreateReq(2, 2))
		if got := connectCode(t, err); got != connect.CodeInvalidArgument {
			t.Errorf("code = %v, want %v", got, connect.CodeInvalidArgument)
		}
	})

	t.Run("定員ちょうどなら登録できる", func(t *testing.T) {
		if _, err := svc.CreateTicket(ctx, newCreateReq(2, 1)); err != nil {
			t.Errorf("CreateTicket に失敗: %v", err)
		}
	})
}

func TestIntegrationEventURLUnique(t *testing.T) {
	db := testdb.OpenTruncated(t)
	ctx := context.Background()
	svc := newTicketService(db)

	adminID := createTestUser(t, db, "admin-user", auth.RoleAdmin)
	existingEvent, err := queries.New(db).GetEventByID(ctx, createTestEvent(t, db, "既存公演"))
	if err != nil {
		t.Fatalf("event の取得に失敗: %v", err)
	}

	create := func(eventURL string) (*connect.Response[nazobuv1.CreateTicketWithEventResponse], error) {
		req := connect.NewRequest(&nazobuv1.CreateTicketWithEventRequest{
			EventTitle:                   "新規公演",
			EventUrl:                     eventURL,
			EventExpectedDurationMinutes: 120,
			StartAt:                      "2026-08-01T14:00:00+09:00",
			PricePerPerson:               1000,
			MaxParticipants:              1,
			ParticipantUserIds:           []string{adminID},
		})
		setSessionCookie(t, db, req, adminID)
		return svc.CreateTicketWithEvent(ctx, req)
	}
	update := func(ticketID, eventURL string) error {
		req := connect.NewRequest(&nazobuv1.UpdateTicketWithEventRequest{
			TicketId:                     ticketID,
			EventTitle:                   "新規公演",
			EventUrl:                     eventURL,
			EventExpectedDurationMinutes: 120,
			StartAt:                      "2026-08-01T14:00:00+09:00",
			PricePerPerson:               1000,
			MaxParticipants:              1,
			PurchasedByUserId:            adminID,
		})
		setSessionCookie(t, db, req, adminID)
		_, err := svc.UpdateTicketWithEvent(ctx, req)
		return err
	}

	t.Run("登録済みの URL で公演を新規登録すると AlreadyExists", func(t *testing.T) {
		_, err := create(existingEvent.Url)
		if got := connectCode(t, err); got != connect.CodeAlreadyExists {
			t.Errorf("code = %v, want %v", got, connect.CodeAlreadyExists)
		}
	})

	res, err := create("https://example.com/another-event")
	if err != nil {
		t.Fatalf("別 URL の公演登録に失敗: %v", err)
	}
	ticketID := res.Msg.GetTicket().GetId()

	t.Run("自身の URL のままなら更新できる", func(t *testing.T) {
		if err := update(ticketID, "https://example.com/another-event"); err != nil {
			t.Errorf("UpdateTicketWithEvent に失敗: %v", err)
		}
	})

	t.Run("他の公演の URL に変更すると AlreadyExists", func(t *testing.T) {
		err := update(ticketID, existingEvent.Url)
		if got := connectCode(t, err); got != connect.CodeAlreadyExists {
			t.Errorf("code = %v, want %v", got, connect.CodeAlreadyExists)
		}
	})
}

func TestIntegrationTicketParticipantManagement(t *testing.T) {
	db := testdb.OpenTruncated(t)
	ctx := context.Background()
	svc := newTicketService(db)

	adminID := createTestUser(t, db, "admin-user", auth.RoleAdmin)
	memberID := createTestUser(t, db, "member-user", auth.RoleMember)
	otherID := createTestUser(t, db, "other-user", auth.RoleMember)
	eventID := createTestEvent(t, db, "テスト公演")

	createReq := connect.NewRequest(&nazobuv1.CreateTicketRequest{
		EventId:            eventID,
		StartAt:            "2026-08-01T14:00:00+09:00",
		PricePerPerson:     2000,
		MaxParticipants:    2,
		ParticipantUserIds: []string{adminID},
	})
	setSessionCookie(t, db, createReq, adminID)
	createRes, err := svc.CreateTicket(ctx, createReq)
	if err != nil {
		t.Fatalf("CreateTicket に失敗: %v", err)
	}
	ticketID := createRes.Msg.Ticket.Id

	addParticipants := func(t *testing.T, userIDs ...string) error {
		t.Helper()
		req := connect.NewRequest(&nazobuv1.AddTicketParticipantsRequest{
			TicketId: ticketID,
			UserIds:  userIDs,
		})
		setSessionCookie(t, db, req, adminID)
		_, err := svc.AddTicketParticipants(ctx, req)
		return err
	}
	participantCount := func(t *testing.T) int {
		t.Helper()
		req := connect.NewRequest(&nazobuv1.GetTicketRequest{TicketId: ticketID})
		setSessionCookie(t, db, req, adminID)
		res, err := svc.GetTicket(ctx, req)
		if err != nil {
			t.Fatalf("GetTicket に失敗: %v", err)
		}
		return len(res.Msg.Participants)
	}

	if err := addParticipants(t, memberID); err != nil {
		t.Fatalf("参加者追加に失敗: %v", err)
	}
	if got := participantCount(t); got != 2 {
		t.Fatalf("参加者数 = %d, want 2", got)
	}

	if err := addParticipants(t, otherID); connectCode(t, err) != connect.CodeFailedPrecondition {
		t.Errorf("満席時の追加 code = %v, want %v", connectCode(t, err), connect.CodeFailedPrecondition)
	}

	if err := addParticipants(t, memberID); err != nil {
		t.Fatalf("参加済みユーザの再追加がエラー: %v", err)
	}
	if got := participantCount(t); got != 2 {
		t.Errorf("再追加後の参加者数 = %d, want 2", got)
	}

	removeReq := connect.NewRequest(&nazobuv1.RemoveTicketParticipantRequest{
		TicketId: ticketID,
		UserId:   adminID,
	})
	setSessionCookie(t, db, removeReq, adminID)
	_, err = svc.RemoveTicketParticipant(ctx, removeReq)
	if got := connectCode(t, err); got != connect.CodeFailedPrecondition {
		t.Errorf("立替者削除 code = %v, want %v", got, connect.CodeFailedPrecondition)
	}

	removeReq = connect.NewRequest(&nazobuv1.RemoveTicketParticipantRequest{
		TicketId: ticketID,
		UserId:   memberID,
	})
	setSessionCookie(t, db, removeReq, adminID)
	if _, err := svc.RemoveTicketParticipant(ctx, removeReq); err != nil {
		t.Fatalf("参加者削除に失敗: %v", err)
	}
	if err := addParticipants(t, otherID); err != nil {
		t.Fatalf("削除後の追加に失敗: %v", err)
	}
	if got := participantCount(t); got != 2 {
		t.Errorf("入れ替え後の参加者数 = %d, want 2", got)
	}
}

func TestIntegrationGrantTicketSpoilerChannelAccess(t *testing.T) {
	db := testdb.OpenTruncated(t)
	ctx := context.Background()
	manager := &fakeDiscordSpoilerChannelManager{configured: true, createdID: "discord-channel-1"}
	svc := newTicketServiceWithDiscord(db, manager)

	adminID := createTestUser(t, db, "admin-user", auth.RoleAdmin)
	member1ID := createTestUser(t, db, "member-1", auth.RoleMember)
	member2ID := createTestUser(t, db, "member-2", auth.RoleMember)
	createTestDiscordIdentity(t, db, adminID, "discord-admin")
	createTestDiscordIdentity(t, db, member1ID, "discord-member-1")
	createTestDiscordIdentity(t, db, member2ID, "discord-member-2")
	eventID := createTestEvent(t, db, "テスト / 公演")

	createTicket := func(startAt string, participantIDs ...string) string {
		t.Helper()
		req := connect.NewRequest(&nazobuv1.CreateTicketRequest{
			EventId: eventID, StartAt: startAt, PricePerPerson: 3000,
			MaxParticipants: int32(len(participantIDs)), ParticipantUserIds: participantIDs,
		})
		setSessionCookie(t, db, req, adminID)
		res, err := svc.CreateTicket(ctx, req)
		if err != nil {
			t.Fatalf("CreateTicket に失敗: %v", err)
		}
		return res.Msg.Ticket.Id
	}
	grant := func(ticketID, actorID string) (*nazobuv1.GrantTicketSpoilerChannelAccessResponse, error) {
		t.Helper()
		req := connect.NewRequest(&nazobuv1.GrantTicketSpoilerChannelAccessRequest{TicketId: ticketID})
		setSessionCookie(t, db, req, actorID)
		res, err := svc.GrantTicketSpoilerChannelAccess(ctx, req)
		if err != nil {
			return nil, err
		}
		return res.Msg, nil
	}

	firstTicketID := createTicket("2026-08-30T14:00:00+09:00", adminID, member1ID)
	created, err := grant(firstTicketID, adminID)
	if err != nil {
		t.Fatalf("チャンネル作成と権限付与に失敗: %v", err)
	}
	if !created.ChannelCreated || created.DiscordChannelUrl != "https://discord.example/channels/discord-channel-1" {
		t.Errorf("create response = %+v", created)
	}
	if len(manager.createNames) != 1 || manager.createNames[0] != "20260830-テスト-公演" {
		t.Errorf("create names = %v", manager.createNames)
	}
	if !slices.Equal(manager.createMembers[0], []string{"discord-admin", "discord-member-1"}) {
		t.Errorf("create members = %v", manager.createMembers[0])
	}
	if len(manager.grantMembers) != 0 {
		t.Errorf("新規作成時に追加の grant が呼ばれた: %v", manager.grantMembers)
	}

	getReq := connect.NewRequest(&nazobuv1.GetTicketRequest{TicketId: firstTicketID})
	setSessionCookie(t, db, getReq, adminID)
	getRes, err := svc.GetTicket(ctx, getReq)
	if err != nil {
		t.Fatalf("GetTicket に失敗: %v", err)
	}
	if getRes.Msg.DiscordSpoilerChannelUrl != "https://discord.example/channels/discord-channel-1" {
		t.Errorf("DiscordSpoilerChannelUrl = %q", getRes.Msg.DiscordSpoilerChannelUrl)
	}
	memberGetReq := connect.NewRequest(&nazobuv1.GetTicketRequest{TicketId: firstTicketID})
	setSessionCookie(t, db, memberGetReq, member1ID)
	memberGetRes, err := svc.GetTicket(ctx, memberGetReq)
	if err != nil {
		t.Fatalf("member の GetTicket に失敗: %v", err)
	}
	if memberGetRes.Msg.DiscordSpoilerChannelUrl != "https://discord.example/channels/discord-channel-1" {
		t.Errorf("member の DiscordSpoilerChannelUrl = %q", memberGetRes.Msg.DiscordSpoilerChannelUrl)
	}

	secondTicketID := createTicket("2026-09-15T19:00:00+09:00", member2ID)
	synced, err := grant(secondTicketID, adminID)
	if err != nil {
		t.Fatalf("別日 ticket の権限付与に失敗: %v", err)
	}
	if synced.ChannelCreated {
		t.Error("既存 channel に対し ChannelCreated = true")
	}
	if len(manager.createNames) != 1 {
		t.Errorf("チャンネルが二重作成された: %v", manager.createNames)
	}
	if len(manager.grantChannels) != 1 || manager.grantChannels[0] != "discord-channel-1" ||
		!slices.Equal(manager.grantMembers[0], []string{"discord-member-2"}) {
		t.Errorf("grant = channels:%v members:%v", manager.grantChannels, manager.grantMembers)
	}

	if _, err := grant(secondTicketID, member2ID); connectCode(t, err) != connect.CodePermissionDenied {
		t.Errorf("member の実行 code = %v, want %v", connectCode(t, err), connect.CodePermissionDenied)
	}

	legacyEventID := createTestEvent(t, db, "旧公演")
	legacyReq := connect.NewRequest(&nazobuv1.CreateTicketRequest{
		EventId: legacyEventID, StartAt: "2026-08-29T23:59:59+09:00", PricePerPerson: 1000,
		MaxParticipants: 1, ParticipantUserIds: []string{adminID},
	})
	setSessionCookie(t, db, legacyReq, adminID)
	legacyRes, err := svc.CreateTicket(ctx, legacyReq)
	if err != nil {
		t.Fatalf("旧 ticket の作成に失敗: %v", err)
	}
	if _, err := grant(legacyRes.Msg.Ticket.Id, adminID); connectCode(t, err) != connect.CodeFailedPrecondition {
		t.Errorf("旧 ticket の grant code = %v, want %v", connectCode(t, err), connect.CodeFailedPrecondition)
	}
}

func createTestTicket(t *testing.T, db *sql.DB, eventID, purchasedBy string) string {
	t.Helper()
	ticketID := id.New()
	if err := queries.New(db).CreateTicket(context.Background(), queries.CreateTicketParams{
		ID:              ticketID,
		EventID:         eventID,
		StartAt:         time.Date(2026, 8, 1, 14, 0, 0, 0, jst),
		PricePerPerson:  3000,
		MaxParticipants: 4,
		PurchasedBy:     purchasedBy,
		MeetingPlace:    "",
	}); err != nil {
		t.Fatalf("ticket 作成に失敗: %v", err)
	}
	return ticketID
}

func TestIntegrationTicketResponseConsistency(t *testing.T) {
	db := testdb.OpenTruncated(t)
	ctx := context.Background()
	svc := newTicketService(db)
	events := newEventService(db)

	userID := createTestUser(t, db, "user", auth.RoleMember)

	longText := strings.Repeat("謎", 100)
	doorsOpen := int32(15)
	withEventReq := connect.NewRequest(&nazobuv1.CreateTicketWithEventRequest{
		EventTitle:                   longText,
		EventUrl:                     "https://example.com/event",
		EventDoorsOpenMinutesBefore:  &doorsOpen,
		EventExpectedDurationMinutes: 60,
		StartAt:                      "2026-09-01T14:00:00+09:00",
		MeetingPlace:                 longText,
		MaxParticipants:              2,
		ParticipantUserIds:           []string{userID},
	})
	setSessionCookie(t, db, withEventReq, userID)
	withEventRes, err := svc.CreateTicketWithEvent(ctx, withEventReq)
	if err != nil {
		t.Fatalf("CreateTicketWithEvent に失敗: %v", err)
	}
	eventID := withEventRes.Msg.Ticket.EventId

	createReq := connect.NewRequest(&nazobuv1.CreateTicketRequest{
		EventId:            eventID,
		StartAt:            "2026-09-02T14:00:00+09:00",
		MaxParticipants:    2,
		ParticipantUserIds: []string{userID},
	})
	setSessionCookie(t, db, createReq, userID)
	createRes, err := svc.CreateTicket(ctx, createReq)
	if err != nil {
		t.Fatalf("CreateTicket に失敗: %v", err)
	}
	if got := createRes.Msg.Ticket.EventDoorsOpenMinutesBefore; got == nil || *got != doorsOpen {
		t.Errorf("CreateTicket の EventDoorsOpenMinutesBefore = %v, want %d", got, doorsOpen)
	}

	updateReq := connect.NewRequest(&nazobuv1.UpdateTicketWithEventRequest{
		TicketId:                     createRes.Msg.Ticket.Id,
		EventTitle:                   longText,
		EventUrl:                     "https://example.com/event",
		EventDoorsOpenMinutesBefore:  &doorsOpen,
		EventExpectedDurationMinutes: 60,
		StartAt:                      "2026-09-03T14:00:00+09:00",
		MaxParticipants:              2,
		PurchasedByUserId:            userID,
	})
	setSessionCookie(t, db, updateReq, userID)
	updateRes, err := svc.UpdateTicketWithEvent(ctx, updateReq)
	if err != nil {
		t.Fatalf("UpdateTicketWithEvent に失敗: %v", err)
	}
	if got := updateRes.Msg.Ticket.EventDoorsOpenMinutesBefore; got == nil || *got != doorsOpen {
		t.Errorf("UpdateTicketWithEvent の EventDoorsOpenMinutesBefore = %v, want %d", got, doorsOpen)
	}

	getEventReq := connect.NewRequest(&nazobuv1.GetEventRequest{EventId: eventID})
	setSessionCookie(t, db, getEventReq, userID)
	getEventRes, err := events.GetEvent(ctx, getEventReq)
	if err != nil {
		t.Fatalf("GetEvent に失敗: %v", err)
	}
	if got := len(getEventRes.Msg.Event.Tickets); got != 2 {
		t.Errorf("GetEvent の tickets = %d 件, want 2", got)
	}
}

type stubTransport func(*http.Request) (*http.Response, error)

func (f stubTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestIntegrationUpdateTicketWithEventImageURL(t *testing.T) {
	db := testdb.OpenTruncated(t)
	ctx := context.Background()
	svc := newTicketService(db)
	ogFetchFails := false
	svc.httpClient = &http.Client{Transport: stubTransport(func(r *http.Request) (*http.Response, error) {
		if ogFetchFails {
			return nil, errors.New("取得失敗")
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"text/html"}},
			Body:       io.NopCloser(strings.NewReader(`<meta property="og:image" content="/cover.png">`)),
			Request:    r,
		}, nil
	})}

	adminID := createTestUser(t, db, "admin-user", auth.RoleAdmin)
	const eventURL = "https://realdgame.jp/event"
	createReq := connect.NewRequest(&nazobuv1.CreateTicketWithEventRequest{
		EventTitle:                   "公演",
		EventUrl:                     eventURL,
		EventExpectedDurationMinutes: 120,
		StartAt:                      "2026-08-01T14:00:00+09:00",
		MaxParticipants:              1,
		ParticipantUserIds:           []string{adminID},
	})
	setSessionCookie(t, db, createReq, adminID)
	created, err := svc.CreateTicketWithEvent(ctx, createReq)
	if err != nil {
		t.Fatalf("CreateTicketWithEvent に失敗: %v", err)
	}
	const imageURL = "https://realdgame.jp/cover.png"
	if got := created.Msg.GetTicket().GetEventImageUrl(); got != imageURL {
		t.Fatalf("登録時の event_image_url = %q, want %q", got, imageURL)
	}

	ogFetchFails = true
	for _, c := range []struct {
		name, url, want string
	}{
		{"URL が同じなら取得に失敗しても画像を維持する", eventURL, imageURL},
		{"URL を変えて取得に失敗したら前の公演の画像は残さない", "https://realdgame.jp/other", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			req := connect.NewRequest(&nazobuv1.UpdateTicketWithEventRequest{
				TicketId:                     created.Msg.GetTicket().GetId(),
				EventTitle:                   "公演",
				EventUrl:                     c.url,
				EventExpectedDurationMinutes: 120,
				StartAt:                      "2026-08-01T14:00:00+09:00",
				MaxParticipants:              1,
				PurchasedByUserId:            adminID,
			})
			setSessionCookie(t, db, req, adminID)
			res, err := svc.UpdateTicketWithEvent(ctx, req)
			if err != nil {
				t.Fatalf("UpdateTicketWithEvent に失敗: %v", err)
			}
			if got := res.Msg.GetTicket().GetEventImageUrl(); got != c.want {
				t.Errorf("event_image_url = %q, want %q", got, c.want)
			}
		})
	}
}
