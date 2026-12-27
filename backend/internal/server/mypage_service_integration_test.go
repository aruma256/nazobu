package server

import (
	"context"
	"database/sql"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/aruma256/nazobu/backend/internal/auth"
	nazobuv1 "github.com/aruma256/nazobu/backend/internal/gen/nazobu/v1"
	"github.com/aruma256/nazobu/backend/internal/gen/queries"
	"github.com/aruma256/nazobu/backend/internal/testdb"
)

func newMyPageServiceAt(db *sql.DB, now time.Time) *myPageService {
	return &myPageService{db: db, q: queries.New(db), now: func() time.Time { return now }}
}

func ticketIDs(tickets []*nazobuv1.Ticket) []string {
	ids := make([]string, 0, len(tickets))
	for _, ticket := range tickets {
		ids = append(ids, ticket.Id)
	}
	return ids
}

func markSettled(t *testing.T, db *sql.DB, ticketID, userID string) {
	t.Helper()
	if err := queries.New(db).MarkTicketParticipantSettled(context.Background(), queries.MarkTicketParticipantSettledParams{TicketID: ticketID, UserID: userID, Now: sql.NullTime{Time: time.Now(), Valid: true}}); err != nil {
		t.Fatal(err)
	}
}

func TestIntegrationUnsettledLists(t *testing.T) {
	db := testdb.Open(t)
	mypage := newMyPageServiceAt(db, time.Date(2026, 7, 15, 12, 0, 0, 0, jst))
	payer := createTestUser(t, db, "payer", auth.RoleMember)
	member := createTestUser(t, db, "member", auth.RoleMember)
	other := createTestUser(t, db, "other", auth.RoleMember)
	event := createTestEvent(t, db, "公演")

	justStarted := createTestTicket(t, db, event, payer, "2026-07-15T12:00:00+09:00", payer, member)
	past := createTestTicket(t, db, event, payer, "2026-07-10T14:00:00+09:00", payer, member, other)
	createTestTicket(t, db, event, payer, "2026-07-15T12:00:01+09:00", payer, member)
	createTestTicket(t, db, event, payer, "2026-07-09T14:00:00+09:00", payer)

	assertLists := func(t *testing.T, userID string, wantUnsettled, wantReceivables []string) {
		t.Helper()
		unsettled := mustCall(t, db, userID, mypage.ListMyUnsettledTickets, &nazobuv1.ListMyUnsettledTicketsRequest{}).Tickets
		if got := ticketIDs(unsettled); !slices.Equal(got, wantUnsettled) {
			t.Errorf("未精算 = %v, want %v", got, wantUnsettled)
		}
		receivables := mustCall(t, db, userID, mypage.ListMyUnsettledReceivables, &nazobuv1.ListMyUnsettledReceivablesRequest{}).Tickets
		if got := ticketIDs(receivables); !slices.Equal(got, wantReceivables) {
			t.Errorf("未回収 = %v, want %v", got, wantReceivables)
		}
	}

	assertLists(t, payer, nil, []string{past, justStarted})
	assertLists(t, member, []string{past, justStarted}, nil)
	assertLists(t, other, []string{past}, nil)

	unsettled := mustCall(t, db, other, mypage.ListMyUnsettledTickets, &nazobuv1.ListMyUnsettledTicketsRequest{}).Tickets
	if got := unsettled[0].ParticipantNames; !slices.Equal(got, []string{"payer", "member", "other"}) {
		t.Errorf("participant_names = %v", got)
	}

	markSettled(t, db, past, member)
	assertLists(t, member, []string{justStarted}, nil)
	assertLists(t, payer, nil, []string{past, justStarted})
	markSettled(t, db, past, other)
	assertLists(t, other, nil, nil)
	assertLists(t, payer, nil, []string{justStarted})
}

