package server

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	"github.com/aruma256/nazobu/backend/internal/auth"
	nazobuv1 "github.com/aruma256/nazobu/backend/internal/gen/nazobu/v1"
	"github.com/aruma256/nazobu/backend/internal/gen/queries"
	"github.com/aruma256/nazobu/backend/internal/id"
	"github.com/aruma256/nazobu/backend/internal/testdb"
)

func getTicketRow(t *testing.T, db *sql.DB, ticketID string) queries.GetTicketByIDRow {
	t.Helper()
	row, err := queries.New(db).GetTicketByID(context.Background(), ticketID)
	if err != nil {
		t.Fatalf("ticket の取得に失敗: %v", err)
	}
	return row
}

func participantIDs(t *testing.T, db *sql.DB, ticketID string) []string {
	t.Helper()
	rows, err := queries.New(db).ListTicketParticipantsByTicketID(context.Background(), ticketID)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.UserID)
	}
	return ids
}

func validCreateTicketRequest(eventID string, participantIDs ...string) *nazobuv1.CreateTicketRequest {
	return &nazobuv1.CreateTicketRequest{
		EventId:            eventID,
		StartAt:            "2026-08-01T14:00:00+09:00",
		PricePerPerson:     3000,
		MaxParticipants:    testTicketCapacity,
		ParticipantUserIds: participantIDs,
	}
}

func validCreateTicketWithEventRequest(eventURL string, participantIDs ...string) *nazobuv1.CreateTicketWithEventRequest {
	return &nazobuv1.CreateTicketWithEventRequest{
		EventTitle:                   "公演",
		EventUrl:                     eventURL,
		EventExpectedDurationMinutes: 120,
		StartAt:                      "2026-08-01T14:00:00+09:00",
		PricePerPerson:               3000,
		MaxParticipants:              testTicketCapacity,
		ParticipantUserIds:           participantIDs,
	}
}

func validUpdateTicketRequest(ticketID, eventURL, purchasedBy string) *nazobuv1.UpdateTicketWithEventRequest {
	return &nazobuv1.UpdateTicketWithEventRequest{
		TicketId:                     ticketID,
		EventTitle:                   "公演",
		EventUrl:                     eventURL,
		EventExpectedDurationMinutes: 120,
		StartAt:                      "2026-08-01T14:00:00+09:00",
		PricePerPerson:               3000,
		MaxParticipants:              testTicketCapacity,
		PurchasedByUserId:            purchasedBy,
	}
}

func TestIntegrationCreateTicket(t *testing.T) {
	db := testdb.OpenTruncated(t)
	svc := newTicketService(db)
	payer := createTestUser(t, db, "payer", auth.RoleMember)
	member := createTestUser(t, db, "member", auth.RoleMember)
	admin := createTestUser(t, db, "admin", auth.RoleAdmin)
	eventID := createTestEvent(t, db, "公演")

	created := mustCall(t, db, payer, svc.CreateTicket, &nazobuv1.CreateTicketRequest{
		EventId:                       " " + eventID + " ",
		StartAt:                       "2026-08-01T05:00:00Z",
		MeetingAt:                     "2026-08-01T13:30:00+09:00",
		PricePerPerson:                3500,
		MaxParticipants:               3,
		UnregisteredParticipantsCount: 1,
		MeetingPlace:                  " 会場前 ",
		Memo:                          "  持ち物: ペン\n集合は改札前  ",
		ParticipantUserIds:            []string{payer, member, " " + payer},
	}).Ticket

	want := &nazobuv1.Ticket{
		Id:                            created.Id,
		EventId:                       eventID,
		EventTitle:                    "公演",
		EventUrl:                      "https://example.com/events/" + eventID,
		EventExpectedDurationMinutes:  120,
		StartAt:                       "2026-08-01T14:00:00+09:00",
		MeetingAt:                     "2026-08-01T13:30:00+09:00",
		PricePerPerson:                3500,
		MaxParticipants:               3,
		UnregisteredParticipantsCount: 1,
		MeetingPlace:                  "会場前",
		Memo:                          "持ち物: ペン\n集合は改札前",
		PurchaserName:                 "payer",
		ParticipantNames:              []string{"payer", "member"},
	}
	if created.Id == "" || !proto.Equal(created, want) {
		t.Errorf("CreateTicket = %v, want %v", created, want)
	}

	wantParticipants := []*nazobuv1.TicketParticipant{
		{UserId: payer, Name: "payer", Settled: true, IsPurchaser: true},
		{UserId: member, Name: "member"},
	}
	for name, viewer := range map[string]struct {
		userID  string
		canEdit bool
	}{"立替者": {payer, true}, "参加者": {member, false}, "admin": {admin, true}} {
		got := mustCall(t, db, viewer.userID, svc.GetTicket, &nazobuv1.GetTicketRequest{TicketId: created.Id})
		if !proto.Equal(got.Ticket, want) {
			t.Errorf("%s: GetTicket = %v, want %v", name, got.Ticket, want)
		}
		if !slices.EqualFunc(got.Participants, wantParticipants, func(a, b *nazobuv1.TicketParticipant) bool { return proto.Equal(a, b) }) {
			t.Errorf("%s: participants = %v, want %v", name, got.Participants, wantParticipants)
		}
		if got.CanEdit != viewer.canEdit {
			t.Errorf("%s: CanEdit = %v, want %v", name, got.CanEdit, viewer.canEdit)
		}
	}
}

