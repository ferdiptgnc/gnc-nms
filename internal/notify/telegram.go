package notify

import (
	"context"
	"fmt"
	"strings"
)

// Telegram sends through the Bot API. Text is sent without parse_mode so
// device-supplied strings can never inject markup.
type Telegram struct {
	BotToken string `json:"bot_token"`
	ChatID   string `json:"chat_id"`
	BaseURL  string `json:"base_url,omitempty"` // default https://api.telegram.org
}

// Send implements Channel.
func (t Telegram) Send(ctx context.Context, m Message) error {
	base := strings.TrimRight(t.BaseURL, "/")
	if base == "" {
		base = "https://api.telegram.org"
	}
	err := postJSON(ctx, base+"/bot"+t.BotToken+"/sendMessage", nil, map[string]any{
		"chat_id":                  t.ChatID,
		"text":                     m.Text(),
		"disable_web_page_preview": true,
	}, t.BotToken)
	if err != nil {
		return fmt.Errorf("telegram: %w", err)
	}
	return nil
}
