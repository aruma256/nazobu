package discord

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

type allowedMentions struct {
	// Parse を空配列にすることで @everyone / @here / ロールメンションを許可しない。
	Parse []string `json:"parse"`
	Users []string `json:"users"`
}

type createMessageRequest struct {
	Content         string          `json:"content"`
	AllowedMentions allowedMentions `json:"allowed_mentions"`
	Components      []actionRow     `json:"components,omitempty"`
}

type messageResponse struct {
	ID string `json:"id"`
}

// MessageConfigured は Bot 認証と投稿先チャンネルの設定が揃っているかを返す。
func (c *Client) MessageConfigured(channelID string) bool {
	return c != nil && c.botToken != "" && strings.TrimSpace(channelID) != ""
}

// SendMessage は bot として channelID へ投稿する。実際に通知されるのは mentionUserIDs だけ。
func (c *Client) SendMessage(ctx context.Context, channelID, content string, mentionUserIDs []string) error {
	_, err := c.createMessage(ctx, channelID, createMessageRequest{
		Content: content,
		AllowedMentions: allowedMentions{
			Parse: []string{},
			Users: append([]string{}, mentionUserIDs...),
		},
	})
	return err
}

// SendMessageWithButtons は bot としてボタン付きのメッセージを投稿し、メッセージ ID を返す。
// メンションは名前として表示するだけで、誰にも通知しない。
func (c *Client) SendMessageWithButtons(ctx context.Context, channelID, content string, buttons ...Button) (string, error) {
	return c.createMessage(ctx, channelID, createMessageRequest{
		Content:         content,
		AllowedMentions: suppressMentions(),
		Components:      buttonRow(buttons),
	})
}

func (c *Client) createMessage(ctx context.Context, channelID string, payload createMessageRequest) (string, error) {
	channelID = strings.TrimSpace(channelID)
	if !c.MessageConfigured(channelID) {
		return "", fmt.Errorf("Discord bot メッセージ投稿設定が未完了")
	}
	var created messageResponse
	path := "/channels/" + url.PathEscape(channelID) + "/messages"
	if err := c.doJSON(ctx, http.MethodPost, path, payload, &created); err != nil {
		return "", err
	}
	if created.ID == "" {
		return "", fmt.Errorf("Discord のメッセージ作成応答に id が無い")
	}
	return created.ID, nil
}

// DeleteMessage は bot 自身が投稿したメッセージを削除する。既に無ければ成功として扱う。
func (c *Client) DeleteMessage(ctx context.Context, channelID, messageID string) error {
	path := "/channels/" + url.PathEscape(channelID) + "/messages/" + url.PathEscape(messageID)
	err := c.doJSON(ctx, http.MethodDelete, path, nil, nil)
	if apiErr, ok := errors.AsType[*apiError](err); ok && apiErr.statusCode == http.StatusNotFound {
		return nil
	}
	return err
}

// MessageURL は設定済みサーバーのメッセージへのリンクを返す。
func (c *Client) MessageURL(channelID, messageID string) string {
	return "https://discord.com/channels/" + url.PathEscape(c.guildID) + "/" +
		url.PathEscape(strings.TrimSpace(channelID)) + "/" + url.PathEscape(messageID)
}
