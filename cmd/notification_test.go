package cmd

import (
	"bufio"
	"fmt"
	"io"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/bitcanon/natt/internal/interpreter"
	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
)

func TestShellSendsTestNotification(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	messages := make(chan string, 1)
	done := make(chan error, 1)
	go func() { done <- receiveTestSMTP(listener, messages) }()

	cfg := model.Default()
	cfg.Notify = model.Notify{
		Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port,
		From: "natt@example.com", Security: model.SMTPNone, SMTPEnabled: true,
	}
	cfg.Users = []model.User{{
		Name: "reader", Privilege: model.PrivilegeReadOnly,
		Email: "reader@example.com", NotifyOff: true,
	}}
	cfg.Projects = []model.Project{{Name: "reading", Status: model.ProjectActive}}
	cfg.Tasks = []model.Task{{ID: 1, Title: "Read a book", Project: "reading", Assignee: "reader", Status: model.TaskPending, Priority: model.PriorityNormal, Due: "2000-01-01"}}
	state := nruntime.New(cfg)
	session := interpreter.New(state, "test")
	if err := session.SetRemoteUser("reader"); err != nil {
		t.Fatal(err)
	}
	m := shellModel{session: session, input: newShellInput(session)}
	m.input.SetValue("notify test")
	m.input.CursorEnd()
	_, output := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if output == nil || !strings.Contains(fmt.Sprint(output()), "Test notification sent to reader.") {
		t.Fatal("shell did not report successful delivery")
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	message := <-messages
	for _, want := range []string{"To: reader@example.com", "Subject: [NATT] 0 due today, 1 overdue", "Read a book"} {
		if !strings.Contains(message, want) {
			t.Errorf("test email missing %q: %s", want, message)
		}
	}
	email, err := mail.ReadMessage(strings.NewReader(message))
	if err != nil {
		t.Fatal(err)
	}
	from, err := mail.ParseAddress(email.Header.Get("From"))
	if err != nil || from.Name != model.DefaultNotifyFromName || from.Address != "natt@example.com" {
		t.Fatalf("From header = %+v, %v", from, err)
	}
	body, err := io.ReadAll(quotedprintable.NewReader(email.Body))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"NATT // DAILY BRIEFING", "[!] 1 OVERDUE   [>] 0 DUE TODAY", "  reading\r\n", "Jan 01 ·", "NATT // Stay on top of things."} {
		if !strings.Contains(string(body), want) {
			t.Errorf("decoded test email missing %q: %s", want, body)
		}
	}
	if state.Dirty() {
		t.Fatal("test email changed the configuration")
	}
}

func receiveTestSMTP(listener net.Listener, messages chan<- string) error {
	conn, err := listener.Accept()
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return err
	}
	if _, err := io.WriteString(conn, "220 localhost ESMTP\r\n"); err != nil {
		return err
	}
	reader := bufio.NewReader(conn)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return err
		}
		switch {
		case strings.HasPrefix(line, "MAIL FROM:"):
			if !strings.HasPrefix(line, "MAIL FROM:<natt@example.com>") {
				return fmt.Errorf("unexpected SMTP envelope sender: %s", line)
			}
			if _, err := io.WriteString(conn, "250 OK\r\n"); err != nil {
				return err
			}
		case strings.HasPrefix(line, "DATA"):
			if _, err := io.WriteString(conn, "354 End with dot\r\n"); err != nil {
				return err
			}
			var message strings.Builder
			for {
				line, err := reader.ReadString('\n')
				if err != nil {
					return err
				}
				if line == ".\r\n" {
					break
				}
				message.WriteString(line)
			}
			messages <- message.String()
			if _, err := io.WriteString(conn, "250 OK\r\n"); err != nil {
				return err
			}
		case strings.HasPrefix(line, "QUIT"):
			_, err := io.WriteString(conn, "221 Bye\r\n")
			return err
		default:
			if _, err := io.WriteString(conn, "250 OK\r\n"); err != nil {
				return err
			}
		}
	}
}