func TestIntegrationListTickets(t *testing.T) {
	db := testdb.OpenTruncated(t)
	svc := newTicketService(db)
	payer := createTestUser(t, db, "payer", auth.RoleMember)
	viewer := createTestUser(t, db, "viewer", auth.RoleMember)
	eventID := createTestEvent(t, db, "公演")

	if tickets := mustCall(t, db, viewer, svc.ListTickets, &nazobuv1.ListTicketsRequest{}).Tickets; len(tickets) != 0 {
		t.Fatalf("tickets = %v, want 空", tickets)
	}

	earlier := createTestTicket(t, db, eventID, payer, "2026-08-01T14:00:00+09:00", payer)
	later := createTestTicket(t, db, eventID, payer, "2026-08-02T14:00:00+09:00")
	tickets := mustCall(t, db, viewer, svc.ListTickets, &nazobuv1.ListTicketsRequest{}).Tickets
	if got, want := ticketIDs(tickets), []string{later, earlier}; !slices.Equal(got, want) {
		t.Fatalf("tickets = %v, want 開演日時の降順 %v", got, want)
	}
	if len(tickets[0].ParticipantNames) != 0 || !slices.Equal(tickets[1].ParticipantNames, []string{"payer"}) {
		t.Errorf("participant_names = %v, %v", tickets[0].ParticipantNames, tickets[1].ParticipantNames)
	}
}

func TestIntegrationTicketTextLimitsFitDatabase(t *testing.T) {
	db := testdb.OpenTruncated(t)
	svc := newTicketService(db)
	userID := createTestUser(t, db, "user", auth.RoleMember)

	eventURL := "https://example.com/"
	eventURL += strings.Repeat("u", eventURLMaxLen-len(eventURL))
	msg := validCreateTicketWithEventRequest(eventURL, userID)
	msg.EventTitle = strings.Repeat("😀", eventTitleMaxLen)
	msg.EventCatchphrase = strings.Repeat("😀", eventCatchphraseMaxLen)
	msg.MeetingPlace = strings.Repeat("😀", meetingPlaceMaxLen)
	msg.Memo = strings.Repeat("😀", ticketMemoMaxChars)

	ticket := mustCall(t, db, userID, svc.CreateTicketWithEvent, msg).Ticket
	if ticket.EventTitle != msg.EventTitle || ticket.EventUrl != msg.EventUrl || ticket.EventCatchphrase != msg.EventCatchphrase ||
		ticket.MeetingPlace != msg.MeetingPlace || ticket.Memo != msg.Memo {
		t.Error("上限ちょうどの入力がそのまま保存されていない")
	}
}

type ticketFields struct {
	startAt, meetingAt, meetingPlace, memo *string
	price, max, unregistered               *int32
}

