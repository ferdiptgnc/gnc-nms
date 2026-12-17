package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

var msg = Message{Title: "🔴 DOWN: core-01 (10.0.0.1)", Body: "Pelanggan: PT \"Alpha\"\nWaktu: 10:00 WIB", Severity: "critical"}

func capture(t *testing.T, status int) (*httptest.Server, *http.Request, *[]byte) {
	t.Helper()
	var req http.Request
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req = *r
		body, _ = io.ReadAll(r.Body)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(srv.Close)
	return srv, &req, &body
}

func TestTelegramPayload(t *testing.T) {
	srv, req, body := capture(t, 200)
	ch := Telegram{BotToken: "123:ABC", ChatID: "-100777", BaseURL: srv.URL}
	if err := ch.Send(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	if req.URL.Path != "/bot123:ABC/sendMessage" {
		t.Fatalf("path %s", req.URL.Path)
	}
	var p map[string]any
	if err := json.Unmarshal(*body, &p); err != nil {
		t.Fatal(err)
	}
	if p["chat_id"] != "-100777" || p["text"] != msg.Title+"\n"+msg.Body {
		t.Fatalf("payload %v", p)
	}
	if _, ok := p["parse_mode"]; ok {
		t.Fatal("parse_mode must not be set: device strings are untrusted")
	}
}

func TestTelegramErrorRedactsToken(t *testing.T) {
	srv, _, _ := capture(t, 401)
	err := Telegram{BotToken: "123:SECRET", ChatID: "1", BaseURL: srv.URL}.Send(context.Background(), msg)
	if err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("err = %v", err)
	}
	err = Telegram{BotToken: "123:SECRET", ChatID: "1", BaseURL: "http://127.0.0.1:1"}.Send(context.Background(), msg)
	if err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("transport err = %v", err)
	}
}

func TestWhatsAppCloudPayload(t *testing.T) {
	srv, req, body := capture(t, 200)
	ch := WhatsAppCloud{Token: "tok", PhoneNumberID: "555", To: "6281234567890", BaseURL: srv.URL}
	if err := ch.Send(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	if req.URL.Path != "/555/messages" || req.Header.Get("Authorization") != "Bearer tok" {
		t.Fatalf("path %s auth %q", req.URL.Path, req.Header.Get("Authorization"))
	}
	var p struct {
		Product string `json:"messaging_product"`
		To      string `json:"to"`
		Type    string `json:"type"`
		Text    struct {
			Body string `json:"body"`
		} `json:"text"`
	}
	_ = json.Unmarshal(*body, &p)
	if p.Product != "whatsapp" || p.To != "6281234567890" || p.Type != "text" || p.Text.Body != msg.Title+"\n"+msg.Body {
		t.Fatalf("payload %s", *body)
	}
}

func TestWhatsAppGatewayTemplate(t *testing.T) {
	srv, req, body := capture(t, 200)
	ch := WhatsAppGateway{
		URL: srv.URL + "/send", Phone: "6281234567890",
		Headers:      map[string]string{"Authorization": "gw-key", "Content-Type": "application/json"},
		BodyTemplate: `{"target":"{{.Phone}}","message":"{{.Text}}"}`,
	}
	if err := ch.Send(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	if req.Method != http.MethodPost || req.Header.Get("Authorization") != "gw-key" {
		t.Fatalf("method %s headers %v", req.Method, req.Header)
	}
	var p map[string]string
	if err := json.Unmarshal(*body, &p); err != nil {
		t.Fatalf("gateway body is not valid JSON (quotes/newlines must be escaped): %s", *body)
	}
	if p["target"] != "6281234567890" || p["message"] != msg.Title+"\n"+msg.Body {
		t.Fatalf("payload %v", p)
	}
}

func TestWhatsAppGatewayForm(t *testing.T) {
	srv, req, body := capture(t, 200)
	ch := WhatsAppGateway{URL: srv.URL, Phone: "62812", BodyTemplate: "target={{.Phone}}&message={{.Text}}",
		Headers: map[string]string{"Content-Type": "application/x-www-form-urlencoded"}}
	if err := ch.Send(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	_ = req
	if !strings.HasPrefix(string(*body), "target=62812&message=%F0%9F%94%B4") || strings.Contains(string(*body), "\n") {
		t.Fatalf("form body %q", *body)
	}
}

func TestWebhookSignature(t *testing.T) {
	srv, req, body := capture(t, 204)
	ch := Webhook{URL: srv.URL, Secret: "s3cret"}
	if err := ch.Send(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha256.New, []byte("s3cret"))
	mac.Write(*body)
	want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if got := req.Header.Get("X-GNC-Signature"); got != want {
		t.Fatalf("signature %q want %q", got, want)
	}
	var p Message
	if err := json.Unmarshal(*body, &p); err != nil || p.Title != msg.Title || p.Severity != "critical" {
		t.Fatalf("payload %s", *body)
	}
}

type hang struct{}

func (hang) Send(context.Context, Message) error { select {} }

type fail struct{}

func (fail) Send(context.Context, Message) error { return errors.New("boom") }

type count struct{ n *atomic.Int32 }

func (c count) Send(context.Context, Message) error { c.n.Add(1); return nil }

func TestNotifierChannelFailureIsolated(t *testing.T) {
	if SendTimeout != 10*time.Second {
		t.Fatalf("SendTimeout = %v, spec says 10s", SendTimeout)
	}
	old := SendTimeout
	SendTimeout = 300 * time.Millisecond // keep the test fast; behaviour is the same
	defer func() { SendTimeout = old }()

	var n atomic.Int32
	start := time.Now()
	errs := Dispatch(context.Background(), []Channel{count{&n}, hang{}, count{&n}}, msg)
	if el := time.Since(start); el > SendTimeout+time.Second {
		t.Fatalf("Dispatch took %v", el)
	}
	if n.Load() != 2 {
		t.Fatalf("delivered %d, want 2", n.Load())
	}
	if len(errs) != 3 || errs[0] != nil || errs[1] == nil || errs[2] != nil {
		t.Fatalf("errs %v", errs)
	}
	errs = Dispatch(context.Background(), []Channel{fail{}, count{&n}}, msg)
	if errs[0] == nil || errs[1] != nil || n.Load() != 3 {
		t.Fatalf("errs %v n %d", errs, n.Load())
	}
}

func TestBuildFromConfig(t *testing.T) {
	ch, err := Build("telegram", []byte(`{"bot_token":"1:a","chat_id":"9"}`))
	if err != nil {
		t.Fatal(err)
	}
	if tg, ok := ch.(Telegram); !ok || tg.ChatID != "9" {
		t.Fatalf("got %#v", ch)
	}
	if _, err := Build("pigeon", []byte(`{}`)); err == nil {
		t.Fatal("unknown kind accepted")
	}
	if _, err := Build("webhook", []byte(`{"url":"ftp://x"}`)); err == nil {
		t.Fatal("non-http webhook accepted")
	}
}
