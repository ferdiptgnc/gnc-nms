package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
)

// Webhook POSTs the message as JSON. When Secret is set the body is signed:
// X-GNC-Signature: sha256=<hex HMAC-SHA256(secret, body)>.
type Webhook struct {
	URL    string `json:"url"`
	Secret string `json:"secret,omitempty"`
}

// Send implements Channel.
func (w Webhook) Send(ctx context.Context, m Message) error {
	body, err := json.Marshal(m)
	if err != nil {
		return err
	}
	h := map[string]string{"Content-Type": "application/json", "User-Agent": "GNC-NMS-Webhook/1"}
	if w.Secret != "" {
		mac := hmac.New(sha256.New, []byte(w.Secret))
		mac.Write(body)
		h["X-GNC-Signature"] = "sha256=" + hex.EncodeToString(mac.Sum(nil))
	}
	if err := do(ctx, http.MethodPost, w.URL, h, body); err != nil {
		return fmt.Errorf("webhook: %w", err)
	}
	return nil
}
