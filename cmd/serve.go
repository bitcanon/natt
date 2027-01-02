package cmd

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/config"
	"github.com/bitcanon/natt/internal/interpreter"
	"github.com/bitcanon/natt/internal/model"
	"github.com/bitcanon/natt/internal/notify"
	nruntime "github.com/bitcanon/natt/internal/runtime"
	"github.com/bitcanon/natt/internal/storage"
	"golang.org/x/crypto/ssh"
)

func serveCommand(listen string, paths config.Paths, state *nruntime.Runtime, store interpreter.Store, flash storage.Flash) error {
	if !auth.HasAdmin(state.Running()) {
		return fmt.Errorf("configure and save an administrator with a password or SSH key before starting the server")
	}
	unchanged, err := initialPasswordInUse(state.Running())
	if err != nil {
		return err
	}
	if unchanged {
		return fmt.Errorf("change the initial admin password in natt shell and save it before starting the SSH server")
	}
	signer, err := loadHostKey(filepath.Join(paths.Directory, "ssh_host_ed25519_key"))
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", listen)
	if err != nil {
		return fmt.Errorf("listen for SSH: %w", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if _, err := fmt.Fprintf(os.Stderr, "NATT SSH server listening on %s\nSSH host key fingerprint: %s\n",
		listener.Addr(), ssh.FingerprintSHA256(signer.PublicKey())); err != nil {
		return errors.Join(fmt.Errorf("report SSH server address: %w", err), listener.Close())
	}
	scheduler := &notify.Scheduler{
		Config:    state.Running,
		Sender:    notify.SMTPSender{},
		Password:  func() string { return os.Getenv("NATT_SMTP_PASSWORD") },
		StatePath: filepath.Join(paths.Directory, "notify_state.json"),
		Logf:      log.Printf,
	}
	go scheduler.Run(ctx)
	return serveSSHWithMind(ctx, listener, state, store, flash, newMindStore(paths), signer)
}

func initialPasswordInUse(cfg model.Config) (bool, error) {
	admin := auth.FindUser(cfg, "admin")
	if admin == nil || admin.PasswordHash == "" {
		return false, nil
	}
	match, err := auth.VerifyPassword(admin.PasswordHash, initialAdminPassword)
	if err != nil {
		return false, fmt.Errorf("verify initial administrator password: %w", err)
	}
	return match, nil
}

type initialPasswordGuard struct {
	mu      sync.Mutex
	hash    string
	checked bool
	blocked bool
	err     error
}

func (g *initialPasswordGuard) check(cfg model.Config) (bool, error) {
	admin := auth.FindUser(cfg, "admin")
	if admin == nil || admin.PasswordHash == "" {
		return false, nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.checked || g.hash != admin.PasswordHash {
		g.hash = admin.PasswordHash
		g.blocked, g.err = initialPasswordInUse(cfg)
		g.checked = true
	}
	return g.blocked, g.err
}

func loadHostKey(path string) (ssh.Signer, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		_, private, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nil, fmt.Errorf("generate SSH host key: %w", err)
		}
		encoded, err := x509.MarshalPKCS8PrivateKey(private)
		if err != nil {
			return nil, fmt.Errorf("encode SSH host key: %w", err)
		}
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return nil, fmt.Errorf("create SSH host key: %w", err)
		}
		data = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: encoded})
		if _, err := file.Write(data); err != nil {
			return nil, errors.Join(fmt.Errorf("write SSH host key: %w", err), file.Close())
		}
		if err := file.Sync(); err != nil {
			return nil, errors.Join(fmt.Errorf("sync SSH host key: %w", err), file.Close())
		}
		if err := file.Close(); err != nil {
			return nil, fmt.Errorf("close SSH host key: %w", err)
		}
	} else if err != nil {
		return nil, fmt.Errorf("read SSH host key: %w", err)
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("stat SSH host key: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("SSH host key %q is not a regular file", path)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("SSH host key %q must not be accessible to group or others", path)
	}
	signer, err := ssh.ParsePrivateKey(data)
	if err != nil {
		return nil, fmt.Errorf("parse SSH host key: %w", err)
	}
	return signer, nil
}

type authAttempts struct {
	mu       sync.Mutex
	failures map[string][]time.Time
}

type sshServerStatus struct {
	mu          sync.RWMutex
	started     time.Time
	listen      string
	clients     map[*ssh.ServerConn]struct{}
	state       *nruntime.Runtime
	connections int
	sessionSeq  uint64
}

