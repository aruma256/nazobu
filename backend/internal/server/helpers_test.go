package server

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/aruma256/nazobu/backend/internal/auth"
	"github.com/aruma256/nazobu/backend/internal/gen/queries"
	"github.com/aruma256/nazobu/backend/internal/id"
)

type stubTransport func(*http.Request) (*http.Response, error)

func (f stubTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func ptr[T any](v T) *T { return &v }

func call[Req, Res any](
	t *testing.T, db *sql.DB, actorID string,
	rpc func(context.Context, *connect.Request[Req]) (*connect.Response[Res], error),
	msg *Req,
) (*Res, error) {
	t.Helper()
	req := connect.NewRequest(msg)
	setSessionCookie(t, db, req, actorID)
	res, err := rpc(context.Background(), req)
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

func mustCall[Req, Res any](
	t *testing.T, db *sql.DB, actorID string,
	rpc func(context.Context, *connect.Request[Req]) (*connect.Response[Res], error),
	msg *Req,
) *Res {
	t.Helper()
	res, err := call(t, db, actorID, rpc, msg)
	if err != nil {
		t.Fatalf("%T に失敗: %v", msg, err)
	}
	return res
}

func setSessionCookie[T any](t *testing.T, db *sql.DB, req *connect.Request[T], userID string) {
	t.Helper()
	token, err := auth.CreateSession(context.Background(), db, userID)
	if err != nil {
		t.Fatalf("session 作成に失敗: %v", err)
	}
	req.Header().Set("Cookie", auth.SessionCookieName+"="+token)
}

func assertConnectCode(t *testing.T, err error, want connect.Code) {
	t.Helper()
	var cerr *connect.Error
	if !errors.As(err, &cerr) {
		t.Fatalf("err = %v (%T), want code %v の connect.Error", err, err, want)
	}
	if cerr.Code() != want {
		t.Errorf("code = %v, want %v: %v", cerr.Code(), want, err)
	}
}

func createTestUser(t *testing.T, db *sql.DB, displayName, role string) string {
	t.Helper()
	ctx := context.Background()
	q := queries.New(db)
	userID := id.New()
	if err := q.CreateUser(ctx, queries.CreateUserParams{ID: userID, DisplayName: displayName, Now: time.Now()}); err != nil {
		t.Fatalf("user 作成に失敗: %v", err)
	}
	if err := q.UpdateUserRole(ctx, queries.UpdateUserRoleParams{Role: role, ID: userID, Now: time.Now()}); err != nil {
		t.Fatalf("role 更新に失敗: %v", err)
	}
	return userID
}

func createTestDiscordIdentity(t *testing.T, db *sql.DB, userID, subject string) {
	t.Helper()
	if err := queries.New(db).CreateUserIdentity(context.Background(), queries.CreateUserIdentityParams{
		UserID: userID, Provider: auth.ProviderDiscord, Subject: subject,
		Now: time.Now(),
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
		Now:                     time.Now(),
	}); err != nil {
		t.Fatalf("event 作成に失敗: %v", err)
	}
	return eventID
}

const testTicketCapacity = 4

func createTestTicket(t *testing.T, db *sql.DB, eventID, purchasedBy, startAt string, participantIDs ...string) string {
	t.Helper()
	ctx := context.Background()
	q := queries.New(db)
	start, err := time.Parse(time.RFC3339, startAt)
	if err != nil {
		t.Fatal(err)
	}
	ticketID := id.New()
	if err := q.CreateTicket(ctx, queries.CreateTicketParams{
		ID:              ticketID,
		EventID:         eventID,
		StartAt:         start,
		PricePerPerson:  3000,
		MaxParticipants: testTicketCapacity,
		PurchasedBy:     purchasedBy,
		Now:             time.Now(),
	}); err != nil {
		t.Fatalf("ticket 作成に失敗: %v", err)
	}
	for _, userID := range participantIDs {
		if err := q.CreateTicketParticipant(ctx, queries.CreateTicketParticipantParams{TicketID: ticketID, UserID: userID, Now: time.Now()}); err != nil {
			t.Fatalf("参加者作成に失敗: %v", err)
		}
	}
	return ticketID
}

func countRows(t *testing.T, db *sql.DB, table string) int {
	t.Helper()
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var output bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&output, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &output
}

func decodeLog(t *testing.T, output *bytes.Buffer) map[string]any {
	t.Helper()
	var record map[string]any
	if err := json.Unmarshal(output.Bytes(), &record); err != nil {
		t.Fatalf("ログが JSON 1 行ではない: %v: %q", err, output)
	}
	return record
}
