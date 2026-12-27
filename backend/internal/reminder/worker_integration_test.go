package reminder

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aruma256/nazobu/backend/internal/auth"
	"github.com/aruma256/nazobu/backend/internal/gen/queries"
	"github.com/aruma256/nazobu/backend/internal/id"
	"github.com/aruma256/nazobu/backend/internal/testdb"
)

const testFrontendURL = "https://nazobu.example.com"

type sentMessage struct {
	content  string
	mentions []string
}

type fakePoster struct {
	err  error
	sent []sentMessage
}

func (p *fakePoster) post(_ context.Context, content string, mentionUserIDs []string) error {
	if p.err != nil {
		return p.err
	}
	p.sent = append(p.sent, sentMessage{content, mentionUserIDs})
	return nil
}

type workerEnv struct {
	db     *sql.DB
	q      *queries.Queries
	poster *fakePoster
	worker *Worker
}

func newWorkerEnv(t *testing.T) *workerEnv {
	t.Helper()
	db := testdb.Open(t)
	poster := &fakePoster{}
	return &workerEnv{
		db:     db,
		q:      queries.New(db),
		poster: poster,
		worker: &Worker{q: queries.New(db), poster: poster, frontendURL: testFrontendURL},
	}
}

func (e *workerEnv) createUser(t *testing.T, discordSubject string) string {
	t.Helper()
	user, err := auth.RegisterUser(context.Background(), e.db, auth.ProviderDiscord, discordSubject, auth.UserProfile{DisplayName: "user-" + discordSubject})
	if err != nil {
		t.Fatalf("user 作成に失敗: %v", err)
	}
	return user.ID
}

func (e *workerEnv) createTicket(t *testing.T, startAt time.Time, meetingAt sql.NullTime, purchasedBy string, participantIDs ...string) string {
	t.Helper()
	ctx := context.Background()
	eventID := id.New()
	if err := e.q.CreateEvent(ctx, queries.CreateEventParams{
		ID: eventID, Title: "公演", Url: "https://example.com/" + eventID, ExpectedDurationMinutes: 120,
		Now: time.Now(),
	}); err != nil {
		t.Fatalf("event 作成に失敗: %v", err)
	}
	ticketID := id.New()
	if err := e.q.CreateTicket(ctx, queries.CreateTicketParams{
		ID: ticketID, EventID: eventID, StartAt: startAt, MeetingAt: meetingAt, MaxParticipants: 4, PurchasedBy: purchasedBy,
		Now: time.Now(),
	}); err != nil {
		t.Fatalf("ticket 作成に失敗: %v", err)
	}
	for _, userID := range participantIDs {
		e.addParticipant(t, ticketID, userID)
	}
	return ticketID
}

func (e *workerEnv) addParticipant(t *testing.T, ticketID, userID string) {
	t.Helper()
	if err := e.q.CreateTicketParticipant(context.Background(), queries.CreateTicketParticipantParams{TicketID: ticketID, UserID: userID, Now: time.Now()}); err != nil {
		t.Fatalf("参加者作成に失敗: %v", err)
	}
}

func (e *workerEnv) tick(now time.Time) []sentMessage {
	before := len(e.poster.sent)
	e.worker.runOnce(context.Background(), now)
	return e.poster.sent[before:]
}

func assertMentionsTickets(t *testing.T, message sentMessage, want, notWant []string) {
	t.Helper()
	for _, ticketID := range want {
		if !strings.Contains(message.content, ticketURL(testFrontendURL, ticketID)) {
			t.Errorf("対象のチケット %s が本文に無い: %q", ticketID, message.content)
		}
	}
	for _, ticketID := range notWant {
		if strings.Contains(message.content, ticketURL(testFrontendURL, ticketID)) {
			t.Errorf("対象外のチケット %s が本文にある: %q", ticketID, message.content)
		}
	}
}

