package server

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aruma256/nazobu/backend/internal/auth"
	"github.com/aruma256/nazobu/backend/internal/gen/queries"
	"github.com/aruma256/nazobu/backend/internal/id"
	"github.com/aruma256/nazobu/backend/internal/oauth"
	"github.com/aruma256/nazobu/backend/internal/testdb"
)

const (
	readScope      = oauth.ScopeRead
	readWriteScope = oauth.ScopeRead + " " + oauth.ScopeWrite
)

type bearerTransport struct {
	token string
}

func (t *bearerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	r.Header.Set("Authorization", "Bearer "+t.token)
	return http.DefaultTransport.RoundTrip(r)
}

type mcpEnv struct {
	db       *sql.DB
	q        *queries.Queries
	manager  *fakeDiscordSpoilerChannelManager
	endpoint string
}

func newMCPEnv(t *testing.T) *mcpEnv {
	t.Helper()
	db := testdb.Open(t)
	manager := &fakeDiscordSpoilerChannelManager{configured: true}
	oauthSrv := oauth.NewServer(db, http.DefaultClient, "https://nazobu.example.com", false)
	handler := newMCPHandler(newMyPageService(db), newTicketService(db), newEventServiceWithDiscord(db, manager), newUserService(db))
	ts := httptest.NewServer(oauthSrv.RequireBearer(handler))
	t.Cleanup(ts.Close)
	return &mcpEnv{db: db, q: queries.New(db), manager: manager, endpoint: ts.URL}
}

func (e *mcpEnv) connect(t *testing.T, userID, scope string) *mcp.ClientSession {
	t.Helper()
	transport := &mcp.StreamableClientTransport{
		Endpoint:             e.endpoint,
		HTTPClient:           &http.Client{Transport: &bearerTransport{token: issueAccessToken(t, e.db, userID, scope)}},
		DisableStandaloneSSE: true,
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, nil)
	session, err := client.Connect(context.Background(), transport, nil)
	if err != nil {
		t.Fatalf("MCP 接続に失敗: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func issueAccessToken(t *testing.T, db *sql.DB, userID, scope string) string {
	t.Helper()
	sha256Hex := func(s string) string {
		sum := sha256.Sum256([]byte(s))
		return hex.EncodeToString(sum[:])
	}
	accessToken := "test-access-token-" + id.New()
	if err := queries.New(db).CreateOAuthToken(context.Background(), queries.CreateOAuthTokenParams{
		ID:                    id.New(),
		UserID:                userID,
		ClientID:              "https://claude.ai/oauth/test-client-metadata",
		Scope:                 scope,
		AccessTokenHash:       sha256Hex(accessToken),
		AccessTokenExpiresAt:  time.Now().Add(time.Hour),
		RefreshTokenHash:      sha256Hex(accessToken + "-refresh"),
		RefreshTokenExpiresAt: time.Now().Add(time.Hour),
		Now:                   time.Now(),
	}); err != nil {
		t.Fatalf("アクセストークン発行に失敗: %v", err)
	}
	return accessToken
}

func callTool(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s の呼び出しに失敗: %v", name, err)
	}
	return res
}

func mustCallTool[Out any](t *testing.T, session *mcp.ClientSession, name string, args map[string]any) Out {
	t.Helper()
	res := callTool(t, session, name, args)
	if res.IsError {
		t.Fatalf("%s がエラーを返した: %s", name, toolText(t, res))
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var out Out
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func toolText(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if len(res.Content) != 1 {
		t.Fatalf("content = %+v, want 1 件", res.Content)
	}
	text, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("content = %T, want TextContent", res.Content[0])
	}
	return text.Text
}

func TestIntegrationMCPRequiresBearer(t *testing.T) {
	e := newMCPEnv(t)
	resp, err := http.Post(e.endpoint, "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", resp.StatusCode)
	}
}

func TestIntegrationMCPWriteToolsRequireWriteScope(t *testing.T) {
	e := newMCPEnv(t)
	admin := createTestUser(t, e.db, "admin", auth.RoleAdmin)
	session := e.connect(t, admin, readScope)

	readTools := []string{"get_ticket", "list_my_upcoming_tickets", "list_tickets", "list_users"}
	writeTools := map[string]map[string]any{
		"register_user":              {"discord_user_id": "", "display_name": ""},
		"create_ticket_with_event":   {"event_title": "", "event_url": "", "event_expected_duration_minutes": 0, "start_at": "", "price_per_person": 0, "max_participants": 0, "participant_user_ids": []string{}},
		"create_ticket":              {"event_id": "", "start_at": "", "price_per_person": 0, "max_participants": 0, "participant_user_ids": []string{}},
		"update_ticket_with_event":   {"ticket_id": ""},
		"delete_ticket":              {"ticket_id": ""},
		"delete_event":               {"event_id": ""},
		"link_event_spoiler_channel": {"event_id": "", "discord_channel": ""},
	}

	tools, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if _, isWrite := writeTools[tool.Name]; !isWrite && !slices.Contains(readTools, tool.Name) {
			t.Errorf("%s が読み取り・書き込みのどちらにも分類されていない", tool.Name)
		}
	}
	if got, want := len(tools.Tools), len(readTools)+len(writeTools); got != want {
		t.Errorf("公開されているツール = %d 個, want %d", got, want)
	}

	for name, args := range writeTools {
		t.Run(name, func(t *testing.T) {
			res := callTool(t, session, name, args)
			if got := toolText(t, res); !res.IsError || got != errWriteScopeRequired.Error() {
				t.Errorf("IsError = %v, 応答 = %q, want スコープ不足", res.IsError, got)
			}
		})
	}
}

