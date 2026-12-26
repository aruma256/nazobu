package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/aruma256/nazobu/backend/internal/auth"
	nazobuv1 "github.com/aruma256/nazobu/backend/internal/gen/nazobu/v1"
	"github.com/aruma256/nazobu/backend/internal/testdb"
)

func TestEveryRPCRequiresSession(t *testing.T) {
	mux := http.NewServeMux()
	registerRPCHandlers(mux, newUserService(nil), newMyPageService(nil), newEventService(nil), newTicketService(nil))
	ts := httptest.NewServer(mux)
	defer ts.Close()

	var procedures []string
	protoregistry.GlobalFiles.RangeFilesByPackage(nazobuv1.File_nazobu_v1_user_proto.Package(), func(file protoreflect.FileDescriptor) bool {
		for i := range file.Services().Len() {
			service := file.Services().Get(i)
			for j := range service.Methods().Len() {
				procedures = append(procedures, "/"+string(service.FullName())+"/"+string(service.Methods().Get(j).Name()))
			}
		}
		return true
	})
	if len(procedures) == 0 {
		t.Fatal("RPC が見つからない")
	}
	for _, procedure := range procedures {
		t.Run(procedure, func(t *testing.T) {
			if got := postRPC(t, ts, procedure, "", nil); got != connect.CodeUnauthenticated.String() {
				t.Errorf("code = %q, want %q", got, connect.CodeUnauthenticated)
			}
		})
	}
}

func TestIntegrationLookupSessionUser(t *testing.T) {
	db := testdb.OpenTruncated(t)
	ctx := context.Background()
	userID := createTestUser(t, db, "user", auth.RoleMember)
	token, err := auth.CreateSession(ctx, db, userID)
	if err != nil {
		t.Fatal(err)
	}
	cookie := func(token string) http.Header {
		return http.Header{"Cookie": {"other=1; " + auth.SessionCookieName + "=" + token}}
	}

	user, err := lookupSessionUser(ctx, db, cookie(token))
	if err != nil || user.ID != userID {
		t.Fatalf("user = %+v, err = %v, want %s", user, err, userID)
	}

	bearerUser := &auth.User{ID: "bearer-user"}
	user, err = lookupSessionUser(auth.WithUser(ctx, bearerUser), db, http.Header{})
	if err != nil || user != bearerUser {
		t.Errorf("Bearer 認証済みの user = %+v, err = %v", user, err)
	}

	_, err = lookupSessionUser(ctx, db, cookie("unknown"))
	assertConnectCode(t, err, connect.CodeUnauthenticated)

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = lookupSessionUser(ctx, db, cookie(token))
	assertConnectCode(t, err, connect.CodeInternal)
}
