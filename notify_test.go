package main

import (
	"bufio"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRecordCheckTransitions(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := migrate(db); err != nil {
		t.Fatal(err)
	}

	steps := []struct {
		status         string
		opened, closed bool
	}{
		{"up", false, false},   // no incident to close
		{"down", true, false},  // opens one
		{"down", false, false}, // still the same incident, no second alert
		{"up", false, true},    // closes it
		{"up", false, false},   // nothing left to close
		{"down", true, false},  // a new incident
	}
	for i, s := range steps {
		tr, err := recordCheck(db, s.status, 10, 200)
		if err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
		if tr.Opened != s.opened || tr.Closed != s.closed {
			t.Fatalf("step %d (%s): got opened=%v closed=%v, want %v %v", i, s.status, tr.Opened, tr.Closed, s.opened, s.closed)
		}
	}
}

func TestNotifierSendsToTelegram(t *testing.T) {
	var (
		mu   sync.Mutex
		got  []string
		path string
		chat string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		mu.Lock()
		path, chat = r.URL.Path, r.Form.Get("chat_id")
		got = append(got, r.Form.Get("text"))
		mu.Unlock()
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	n := &Notifier{}
	n.add(&telegram{token: "123:abc", chatID: "-10042", apiBase: srv.URL, client: srv.Client()})
	n.Send("hello")

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		done := len(got) == 1
		mu.Unlock()
		if done {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || got[0] != "hello" {
		t.Fatalf("messages = %q", got)
	}
	if path != "/bot123:abc/sendMessage" {
		t.Fatalf("path = %q", path)
	}
	if chat != "-10042" {
		t.Fatalf("chat_id = %q", chat)
	}
}

func TestNotifierDisabledWithoutConfig(t *testing.T) {
	n := newNotifier(Config{})
	if n.enabled() {
		t.Fatal("notifier must be off without Telegram or mail settings")
	}
	n.Send("nothing happens") // must not block or panic
}

func TestPostErrorHidesToken(t *testing.T) {
	tg := &telegram{token: "999:secret", chatID: "1", apiBase: "http://127.0.0.1:1", client: &http.Client{Timeout: time.Second}}
	err := tg.send("x")
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(err.Error(), "999:secret") {
		t.Fatalf("token leaked into error: %v", err)
	}
}

func TestDownMessage(t *testing.T) {
	cfg := Config{TargetURL: "https://meetify.cc/api/health", SiteName: "Meetify"}
	m := downMessage(cfg, 526, "")
	for _, want := range []string{"DOWN: meetify.cc", "HTTP 526", "invalid origin certificate"} {
		if !strings.Contains(m, want) {
			t.Fatalf("%q missing in %q", want, m)
		}
	}
	m = downMessage(cfg, 0, "dial tcp: i/o timeout")
	if !strings.Contains(m, "Error: dial tcp: i/o timeout") {
		t.Fatalf("error text missing: %q", m)
	}
	if got := upMessage(cfg, 97*time.Hour+5*time.Minute); got != "UP again: meetify.cc\nWas down for 4d 1h" {
		t.Fatalf("up message = %q", got)
	}
}

func TestNotifierOutlets(t *testing.T) {
	n := newNotifier(Config{SMTPHost: "mail.example.com", SMTPPort: "25", MailFrom: "m@example.com", AlertEmailTo: []string{"a@example.com"}})
	if !n.enabled() || n.names() != "mail" {
		t.Fatalf("outlets = %q", n.names())
	}
	if newNotifier(Config{SMTPHost: "mail.example.com"}).enabled() {
		t.Fatal("mail needs a recipient")
	}
}

func TestSplitList(t *testing.T) {
	got := splitList(" a@x.cc, ,b@x.cc ")
	if len(got) != 2 || got[0] != "a@x.cc" || got[1] != "b@x.cc" {
		t.Fatalf("splitList = %q", got)
	}
}

func TestMailMessage(t *testing.T) {
	m := &mailer{from: "monitor@meetify.cc", to: []string{"admin@meetify.cc"}}
	msg := string(m.message("DOWN: meetify.cc\nHTTP 522", time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)))
	for _, want := range []string{
		"From: meetify-monitor <monitor@meetify.cc>\r\n",
		"To: admin@meetify.cc\r\n",
		"Subject: [monitor] DOWN: meetify.cc\r\n",
		"@meetify.cc>\r\n",
		"\r\n\r\nDOWN: meetify.cc\r\nHTTP 522\r\n",
	} {
		if !strings.Contains(msg, want) {
			t.Fatalf("%q missing in:\n%s", want, msg)
		}
	}
}

// fakeSMTP is a minimal plain SMTP server (no STARTTLS, no auth) that records one message.
func fakeSMTP(t *testing.T) (addr string, got chan string) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	got = make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		r := bufio.NewReader(c)
		say := func(s string) { fmt.Fprintf(c, "%s\r\n", s) }
		say("220 fake")
		var rcpt, data strings.Builder
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			cmd := strings.ToUpper(strings.TrimSpace(line))
			switch {
			case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
				say("250 fake")
			case strings.HasPrefix(cmd, "RCPT TO:"):
				rcpt.WriteString(strings.TrimSpace(line[8:]) + ";")
				say("250 ok")
			case cmd == "DATA":
				say("354 go")
				for {
					l, err := r.ReadString('\n')
					if err != nil || l == ".\r\n" {
						break
					}
					data.WriteString(l)
				}
				say("250 queued")
			case cmd == "QUIT":
				say("221 bye")
				got <- rcpt.String() + "\n" + data.String()
				return
			default:
				say("250 ok")
			}
		}
	}()
	return ln.Addr().String(), got
}

func TestMailerSends(t *testing.T) {
	addr, got := fakeSMTP(t)
	host, port, _ := net.SplitHostPort(addr)
	m := &mailer{host: host, port: port, from: "monitor@meetify.cc", to: []string{"admin@meetify.cc"}}
	if err := m.send("UP again: meetify.cc\nWas down for 3m"); err != nil {
		t.Fatal(err)
	}
	select {
	case s := <-got:
		if !strings.Contains(s, "<admin@meetify.cc>;") || !strings.Contains(s, "Was down for 3m") {
			t.Fatalf("server got:\n%s", s)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no message")
	}
}

func TestMailerRefusesPasswordWithoutTLS(t *testing.T) {
	addr, _ := fakeSMTP(t)
	host, port, _ := net.SplitHostPort(addr)
	m := &mailer{host: host, port: port, user: "u", pass: "p", from: "a@x.cc", to: []string{"b@x.cc"}}
	if err := m.send("x"); err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("err = %v", err)
	}
}