var invalidTicketFields = []struct {
	name   string
	modify func(ticketFields)
}{
	{"start_at なし", func(f ticketFields) { *f.startAt = " " }},
	{"start_at が RFC3339 でない", func(f ticketFields) { *f.startAt = "2026/08/01 14:00" }},
	{"meeting_at が RFC3339 でない", func(f ticketFields) { *f.meetingAt = "13:30" }},
	{"meeting_place が長すぎる", func(f ticketFields) { *f.meetingPlace = strings.Repeat("謎", meetingPlaceMaxLen+1) }},
	{"memo が長すぎる", func(f ticketFields) { *f.memo = strings.Repeat("謎", ticketMemoMaxChars+1) }},
	{"price_per_person が負", func(f ticketFields) { *f.price = -1 }},
	{"max_participants が 0", func(f ticketFields) { *f.max = 0 }},
	{"未登録の同行者が負", func(f ticketFields) { *f.unregistered = -1 }},
}

type eventFields struct {
	title, url, catchphrase  *string
	doorsOpen, entryDeadline **int32
	expectedDuration         *int32
}

var invalidEventFields = []struct {
	name   string
	modify func(eventFields)
}{
	{"title なし", func(f eventFields) { *f.title = " " }},
	{"title が長すぎる", func(f eventFields) { *f.title = strings.Repeat("謎", eventTitleMaxLen+1) }},
	{"url なし", func(f eventFields) { *f.url = " " }},
	{"url が長すぎる", func(f eventFields) { *f.url = "https://example.com/" + strings.Repeat("u", eventURLMaxLen) }},
	{"url が http(s) でない", func(f eventFields) { *f.url = "ftp://example.com/event" }},
	{"url にホストが無い", func(f eventFields) { *f.url = "https:///event" }},
	{"catchphrase が長すぎる", func(f eventFields) { *f.catchphrase = strings.Repeat("謎", eventCatchphraseMaxLen+1) }},
	{"doors_open_minutes_before が負", func(f eventFields) { *f.doorsOpen = ptr(int32(-1)) }},
	{"entry_deadline_minutes_before が負", func(f eventFields) { *f.entryDeadline = ptr(int32(-1)) }},
	{"expected_duration_minutes が 0", func(f eventFields) { *f.expectedDuration = 0 }},
}

func TestIntegrationCreateTicketRejectsInvalidInput(t *testing.T) {
	db := testdb.OpenTruncated(t)
	svc := newTicketService(db)
	userID := createTestUser(t, db, "user", auth.RoleMember)
	eventID := createTestEvent(t, db, "公演")

	reject := func(name string, modify func(*nazobuv1.CreateTicketRequest)) {
		t.Run(name, func(t *testing.T) {
			msg := validCreateTicketRequest(eventID, userID)
			modify(msg)
			_, err := call(t, db, userID, svc.CreateTicket, msg)
			assertConnectCode(t, err, connect.CodeInvalidArgument)
		})
	}
	for _, tt := range invalidTicketFields {
		reject(tt.name, func(m *nazobuv1.CreateTicketRequest) {
			tt.modify(ticketFields{&m.StartAt, &m.MeetingAt, &m.MeetingPlace, &m.Memo, &m.PricePerPerson, &m.MaxParticipants, &m.UnregisteredParticipantsCount})
		})
	}
	reject("event_id なし", func(m *nazobuv1.CreateTicketRequest) { m.EventId = " " })
	reject("存在しない公演", func(m *nazobuv1.CreateTicketRequest) { m.EventId = id.New() })
	reject("参加者なし", func(m *nazobuv1.CreateTicketRequest) { m.ParticipantUserIds = []string{" "} })
	reject("存在しない参加者", func(m *nazobuv1.CreateTicketRequest) { m.ParticipantUserIds = []string{userID, id.New()} })
	reject("未登録の同行者を含めて定員超過", func(m *nazobuv1.CreateTicketRequest) { m.UnregisteredParticipantsCount = testTicketCapacity })

	if n := countRows(t, db, "tickets"); n != 0 {
		t.Fatalf("拒否したのに ticket が %d 件作成された", n)
	}
	full := validCreateTicketRequest(eventID, userID)
	full.UnregisteredParticipantsCount = testTicketCapacity - 1
	mustCall(t, db, userID, svc.CreateTicket, full)
}

