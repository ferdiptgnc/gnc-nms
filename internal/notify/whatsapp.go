package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"text/template"
)

// WhatsAppCloud sends through Meta's WhatsApp Cloud API. Free-form text is
// only delivered inside the 24-hour customer-service window; outside it set
// Template to an approved template with one body parameter ({{1}}), which
// receives the whole message text.
type WhatsAppCloud struct {
	Token         string `json:"token"`
	PhoneNumberID string `json:"phone_number_id"`
	To            string `json:"to"`
	Template      string `json:"template,omitempty"`
	Language      string `json:"language,omitempty"` // template language, default "id"
	BaseURL       string `json:"base_url,omitempty"` // default https://graph.facebook.com/v23.0
}

// Send implements Channel.
func (w WhatsAppCloud) Send(ctx context.Context, m Message) error {
	base := strings.TrimRight(w.BaseURL, "/")
	if base == "" {
		base = "https://graph.facebook.com/v23.0"
	}
	payload := map[string]any{
		"messaging_product": "whatsapp",
		"recipient_type":    "individual",
		"to":                w.To,
	}
	if w.Template != "" {
		lang := w.Language
		if lang == "" {
			lang = "id"
		}
		payload["type"] = "template"
		payload["template"] = map[string]any{
			"name":     w.Template,
			"language": map[string]string{"code": lang},
			"components": []any{map[string]any{
				"type":       "body",
				"parameters": []any{map[string]string{"type": "text", "text": m.Text()}},
			}},
		}
	} else {
		payload["type"] = "text"
		payload["text"] = map[string]any{"body": m.Text(), "preview_url": false}
	}
	err := postJSON(ctx, base+"/"+url.PathEscape(w.PhoneNumberID)+"/messages",
		map[string]string{"Authorization": "Bearer " + w.Token}, payload, w.Token)
	if err != nil {
		return fmt.Errorf("whatsapp cloud: %w", err)
	}
	return nil
}

// WhatsAppGateway posts to a third-party WhatsApp gateway (common in
// Indonesia) using a body template with {{.Phone}} and {{.Text}}. Values are
// escaped for the body's Content-Type: JSON string content for JSON bodies,
// URL-encoding for form bodies, raw otherwise.
type WhatsAppGateway struct {
	URL          string            `json:"url"`
	Method       string            `json:"method,omitempty"` // default POST
	Headers      map[string]string `json:"headers,omitempty"`
	BodyTemplate string            `json:"body_template"`
	Phone        string            `json:"phone"`
}

func (g WhatsAppGateway) render() (*template.Template, error) {
	return template.New("body").Option("missingkey=error").Parse(g.BodyTemplate)
}

func (g WhatsAppGateway) contentType() string {
	for k, v := range g.Headers {
		if strings.EqualFold(k, "Content-Type") {
			return strings.ToLower(v)
		}
	}
	if strings.HasPrefix(strings.TrimSpace(g.BodyTemplate), "{") {
		return "application/json"
	}
	return "application/x-www-form-urlencoded"
}

// Send implements Channel.
func (g WhatsAppGateway) Send(ctx context.Context, m Message) error {
	tpl, err := g.render()
	if err != nil {
		return fmt.Errorf("whatsapp gateway: template: %w", err)
	}
	ct := g.contentType()
	esc := func(s string) string { return s }
	switch {
	case strings.Contains(ct, "json"):
		esc = func(s string) string {
			b, _ := json.Marshal(s)
			return string(b[1 : len(b)-1])
		}
	case strings.Contains(ct, "x-www-form-urlencoded"):
		esc = url.QueryEscape
	}
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, map[string]string{"Phone": esc(g.Phone), "Text": esc(m.Text())}); err != nil {
		return fmt.Errorf("whatsapp gateway: template: %w", err)
	}
	method := strings.ToUpper(g.Method)
	if method == "" {
		method = http.MethodPost
	}
	h := map[string]string{"Content-Type": ct}
	secrets := []string{}
	for k, v := range g.Headers {
		h[k] = v
		secrets = append(secrets, v)
	}
	if err := do(ctx, method, g.URL, h, buf.Bytes(), secrets...); err != nil {
		return fmt.Errorf("whatsapp gateway: %w", err)
	}
	return nil
}