func (s *sshServerStatus) nextSessionLabel() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessionSeq++
	return fmt.Sprintf("SSH-%02d", s.sessionSeq)
}

func (s *sshServerStatus) snapshot(current *ssh.ServerConn) interpreter.ServerStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()
	status := interpreter.ServerStatus{
		Started: s.started, ListenAddress: s.listen, LocalAddress: current.LocalAddr().String(),
		ActiveSessions: s.state.InteractiveCount(), SessionLimit: s.state.Running().SSHMaxSessions,
	}
	for conn := range s.clients {
		status.Clients = append(status.Clients, interpreter.ServerClient{
			User: conn.User(), Address: conn.RemoteAddr().String(), Current: conn == current,
		})
	}
	sort.Slice(status.Clients, func(i, j int) bool {
		if status.Clients[i].User != status.Clients[j].User {
			return status.Clients[i].User < status.Clients[j].User
		}
		return status.Clients[i].Address < status.Clients[j].Address
	})
	return status
}

func (s *sshServerStatus) reserveConnection() bool {
	limit := s.state.Running().SSHMaxSessions + 4
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.connections >= limit {
		return false
	}
	s.connections++
	return true
}

func (s *sshServerStatus) releaseConnection() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.connections--
}

func (a *authAttempts) allowed(addr net.Addr, failed bool) bool {
	host, _, err := net.SplitHostPort(addr.String())
	if err != nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	for ip, times := range a.failures {
		if len(times) == 0 || now.Sub(times[len(times)-1]) >= time.Minute {
			delete(a.failures, ip)
		}
	}
	times := a.failures[host]
	start := 0
	for start < len(times) && now.Sub(times[start]) >= time.Minute {
		start++
	}
	times = times[start:]
	if len(times) >= 5 || len(a.failures) >= 4096 && len(times) == 0 {
		return false
	}
	if failed {
		a.failures[host] = append(times, now)
	}
	return true
}

var (
	errSSHKeyRejected = errors.New("SSH public key not accepted")
	errSSHLoginDenied = errors.New("authentication failed")
)

func recordSSHLoginFailure(state *nruntime.Runtime, user, source string, initialPasswordBlocked bool) {
	severity, message := 4, "Login failed"
	if initialPasswordBlocked {
		severity, message = 3, "SSH login blocked: change the default admin password in the local shell"
	}
	if err := state.Log(severity, "SEC_LOGIN", "LOGIN_FAILED", fmt.Sprintf("%s [user: %q] [source: %q]", message, user, source)); err != nil {
		log.Printf("record SSH login failure: %v", err)
	}
}

func serveSSH(ctx context.Context, listener net.Listener, state *nruntime.Runtime, store interpreter.Store, flash storage.Flash, signer ssh.Signer) error {
	return serveSSHWithMind(ctx, listener, state, store, flash, nil, signer)
}