func TestIntegrationCreateTicketWithEvent(t *testing.T) {
	db := testdb.OpenTruncated(t)
	svc := newTicketService(db)
	payer := createTestUser(t, db, "payer", auth.RoleMember)
	member := createTestUser(t, db, "member", auth.RoleMember)

	ticket := mustCall(t, db, payer, svc.CreateTicketWithEvent, &nazobuv1.CreateTicketWithEventRequest{
		EventTitle:                      " 新作公演 ",
		EventUrl:                        " https://example.com/new ",
		EventCatchphrase:                " 謎を解け ",
		EventDoorsOpenMinutesBefore:     ptr(int32(30)),
		EventEntryDeadlineMinutesBefore: ptr(int32(0)),
		EventExpectedDurationMinutes:    90,
		StartAt:                         "2026-08-01T14:00:00+09:00",
		MeetingAt:                       "2026-08-01T13:30:00+09:00",
		MeetingPlace:                    "会場前",
		Memo:                            "持ち物: ペン",
		PricePerPerson:                  3500,
		MaxParticipants:                 3,
		UnregisteredParticipantsCount:   1,
		ParticipantUserIds:              []string{member},
	}).Ticket

	want := &nazobuv1.Ticket{
		Id:                            ticket.Id,
		EventId:                       ticket.EventId,
		EventTitle:                    "新作公演",
		EventUrl:                      "https://example.com/new",
		EventCatchphrase:              "謎を解け",
		EventExpectedDurationMinutes:  90,
		EventDoorsOpenMinutesBefore:   ptr(int32(30)),
		StartAt:                       "2026-08-01T14:00:00+09:00",
		MeetingAt:                     "2026-08-01T13:30:00+09:00",
		MeetingPlace:                  "会場前",
		Memo:                          "持ち物: ペン",
		PricePerPerson:                3500,
		MaxParticipants:               3,
		UnregisteredParticipantsCount: 1,
		PurchaserName:                 "payer",
		ParticipantNames:              []string{"member"},
	}
	if ticket.Id == "" || ticket.EventId == "" || !proto.Equal(ticket, want) {
		t.Errorf("ticket = %v, want %v", ticket, want)
	}
	event, err := queries.New(db).GetEventByID(context.Background(), ticket.EventId)
	if err != nil {
		t.Fatal(err)
	}
	if want := (sql.NullInt32{Int32: 0, Valid: true}); event.EntryDeadlineMinutesBefore != want {
		t.Errorf("entry_deadline_minutes_before = %+v, want %+v", event.EntryDeadlineMinutesBefore, want)
	}
}

func TestIntegrationCreateTicketWithEventRejectsInvalidInput(t *testing.T) {
	db := testdb.OpenTruncated(t)
	svc := newTicketService(db)
	userID := createTestUser(t, db, "user", auth.RoleMember)

	reject := func(name string, modify func(*nazobuv1.CreateTicketWithEventRequest)) {
		t.Run(name, func(t *testing.T) {
			msg := validCreateTicketWithEventRequest("https://example.com/event", userID)
			modify(msg)
			_, err := call(t, db, userID, svc.CreateTicketWithEvent, msg)
			assertConnectCode(t, err, connect.CodeInvalidArgument)
		})
	}
	for _, tt := range invalidEventFields {
		reject(tt.name, func(m *nazobuv1.CreateTicketWithEventRequest) {
			tt.modify(eventFields{&m.EventTitle, &m.EventUrl, &m.EventCatchphrase, &m.EventDoorsOpenMinutesBefore, &m.EventEntryDeadlineMinutesBefore, &m.EventExpectedDurationMinutes})
		})
	}
	for _, tt := range invalidTicketFields {
		reject(tt.name, func(m *nazobuv1.CreateTicketWithEventRequest) {
			tt.modify(ticketFields{&m.StartAt, &m.MeetingAt, &m.MeetingPlace, &m.Memo, &m.PricePerPerson, &m.MaxParticipants, &m.UnregisteredParticipantsCount})
		})
	}
	reject("参加者なし", func(m *nazobuv1.CreateTicketWithEventRequest) { m.ParticipantUserIds = nil })
	reject("存在しない参加者", func(m *nazobuv1.CreateTicketWithEventRequest) { m.ParticipantUserIds = []string{id.New()} })
	reject("未登録の同行者を含めて定員超過", func(m *nazobuv1.CreateTicketWithEventRequest) {
		m.UnregisteredParticipantsCount = testTicketCapacity
	})

	if events, tickets := countRows(t, db, "events"), countRows(t, db, "tickets"); events != 0 || tickets != 0 {
		t.Errorf("拒否したのに event %d 件、ticket %d 件が作成された", events, tickets)
	}
}