func TestIntegrationMCPToolsActAsTokenOwner(t *testing.T) {
	e := newMCPEnv(t)
	payer := createTestUser(t, e.db, "payer", auth.RoleMember)
	outsider := createTestUser(t, e.db, "outsider", auth.RoleMember)
	event := createTestEvent(t, e.db, "公演")
	ticket := createTestTicket(t, e.db, event, payer, "2026-08-01T14:00:00+09:00", payer)
	session := e.connect(t, outsider, readWriteScope)

	for name, args := range map[string]map[string]any{
		"register_user":              {"discord_user_id": "123456789012345678", "display_name": "招待"},
		"update_ticket_with_event":   {"ticket_id": ticket, "memo": "書き換え"},
		"delete_ticket":              {"ticket_id": ticket},
		"delete_event":               {"event_id": event},
		"link_event_spoiler_channel": {"event_id": event, "discord_channel": "456"},
	} {
		if res := callTool(t, session, name, args); !res.IsError {
			t.Errorf("%s: 権限の無いユーザーで成功した", name)
		}
	}
	if got := getTicketRow(t, e.db, ticket); got.Memo != "" || got.DiscordSpoilerChannelID.Valid {
		t.Errorf("権限が無いのに変更された: %+v", got)
	}
	if n := countRows(t, e.db, "users"); n != 2 {
		t.Errorf("users = %d 人, want 2", n)
	}
}

