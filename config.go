package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	TargetURL      string
	PollInterval   time.Duration
	DBPath         string
	Port           string
	SiteName       string
	SiteURL        string
	AdminToken     string // enables the maintenance admin API (admin build only)
	Domain         string // when set, serve HTTPS on :443 with an auto-renewed Let's Encrypt certificate
	ACMEEmail      string // optional contact address for Let's Encrypt expiry notices
	CertDir        string // autocert cache; must live on a persistent volume
	TelegramToken  string // bot token for down/up alerts; empty = no alerts
	TelegramChatID string // chat, group or channel id that gets the alerts
	SMTPHost       string // mail server for down/up alerts; empty = no mail
	SMTPPort       string // 25 or 587 (STARTTLS when offered), 465 (implicit TLS)
	SMTPUser       string // optional; not needed for local mailboxes of the mail server
	SMTPPassword   string
	MailFrom       string
	AlertEmailTo   []string // recipients, from a comma-separated ALERT_EMAIL_TO
}

func loadConfig() Config {
	dbPath := env("DB_PATH", "./data/monitor.db")
	secs, _ := strconv.Atoi(env("POLL_INTERVAL", "60"))
	if secs < 10 {
		secs = 10
	}
	return Config{
		TargetURL:      env("TARGET_URL", "http://localhost:3000/api/health"),
		PollInterval:   time.Duration(secs) * time.Second,
		DBPath:         dbPath,
		Port:           env("PORT", "8080"),
		SiteName:       env("SITE_NAME", "Meetify"),
		SiteURL:        env("SITE_URL", ""),
		AdminToken:     env("ADMIN_TOKEN", ""),
		Domain:         env("DOMAIN", ""),
		ACMEEmail:      env("ACME_EMAIL", ""),
		CertDir:        env("CERT_DIR", filepath.Join(filepath.Dir(dbPath), "certs")),
		TelegramToken:  env("TELEGRAM_BOT_TOKEN", ""),
		TelegramChatID: env("TELEGRAM_CHAT_ID", ""),
		SMTPHost:       env("SMTP_HOST", ""),
		SMTPPort:       env("SMTP_PORT", "25"),
		SMTPUser:       env("SMTP_USER", ""),
		SMTPPassword:   env("SMTP_PASSWORD", ""),
		MailFrom:       env("MAIL_FROM", "monitor@localhost"),
		AlertEmailTo:   splitList(env("ALERT_EMAIL_TO", "")),
	}
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