func TestIntegrationUpdateTicketWithEvent(t *testing.T) {
	db := testdb.OpenTruncated(t)
	svc := newTicketService(db)
	payer := createTestUser(t, db, "payer", auth.RoleMember)
	member := createTestUser(t, db, "member", auth.RoleMember)
	eventID := createTestEvent(t, db, "変更前")
	ticketID := createTestTicket(t, db, eventID, payer, "2026-08-01T14:00:00+09:00", payer, member)
	sameEventTicketID := createTestTicket(t, db, eventID, payer, "2026-08-02T14:00:00+09:00", payer)

	updated := mustCall(t, db, payer, svc.UpdateTicketWithEvent, &nazobuv1.UpdateTicketWithEventRequest{
		TicketId:                        ticketID,
		EventTitle:                      "変更後",
		EventUrl:                        "https://example.com/updated",
		EventCatchphrase:                "新しいコピー",
		EventDoorsOpenMinutesBefore:     ptr(int32(20)),
		EventEntryDeadlineMinutesBefore: ptr(int32(10)),
		EventExpectedDurationMinutes:    60,
		StartAt:                         "2026-09-01T18:00:00+09:00",
		MeetingAt:                       "2026-09-01T17:30:00+09:00",
		MeetingPlace:                    "駅前",
		Memo:                            "変更後のメモ",
		PricePerPerson:                  4000,
		MaxParticipants:                 3,
		UnregisteredParticipantsCount:   1,
		PurchasedByUserId:               member,
	}).Ticket

	want := &nazobuv1.Ticket{
		Id:                            ticketID,
		EventId:                       eventID,
		EventTitle:                    "変更後",
		EventUrl:                      "https://example.com/updated",
		EventCatchphrase:              "新しいコピー",
		EventExpectedDurationMinutes:  60,
		EventDoorsOpenMinutesBefore:   ptr(int32(20)),
		StartAt:                       "2026-09-01T18:00:00+09:00",
		MeetingAt:                     "2026-09-01T17:30:00+09:00",
		MeetingPlace:                  "駅前",
		Memo:                          "変更後のメモ",
		PricePerPerson:                4000,
		MaxParticipants:               3,
		UnregisteredParticipantsCount: 1,
		PurchaserName:                 "member",
		ParticipantNames:              []string{"payer", "member"},
	}
	if !proto.Equal(updated, want) {
		t.Errorf("ticket = %v, want %v", updated, want)
	}
	event, err := queries.New(db).GetEventByID(context.Background(), eventID)
	if err != nil {
		t.Fatal(err)
	}
	if event.EntryDeadlineMinutesBefore.Int32 != 10 {
		t.Errorf("entry_deadline_minutes_before = %+v, want 10", event.EntryDeadlineMinutesBefore)
	}

	other := getTicketRow(t, db, sameEventTicketID)
	if other.EventTitle != "変更後" || formatJSTDateTime(other.StartAt) != "2026-08-02T14:00:00+09:00" || other.PurchasedBy != payer {
		t.Errorf("同じ公演の別チケット = %+v, want 公演だけ変わる", other)
	}
}

