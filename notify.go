package main

import (
	"crypto/tls"
	"fmt"
	"log"
	"mime"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"strings"
	"time"
)

// Notifier sends status changes to every configured outlet (Telegram, e-mail).
// Each outlet has its own queue and retries, so a slow mail server never delays
// the Telegram message. With nothing configured it does nothing.
type Notifier struct {
	outs []*outlet
}

// sender delivers one message over one channel.
type sender interface {
	name() string
	send(text string) error
}

type outlet struct {
	s      sender
	queue  chan string
	delays []time.Duration
}

func newNotifier(cfg Config) *Notifier {
	n := &Notifier{}
	if cfg.TelegramToken != "" && cfg.TelegramChatID != "" {
		n.add(&telegram{
			token:   cfg.TelegramToken,
			chatID:  cfg.TelegramChatID,
			apiBase: "https://api.telegram.org",
			client:  &http.Client{Timeout: 15 * time.Second},
		})
	}
	if cfg.SMTPHost != "" && len(cfg.AlertEmailTo) > 0 {
		n.add(&mailer{
			host: cfg.SMTPHost, port: cfg.SMTPPort,
			user: cfg.SMTPUser, pass: cfg.SMTPPassword,
			from: cfg.MailFrom, to: cfg.AlertEmailTo,
		})
	}
	return n
}

func (n *Notifier) add(s sender) {
	o := &outlet{s: s, queue: make(chan string, 32),
		delays: []time.Duration{0, 5 * time.Second, 30 * time.Second, 2 * time.Minute}}
	n.outs = append(n.outs, o)
	go o.run()
}

func (n *Notifier) enabled() bool { return n != nil && len(n.outs) > 0 }

// names lists the active outlets, for the startup log line.
func (n *Notifier) names() string {
	var s []string
	for _, o := range n.outs {
		s = append(s, o.s.name())
	}
	return strings.Join(s, ", ")
}

// Send queues a message on every outlet; it never blocks the poller.
func (n *Notifier) Send(text string) {
	if !n.enabled() {
		return
	}
	for _, o := range n.outs {
		select {
		case o.queue <- text:
		default:
			log.Printf("notify %s: queue full, message dropped", o.s.name())
		}
	}
}

func (o *outlet) run() {
	for text := range o.queue {
		o.deliver(text)
	}
}

// deliver tries a few times, so a short hiccup does not lose an alert.
func (o *outlet) deliver(text string) bool {
	for i, d := range o.delays {
		time.Sleep(d)
		err := o.s.send(text)
		if err == nil {
			return true
		}
		log.Printf("notify %s: attempt %d/%d failed: %v", o.s.name(), i+1, len(o.delays), err)
	}
	return false
}

// ── Telegram ─────────────────────────────────────────────────────────────────

type telegram struct {
	token   string
	chatID  string
	apiBase string // https://api.telegram.org, replaced in tests
	client  *http.Client
}

func (t *telegram) name() string { return "telegram" }

func (t *telegram) send(text string) error {
	form := url.Values{
		"chat_id":                  {t.chatID},
		"text":                     {text},
		"disable_web_page_preview": {"true"},
	}
	resp, err := t.client.PostForm(t.apiBase+"/bot"+t.token+"/sendMessage", form)
	if err != nil {
		// The error text contains the request URL, and with it the token.
		return fmt.Errorf("%s", strings.ReplaceAll(err.Error(), t.token, "***"))
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("telegram answered %d", resp.StatusCode)
	}
	return nil
}

// ── E-mail ───────────────────────────────────────────────────────────────────

type mailer struct {
	host, port string
	user, pass string // optional; without them the server must accept the recipients (local mailboxes)
	from       string
	to         []string
	insecure   bool // tests only: skip certificate checks
}

func (m *mailer) name() string { return "mail" }

func (m *mailer) send(text string) error {
	addr := net.JoinHostPort(m.host, m.port)
	tlsCfg := &tls.Config{ServerName: m.host, InsecureSkipVerify: m.insecure}

	var conn net.Conn
	var err error
	dialer := &net.Dialer{Timeout: 20 * time.Second}
	if m.port == "465" { // implicit TLS
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, tlsCfg)
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return err
	}
	conn.SetDeadline(time.Now().Add(60 * time.Second))
	c, err := smtp.NewClient(conn, m.host)
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()

	if m.port != "465" {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(tlsCfg); err != nil {
				return fmt.Errorf("starttls: %w", err)
			}
		} else if m.user != "" {
			return fmt.Errorf("server offers no STARTTLS; refusing to send the password in clear")
		}
	}
	if m.user != "" {
		if err := c.Auth(smtp.PlainAuth("", m.user, m.pass, m.host)); err != nil {
			return fmt.Errorf("auth: %w", err)
		}
	}
	if err := c.Mail(m.from); err != nil {
		return fmt.Errorf("mail from: %w", err)
	}
	for _, rcpt := range m.to {
		if err := c.Rcpt(rcpt); err != nil {
			return fmt.Errorf("rcpt %s: %w", rcpt, err)
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(m.message(text, time.Now())); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

// message builds a plain-text mail; the first line of the alert is the subject.
func (m *mailer) message(text string, now time.Time) []byte {
	subject, _, _ := strings.Cut(text, "\n")
	domain := "localhost"
	if _, d, ok := strings.Cut(m.from, "@"); ok {
		domain = d
	}
	var b strings.Builder
	fmt.Fprintf(&b, "From: meetify-monitor <%s>\r\n", m.from)
	fmt.Fprintf(&b, "To: %s\r\n", strings.Join(m.to, ", "))
	fmt.Fprintf(&b, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", "[monitor] "+subject))
	fmt.Fprintf(&b, "Date: %s\r\n", now.Format(time.RFC1123Z))
	fmt.Fprintf(&b, "Message-ID: <%d.monitor@%s>\r\n", now.UnixNano(), domain)
	b.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n")
	b.WriteString(strings.ReplaceAll(text, "\n", "\r\n"))
	b.WriteString("\r\n")
	return []byte(b.String())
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
