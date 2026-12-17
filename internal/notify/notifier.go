// Package notify delivers alert messages to Telegram, WhatsApp, e-mail and
// webhooks. Channels are independent: one slow or broken channel never
// blocks the others.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// SendTimeout bounds each channel's delivery.
var SendTimeout = 10 * time.Second

// Message is one notification. Title and Body are plain text.
type Message struct {
	Title    string    `json:"title"`
	Body     string    `json:"body"`
	Severity string    `json:"severity"` // info | warning | critical
	Resolved bool      `json:"resolved"`
	Kind     string    `json:"kind,omitempty"` // rule kind, e.g. device_down
	Tenant   string    `json:"tenant,omitempty"`
	Device   string    `json:"device,omitempty"`
	IP       string    `json:"ip,omitempty"`
	At       time.Time `json:"at,omitzero"`
}

// Text is the message as one plain-text block.
func (m Message) Text() string {
	if m.Body == "" {
		return m.Title
	}
	return m.Title + "\n" + m.Body
}

// Channel delivers a message.
type Channel interface {
	Send(ctx context.Context, m Message) error
}

// Dispatch sends m to every channel in parallel, each bounded by
// SendTimeout. errs[i] is the result for chans[i] (nil = delivered). It
// returns even if a channel ignores its context.
func Dispatch(ctx context.Context, chans []Channel, m Message) []error {
	errs := make([]error, len(chans))
	done := make(chan struct{}, len(chans))
	for i, ch := range chans {
		go func() {
			defer func() { done <- struct{}{} }()
			cctx, cancel := context.WithTimeout(ctx, SendTimeout)
			defer cancel()
			res := make(chan error, 1)
			go func() { res <- ch.Send(cctx, m) }()
			select {
			case err := <-res:
				errs[i] = err
			case <-cctx.Done():
				errs[i] = fmt.Errorf("timeout setelah %s", SendTimeout)
			}
		}()
	}
	for range chans {
		<-done
	}
	return errs
}

// Build constructs a channel from its stored kind and JSON config.
func Build(kind string, cfg []byte) (Channel, error) {
	var ch Channel
	var err error
	switch kind {
	case "telegram":
		var c Telegram
		err = json.Unmarshal(cfg, &c)
		if err == nil && (c.BotToken == "" || c.ChatID == "") {
			err = errors.New("bot_token dan chat_id wajib diisi")
		}
		ch = c
	case "whatsapp_cloud":
		var c WhatsAppCloud
		err = json.Unmarshal(cfg, &c)
		if err == nil && (c.Token == "" || c.PhoneNumberID == "" || c.To == "") {
			err = errors.New("token, phone_number_id dan to wajib diisi")
		}
		ch = c
	case "whatsapp_gateway":
		var c WhatsAppGateway
		err = json.Unmarshal(cfg, &c)
		if err == nil {
			err = checkURL(c.URL)
		}
		if err == nil && (c.Phone == "" || c.BodyTemplate == "") {
			err = errors.New("phone dan body_template wajib diisi")
		}
		if err == nil {
			_, err = c.render()
		}
		ch = c
	case "email":
		var c Email
		err = json.Unmarshal(cfg, &c)
		if err == nil && (c.Host == "" || c.From == "" || c.To == "") {
			err = errors.New("host, from dan to wajib diisi")
		}
		ch = c
	case "webhook":
		var c Webhook
		err = json.Unmarshal(cfg, &c)
		if err == nil {
			err = checkURL(c.URL)
		}
		ch = c
	default:
		return nil, fmt.Errorf("jenis kanal tidak dikenal: %q", kind)
	}
	if err != nil {
		return nil, fmt.Errorf("konfigurasi %s tidak valid: %w", kind, err)
	}
	return ch, nil
}

func checkURL(s string) error {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("url harus http(s)")
	}
	return nil
}

// do sends a request and turns transport errors and non-2xx answers into
// errors. Secrets in the URL are replaced by "***" in error text.
func do(ctx context.Context, method, rawURL string, headers map[string]string, body []byte, secrets ...string) error {
	redact := func(s string) string {
		for _, sec := range secrets {
			if sec != "" {
				s = strings.ReplaceAll(s, sec, "***")
			}
		}
		return s
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, bytes.NewReader(body))
	if err != nil {
		return redactedError{redact(err.Error()), err}
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return redactedError{redact(err.Error()), err}
	}
	defer resp.Body.Close()
	snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, redact(strings.TrimSpace(string(snippet))))
	}
	return nil
}

// redactedError hides secrets in its text but still matches its cause with
// errors.Is (it deliberately has no Unwrap, which would expose the raw text).
type redactedError struct {
	msg   string
	cause error
}

func (e redactedError) Error() string        { return e.msg }
func (e redactedError) Is(target error) bool { return errors.Is(e.cause, target) }

func postJSON(ctx context.Context, rawURL string, headers map[string]string, v any, secrets ...string) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	h := map[string]string{"Content-Type": "application/json"}
	for k, val := range headers {
		h[k] = val
	}
	return do(ctx, http.MethodPost, rawURL, h, b, secrets...)
}