func TestIntegrationUpdateTicketWithEventRejectsInvalidInput(t *testing.T) {
	db := testdb.OpenTruncated(t)
	svc := newTicketService(db)
	payer := createTestUser(t, db, "payer", auth.RoleMember)
	member := createTestUser(t, db, "member", auth.RoleMember)
	outsider := createTestUser(t, db, "outsider", auth.RoleMember)
	ticketID := createTestTicket(t, db, createTestEvent(t, db, "公演"), payer, "2026-08-01T14:00:00+09:00", payer, member)
	before := getTicketRow(t, db, ticketID)

	reject := func(name string, want connect.Code, modify func(*nazobuv1.UpdateTicketWithEventRequest)) {
		t.Run(name, func(t *testing.T) {
			msg := validUpdateTicketRequest(ticketID, "https://example.com/updated", payer)
			modify(msg)
			_, err := call(t, db, payer, svc.UpdateTicketWithEvent, msg)
			assertConnectCode(t, err, want)
		})
	}
	for _, tt := range invalidEventFields {
		reject(tt.name, connect.CodeInvalidArgument, func(m *nazobuv1.UpdateTicketWithEventRequest) {
			tt.modify(eventFields{&m.EventTitle, &m.EventUrl, &m.EventCatchphrase, &m.EventDoorsOpenMinutesBefore, &m.EventEntryDeadlineMinutesBefore, &m.EventExpectedDurationMinutes})
		})
	}
	for _, tt := range invalidTicketFields {
		reject(tt.name, connect.CodeInvalidArgument, func(m *nazobuv1.UpdateTicketWithEventRequest) {
			tt.modify(ticketFields{&m.StartAt, &m.MeetingAt, &m.MeetingPlace, &m.Memo, &m.PricePerPerson, &m.MaxParticipants, &m.UnregisteredParticipantsCount})
		})
	}
	reject("立替者なし", connect.CodeInvalidArgument, func(m *nazobuv1.UpdateTicketWithEventRequest) { m.PurchasedByUserId = " " })
	reject("参加者でない立替者", connect.CodeFailedPrecondition, func(m *nazobuv1.UpdateTicketWithEventRequest) { m.PurchasedByUserId = outsider })
	reject("現在の参加者数より小さい定員", connect.CodeFailedPrecondition, func(m *nazobuv1.UpdateTicketWithEventRequest) { m.MaxParticipants = 1 })
	reject("未登録の同行者を含めて定員超過", connect.CodeFailedPrecondition, func(m *nazobuv1.UpdateTicketWithEventRequest) { m.UnregisteredParticipantsCount = 3 })

	if after := getTicketRow(t, db, ticketID); !reflect.DeepEqual(after, before) {
		t.Errorf("拒否したのに変更された: %+v, want %+v", after, before)
	}
}

func TestIntegrationTicketAccessControl(t *testing.T) {
	db := testdb.OpenTruncated(t)
	svc := newTicketService(db)
	admin := createTestUser(t, db, "admin", auth.RoleAdmin)
	payer := createTestUser(t, db, "payer", auth.RoleMember)
	member := createTestUser(t, db, "member", auth.RoleMember)
	newcomer := createTestUser(t, db, "newcomer", auth.RoleMember)

	for _, operation := range []struct {
		name string
		run  func(t *testing.T, actorID, ticketID string) error
	}{
		{"更新", func(t *testing.T, actorID, ticketID string) error {
			_, err := call(t, db, actorID, svc.UpdateTicketWithEvent, validUpdateTicketRequest(ticketID, "https://example.com/"+id.New(), payer))
			return err
		}},
		{"参加者の追加", func(t *testing.T, actorID, ticketID string) error {
			_, err := call(t, db, actorID, svc.AddTicketParticipants, &nazobuv1.AddTicketParticipantsRequest{TicketId: ticketID, UserIds: []string{newcomer}})
			return err
		}},
		{"参加者の削除", func(t *testing.T, actorID, ticketID string) error {
			_, err := call(t, db, actorID, svc.RemoveTicketParticipant, &nazobuv1.RemoveTicketParticipantRequest{TicketId: ticketID, UserId: member})
			return err
		}},
		{"精算状態の更新", func(t *testing.T, actorID, ticketID string) error {
			_, err := call(t, db, actorID, svc.UpdateTicketParticipantSettlement, &nazobuv1.UpdateTicketParticipantSettlementRequest{TicketId: ticketID, UserId: member, Settled: true})
			return err
		}},
		{"チケットの削除", func(t *testing.T, actorID, ticketID string) error {
			_, err := call(t, db, actorID, svc.DeleteTicket, &nazobuv1.DeleteTicketRequest{TicketId: ticketID})
			return err
		}},
	} {
		t.Run(operation.name, func(t *testing.T) {
			newTicket := func() string {
				return createTestTicket(t, db, createTestEvent(t, db, "公演"), payer, "2026-08-01T14:00:00+09:00", payer, member)
			}
			ticketID := newTicket()
			before, beforeParticipants := getTicketRow(t, db, ticketID), participantIDs(t, db, ticketID)
			assertConnectCode(t, operation.run(t, member, ticketID), connect.CodePermissionDenied)
			if !reflect.DeepEqual(getTicketRow(t, db, ticketID), before) || !slices.Equal(participantIDs(t, db, ticketID), beforeParticipants) {
				t.Error("権限が無いのに変更された")
			}

			if err := operation.run(t, payer, ticketID); err != nil {
				t.Errorf("立替者が操作できない: %v", err)
			}
			if err := operation.run(t, admin, newTicket()); err != nil {
				t.Errorf("admin が操作できない: %v", err)
			}
			assertConnectCode(t, operation.run(t, admin, " "), connect.CodeInvalidArgument)
			assertConnectCode(t, operation.run(t, admin, id.New()), connect.CodeNotFound)
		})
	}

	_, err := call(t, db, member, svc.GetTicket, &nazobuv1.GetTicketRequest{TicketId: " "})
	assertConnectCode(t, err, connect.CodeInvalidArgument)
	_, err = call(t, db, member, svc.GetTicket, &nazobuv1.GetTicketRequest{TicketId: id.New()})
	assertConnectCode(t, err, connect.CodeNotFound)
}

