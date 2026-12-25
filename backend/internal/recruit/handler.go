// Package recruit は Discord の /joinus コマンドと「参加」ボタンを処理する。
package recruit

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aruma256/nazobu/backend/internal/discord"
	"github.com/aruma256/nazobu/backend/internal/gen/queries"
	"github.com/aruma256/nazobu/backend/internal/id"
	"github.com/aruma256/nazobu/backend/internal/logging"
)

const (
	commandName     = "joinus"
	titleOptionName = "公演名"
	titleMaxRunes   = 200

	joinButtonLabel    = "参加"
	joinCustomIDPrefix = "recruit:join:"

	maxBodyBytes = 1 << 20
	// Discord は 3 秒以内の応答を求めるため、間に合わなくなる前に打ち切って本人へ失敗を伝える。
	handleTimeout = 2 * time.Second

	failureMessage = "うまく処理できませんでした。少し待ってからもう一度試してください。"
)

// Command は Discord に登録する /joinus の定義。
var Command = discord.StringCommand{
	Name:              commandName,
	Description:       "一緒に行く人を募集する",
	OptionName:        titleOptionName,
	OptionDescription: "公演名（日時や URL を添えても OK）",
	OptionMaxLength:   titleMaxRunes,
}

var errRecruitmentNotFound = errors.New("募集が存在しない")

type Handler struct {
	db        *sql.DB
	q         *queries.Queries
	publicKey ed25519.PublicKey
}

func NewHandler(db *sql.DB, publicKey ed25519.PublicKey) *Handler {
	return &Handler{db: db, q: queries.New(db), publicKey: publicKey}
}

// ServeHTTP は Discord の Interactions Endpoint。Discord は登録時と登録後の抜き打ちで
// 不正な署名も送ってくるため、検証に失敗したら必ず 401 を返す。
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		http.Error(w, "リクエストの読み込みに失敗", http.StatusBadRequest)
		return
	}
	if !discord.VerifyInteraction(h.publicKey, r.Header, body) {
		http.Error(w, "署名が不正", http.StatusUnauthorized)
		return
	}
	var interaction discord.Interaction
	if err := json.Unmarshal(body, &interaction); err != nil {
		http.Error(w, "JSON の解析に失敗", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), handleTimeout)
	defer cancel()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(h.respond(ctx, interaction))
}

func (h *Handler) respond(ctx context.Context, interaction discord.Interaction) discord.InteractionResponse {
	subject := interaction.Member.User.ID
	switch interaction.Type {
	case discord.InteractionTypePing:
		return discord.PongResponse()
	case discord.InteractionTypeApplicationCommand:
		if interaction.Data.Name == commandName && subject != "" {
			return h.create(ctx, subject, interaction.Data.StringOption(titleOptionName))
		}
	case discord.InteractionTypeMessageComponent:
		recruitmentID, ok := strings.CutPrefix(interaction.Data.CustomID, joinCustomIDPrefix)
		if ok && subject != "" {
			return h.toggle(ctx, recruitmentID, subject)
		}
	}
	return discord.EphemeralMessage("この操作には対応していません。")
}

func (h *Handler) create(ctx context.Context, subject, rawTitle string) discord.InteractionResponse {
	// 改行や連続する空白でカードの形が崩れないよう 1 行にまとめる。
	title := strings.Join(strings.Fields(rawTitle), " ")
	if title == "" {
		return discord.EphemeralMessage("公演名を入力してください。")
	}
	if utf8.RuneCountInString(title) > titleMaxRunes {
		return discord.EphemeralMessage(fmt.Sprintf("公演名は%d文字以内で入力してください。", titleMaxRunes))
	}

	recruitmentID := id.New()
	if err := h.q.CreateRecruitment(ctx, queries.CreateRecruitmentParams{
		ID: recruitmentID, Title: title, CreatedBySubject: subject,
	}); err != nil {
		slog.ErrorContext(ctx, "operation failed", "operation", "CreateRecruitment")
		return discord.EphemeralMessage(failureMessage)
	}
	slog.InfoContext(ctx, "recruitment created", logging.ID("recruitment_id", recruitmentID))
	return discord.NewMessageWithButton(formatCard(title, subject, nil), joinButtonLabel, joinCustomIDPrefix+recruitmentID)
}

func (h *Handler) toggle(ctx context.Context, recruitmentID, subject string) discord.InteractionResponse {
	recruitment, participants, err := h.toggleParticipant(ctx, recruitmentID, subject)
	if errors.Is(err, errRecruitmentNotFound) {
		return discord.EphemeralMessage("この募集は見つかりませんでした。")
	}
	if err != nil {
		slog.ErrorContext(ctx, "operation failed", "operation", "ToggleRecruitmentParticipant", logging.ID("recruitment_id", recruitmentID))
		return discord.EphemeralMessage(failureMessage)
	}
	slog.InfoContext(ctx, "recruitment participation changed",
		logging.ID("recruitment_id", recruitmentID),
		"joined", slices.Contains(participants, subject),
		"participants_count", len(participants),
	)
	return discord.UpdateMessageWithButton(
		formatCard(recruitment.Title, recruitment.CreatedBySubject, participants),
		joinButtonLabel, joinCustomIDPrefix+recruitmentID,
	)
}

// toggleParticipant は未参加なら参加、参加済みなら取り消しにして、変更後の参加者を参加順で返す。
// 同時に押されても一覧が欠けないよう、募集の行ロックで直列化する。
func (h *Handler) toggleParticipant(ctx context.Context, recruitmentID, subject string) (queries.GetRecruitmentForUpdateRow, []string, error) {
	var none queries.GetRecruitmentForUpdateRow
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return none, nil, err
	}
	defer func() { _ = tx.Rollback() }()
	q := h.q.WithTx(tx)

	recruitment, err := q.GetRecruitmentForUpdate(ctx, recruitmentID)
	if errors.Is(err, sql.ErrNoRows) {
		return none, nil, errRecruitmentNotFound
	}
	if err != nil {
		return none, nil, err
	}
	participants, err := q.ListRecruitmentParticipantSubjects(ctx, recruitmentID)
	if err != nil {
		return none, nil, err
	}
	if i := slices.Index(participants, subject); i >= 0 {
		err = q.DeleteRecruitmentParticipant(ctx, queries.DeleteRecruitmentParticipantParams{
			RecruitmentID: recruitmentID, Subject: subject,
		})
		participants = slices.Delete(participants, i, i+1)
	} else {
		err = q.CreateRecruitmentParticipant(ctx, queries.CreateRecruitmentParticipantParams{
			RecruitmentID: recruitmentID, Subject: subject,
		})
		participants = append(participants, subject)
	}
	if err != nil {
		return none, nil, err
	}
	if err := tx.Commit(); err != nil {
		return none, nil, err
	}
	return recruitment, participants, nil
}
