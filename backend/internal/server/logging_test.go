package server

import (
	"context"
	"errors"
	"strings"
	"testing"

	"connectrpc.com/connect"

	"github.com/aruma256/nazobu/backend/internal/auth"
	"github.com/aruma256/nazobu/backend/internal/testdb"
)

func TestRPCFailureLogPrivacy(t *testing.T) {
	output := captureLogs(t)
	for _, code := range []connect.Code{connect.CodeInternal, connect.CodeUnavailable, connect.CodeDeadlineExceeded} {
		output.Reset()
		var err error = connect.NewError(code, errors.New("alice@example.com token=secret https://example.com/private"))
		logRPCFailure(context.Background(), "CreateEvent", &err)
		if strings.Contains(output.String(), "alice") || strings.Contains(output.String(), "secret") || strings.Contains(output.String(), "example.com") {
			t.Fatal("error text leaked")
		}
		record := decodeLog(t, output)
		if record["operation"] != "CreateEvent" || record["code"] != code.String() || record["level"] != "ERROR" {
			t.Fatalf("unexpected record: %v", record)
		}
	}
	output.Reset()
	for _, err := range []error{nil, connect.NewError(connect.CodeInvalidArgument, errors.New("private input")), connect.NewError(connect.CodePermissionDenied, errors.New("private input"))} {
		logRPCFailure(context.Background(), "CreateEvent", &err)
	}
	if output.Len() != 0 {
		t.Fatal("normal results must not produce failure logs")
	}
}

func TestIntegrationMutationLogs(t *testing.T) {
	db := testdb.OpenTruncated(t)
	userID := createTestUser(t, db, "private-display-name", auth.RoleMember)
	svc := newTicketService(db)
	msg := validCreateTicketRequest(createTestEvent(t, db, "private-event-title"), userID)
	msg.MeetingPlace = "private-meeting-place"
	req := connect.NewRequest(msg)
	setSessionCookie(t, db, req, userID)
	sessionToken := sessionTokenFromHeader(req.Header())
	output := captureLogs(t)

	res, err := svc.CreateTicket(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	record := decodeLog(t, output)
	if record["msg"] != "ticket created" || record["ticket_id"] != res.Msg.Ticket.Id || record["actor_user_id"] != userID {
		t.Fatalf("unexpected log: %v", record)
	}
	if sessionToken == "" || strings.Contains(output.String(), "private-") || strings.Contains(output.String(), sessionToken) {
		t.Fatal("private data leaked")
	}

	output.Reset()
	msg.MaxParticipants = 0
	if _, err := call(t, db, userID, svc.CreateTicket, msg); err == nil {
		t.Fatal("expected validation error")
	}
	if output.Len() != 0 {
		t.Fatal("rejected mutation logged as successful")
	}
}