func TestIntegrationEventURLUnique(t *testing.T) {
	db := testdb.OpenTruncated(t)
	svc := newTicketService(db)
	userID := createTestUser(t, db, "user", auth.RoleMember)
	const existingURL, ownURL = "https://example.com/existing", "https://example.com/own"
	mustCall(t, db, userID, svc.CreateTicketWithEvent, validCreateTicketWithEventRequest(existingURL, userID))
	ticketID := mustCall(t, db, userID, svc.CreateTicketWithEvent, validCreateTicketWithEventRequest(ownURL, userID)).Ticket.Id

	_, err := call(t, db, userID, svc.CreateTicketWithEvent, validCreateTicketWithEventRequest(existingURL, userID))
	assertConnectCode(t, err, connect.CodeAlreadyExists)
	_, err = call(t, db, userID, svc.UpdateTicketWithEvent, validUpdateTicketRequest(ticketID, existingURL, userID))
	assertConnectCode(t, err, connect.CodeAlreadyExists)
	mustCall(t, db, userID, svc.UpdateTicketWithEvent, validUpdateTicketRequest(ticketID, ownURL, userID))
	if n := countRows(t, db, "events"); n != 2 {
		t.Errorf("events = %d 件, want 2", n)
	}
}

func TestIntegrationTicketParticipantManagement(t *testing.T) {
	db := testdb.OpenTruncated(t)
	svc := newTicketService(db)
	payer := createTestUser(t, db, "payer", auth.RoleMember)
	alice := createTestUser(t, db, "alice", auth.RoleMember)
	bob := createTestUser(t, db, "bob", auth.RoleMember)
	msg := validCreateTicketRequest(createTestEvent(t, db, "公演"), payer)
	msg.MaxParticipants = 3
	msg.UnregisteredParticipantsCount = 1
	ticketID := mustCall(t, db, payer, svc.CreateTicket, msg).Ticket.Id

	add := func(userIDs ...string) error {
		_, err := call(t, db, payer, svc.AddTicketParticipants, &nazobuv1.AddTicketParticipantsRequest{TicketId: ticketID, UserIds: userIDs})
		return err
	}
	remove := func(userID string) error {
		_, err := call(t, db, payer, svc.RemoveTicketParticipant, &nazobuv1.RemoveTicketParticipantRequest{TicketId: ticketID, UserId: userID})
		return err
	}
	assertParticipants := func(want ...string) {
		t.Helper()
		if got := participantIDs(t, db, ticketID); !slices.Equal(got, want) {
			t.Errorf("参加者 = %v, want %v", got, want)
		}
	}

	assertConnectCode(t, add(" "), connect.CodeInvalidArgument)
	assertConnectCode(t, add(id.New()), connect.CodeInvalidArgument)
	assertConnectCode(t, add(alice, bob), connect.CodeFailedPrecondition)
	assertParticipants(payer)

	if err := add(payer, alice, alice); err != nil {
		t.Fatalf("参加済みを含む追加に失敗: %v", err)
	}
	assertParticipants(payer, alice)
	if err := add(alice); err != nil {
		t.Errorf("満席でも参加済みの再追加は成功するはず: %v", err)
	}
	assertConnectCode(t, add(bob), connect.CodeFailedPrecondition)

	assertConnectCode(t, remove(" "), connect.CodeInvalidArgument)
	assertConnectCode(t, remove(payer), connect.CodeFailedPrecondition)
	if err := remove(alice); err != nil {
		t.Fatalf("参加者の削除に失敗: %v", err)
	}
	if err := add(bob); err != nil {
		t.Fatalf("空いた枠への追加に失敗: %v", err)
	}
	assertParticipants(payer, bob)
}