func TestIntegrationDayBeforeReminder(t *testing.T) {
	e := newWorkerEnv(t)
	alice := e.createUser(t, "111")
	bob := e.createUser(t, "222")
	muted := e.createUser(t, "333")
	if _, err := e.db.Exec("UPDATE users SET notifications_enabled = 0 WHERE id = ?", muted); err != nil {
		t.Fatal(err)
	}

	tonight := e.createTicket(t, ts(2026, 6, 13, 23, 0), sql.NullTime{}, alice, alice)
	tomorrowNoon := e.createTicket(t, ts(2026, 6, 14, 12, 0), sql.NullTime{}, alice, alice, muted)
	tomorrowNight := e.createTicket(t, ts(2026, 6, 14, 23, 59), sql.NullTime{}, alice, bob)
	dayAfterTomorrow := e.createTicket(t, ts(2026, 6, 15, 0, 0), sql.NullTime{}, alice, alice)

	if sent := e.tick(ts(2026, 6, 13, 19, 59)); len(sent) != 0 {
		t.Fatalf("20 時より前に通知した: %+v", sent)
	}

	sent := e.tick(ts(2026, 6, 13, 20, 0))
	if len(sent) != 1 {
		t.Fatalf("通知 = %d 件, want 翌日分をまとめて 1 件: %+v", len(sent), sent)
	}
	assertMentionsTickets(t, sent[0], []string{tomorrowNoon, tomorrowNight}, []string{tonight, dayAfterTomorrow})
	if want := []string{"111", "222"}; !slices.Equal(sent[0].mentions, want) {
		t.Errorf("mentions = %v, want 通知を切っている人を除く %v", sent[0].mentions, want)
	}

	if sent := e.tick(ts(2026, 6, 13, 20, 1)); len(sent) != 0 {
		t.Errorf("通知済みのチケットを再通知した: %+v", sent)
	}
	next := e.tick(ts(2026, 6, 14, 20, 0))
	if len(next) != 1 {
		t.Fatalf("翌日の通知 = %d 件, want 1", len(next))
	}
	assertMentionsTickets(t, next[0], []string{dayAfterTomorrow}, []string{tomorrowNight})
}

func TestIntegrationMeetingReminder(t *testing.T) {
	e := newWorkerEnv(t)
	alice := e.createUser(t, "111")
	bob := e.createUser(t, "222")

	first := e.createTicket(t, ts(2026, 6, 14, 14, 0), nt(ts(2026, 6, 14, 13, 30)), alice, alice, bob)
	second := e.createTicket(t, ts(2026, 6, 14, 14, 0), nt(ts(2026, 6, 14, 13, 30)), alice, bob)
	e.createTicket(t, ts(2026, 6, 14, 14, 0), sql.NullTime{}, alice, alice)

	if sent := e.tick(ts(2026, 6, 14, 11, 29)); len(sent) != 0 {
		t.Fatalf("集合 2 時間前より早く通知した: %+v", sent)
	}

	sent := e.tick(ts(2026, 6, 14, 11, 30))
	if len(sent) != 2 {
		t.Fatalf("通知 = %d 件, want 集合時刻のあるチケットごとに 1 件: %+v", len(sent), sent)
	}
	assertMentionsTickets(t, sent[0], []string{first}, []string{second})
	assertMentionsTickets(t, sent[1], []string{second}, []string{first})
	if !slices.Equal(sent[0].mentions, []string{"111", "222"}) || !slices.Equal(sent[1].mentions, []string{"222"}) {
		t.Errorf("mentions = %v, %v", sent[0].mentions, sent[1].mentions)
	}

	if sent := e.tick(ts(2026, 6, 14, 11, 31)); len(sent) != 0 {
		t.Errorf("通知済みのチケットを再通知した: %+v", sent)
	}
}

func TestIntegrationReminderRetriesWithinGraceWindow(t *testing.T) {
	for _, tt := range []struct {
		name      string
		meetingAt sql.NullTime
		deadline  time.Time
	}{
		{"前日", sql.NullTime{}, ts(2026, 6, 13, 20, 0)},
		{"集合前", nt(ts(2026, 6, 14, 13, 30)), ts(2026, 6, 14, 11, 30)},
	} {
		t.Run(tt.name+"の投稿に失敗したら次の周期で送り直す", func(t *testing.T) {
			e := newWorkerEnv(t)
			alice := e.createUser(t, "111")
			e.createTicket(t, ts(2026, 6, 14, 14, 0), tt.meetingAt, alice, alice)

			e.poster.err = errors.New("Discord API failure")
			e.tick(tt.deadline)
			e.poster.err = nil
			if sent := e.tick(tt.deadline.Add(time.Minute)); len(sent) != 1 {
				t.Errorf("通知 = %d 件, want 1", len(sent))
			}
		})

		t.Run(tt.name+"の宛先がいなければ送らず、後から参加した人には送る", func(t *testing.T) {
			e := newWorkerEnv(t)
			alice := e.createUser(t, "111")
			ticketID := e.createTicket(t, ts(2026, 6, 14, 14, 0), tt.meetingAt, alice)

			if sent := e.tick(tt.deadline); len(sent) != 0 {
				t.Fatalf("宛先が無いのに通知した: %+v", sent)
			}
			e.addParticipant(t, ticketID, alice)
			if sent := e.tick(tt.deadline.Add(time.Minute)); len(sent) != 1 {
				t.Errorf("通知 = %d 件, want 1", len(sent))
			}
		})

		t.Run(tt.name+"の猶予時間を過ぎたら送らない", func(t *testing.T) {
			e := newWorkerEnv(t)
			alice := e.createUser(t, "111")
			e.createTicket(t, ts(2026, 6, 14, 14, 0), tt.meetingAt, alice, alice)

			if sent := e.tick(tt.deadline.Add(graceWindow + time.Second)); len(sent) != 0 {
				t.Errorf("遅れすぎた通知を送った: %+v", sent)
			}
		})
	}
}
