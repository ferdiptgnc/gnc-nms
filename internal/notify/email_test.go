package notify

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"
)

// fakeSMTP accepts one session and returns the DATA section.
func fakeSMTP(t *testing.T) (port int, data <-chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	out := make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		r := bufio.NewReader(c)
		say := func(s string) { _, _ = c.Write([]byte(s + "\r\n")) }
		say("220 fake ESMTP")
		var body strings.Builder
		inData := false
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if inData {
				if line == ".\r\n" {
					inData = false
					out <- body.String()
					say("250 queued")
					continue
				}
				body.WriteString(line)
				continue
			}
			switch cmd := strings.ToUpper(strings.Fields(line)[0]); cmd {
			case "EHLO", "HELO":
				say("250 fake")
			case "DATA":
				inData = true
				say("354 go ahead")
			case "QUIT":
				say("221 bye")
				return
			default:
				say("250 ok")
			}
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, out
}

func TestEmailSend(t *testing.T) {
	port, data := fakeSMTP(t)
	m := Message{Title: "🔴 DOWN: core\r\nBcc: victim@example.com", Body: "baris 1\nbaris 2"}
	err := Email{Host: "127.0.0.1", Port: port, From: "nms@gnc.example", To: "noc@gnc.example, ops@gnc.example"}.Send(context.Background(), m)
	if err != nil {
		t.Fatal(err)
	}
	got := <-data
	head, body, _ := strings.Cut(got, "\r\n\r\n")
	if strings.Contains(head, "\r\nBcc:") {
		t.Fatalf("header injection: %q", head)
	}
	if !strings.Contains(head, "To: noc@gnc.example, ops@gnc.example") || !strings.Contains(head, "Subject: =?utf-8?q?") {
		t.Fatalf("headers %q", head)
	}
	if !strings.Contains(body, "baris 1\r\nbaris 2") {
		t.Fatalf("body %q", body)
	}
}
