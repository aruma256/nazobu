package discord

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Discord Interactions の種別。
// https://docs.discord.com/developers/interactions/receiving-and-responding
const (
	InteractionTypePing               = 1
	InteractionTypeApplicationCommand = 2
	InteractionTypeMessageComponent   = 3

	callbackTypePong          = 1
	callbackTypeNewMessage    = 4
	callbackTypeUpdateMessage = 7

	messageFlagEphemeral = 1 << 6

	componentTypeActionRow = 1
	componentTypeButton    = 2

	ButtonStylePrimary   = 1
	ButtonStyleSecondary = 2
	ButtonStyleDanger    = 4

	commandTypeChatInput    = 1
	commandOptionTypeString = 3
)

type Interaction struct {
	Type      int               `json:"type"`
	Data      InteractionData   `json:"data"`
	Member    InteractionMember `json:"member"`
	ChannelID string            `json:"channel_id"`
	// Message はボタン押下のとき、そのボタンが付いていたメッセージ。
	Message InteractionMessage `json:"message"`
}

type InteractionMessage struct {
	ID string `json:"id"`
}

type InteractionData struct {
	// Name と Options はスラッシュコマンド、CustomID はボタン押下のときに入る。
	Name     string              `json:"name"`
	Options  []InteractionOption `json:"options"`
	CustomID string              `json:"custom_id"`
}

type InteractionOption struct {
	Name string `json:"name"`
	// Value の型はオプションの種別で変わる（文字列オプションなら string）。
	Value any `json:"value"`
}

type InteractionMember struct {
	User InteractionUser `json:"user"`
}

type InteractionUser struct {
	ID string `json:"id"`
}

// StringOption は name の文字列オプションの値を返す。無ければ空文字。
func (d InteractionData) StringOption(name string) string {
	for _, option := range d.Options {
		if option.Name == name {
			value, _ := option.Value.(string)
			return value
		}
	}
	return ""
}

type InteractionResponse struct {
	Type int                      `json:"type"`
	Data *interactionResponseData `json:"data,omitempty"`
}

type interactionResponseData struct {
	Content         string          `json:"content"`
	Flags           int             `json:"flags,omitempty"`
	AllowedMentions allowedMentions `json:"allowed_mentions"`
	// Components を空配列で返すと、書き換え時に元のボタンが消える（省略すると残る）。
	Components []actionRow `json:"components"`
}

type actionRow struct {
	Type       int      `json:"type"`
	Components []button `json:"components"`
}

type button struct {
	Type     int    `json:"type"`
	Style    int    `json:"style"`
	Label    string `json:"label"`
	CustomID string `json:"custom_id"`
}

// Button は押すと CustomID が Interactions Endpoint に届くボタン。
type Button struct {
	Style    int
	Label    string
	CustomID string
}

func PongResponse() InteractionResponse {
	return InteractionResponse{Type: callbackTypePong}
}

// UpdateMessage はボタンが付いていた元のメッセージを、ボタンごと書き換える応答。
func UpdateMessage(content string, buttons ...Button) InteractionResponse {
	return InteractionResponse{Type: callbackTypeUpdateMessage, Data: &interactionResponseData{
		Content:         content,
		AllowedMentions: suppressMentions(),
		Components:      buttonRow(buttons),
	}}
}

// EphemeralMessage は操作した本人にだけ見えるメッセージを返す応答。
func EphemeralMessage(content string, buttons ...Button) InteractionResponse {
	return InteractionResponse{Type: callbackTypeNewMessage, Data: &interactionResponseData{
		Content:         content,
		Flags:           messageFlagEphemeral,
		AllowedMentions: suppressMentions(),
		Components:      buttonRow(buttons),
	}}
}

// buttonRow はボタンを横 1 列に並べる。ボタンが無ければ空配列を返す。
func buttonRow(buttons []Button) []actionRow {
	if len(buttons) == 0 {
		return []actionRow{}
	}
	row := actionRow{Type: componentTypeActionRow}
	for _, b := range buttons {
		row.Components = append(row.Components, button{
			Type: componentTypeButton, Style: b.Style, Label: b.Label, CustomID: b.CustomID,
		})
	}
	return []actionRow{row}
}

// suppressMentions はメンションを名前として表示するだけで、誰にも通知しない指定。
func suppressMentions() allowedMentions {
	return allowedMentions{Parse: []string{}, Users: []string{}}
}

// ParsePublicKey は Developer Portal の Public Key（hex）を解析する。
func ParsePublicKey(raw string) (ed25519.PublicKey, error) {
	key, err := hex.DecodeString(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("Discord public key の解析に失敗: %w", err)
	}
	if len(key) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("Discord public key の長さが不正: %d bytes", len(key))
	}
	return key, nil
}

// VerifyInteraction は Discord の署名を検証する。body は受信したままのバイト列を渡すこと。
func VerifyInteraction(publicKey ed25519.PublicKey, header http.Header, body []byte) bool {
	timestamp := header.Get("X-Signature-Timestamp")
	signature, err := hex.DecodeString(header.Get("X-Signature-Ed25519"))
	if err != nil || timestamp == "" || len(signature) != ed25519.SignatureSize {
		return false
	}
	return ed25519.Verify(publicKey, append([]byte(timestamp), body...), signature)
}

// StringCommand は必須の文字列オプションを 1 つ取るスラッシュコマンドの定義。
type StringCommand struct {
	Name              string
	Description       string
	OptionName        string
	OptionDescription string
	OptionMaxLength   int
}

type createCommandRequest struct {
	Name        string                 `json:"name"`
	Type        int                    `json:"type"`
	Description string                 `json:"description"`
	Options     []commandOptionRequest `json:"options"`
}

type commandOptionRequest struct {
	Type        int    `json:"type"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Required    bool   `json:"required"`
	MaxLength   int    `json:"max_length"`
}

// RegisterGuildCommand は設定済みサーバーにスラッシュコマンドを登録する。
// 同名のコマンドは上書きされ、他のコマンドには影響しない。
func (c *Client) RegisterGuildCommand(ctx context.Context, applicationID string, command StringCommand) error {
	applicationID = strings.TrimSpace(applicationID)
	if c == nil || c.botToken == "" || c.guildID == "" || applicationID == "" {
		return fmt.Errorf("Discord コマンド登録の設定が未完了")
	}
	path := "/applications/" + url.PathEscape(applicationID) + "/guilds/" + url.PathEscape(c.guildID) + "/commands"
	return c.doJSON(ctx, http.MethodPost, path, createCommandRequest{
		Name:        command.Name,
		Type:        commandTypeChatInput,
		Description: command.Description,
		Options: []commandOptionRequest{{
			Type:        commandOptionTypeString,
			Name:        command.OptionName,
			Description: command.OptionDescription,
			Required:    true,
			MaxLength:   command.OptionMaxLength,
		}},
	}, nil)
}
