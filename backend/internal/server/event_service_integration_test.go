package server

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	"github.com/aruma256/nazobu/backend/internal/auth"
	nazobuv1 "github.com/aruma256/nazobu/backend/internal/gen/nazobu/v1"
	"github.com/aruma256/nazobu/backend/internal/gen/queries"
	"github.com/aruma256/nazobu/backend/internal/id"
	"github.com/aruma256/nazobu/backend/internal/testdb"
)

func TestIntegrationListAndGetEvents(t *testing.T) {
	db := testdb.Open(t)
	svc := newEventService(db)
	aliceID := createTestUser(t, db, "alice", auth.RoleMember)
	bobID := createTestUser(t, db, "bob", auth.RoleMember)

	if events := mustCall(t, db, aliceID, svc.ListEvents, &nazobuv1.ListEventsRequest{}).Events; len(events) != 0 {
		t.Fatalf("events = %v, want 空", events)
	}

	eventID := id.New()
	q := queries.New(db)
	if err := q.CreateEvent(context.Background(), queries.CreateEventParams{
		ID:                         eventID,
		Title:                      "公演",
		Url:                        "https://example.com/event",
		Catchphrase:                "謎を解け",
		ImageUrl:                   sql.NullString{String: "https://example.com/image.png", Valid: true},
		DoorsOpenMinutesBefore:     sql.NullInt32{Int32: 30, Valid: true},
		EntryDeadlineMinutesBefore: sql.NullInt32{Int32: 0, Valid: true},
		ExpectedDurationMinutes:    90,
		Now:                        time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	earlier := createTestTicket(t, db, eventID, aliceID, "2026-08-01T14:00:00+09:00", aliceID, bobID)
	later := createTestTicket(t, db, eventID, bobID, "2026-08-02T14:00:00+09:00")
	emptyEventID := createTestEvent(t, db, "チケットの無い公演")

	want := &nazobuv1.Event{
		Id:                         eventID,
		Title:                      "公演",
		Url:                        "https://example.com/event",
		Catchphrase:                "謎を解け",
		ImageUrl:                   "https://example.com/image.png",
		DoorsOpenMinutesBefore:     ptr(int32(30)),
		EntryDeadlineMinutesBefore: ptr(int32(0)),
		ExpectedDurationMinutes:    90,
		Tickets: []*nazobuv1.EventTicket{
			{Id: later, StartAt: "2026-08-02T14:00:00+09:00", PricePerPerson: 3000, PurchaserName: "bob"},
			{Id: earlier, StartAt: "2026-08-01T14:00:00+09:00", PricePerPerson: 3000, PurchaserName: "alice", ParticipantNames: []string{"alice", "bob"}},
		},
	}
	if got := mustCall(t, db, aliceID, svc.GetEvent, &nazobuv1.GetEventRequest{EventId: eventID}).Event; !proto.Equal(got, want) {
		t.Errorf("GetEvent = %v, want %v", got, want)
	}

	events := mustCall(t, db, aliceID, svc.ListEvents, &nazobuv1.ListEventsRequest{}).Events
	if len(events) != 2 {
		t.Fatalf("events = %d 件, want 2", len(events))
	}
	if events[0].Id != emptyEventID || len(events[0].Tickets) != 0 || events[0].DoorsOpenMinutesBefore != nil {
		t.Errorf("events[0] = %v, want 新しい順", events[0])
	}
	if !proto.Equal(events[1], want) {
		t.Errorf("events[1] = %v, want %v", events[1], want)
	}

	_, err := call(t, db, aliceID, svc.GetEvent, &nazobuv1.GetEventRequest{EventId: " "})
	assertConnectCode(t, err, connect.CodeInvalidArgument)
	_, err = call(t, db, aliceID, svc.GetEvent, &nazobuv1.GetEventRequest{EventId: id.New()})
	assertConnectCode(t, err, connect.CodeNotFound)
}