func TestIntegrationListMyUpcomingTickets(t *testing.T) {
	db := testdb.Open(t)
	member := createTestUser(t, db, "member", auth.RoleMember)
	other := createTestUser(t, db, "other", auth.RoleMember)
	twoHourEvent := createTestEvent(t, db, "公演")

	future := createTestTicket(t, db, twoHourEvent, other, "2026-07-20T14:00:00+09:00", member)
	endingNow := createTestTicket(t, db, twoHourEvent, member, "2026-07-15T10:00:00+09:00", member)
	endedJustBefore := createTestTicket(t, db, twoHourEvent, member, "2026-07-15T09:59:59+09:00", member)
	createTestTicket(t, db, twoHourEvent, member, "2026-07-21T14:00:00+09:00", other)
	createTestTicket(t, db, twoHourEvent, member, "2026-07-14T23:30:00+09:00", member)

	for _, tt := range []struct {
		name string
		now  time.Time
		want []string
	}{
		{"終了予定時刻までは表示し、他人だけのチケットは含めない", time.Date(2026, 7, 15, 12, 0, 0, 0, jst), []string{endingNow, future}},
		{"日付が変わったら前日開演の公演は所要時間内でも含めない", time.Date(2026, 7, 15, 0, 10, 0, 0, jst), []string{endedJustBefore, endingNow, future}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			res := mustCall(t, db, member, newMyPageServiceAt(db, tt.now).ListMyUpcomingTickets, &nazobuv1.ListMyUpcomingTicketsRequest{})
			if got := ticketIDs(res.Tickets); !slices.Equal(got, tt.want) {
				t.Errorf("今後の予定 = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestIntegrationListMonthlyTickets(t *testing.T) {
	db := testdb.Open(t)
	mypage := newMyPageServiceAt(db, time.Date(2026, 7, 15, 12, 0, 0, 0, jst))
	payer := createTestUser(t, db, "payer", auth.RoleMember)
	member := createTestUser(t, db, "member", auth.RoleMember)
	event := createTestEvent(t, db, "公演")

	mayEnd := createTestTicket(t, db, event, payer, "2026-05-31T23:59:59+09:00", member)
	juneStart := createTestTicket(t, db, event, payer, "2026-06-01T00:00:00+09:00", member)
	juneEnd := createTestTicket(t, db, event, member, "2026-06-30T23:59:59+09:00", member)
	julyStart := createTestTicket(t, db, event, payer, "2026-07-01T00:00:00+09:00", member)
	yesterday := createTestTicket(t, db, event, payer, "2026-07-14T23:59:59+09:00", member)
	createTestTicket(t, db, event, payer, "2026-07-15T00:00:00+09:00", member)
	createTestTicket(t, db, event, payer, "2026-06-10T00:00:00+09:00", payer)
	markSettled(t, db, julyStart, member)

	type entry struct {
		id      string
		settled bool
	}
	for _, tt := range []struct {
		name                string
		year, month         int32
		wantYear, wantMonth int32
		want                []entry
	}{
		{"年月を省略すると先月", 0, 0, 2026, 6, []entry{{juneStart, false}, {juneEnd, true}}},
		{"過去の月", 2026, 5, 2026, 5, []entry{{mayEnd, false}}},
		{"今月は昨日まで", 2026, 7, 2026, 7, []entry{{julyStart, true}, {yesterday, false}}},
		{"未来の月は空", 2026, 8, 2026, 8, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			res := mustCall(t, db, member, mypage.ListMonthlyTickets, &nazobuv1.ListMonthlyTicketsRequest{Year: tt.year, Month: tt.month})
			if res.Year != tt.wantYear || res.Month != tt.wantMonth {
				t.Errorf("年月 = %d-%d, want %d-%d", res.Year, res.Month, tt.wantYear, tt.wantMonth)
			}
			var got []entry
			for _, ticket := range res.Monthly {
				got = append(got, entry{ticket.TicketId, ticket.Settled})
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("履歴 = %v, want %v", got, tt.want)
			}
		})
	}

	for _, msg := range []*nazobuv1.ListMonthlyTicketsRequest{
		{Year: 2026, Month: 0}, {Year: 2026, Month: 13}, {Year: 0, Month: 7}, {Year: -1, Month: 7},
	} {
		_, err := call(t, db, member, mypage.ListMonthlyTickets, msg)
		assertConnectCode(t, err, connect.CodeInvalidArgument)
	}
}
