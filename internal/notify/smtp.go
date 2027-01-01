package notify

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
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

func format(settings model.Notify, msg Message, now time.Time) []byte {
	var body bytes.Buffer
	w := quotedprintable.NewWriter(&body)
	_, _ = w.Write([]byte(strings.ReplaceAll(msg.Body, "\n", "\r\n")))
	_ = w.Close()
	var out bytes.Buffer
	fmt.Fprintf(&out, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\n", settings.From, msg.To,
		mime.QEncoding.Encode("utf-8", msg.Subject), now.Format(time.RFC1123Z))
	out.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n")
	out.Write(body.Bytes())
	return out.Bytes()
}

func (SMTPSender) Send(ctx context.Context, settings model.Notify, password string, msg Message) error {
	if strings.ContainsAny(msg.To+settings.From, "\r\n") {
		return fmt.Errorf("invalid address")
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
	_ = conn.SetDeadline(time.Now().Add(smtpTimeout))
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
