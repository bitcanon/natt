package notify

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"github.com/bitcanon/natt/internal/model"
)

const smtpTimeout = 30 * time.Second

// Sender delivers a message using the configured SMTP server.
type Sender interface {
	Send(ctx context.Context, settings model.Notify, password string, msg Message) error
}

// SMTPSender sends through net/smtp.
type SMTPSender struct{}

// SendTest sends a digest without changing scheduled notification state.
func SendTest(ctx context.Context, sender Sender, cfg model.Config, password string, user model.User, now time.Time) error {
	settings := cfg.Notify
	if !settings.SMTPEnabled {
		return fmt.Errorf("SMTP is disabled; enable it in notification settings")
	}
	if settings.Host == "" || settings.From == "" {
		return fmt.Errorf("configure the SMTP host and sender address first")
	}
	if err := model.ValidEmail(settings.From); err != nil {
		return fmt.Errorf("invalid SMTP sender: %w", err)
	}
	if err := model.ValidFromName(settings.EffectiveFromName()); err != nil {
		return err
	}
	if user.Email == "" {
		return fmt.Errorf("user %q has no email address", user.Name)
	}
	if err := model.ValidEmail(user.Email); err != nil {
		return fmt.Errorf("invalid email address for user %q: %w", user.Name, err)
	}
	if settings.Username != "" && password == "" {
		return fmt.Errorf("NATT_SMTP_PASSWORD is not set")
	}
	if sender == nil {
		return fmt.Errorf("SMTP sender is unavailable")
	}
	today, err := DigestDate(cfg, user, now)
	if err != nil {
		return fmt.Errorf("resolve notification timezone: %w", err)
	}
	msg, ok := Compose(cfg.Hostname, user, BuildDigest(cfg, user, today), today)
	if !ok {
		msg = testEmptyMessage(cfg.Hostname, user)
	}
	if err := sender.Send(ctx, settings, password, msg); err != nil {
		return fmt.Errorf("send test notification: %w", err)
	}
	return nil
}

func format(settings model.Notify, msg Message, now time.Time) []byte {
	var body bytes.Buffer
	w := quotedprintable.NewWriter(&body)
	_, _ = w.Write([]byte(strings.ReplaceAll(msg.Body, "\n", "\r\n")))
	_ = w.Close()
	var out bytes.Buffer
	from := (&mail.Address{Name: settings.EffectiveFromName(), Address: settings.From}).String()
	fmt.Fprintf(&out, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\n", from, msg.To,
		mime.QEncoding.Encode("utf-8", msg.Subject), now.Format(time.RFC1123Z))
	out.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n")
	out.Write(body.Bytes())
	return out.Bytes()
}

func (SMTPSender) Send(ctx context.Context, settings model.Notify, password string, msg Message) error {
	if !settings.SMTPEnabled {
		return fmt.Errorf("SMTP is disabled; enable it in notification settings")
	}
	if strings.ContainsAny(msg.To+settings.From, "\r\n") {
		return fmt.Errorf("invalid address")
	}
	if err := model.ValidFromName(settings.EffectiveFromName()); err != nil {
		return err
	}
	address := net.JoinHostPort(settings.Host, strconv.Itoa(settings.EffectivePort()))
	dialer := &net.Dialer{Timeout: smtpTimeout}
	tlsConfig := &tls.Config{ServerName: settings.Host, MinVersion: tls.VersionTLS12}

	var conn net.Conn
	var err error
	if settings.Security == model.SMTPTLS {
		conn, err = (&tls.Dialer{NetDialer: dialer, Config: tlsConfig}).DialContext(ctx, "tcp", address)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", address)
	}
	if err != nil {
		return fmt.Errorf("connect to %s: %w", address, err)
	}
	deadline := time.Now().Add(smtpTimeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return errors.Join(fmt.Errorf("set SMTP deadline: %w", err), conn.Close())
	}
	client, err := smtp.NewClient(conn, settings.Host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("SMTP greeting: %w", err)
	}
	defer client.Close()

	if settings.Security == model.SMTPStartTLS {
		if err := client.StartTLS(tlsConfig); err != nil {
			return fmt.Errorf("STARTTLS: %w", err)
		}
	}
	if settings.Username != "" {
		auth := smtp.PlainAuth("", settings.Username, password, settings.Host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("SMTP authentication: %w", err)
		}
	}
	if err := client.Mail(settings.From); err != nil {
		return fmt.Errorf("SMTP sender: %w", err)
	}
	if err := client.Rcpt(msg.To); err != nil {
		return fmt.Errorf("SMTP recipient: %w", err)
	}
	data, err := client.Data()
	if err != nil {
		return fmt.Errorf("SMTP data: %w", err)
	}
	if _, err := data.Write(format(settings, msg, time.Now())); err != nil {
		return fmt.Errorf("SMTP data: %w", err)
	}
	if err := data.Close(); err != nil {
		return fmt.Errorf("SMTP data: %w", err)
	}
	return client.Quit()
}