func TestIntegrationUpdateTicketParticipantSettlement(t *testing.T) {
	db := testdb.OpenTruncated(t)
	svc := newTicketService(db)
	payer := createTestUser(t, db, "payer", auth.RoleMember)
	alice := createTestUser(t, db, "alice", auth.RoleMember)
	bob := createTestUser(t, db, "bob", auth.RoleMember)
	outsider := createTestUser(t, db, "outsider", auth.RoleMember)
	ticketID := createTestTicket(t, db, createTestEvent(t, db, "公演"), payer, "2026-08-01T14:00:00+09:00", payer, alice, bob)

	settle := func(userID string, settled bool) error {
		_, err := call(t, db, payer, svc.UpdateTicketParticipantSettlement, &nazobuv1.UpdateTicketParticipantSettlementRequest{TicketId: ticketID, UserId: userID, Settled: settled})
		return err
	}
	assertSettled := func(want ...string) {
		t.Helper()
		var got []string
		for _, p := range mustCall(t, db, payer, svc.GetTicket, &nazobuv1.GetTicketRequest{TicketId: ticketID}).Participants {
			if p.Settled {
				got = append(got, p.UserId)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("精算済み = %v, want %v", got, want)
		}
	}

	assertSettled(payer)
	if err := settle(alice, true); err != nil {
		t.Fatal(err)
	}
	assertSettled(payer, alice)
	if err := settle(alice, false); err != nil {
		t.Fatal(err)
	}
	assertSettled(payer)

	assertConnectCode(t, settle(" ", true), connect.CodeInvalidArgument)
	assertConnectCode(t, settle(payer, false), connect.CodeFailedPrecondition)
	assertConnectCode(t, settle(outsider, true), connect.CodeNotFound)
}

func TestIntegrationEventImageFromOGTags(t *testing.T) {
	db := testdb.OpenTruncated(t)
	svc := newTicketService(db)
	ogFetchFails := false
	svc.httpClient = &http.Client{Transport: stubTransport(func(r *http.Request) (*http.Response, error) {
		if ogFetchFails {
			return nil, errors.New("取得失敗")
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"text/html"}},
			Body:       io.NopCloser(strings.NewReader(`<meta property="og:image" content="/cover.png"><meta property="og:description" content="ある夜の脱出">`)),
			Request:    r,
		}, nil
	})}
	userID := createTestUser(t, db, "user", auth.RoleMember)
	const eventURL, imageURL = "https://escape.id/event", "https://escape.id/cover.png"

	created := mustCall(t, db, userID, svc.CreateTicketWithEvent, validCreateTicketWithEventRequest(eventURL, userID)).Ticket
	if created.EventImageUrl != imageURL || created.EventCatchphrase != "ある夜の脱出" {
		t.Fatalf("image = %q, catchphrase = %q, want 公式ページの値", created.EventImageUrl, created.EventCatchphrase)
	}

	ogFetchFails = true
	for _, tt := range []struct {
		name, url, want string
	}{
		{"URL が同じなら取得に失敗しても画像を維持する", eventURL, imageURL},
		{"URL を変えて取得に失敗したら前の公演の画像は残さない", "https://escape.id/other", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			updated := mustCall(t, db, userID, svc.UpdateTicketWithEvent, validUpdateTicketRequest(created.Id, tt.url, userID)).Ticket
			if updated.EventImageUrl != tt.want {
				t.Errorf("event_image_url = %q, want %q", updated.EventImageUrl, tt.want)
			}
		})
	}
}
