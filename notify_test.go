package main

import (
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

	n := &Notifier{token: "123:abc", chatID: "-10042", apiBase: srv.URL, client: srv.Client(), queue: make(chan string, 4)}
	go n.run()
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
		t.Fatal("notifier must be off without token and chat id")
	}
	n.Send("nothing happens") // must not block or panic
}

func TestPostErrorHidesToken(t *testing.T) {
	n := &Notifier{token: "999:secret", chatID: "1", apiBase: "http://127.0.0.1:1", client: &http.Client{Timeout: time.Second}}
	err := n.post("x")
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