func serveSSHWithMind(ctx context.Context, listener net.Listener, state *nruntime.Runtime, store interpreter.Store, flash storage.Flash, mindStore interpreter.MindStore, signer ssh.Signer) error {
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	defer func() {
		if err := listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			log.Printf("close SSH listener: %v", err)
		}
	}()
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return fmt.Errorf("initialize SSH authentication: %w", err)
	}
	dummyHash, err := auth.HashPassword(string(secret))
	if err != nil {
		return err
	}
	clear(secret)
	attempts := &authAttempts{failures: make(map[string][]time.Time)}
	initialPassword := &initialPasswordGuard{}
	recordFailure := func(conn ssh.ConnMetadata, initialPasswordBlocked bool) {
		recordSSHLoginFailure(state, conn.User(), conn.RemoteAddr().String(), initialPasswordBlocked)
	}
	cfg := &ssh.ServerConfig{
		MaxAuthTries: 3,
		PasswordCallback: func(conn ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			if !attempts.allowed(conn.RemoteAddr(), false) {
				recordFailure(conn, false)
				return nil, errSSHLoginDenied
			}
			current := state.Running()
			blocked, err := initialPassword.check(current)
			if err != nil {
				log.Printf("SSH initial password check: %v", err)
			}
			if err != nil || blocked {
				recordFailure(conn, err == nil && blocked)
				return nil, errSSHLoginDenied
			}
			user := auth.FindUser(current, conn.User())
			hash := dummyHash
			if user != nil && user.PasswordHash != "" {
				hash = user.PasswordHash
			}
			ok, err := auth.VerifyPassword(hash, string(password))
			if err != nil {
				log.Printf("SSH password verification error: %v", err)
			}
			if err != nil || !ok || user == nil || user.PasswordHash == "" {
				attempts.allowed(conn.RemoteAddr(), true)
				recordFailure(conn, false)
				return nil, errSSHLoginDenied
			}
			return &ssh.Permissions{Extensions: map[string]string{"method": "password", "credential": hash}}, nil
		},
		PublicKeyCallback: func(conn ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			current := state.Running()
			blocked, err := initialPassword.check(current)
			if err != nil {
				log.Printf("SSH initial password check: %v", err)
			}
			if err != nil || blocked {
				recordFailure(conn, err == nil && blocked)
				return nil, errSSHLoginDenied
			}
			user := auth.FindUser(current, conn.User())
			if user != nil {
				for _, value := range user.SSHKeys {
					stored, _, _, _, err := ssh.ParseAuthorizedKey([]byte(value))
					if err != nil {
						log.Printf("invalid stored SSH public key: %v", err)
						continue
					}
					if bytes.Equal(stored.Marshal(), key.Marshal()) {
						return &ssh.Permissions{Extensions: map[string]string{"method": "key", "credential": value}}, nil
					}
				}
			}
			return nil, errSSHKeyRejected
		},
	}
	cfg.AddHostKey(signer)
	status := &sshServerStatus{
		started: time.Now(), listen: listener.Addr().String(),
		clients: make(map[*ssh.ServerConn]struct{}), state: state,
	}
	go func() {
		<-ctx.Done()
		if err := listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			log.Printf("close SSH listener: %v", err)
		}
	}()
	for {
		conn, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("accept SSH connection: %w", err)
		}
		if !status.reserveConnection() {
			if err := conn.Close(); err != nil {
				log.Printf("close excess SSH connection: %v", err)
			}
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer status.releaseConnection()
			handleSSHConnection(ctx, conn, cfg, state, store, flash, mindStore, status, initialPassword)
		}()
	}
}

func credentialStillValid(state *nruntime.Runtime, conn *ssh.ServerConn, initialPassword *initialPasswordGuard) bool {
	current := state.Running()
	blocked, err := initialPassword.check(current)
	if err != nil {
		log.Printf("SSH initial password check: %v", err)
	}
	if err != nil || blocked {
		return false
	}
	user := auth.FindUser(current, conn.User())
	if user == nil || conn.Permissions == nil {
		return false
	}
	credential := conn.Permissions.Extensions["credential"]
	switch conn.Permissions.Extensions["method"] {
	case "password":
		return credential != "" && user.PasswordHash == credential
	case "key":
		for _, key := range user.SSHKeys {
			if key == credential {
				return true
			}
		}
	}
	return false
}