func TestIntegrationMCPReadTools(t *testing.T) {
	e := newMCPEnv(t)
	payer := createTestUser(t, e.db, "payer", auth.RoleMember)
	member := createTestUser(t, e.db, "member", auth.RoleMember)
	event := createTestEvent(t, e.db, "公演")
	startAt := time.Now().In(jst).Add(48 * time.Hour).Truncate(time.Second)
	upcoming := id.New()
	if err := e.q.CreateTicket(context.Background(), queries.CreateTicketParams{
		ID:                            upcoming,
		EventID:                       event,
		StartAt:                       startAt,
		MeetingAt:                     sql.NullTime{Time: startAt.Add(-time.Hour), Valid: true},
		MeetingPlace:                  "会場前",
		Memo:                          "持ち物: ペン",
		PricePerPerson:                4500,
		MaxParticipants:               4,
		UnregisteredParticipantsCount: 1,
		PurchasedBy:                   payer,
		Now:                           time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	for _, userID := range []string{payer, member} {
		if err := e.q.CreateTicketParticipant(context.Background(), queries.CreateTicketParticipantParams{TicketID: upcoming, UserID: userID, Now: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	past := createTestTicket(t, e.db, event, payer, "2020-01-01T14:00:00+09:00", payer)
	session := e.connect(t, member, readScope)

	want := mcpTicket{
		EventID:          event,
		TicketID:         upcoming,
		EventTitle:       "公演",
		EventURL:         "https://example.com/events/" + event,
		StartAt:          startAt.Format(time.RFC3339),
		MeetingAt:        startAt.Add(-time.Hour).Format(time.RFC3339),
		MeetingPlace:     "会場前",
		Memo:             "持ち物: ペン",
		PricePerPerson:   4500,
		PurchaserName:    "payer",
		ParticipantNames: []string{"payer", "member"},
	}

	mine := mustCallTool[listMyUpcomingTicketsOutput](t, session, "list_my_upcoming_tickets", nil).Tickets
	if !reflect.DeepEqual(mine, []mcpTicket{want}) {
		t.Errorf("list_my_upcoming_tickets = %+v, want %+v", mine, want)
	}

	all := mustCallTool[listTicketsOutput](t, session, "list_tickets", nil).Tickets
	if len(all) != 2 || !reflect.DeepEqual(all[0], want) || all[1].TicketID != past {
		t.Errorf("list_tickets = %+v", all)
	}

	detail := mustCallTool[getTicketOutput](t, session, "get_ticket", map[string]any{"ticket_id": upcoming})
	wantDetail := getTicketOutput{
		Ticket:                        want,
		MaxParticipants:               4,
		UnregisteredParticipantsCount: 1,
		Participants: []mcpTicketParticipant{
			{UserID: payer, Name: "payer", Settled: true, IsPurchaser: true},
			{UserID: member, Name: "member"},
		},
	}
	if !reflect.DeepEqual(detail, wantDetail) {
		t.Errorf("get_ticket = %+v, want %+v", detail, wantDetail)
	}
	if res := callTool(t, session, "get_ticket", map[string]any{"ticket_id": id.New()}); !res.IsError {
		t.Error("存在しない ticket_id で成功した")
	}

	users := mustCallTool[listUsersOutput](t, session, "list_users", nil).Users
	if want := []mcpUser{{member, "member"}, {payer, "payer"}}; !slices.Equal(users, want) {
		t.Errorf("list_users = %+v, want %+v", users, want)
	}
}

func TestIntegrationMCPRegisterUser(t *testing.T) {
	e := newMCPEnv(t)
	admin := createTestUser(t, e.db, "admin", auth.RoleAdmin)

	registered := mustCallTool[registerUserOutput](t, e.connect(t, admin, readWriteScope), "register_user", map[string]any{
		"discord_user_id": "123456789012345678", "display_name": "招待メンバー",
	}).User
	userID, err := e.q.GetUserIDByIdentity(context.Background(), queries.GetUserIDByIdentityParams{Provider: auth.ProviderDiscord, Subject: "123456789012345678"})
	if err != nil {
		t.Fatalf("登録されていない: %v", err)
	}
	if want := (mcpUser{userID, "招待メンバー"}); registered != want {
		t.Errorf("register_user = %+v, want %+v", registered, want)
	}
}

func TestIntegrationMCPCreateTickets(t *testing.T) {
	e := newMCPEnv(t)
	payer := createTestUser(t, e.db, "payer", auth.RoleMember)
	member := createTestUser(t, e.db, "member", auth.RoleMember)
	session := e.connect(t, payer, readWriteScope)

	first := mustCallTool[createTicketWithEventOutput](t, session, "create_ticket_with_event", map[string]any{
		"event_title":                         "新作公演",
		"event_url":                           "https://example.com/new",
		"event_catchphrase":                   "謎を解け",
		"event_doors_open_minutes_before":     30,
		"event_entry_deadline_minutes_before": 10,
		"event_expected_duration_minutes":     90,
		"start_at":                            "2026-09-01T14:00:00+09:00",
		"meeting_at":                          "2026-09-01T13:30:00+09:00",
		"meeting_place":                       "新宿駅東口",
		"memo":                                "持ち物: ペン",
		"price_per_person":                    3800,
		"max_participants":                    4,
		"unregistered_participants_count":     1,
		"participant_user_ids":                []string{payer, member},
	})
	wantFirst := createTicketWithEventOutput{
		EventID: first.EventID,
		Ticket: mcpTicket{
			EventID:          first.EventID,
			TicketID:         first.Ticket.TicketID,
			EventTitle:       "新作公演",
			EventURL:         "https://example.com/new",
			StartAt:          "2026-09-01T14:00:00+09:00",
			MeetingAt:        "2026-09-01T13:30:00+09:00",
			MeetingPlace:     "新宿駅東口",
			Memo:             "持ち物: ペン",
			PricePerPerson:   3800,
			PurchaserName:    "payer",
			ParticipantNames: []string{"payer", "member"},
		},
		MaxParticipants:               4,
		UnregisteredParticipantsCount: 1,
	}
	if !reflect.DeepEqual(first, wantFirst) {
		t.Errorf("create_ticket_with_event = %+v, want %+v", first, wantFirst)
	}
	event, err := e.q.GetEventByID(context.Background(), first.EventID)
	if err != nil {
		t.Fatal(err)
	}
	if event.Catchphrase != "謎を解け" || event.DoorsOpenMinutesBefore.Int32 != 30 || event.EntryDeadlineMinutesBefore.Int32 != 10 || event.ExpectedDurationMinutes != 90 {
		t.Errorf("event = %+v", event)
	}

	second := mustCallTool[createTicketOutput](t, session, "create_ticket", map[string]any{
		"event_id":                        first.EventID,
		"start_at":                        "2026-09-02T18:00:00+09:00",
		"meeting_at":                      "2026-09-02T17:30:00+09:00",
		"meeting_place":                   "池袋駅西口",
		"memo":                            "2 回目",
		"price_per_person":                4000,
		"max_participants":                3,
		"unregistered_participants_count": 2,
		"participant_user_ids":            []string{member},
	})
	wantSecond := createTicketOutput{
		Ticket: mcpTicket{
			EventID:          first.EventID,
			TicketID:         second.Ticket.TicketID,
			EventTitle:       "新作公演",
			EventURL:         "https://example.com/new",
			StartAt:          "2026-09-02T18:00:00+09:00",
			MeetingAt:        "2026-09-02T17:30:00+09:00",
			MeetingPlace:     "池袋駅西口",
			Memo:             "2 回目",
			PricePerPerson:   4000,
			PurchaserName:    "payer",
			ParticipantNames: []string{"member"},
		},
		MaxParticipants:               3,
		UnregisteredParticipantsCount: 2,
	}
	if !reflect.DeepEqual(second, wantSecond) {
		t.Errorf("create_ticket = %+v, want %+v", second, wantSecond)
	}
}

func TestIntegrationMCPUpdateTicketWithEvent(t *testing.T) {
	e := newMCPEnv(t)
	payer := createTestUser(t, e.db, "payer", auth.RoleMember)
	member := createTestUser(t, e.db, "member", auth.RoleMember)
	session := e.connect(t, payer, readWriteScope)
	created := mustCall(t, e.db, payer, newTicketService(e.db).CreateTicketWithEvent, validCreateTicketWithEventRequest("https://example.com/event", payer, member)).Ticket

	type stored struct {
		event  queries.GetEventByIDRow
		ticket queries.GetTicketByIDRow
	}
	load := func() stored {
		t.Helper()
		event, err := e.q.GetEventByID(context.Background(), created.EventId)
		if err != nil {
			t.Fatal(err)
		}
		return stored{event, getTicketRow(t, e.db, created.Id)}
	}
	update := func(args map[string]any) updateTicketWithEventOutput {
		t.Helper()
		args["ticket_id"] = created.Id
		return mustCallTool[updateTicketWithEventOutput](t, session, "update_ticket_with_event", args)
	}

	out := update(map[string]any{
		"event_title":                         "変更後",
		"event_url":                           "https://example.com/updated",
		"event_catchphrase":                   "新しいコピー",
		"event_doors_open_minutes_before":     15,
		"event_entry_deadline_minutes_before": 5,
		"event_expected_duration_minutes":     60,
		"start_at":                            "2026-09-01T18:00:00+09:00",
		"meeting_at":                          "2026-09-01T17:30:00+09:00",
		"meeting_place":                       "駅前",
		"memo":                                "メモ",
		"price_per_person":                    5000,
		"max_participants":                    3,
		"unregistered_participants_count":     1,
		"purchased_by_user_id":                member,
	})
	wantOut := updateTicketWithEventOutput{
		Ticket: mcpTicket{
			EventID:          created.EventId,
			TicketID:         created.Id,
			EventTitle:       "変更後",
			EventURL:         "https://example.com/updated",
			StartAt:          "2026-09-01T18:00:00+09:00",
			MeetingAt:        "2026-09-01T17:30:00+09:00",
			MeetingPlace:     "駅前",
			Memo:             "メモ",
			PricePerPerson:   5000,
			PurchaserName:    "member",
			ParticipantNames: []string{"payer", "member"},
		},
		MaxParticipants:               3,
		UnregisteredParticipantsCount: 1,
	}
	if !reflect.DeepEqual(out, wantOut) {
		t.Errorf("全項目の更新 = %+v, want %+v", out, wantOut)
	}
	full := load()
	if full.event.Catchphrase != "新しいコピー" || full.event.DoorsOpenMinutesBefore.Int32 != 15 || full.event.EntryDeadlineMinutesBefore.Int32 != 5 || full.event.ExpectedDurationMinutes != 60 {
		t.Errorf("event = %+v", full.event)
	}

	session = e.connect(t, member, readWriteScope)
	update(map[string]any{})
	if got := load(); !reflect.DeepEqual(got, full) {
		t.Errorf("省略した項目が変わった: %+v, want %+v", got, full)
	}

	update(map[string]any{
		"event_catchphrase":                   "",
		"event_doors_open_minutes_before":     -1,
		"event_entry_deadline_minutes_before": -1,
		"meeting_at":                          "",
		"meeting_place":                       "",
		"memo":                                "",
	})
	got := load()
	if got.event.Catchphrase != "" || got.event.DoorsOpenMinutesBefore.Valid || got.event.EntryDeadlineMinutesBefore.Valid ||
		got.ticket.MeetingAt.Valid || got.ticket.MeetingPlace != "" || got.ticket.Memo != "" {
		t.Errorf("未設定に戻っていない: %+v", got)
	}
}

func TestIntegrationMCPLinkAndDelete(t *testing.T) {
	e := newMCPEnv(t)
	admin := createTestUser(t, e.db, "admin", auth.RoleAdmin)
	event := createTestEvent(t, e.db, "公演")
	ticket := createTestTicket(t, e.db, event, admin, "2026-08-01T14:00:00+09:00", admin)
	session := e.connect(t, admin, readWriteScope)

	linked := mustCallTool[linkEventSpoilerChannelOutput](t, session, "link_event_spoiler_channel", map[string]any{"event_id": event, "discord_channel": "456"})
	if linked.DiscordChannelURL != e.manager.ChannelURL("456") || linkedChannel(t, e.db, event) != "456" {
		t.Errorf("link_event_spoiler_channel = %+v, 保存された ID = %q", linked, linkedChannel(t, e.db, event))
	}

	mustCallTool[struct{}](t, session, "delete_ticket", map[string]any{"ticket_id": ticket})
	mustCallTool[struct{}](t, session, "delete_event", map[string]any{"event_id": event})
	if tickets, events := countRows(t, e.db, "tickets"), countRows(t, e.db, "events"); tickets != 0 || events != 0 {
		t.Errorf("ticket %d 件、event %d 件が残っている", tickets, events)
	}
}
