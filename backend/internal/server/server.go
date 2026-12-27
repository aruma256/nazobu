package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"connectrpc.com/connect"
	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/aruma256/nazobu/backend/internal/auth"
	"github.com/aruma256/nazobu/backend/internal/backup"
	"github.com/aruma256/nazobu/backend/internal/config"
	"github.com/aruma256/nazobu/backend/internal/discord"
	"github.com/aruma256/nazobu/backend/internal/gen/nazobu/v1/nazobuv1connect"
	"github.com/aruma256/nazobu/backend/internal/gen/queries"
	"github.com/aruma256/nazobu/backend/internal/oauth"
	"github.com/aruma256/nazobu/backend/internal/recruit"
	"github.com/aruma256/nazobu/backend/internal/reminder"
)

const (
	externalHTTPTimeout = 15 * time.Second

	maxDecompressedRPCMessageBytes = 64 << 10
	maxWireRequestBodyBytes        = 1 << 20
)

type Server struct {
	cfg                    config.Config
	db                     *sql.DB
	discordOAuth           *oauth2.Config
	discordIDTokenVerifier *oidc.IDTokenVerifier
	httpClient             *http.Client
}

func Run(ctx context.Context, cfg config.Config, dbc *sql.DB) error {
	httpClient := &http.Client{Timeout: externalHTTPTimeout}
	provider, err := auth.NewDiscordProvider(ctx, httpClient)
	if err != nil {
		return fmt.Errorf("discord OIDC discovery: %w", err)
	}
	srv := &Server{
		cfg: cfg,
		db:  dbc,
		discordOAuth: auth.DiscordOAuthConfig(
			provider,
			cfg.Discord.ClientID,
			cfg.Discord.ClientSecret,
			cfg.Discord.RedirectURL,
		),
		discordIDTokenVerifier: auth.DiscordIDTokenVerifier(provider, cfg.Discord.ClientID),
		httpClient:             httpClient,
	}

	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprintln(w, "ok")
	})

	mux.HandleFunc("GET /auth/discord/login", srv.handleDiscordLogin)
	mux.HandleFunc("GET /auth/discord/callback", srv.handleDiscordCallback)
	mux.HandleFunc("POST /auth/logout", srv.handleLogout)

	userService := newUserService(dbc)
	myPageService := newMyPageService(dbc)
	discordClient := discord.NewClient(
		srv.httpClient,
		cfg.Discord.BotToken,
		cfg.Discord.GuildID,
		cfg.Discord.SpoilerCategoryID,
	)
	eventService := &eventService{db: dbc, q: queries.New(dbc), spoilerChannelManager: discordClient}
	ticketService := newTicketServiceWithDiscord(dbc, discordClient)
	registerRPCHandlers(mux, userService, myPageService, eventService, ticketService)

	oauthSrv := oauth.NewServer(dbc, srv.httpClient, cfg.FrontendURL, cfg.CookieSecure)
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", oauthSrv.HandleAuthorizationServerMetadata)
	mux.HandleFunc("GET /.well-known/oauth-protected-resource", oauthSrv.HandleProtectedResourceMetadata)
	// MCP パス付きの variant（RFC 9728 のパスサフィックス探索に対応）。
	mux.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", oauthSrv.HandleProtectedResourceMetadata)
	mux.HandleFunc("GET /oauth/authorize", oauthSrv.HandleAuthorizeGet)
	mux.HandleFunc("POST /oauth/authorize", oauthSrv.HandleAuthorizePost)
	mux.HandleFunc("POST /oauth/token", oauthSrv.HandleToken)
	mux.Handle("/mcp", oauthSrv.RequireBearer(newMCPHandler(myPageService, ticketService, eventService, userService)))

	if cfg.Discord.PublicKey == "" {
		slog.InfoContext(ctx, "discord interactions disabled", "reason", "not_configured")
	} else if publicKey, err := discord.ParsePublicKey(cfg.Discord.PublicKey); err != nil {
		slog.ErrorContext(ctx, "discord interactions disabled", "reason", "invalid_public_key")
	} else {
		mux.Handle("POST /discord/interactions", recruit.NewHandler(dbc, publicKey, discordClient, cfg.Discord.RecruitChannelID))
	}

	httpSrv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           newRootHandler(mux),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if discordClient.MessageConfigured(cfg.Discord.ReminderChannelID) {
		go reminder.NewWorker(dbc, discordClient, cfg.Discord.ReminderChannelID, cfg.FrontendURL).Run(ctx)
		slog.InfoContext(ctx, "reminder worker started")
	} else {
		slog.InfoContext(ctx, "reminder worker disabled", "reason", "not_configured")
	}

	if cfg.BackupDir != "" {
		go backup.NewStore(dbc, cfg.BackupDir).RunDaily(ctx)
		slog.InfoContext(ctx, "backup worker started")
	} else {
		slog.InfoContext(ctx, "backup worker disabled", "reason", "not_configured")
	}

	errCh := make(chan error, 1)
	go func() {
		slog.InfoContext(ctx, "server starting")
		errCh <- httpSrv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		slog.InfoContext(ctx, "server stopping")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return httpSrv.Shutdown(shutdownCtx)
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// connect は既定で gzip を受け付け、サイズは無制限。セッションの確認は展開の後（各メソッド内）なので、
// 上限が無いと未ログインの小さなリクエストでメモリを使い切れてしまう。
func registerRPCHandlers(
	mux *http.ServeMux,
	users nazobuv1connect.UserServiceHandler,
	mypage nazobuv1connect.MyPageServiceHandler,
	events nazobuv1connect.EventServiceHandler,
	tickets nazobuv1connect.TicketServiceHandler,
) {
	readLimit := connect.WithReadMaxBytes(maxDecompressedRPCMessageBytes)
	mux.Handle(nazobuv1connect.NewUserServiceHandler(users, readLimit))
	mux.Handle(nazobuv1connect.NewMyPageServiceHandler(mypage, readLimit))
	mux.Handle(nazobuv1connect.NewEventServiceHandler(events, readLimit))
	mux.Handle(nazobuv1connect.NewTicketServiceHandler(tickets, readLimit))
}

// MaxBytesHandler はリクエストを複製して渡すので、内側に置くと mux が書き込む r.Pattern を
// アクセスログから読めなくなる。必ず withAccessLog の外側に置く。
func newRootHandler(mux *http.ServeMux) http.Handler {
	return http.MaxBytesHandler(withAccessLog(mux), maxWireRequestBodyBytes)
}
