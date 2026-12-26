package server

import (
	"context"
	"testing"

	"connectrpc.com/connect"

	"github.com/aruma256/nazobu/backend/internal/auth"
	nazobuv1 "github.com/aruma256/nazobu/backend/internal/gen/nazobu/v1"
	"github.com/aruma256/nazobu/backend/internal/gen/queries"
	"github.com/aruma256/nazobu/backend/internal/id"
	"github.com/aruma256/nazobu/backend/internal/testdb"
)

func TestIntegrationDeleteTicket(t *testing.T) {
	db := testdb.OpenTruncated(t)
	payer := createTestUser(t, db, "payer", auth.RoleMember)
	member := createTestUser(t, db, "member", auth.RoleMember)
	event := createTestEvent(t, db, "公演")
	ticket := createTestTicket(t, db, event, payer, "2026-08-01T14:00:00+09:00", payer, member)
	kept := createTestTicket(t, db, event, payer, "2026-08-02T14:00:00+09:00", payer)
	markSettled(t, db, ticket, member)

	manager := &fakeDiscordSpoilerChannelManager{configured: true}
	mustCall(t, db, payer, newTicketServiceWithDiscord(db, manager).DeleteTicket, &nazobuv1.DeleteTicketRequest{TicketId: ticket})

	if n := countRows(t, db, "tickets"); n != 1 {
		t.Errorf("tickets = %d 件, want 1", n)
	}
	if n := countRows(t, db, "ticket_participants"); n != 1 || len(participantIDs(t, db, kept)) != 1 {
		t.Errorf("ticket_participants = %d 件, want 残したチケットの 1 件", n)
	}
	if _, err := queries.New(db).GetEventByID(context.Background(), event); err != nil {
		t.Errorf("公演が残っていない: %v", err)
	}
	if len(manager.deletedIDs) != 0 {
		t.Error("Discord チャンネルを削除してしまった")
	}
}

func TestIntegrationDeleteEvent(t *testing.T) {
	db := testdb.OpenTruncated(t)
	events, tickets := newEventService(db), newTicketService(db)
	admin := createTestUser(t, db, "admin", auth.RoleAdmin)
	payer := createTestUser(t, db, "payer", auth.RoleMember)
	event := createTestEvent(t, db, "公演")
	ticket := createTestTicket(t, db, event, payer, "2026-08-01T14:00:00+09:00")

	deleteEvent := func(actorID, eventID string) error {
		_, err := call(t, db, actorID, events.DeleteEvent, &nazobuv1.DeleteEventRequest{EventId: eventID})
		return err
	}

	assertConnectCode(t, deleteEvent(admin, " "), connect.CodeInvalidArgument)
	assertConnectCode(t, deleteEvent(admin, id.New()), connect.CodeNotFound)
	assertConnectCode(t, deleteEvent(admin, event), connect.CodeFailedPrecondition)

	mustCall(t, db, payer, tickets.DeleteTicket, &nazobuv1.DeleteTicketRequest{TicketId: ticket})
	assertConnectCode(t, deleteEvent(payer, event), connect.CodePermissionDenied)
	if err := deleteEvent(admin, event); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, db, "events"); n != 0 {
		t.Errorf("events = %d 件, want 0", n)
	}
}

func TestIntegrationDeleteTicketRollback(t *testing.T) {
	db := testdb.OpenTruncated(t)
	payer := createTestUser(t, db, "payer", auth.RoleMember)
	ticket := createTestTicket(t, db, createTestEvent(t, db, "公演"), payer, "2026-08-01T14:00:00+09:00", payer)
	if _, err := db.Exec("CREATE TRIGGER reject_deletion BEFORE DELETE ON tickets FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = '削除失敗テスト'"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := db.Exec("DROP TRIGGER reject_deletion"); err != nil {
			t.Error(err)
		}
	}()

	_, err := call(t, db, payer, newTicketService(db).DeleteTicket, &nazobuv1.DeleteTicketRequest{TicketId: ticket})
	assertConnectCode(t, err, connect.CodeInternal)
	if tickets, participants := countRows(t, db, "tickets"), countRows(t, db, "ticket_participants"); tickets != 1 || participants != 1 {
		t.Errorf("ロールバックされていない: ticket %d 件、参加者 %d 件", tickets, participants)
	}
}