func handleSSHConnection(ctx context.Context, netConn net.Conn, cfg *ssh.ServerConfig, state *nruntime.Runtime, store interpreter.Store, flash storage.Flash, mindStore interpreter.MindStore, status *sshServerStatus, initialPassword *initialPasswordGuard) {
	defer netConn.Close()
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			netConn.Close()
		case <-done:
		}
	}()
	if err := netConn.SetDeadline(time.Now().Add(90 * time.Second)); err != nil {
		log.Printf("set SSH handshake deadline: %v", err)
		return
	}
	config := *cfg
	// Rejected public keys may be probes followed by another authentication method.
	var rejectedKeyUser string
	var rejectedKey, failureRecorded bool
	config.AuthLogCallback = func(conn ssh.ConnMetadata, method string, authErr error) {
		if method == "publickey" && errors.Is(authErr, errSSHKeyRejected) {
			rejectedKey, rejectedKeyUser = true, conn.User()
		} else if method == "password" || method == "publickey" && errors.Is(authErr, errSSHLoginDenied) {
			failureRecorded = true
		}
		if cfg.AuthLogCallback != nil {
			cfg.AuthLogCallback(conn, method, authErr)
		}
	}
	conn, channels, requests, err := ssh.NewServerConn(netConn, &config)
	if err != nil {
		if rejectedKey && !failureRecorded {
			recordSSHLoginFailure(state, rejectedKeyUser, netConn.RemoteAddr().String(), false)
		}
		return
	}
	defer conn.Close()
	if err := state.Log(5, "SEC_LOGIN", "LOGIN_SUCCESS", fmt.Sprintf("Login succeeded [user: %q] [source: %q]", conn.User(), conn.RemoteAddr().String())); err != nil {
		log.Printf("record SSH login success: %v", err)
	}
	if err := netConn.SetDeadline(time.Time{}); err != nil {
		log.Printf("clear SSH handshake deadline: %v", err)
		return
	}
	status.mu.Lock()
	status.clients[conn] = struct{}{}
	status.mu.Unlock()
	defer func() {
		status.mu.Lock()
		delete(status.clients, conn)
		status.mu.Unlock()
	}()
	go ssh.DiscardRequests(requests)
	slots := make(chan struct{}, model.MaxSSHMaxSessions+4)
	var sessions sync.WaitGroup
	defer sessions.Wait()
	for channel := range channels {
		if channel.ChannelType() != "session" {
			if err := channel.Reject(ssh.UnknownChannelType, "only session channels are supported"); err != nil {
				log.Printf("reject SSH channel: %v", err)
			}
			continue
		}
		if len(slots) >= state.Running().SSHMaxSessions+4 {
			if err := channel.Reject(ssh.ResourceShortage, "too many SSH session channels"); err != nil {
				log.Printf("reject SSH session channel: %v", err)
			}
			continue
		}
		slots <- struct{}{}
		sessions.Add(1)
		go func() {
			defer sessions.Done()
			defer func() { <-slots }()
			handleSSHSession(ctx, conn, channel, state, store, flash, mindStore, status, initialPassword)
		}()
	}
}

type sshPTY struct {
	Term                    string
	Width, Height           uint32
	PixelWidth, PixelHeight uint32
	Modes                   string
}

type sshWindow struct {
	Width, Height           uint32
	PixelWidth, PixelHeight uint32
}

type sshTerminalOutput struct{ io.Writer }

func (w sshTerminalOutput) Write(p []byte) (int, error) {
	output := bytes.ReplaceAll(p, []byte("\n"), []byte("\r\n"))
	n, err := w.Writer.Write(output)
	if n != len(output) {
		if err == nil {
			err = io.ErrShortWrite
		}
		consumed, written := 0, 0
		for _, b := range p {
			size := 1
			if b == '\n' {
				size++
			}
			if written+size > n {
				break
			}
			written += size
			consumed++
		}
		return consumed, err
	}
	return len(p), err
}

func validTerminal(term string, width, height uint32) bool {
	if len(term) == 0 || len(term) > 64 || width == 0 || height == 0 || width > 4096 || height > 4096 || uint64(width)*uint64(height) > 1<<20 {
		return false
	}
	for _, r := range term {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_.+", r)) {
			return false
		}
	}
	return true
}

