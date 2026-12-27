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
	"sync"
	"time"
	"unicode/utf8"

	"github.com/aruma256/nazobu/backend/internal/discord"
	"github.com/aruma256/nazobu/backend/internal/gen/queries"
	"github.com/aruma256/nazobu/backend/internal/id"
	"github.com/aruma256/nazobu/backend/internal/logging"
)

const (
	commandName           = "joinus"
	messageOptionName     = "メッセージ"
	messageOptionMaxRunes = 500

	joinCustomIDPrefix          = "recruit:join:"
	deleteCustomIDPrefix        = "recruit:delete:"
	confirmDeleteCustomIDPrefix = "recruit:delete-ok:"

	maxBodyBytes = 1 << 20
	// Discord は 3 秒以内の応答を求めるため、間に合わなくなる前に打ち切って本人へ失敗を伝える。
	handleTimeout = 2 * time.Second

	failureMessage  = "うまく処理できませんでした。少し待ってからもう一度試してください。"
	notFoundMessage = "この募集は見つかりませんでした。"
	notOwnerMessage = "削除できるのは募集した人だけです。"
)

var Command = discord.SingleStringOptionCommand{
	Name:              commandName,
	Description:       "一緒に行く人を募集する",
	OptionName:        messageOptionName,
	OptionDescription: "募集カードに載せる内容（公演名、日時、URL など）",
	OptionMaxLength:   messageOptionMaxRunes,
}

var (
	errRecruitmentNotFound = errors.New("募集が存在しない")
	errPostFailed          = errors.New("募集カードの投稿に失敗")
	errNotOwner            = errors.New("募集した本人ではない")
)

type poster interface {
	MessageConfigured(channelID string) bool
	SendMessageWithButtons(ctx context.Context, channelID, content string, buttons ...discord.Button) (messageID string, err error)
	DeleteMessage(ctx context.Context, channelID, messageID string) error
	MessageURL(channelID, messageID string) string
}

type Handler struct {
	// SQLite のロック待ちは順番待ちではなく、間隔を空けた再試行になる。
	// 参加が集中すると待ちが handleTimeout を超えるため、先に並ばせる。
	writeTurn sync.Mutex
	db        *sql.DB
	q         *queries.Queries
	publicKey ed25519.PublicKey
	poster    poster
	channelID string
}

func NewHandler(db *sql.DB, publicKey ed25519.PublicKey, poster poster, channelID string) *Handler {
	return &Handler{db: db, q: queries.New(db), publicKey: publicKey, poster: poster, channelID: channelID}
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
			return h.create(ctx, subject, interaction.Data.StringOption(messageOptionName))
		}
	case discord.InteractionTypeMessageComponent:
		if subject == "" {
			break
		}
		customID := interaction.Data.CustomID
		if recruitmentID, ok := strings.CutPrefix(customID, joinCustomIDPrefix); ok {
			return h.toggle(ctx, recruitmentID, subject)
		}
		if recruitmentID, ok := strings.CutPrefix(customID, deleteCustomIDPrefix); ok {
			return h.askDelete(ctx, recruitmentID, subject, interaction.ChannelID, interaction.Message.ID)
		}
		if target, ok := strings.CutPrefix(customID, confirmDeleteCustomIDPrefix); ok {
			if parts := strings.Split(target, ":"); len(parts) == 3 {
				return h.delete(ctx, parts[0], subject, parts[1], parts[2])
			}
		}
	}
	return discord.EphemeralMessage("この操作には対応していません。")
}

func (h *Handler) create(ctx context.Context, subject, rawMessage string) discord.InteractionResponse {
	message := strings.TrimSpace(rawMessage)
	if message == "" {
		return discord.EphemeralMessage("メッセージを入力してください。")
	}
	if utf8.RuneCountInString(message) > messageOptionMaxRunes {
		return discord.EphemeralMessage(fmt.Sprintf("メッセージは%d文字以内で入力してください。", messageOptionMaxRunes))
	}
	if !h.poster.MessageConfigured(h.channelID) {
		return discord.EphemeralMessage("募集の投稿先チャンネルが設定されていません。")
	}

	recruitmentID := id.New()
	messageID, err := h.createAndPost(ctx, recruitmentID, subject, message)
	if errors.Is(err, errPostFailed) {
		slog.ErrorContext(ctx, "operation failed", "operation", "CreateRecruitment", "stage", "post_message")
		return discord.EphemeralMessage("募集チャンネルに投稿できませんでした。bot の権限を確認してください。")
	}
	if err != nil {
		slog.ErrorContext(ctx, "operation failed", "operation", "CreateRecruitment", "stage", "save")
		return discord.EphemeralMessage(failureMessage)
	}
	slog.InfoContext(ctx, "recruitment created", logging.ID("recruitment_id", recruitmentID))
	return discord.EphemeralMessage("募集を投稿しました: " + h.poster.MessageURL(h.channelID, messageID))
}

