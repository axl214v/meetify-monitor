package main

import (
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Notifier sends status changes to a Telegram chat. With no token or chat id it does nothing.
type Notifier struct {
	token   string
	chatID  string
	apiBase string // https://api.telegram.org, replaced in tests
	client  *http.Client
	queue   chan string
}

func newNotifier(cfg Config) *Notifier {
	n := &Notifier{
		token:   cfg.TelegramToken,
		chatID:  cfg.TelegramChatID,
		apiBase: "https://api.telegram.org",
		client:  &http.Client{Timeout: 15 * time.Second},
		queue:   make(chan string, 32),
	}
	if n.enabled() {
		go n.run()
	}
	return n
}

func (n *Notifier) enabled() bool { return n != nil && n.token != "" && n.chatID != "" }

// Send queues a message; it never blocks the poller.
func (n *Notifier) Send(text string) {
	if !n.enabled() {
		return
	}
	select {
	case n.queue <- text:
	default:
		log.Printf("notify: queue full, message dropped")
	}
}

func (n *Notifier) run() {
	for text := range n.queue {
		n.deliver(text)
	}
}

// deliver tries a few times, so a short Telegram hiccup does not lose an alert.
func (n *Notifier) deliver(text string) bool {
	delays := []time.Duration{0, 5 * time.Second, 30 * time.Second, 2 * time.Minute}
	for i, d := range delays {
		time.Sleep(d)
		err := n.post(text)
		if err == nil {
			return true
		}
		log.Printf("notify: attempt %d/%d failed: %v", i+1, len(delays), err)
	}
	return false
}

func (n *Notifier) post(text string) error {
	form := url.Values{
		"chat_id":                  {n.chatID},
		"text":                     {text},
		"disable_web_page_preview": {"true"},
	}
	resp, err := n.client.PostForm(n.apiBase+"/bot"+n.token+"/sendMessage", form)
	if err != nil {
		// The error text contains the request URL, and with it the token.
		return fmt.Errorf("%s", strings.ReplaceAll(err.Error(), n.token, "***"))
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("telegram answered %d", resp.StatusCode)
	}
	return nil
}

// ── message texts ────────────────────────────────────────────────────────────

func siteLabel(cfg Config) string {
	if u, err := url.Parse(cfg.TargetURL); err == nil && u.Host != "" {
		return u.Host
	}
	return cfg.SiteName
}

func downMessage(cfg Config, code int, errText string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "DOWN: %s\n", siteLabel(cfg))
	if code > 0 {
		fmt.Fprintf(&b, "HTTP %d", code)
		if hint := codeHint(code); hint != "" {
			fmt.Fprintf(&b, ": %s", hint)
		}
		b.WriteString("\n")
	} else if errText != "" {
		fmt.Fprintf(&b, "Error: %s\n", errText)
	}
	fmt.Fprintf(&b, "Since %s\n%s", time.Now().UTC().Format("Jan 2 15:04 UTC"), cfg.TargetURL)
	return b.String()
}

func upMessage(cfg Config, downFor time.Duration) string {
	return fmt.Sprintf("UP again: %s\nWas down for %s", siteLabel(cfg), shortDuration(downFor))
}

func startMessage(cfg Config) string {
	return fmt.Sprintf("Monitor started, watching %s every %s", cfg.TargetURL, cfg.PollInterval)
}

// codeHint explains the Cloudflare and proxy codes we have actually met.
func codeHint(code int) string {
	switch code {
	case 502:
		return "bad gateway (backend not answering behind nginx)"
	case 503:
		return "service unavailable"
	case 504:
		return "gateway timeout (backend too slow)"
	case 520:
		return "Cloudflare: origin returned an empty or unknown answer"
	case 521:
		return "Cloudflare: origin refused the connection (nginx down?)"
	case 522:
		return "Cloudflare: connection to origin timed out (server down?)"
	case 523:
		return "Cloudflare: origin unreachable"
	case 524:
		return "Cloudflare: origin took too long to answer"
	case 525:
		return "Cloudflare: TLS handshake with origin failed"
	case 526:
		return "Cloudflare: invalid origin certificate (expired?)"
	}
	return ""
}

func shortDuration(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%dd %dh", int(d.Hours()/24), int(d.Hours())%24)
	}
}