func handleSSHSession(ctx context.Context, conn *ssh.ServerConn, request ssh.NewChannel, state *nruntime.Runtime, store interpreter.Store, flash storage.Flash, mindStore interpreter.MindStore, status *sshServerStatus, initialPassword *initialPasswordGuard) {
	channel, requests, err := request.Accept()
	if err != nil {
		log.Printf("accept SSH session: %v", err)
		return
	}
	defer channel.Close()
	sessionCtx, cancel := context.WithCancel(ctx)
	var terminal sshPTY
	var program *tea.Program
	var finished <-chan struct{}
	started := false
	newSession := func() (*interpreter.Session, error) {
		session := interpreter.New(state, appVersion())
		session.SetBuildNumber(sourceBuild)
		session.SetStore(store)
		session.SetFlashStore(flash)
		session.SetMindStore(mindStore)
		session.SetSessionLabel(status.nextSessionLabel())
		if err := session.SetRemoteUser(conn.User()); err != nil {
			return nil, err
		}
		if err := session.StartInteractiveAuthorized(func() bool { return credentialStillValid(state, conn, initialPassword) }); err != nil {
			return nil, err
		}
		session.SetServerStatus(func() interpreter.ServerStatus { return status.snapshot(conn) })
		return session, nil
	}
	defer func() {
		cancel()
		if finished != nil {
			<-finished
		}
	}()
	for req := range requests {
		switch req.Type {
		case "pty-req":
			var requested sshPTY
			ok := !started && ssh.Unmarshal(req.Payload, &requested) == nil &&
				validTerminal(requested.Term, requested.Width, requested.Height)
			if ok {
				terminal = requested
			}
			if err := req.Reply(ok, nil); err != nil {
				log.Printf("reply to SSH terminal request: %v", err)
				return
			}
		case "shell":
			ok := !started && terminal.Term != ""
			var session *interpreter.Session
			if ok {
				session, err = newSession()
				if err != nil {
					ok = false
					if _, err := fmt.Fprintf(channel, "NATT SSH session unavailable: %v.\r\n", err); err != nil {
						log.Printf("write SSH session rejection: %v", err)
					}
				}
			}
			if err := req.Reply(ok, nil); err != nil {
				if ok {
					session.AbortInteractive()
				}
				log.Printf("reply to SSH shell request: %v", err)
				return
			}
			if !ok {
				return
			}
			started = true
			input := newShellInput(session)
			output, writer := newShellOutput(sshTerminalOutput{channel})
			shell := shellModel{
				session: session, input: input, output: output, colorProfile: remoteColorProfile(terminal.Term),
				sshNotice: &sshPasswordNotice{state: state, running: initialPassword},
			}
			shell.setSessionPrompt()
			shell.syncPromptStyle()
			// The SSH channel represents the client's PTY but has no local terminal file descriptor.
			program = tea.NewProgram(shell,
				tea.WithContext(sessionCtx), tea.WithInput(channel), tea.WithOutput(writer),
				tea.WithEnvironment([]string{"TERM=" + terminal.Term, "TTY_FORCE=1"}),
				tea.WithWindowSize(int(terminal.Width), int(terminal.Height)), tea.WithoutSignalHandler())
			done := make(chan struct{})
			finished = done
			go func() {
				defer close(done)
				defer close(output.done)
				status := uint32(0)
				err := func() error {
					defer session.Close()
					_, err := program.Run()
					return err
				}()
				if err != nil {
					log.Printf("SSH interactive session: %v", err)
					status = 1
				}
				if _, err := channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{status})); err != nil {
					log.Printf("send SSH exit status: %v", err)
				}
				if err := channel.Close(); err != nil && !errors.Is(err, io.EOF) {
					log.Printf("close SSH session: %v", err)
				}
			}()
		case "exec":
			var payload struct{ Command string }
			ok := !started && ssh.Unmarshal(req.Payload, &payload) == nil
			var session *interpreter.Session
			if ok {
				session, err = newSession()
				if err != nil {
					ok = false
					if _, writeErr := fmt.Fprintf(channel.Stderr(), "NATT SSH session unavailable: %v\n", err); writeErr != nil {
						log.Printf("write SSH session rejection: %v", writeErr)
					}
				}
			}
			if err := req.Reply(ok, nil); err != nil {
				if ok {
					session.AbortInteractive()
				}
				log.Printf("reply to SSH exec request: %v", err)
				return
			}
			if !ok {
				return
			}
			started = true
			session.SetManualSave()
			done := make(chan struct{})
			finished = done
			go func() {
				defer close(done)
				runErr := func() error {
					defer session.AbortInteractive()
					opts, err := decodeRemoteExec(payload.Command)
					if err != nil {
						return err
					}
					return runCommandsWithSave(sessionCtx, session, opts, channel, false)
				}()
				exitStatus := uint32(0)
				if runErr != nil {
					exitStatus = 1
					if !Reported(runErr) {
						if _, err := fmt.Fprintln(channel.Stderr(), runErr); err != nil {
							log.Printf("write SSH command error: %v", err)
						}
					}
				}
				if _, err := channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{exitStatus})); err != nil {
					log.Printf("send SSH exit status: %v", err)
				}
				if err := channel.Close(); err != nil && !errors.Is(err, io.EOF) {
					log.Printf("close SSH session: %v", err)
				}
			}()
		case "window-change":
			var size sshWindow
			ok := program != nil && ssh.Unmarshal(req.Payload, &size) == nil &&
				validTerminal(terminal.Term, size.Width, size.Height)
			if ok {
				program.Send(tea.WindowSizeMsg{Width: int(size.Width), Height: int(size.Height)})
			}
			if req.WantReply {
				if err := req.Reply(ok, nil); err != nil {
					log.Printf("reply to SSH resize: %v", err)
					return
				}
			}
		default:
			if req.WantReply {
				if err := req.Reply(false, nil); err != nil {
					log.Printf("reject SSH request: %v", err)
					return
				}
			}
		}
	}
}