func (h *Handler) commitAfterDiscord(ctx context.Context, save func(q *queries.Queries) error, callDiscord func() error) error {
	h.writeTurn.Lock()
	defer h.writeTurn.Unlock()
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := save(h.q.WithTx(tx)); err != nil {
		return err
	}
	if err := callDiscord(); err != nil {
		return err
	}
	return tx.Commit()
}

func (h *Handler) createAndPost(ctx context.Context, recruitmentID, subject, message string) (string, error) {
	var messageID string
	err := h.commitAfterDiscord(ctx, func(q *queries.Queries) error {
		return q.CreateRecruitment(ctx, queries.CreateRecruitmentParams{
			ID: recruitmentID, Message: message, CreatedBySubject: subject,
			Now: time.Now(),
		})
	}, func() error {
		var err error
		messageID, err = h.poster.SendMessageWithButtons(ctx, h.channelID, formatCard(message, subject, nil), cardButtons(recruitmentID)...)
		if err != nil {
			return fmt.Errorf("%w: %w", errPostFailed, err)
		}
		return nil
	})
	return messageID, err
}

func (h *Handler) toggle(ctx context.Context, recruitmentID, subject string) discord.InteractionResponse {
	recruitment, participants, err := h.toggleParticipant(ctx, recruitmentID, subject)
	if errors.Is(err, errRecruitmentNotFound) {
		return discord.EphemeralMessage(notFoundMessage)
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
	return discord.UpdateMessage(
		formatCard(recruitment.Message, recruitment.CreatedBySubject, participants),
		cardButtons(recruitmentID)...,
	)
}

func (h *Handler) toggleParticipant(ctx context.Context, recruitmentID, subject string) (queries.GetRecruitmentRow, []string, error) {
	var none queries.GetRecruitmentRow
	h.writeTurn.Lock()
	defer h.writeTurn.Unlock()
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return none, nil, err
	}
	defer func() { _ = tx.Rollback() }()
	q := h.q.WithTx(tx)

	recruitment, err := q.GetRecruitment(ctx, recruitmentID)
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
			Now: time.Now(),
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

func cardButtons(recruitmentID string) []discord.Button {
	return []discord.Button{
		{Style: discord.ButtonStylePrimary, Label: "参加", CustomID: joinCustomIDPrefix + recruitmentID},
		{Style: discord.ButtonStyleSecondary, Label: "削除", CustomID: deleteCustomIDPrefix + recruitmentID},
	}
}

// 確認側のボタンからは元のカードが分からないため、カードの場所を custom_id に載せる。
func (h *Handler) askDelete(ctx context.Context, recruitmentID, subject, channelID, messageID string) discord.InteractionResponse {
	createdBy, err := h.q.GetRecruitmentCreatedBySubject(ctx, recruitmentID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return discord.EphemeralMessage(notFoundMessage)
	case err != nil:
		slog.ErrorContext(ctx, "operation failed", "operation", "DeleteRecruitment", "stage", "lookup", logging.ID("recruitment_id", recruitmentID))
		return discord.EphemeralMessage(failureMessage)
	case createdBy != subject:
		return discord.EphemeralMessage(notOwnerMessage)
	}
	return discord.EphemeralMessage("この募集を削除しますか？参加者の一覧も消えます。", discord.Button{
		Style:    discord.ButtonStyleDanger,
		Label:    "削除する",
		CustomID: confirmDeleteCustomIDPrefix + strings.Join([]string{recruitmentID, channelID, messageID}, ":"),
	})
}

func (h *Handler) delete(ctx context.Context, recruitmentID, subject, channelID, messageID string) discord.InteractionResponse {
	err := h.deleteWithCard(ctx, recruitmentID, subject, channelID, messageID)
	switch {
	case errors.Is(err, errRecruitmentNotFound):
		return discord.UpdateMessage(notFoundMessage)
	case errors.Is(err, errNotOwner):
		return discord.EphemeralMessage(notOwnerMessage)
	case err != nil:
		slog.ErrorContext(ctx, "operation failed", "operation", "DeleteRecruitment", "stage", "delete", logging.ID("recruitment_id", recruitmentID))
		return discord.EphemeralMessage(failureMessage)
	}
	slog.InfoContext(ctx, "recruitment deleted", logging.ID("recruitment_id", recruitmentID))
	return discord.UpdateMessage("募集を削除しました。")
}

func (h *Handler) deleteWithCard(ctx context.Context, recruitmentID, subject, channelID, messageID string) error {
	return h.commitAfterDiscord(ctx, func(q *queries.Queries) error {
		recruitment, err := q.GetRecruitment(ctx, recruitmentID)
		if errors.Is(err, sql.ErrNoRows) {
			return errRecruitmentNotFound
		}
		if err != nil {
			return err
		}
		if recruitment.CreatedBySubject != subject {
			return errNotOwner
		}
		if err := q.DeleteRecruitmentParticipants(ctx, recruitmentID); err != nil {
			return err
		}
		return q.DeleteRecruitment(ctx, recruitmentID)
	}, func() error {
		return h.poster.DeleteMessage(ctx, channelID, messageID)
	})
}
