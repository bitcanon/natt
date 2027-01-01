package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/bitcanon/natt/internal/config"
	"github.com/charmbracelet/x/term"
	"github.com/gofrs/flock"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

func runSSHClient(port, identity, login, target string, opts execOptions, stdout, stderr io.Writer) (resultErr error) {
	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > 65535 {
		return fmt.Errorf("invalid SSH port %q", port)
	}
	remoteUser, host, ok := strings.Cut(target, "@")
	if !ok {
		host = target
	}
	if login != "" {
		remoteUser = login
	} else if !ok {
		currentUser, err := user.Current()
		if err != nil {
			return fmt.Errorf("find current user for SSH connection: %w", err)
		}
		remoteUser = currentUser.Username
	}
	if remoteUser == "" || host == "" ||
		strings.ContainsAny(remoteUser, " \t\r\n@") || strings.ContainsAny(host, " \t\r\n@") {
		return fmt.Errorf("usage: natt [-l username] [--identity key] [user@]host")
	}
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	}
	address := net.JoinHostPort(host, strconv.Itoa(number))
	if len(opts.commands) == 0 && (!term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd())) {
		return fmt.Errorf("SSH client requires an interactive terminal")
	}
	paths, err := config.UserPaths()
	if err != nil {
		return err
	}
	if err := ensureConfigDir(paths.Directory); err != nil {
		return err
	}
	var signers []ssh.Signer
	var agentClient agent.Agent
	if socket := os.Getenv("SSH_AUTH_SOCK"); socket != "" {
		agentConn, err := net.DialTimeout("unix", socket, 5*time.Second)
		if err != nil {
			return fmt.Errorf("connect to SSH agent: %w", err)
		}
		defer func() {
			if err := agentConn.Close(); err != nil {
				resultErr = errors.Join(resultErr, fmt.Errorf("close SSH agent: %w", err))
			}
		}()
		agentClient = agent.NewClient(agentConn)
	}
	if identity != "" {
		signer, err := loadClientKey(identity)
		if err != nil {
			return err
		}
		signers = append(signers, signer)
	}
	var methods []ssh.AuthMethod
	var authCallback ssh.ClientAuthCallback
	if identity == "" {
		identities, err := defaultSSHIdentities()
		if err != nil {
			return err
		}
		authCallback = defaultIdentityAuth(agentClient, identities)
	} else if agentClient != nil || len(signers) != 0 {
		methods = append(methods, ssh.PublicKeysCallback(func() ([]ssh.Signer, error) {
			keys := append([]ssh.Signer(nil), signers...)
			if agentClient != nil {
				agentKeys, err := agentClient.Signers()
				if err != nil {
					return nil, fmt.Errorf("read SSH agent keys: %w", err)
				}
				keys = append(keys, agentKeys...)
			}
			return keys, nil
		}))
	}
	methods = append(methods, ssh.PasswordCallback(func() (string, error) {
		password, err := promptSecret(remoteUser + "@" + host + "'s password: ")
		if err != nil {
			return "", err
		}
		defer clear(password)
		return string(password), nil
	}))
	clientConfig := &ssh.ClientConfig{
		User: remoteUser, Auth: methods, AuthCallback: authCallback,
		HostKeyCallback: hostKeyCallback(filepath.Join(paths.Directory, "known_hosts")),
	}
	netConn, err := net.DialTimeout("tcp", address, 10*time.Second)
	if err != nil {
		return fmt.Errorf("connect to SSH server: %w", err)
	}
	defer netConn.Close()
	if err := netConn.SetDeadline(time.Now().Add(2 * time.Minute)); err != nil {
		return fmt.Errorf("set SSH connection deadline: %w", err)
	}
	connection, channels, requests, err := ssh.NewClientConn(netConn, address, clientConfig)
	if err != nil {
		return fmt.Errorf("authenticate SSH connection: %w", err)
	}
	if err := netConn.SetDeadline(time.Time{}); err != nil {
		connection.Close()
		return fmt.Errorf("clear SSH connection deadline: %w", err)
	}
	client := ssh.NewClient(connection, channels, requests)
	defer client.Close()
	session, err := client.NewSession()
	if err != nil {
		return fmt.Errorf("open SSH session: %w", err)
	}
	defer session.Close()
	if len(opts.commands) > 0 {
		command, err := encodeRemoteExec(opts)
		if err != nil {
			return err
		}
		out := &countingWriter{writer: stdout}
		errOut := &countingWriter{writer: stderr}
		session.Stdout, session.Stderr = out, errOut
		if err := session.Run(command); err != nil {
			wrapped := fmt.Errorf("SSH command: %w", err)
			var exitErr *ssh.ExitError
			if errors.As(err, &exitErr) && (errOut.written > 0 || opts.json && out.written > 0) {
				return silentError{wrapped}
			}
			return wrapped
		}
		return nil
	}
	width, height, err := term.GetSize(os.Stdout.Fd())
	if err != nil {
		return fmt.Errorf("get terminal size: %w", err)
	}
	terminal := os.Getenv("TERM")
	if terminal == "" {
		terminal = "xterm-256color"
	}
	if err := session.RequestPty(terminal, height, width, ssh.TerminalModes{}); err != nil {
		return fmt.Errorf("request SSH terminal: %w", err)
	}
	stdin, err := session.StdinPipe()
	if err != nil {
		return fmt.Errorf("open SSH input: %w", err)
	}
	session.Stdout = os.Stdout
	session.Stderr = os.Stderr
	oldState, err := term.MakeRaw(os.Stdin.Fd())
	if err != nil {
		return fmt.Errorf("configure terminal: %w", err)
	}
	defer func() {
		if err := term.Restore(os.Stdin.Fd(), oldState); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("restore terminal: %w", err))
		}
	}()
	if err := session.Shell(); err != nil {
		return fmt.Errorf("start SSH shell: %w", err)
	}
	inputDone := make(chan error, 1)
	go func() {
		_, err := io.Copy(stdin, os.Stdin)
		inputDone <- errors.Join(err, stdin.Close())
	}()
	wait := make(chan error, 1)
	go func() { wait <- session.Wait() }()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case err := <-wait:
			if err != nil {
				return fmt.Errorf("SSH session: %w", err)
			}
			return nil
		case err := <-inputDone:
			inputDone = nil
			if err != nil {
				return fmt.Errorf("send SSH input: %w", err)
			}
		case <-ticker.C:
			w, h, err := term.GetSize(os.Stdout.Fd())
			if err != nil {
				return fmt.Errorf("get terminal size: %w", err)
			}
			if w != width || h != height {
				if err := session.WindowChange(h, w); err != nil {
					select {
					case waitErr := <-wait:
						if waitErr == nil {
							return nil
						}
						return fmt.Errorf("SSH session: %w", waitErr)
					default:
						return fmt.Errorf("resize SSH terminal: %w", err)
					}
				}
				width, height = w, h
			}
		}
	}
}

type countingWriter struct {
	writer  io.Writer
	written int
}

func (w *countingWriter) Write(p []byte) (int, error) {
	n, err := w.writer.Write(p)
	w.written += n
	return n, err
}

func defaultSSHIdentities() ([]string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("find home directory for SSH identity: %w", err)
	}
	sshDirectory := filepath.Join(home, ".ssh")
	return []string{
		filepath.Join(sshDirectory, "id_ed25519"),
		filepath.Join(sshDirectory, "id_ecdsa"),
		filepath.Join(sshDirectory, "id_rsa"),
	}, nil
}

func defaultIdentityAuth(agentClient agent.Agent, identities []string) ssh.ClientAuthCallback {
	agentTried := false
	nextIdentity := 0
	return func(ctx *ssh.ClientAuthContext) (ssh.AuthMethod, error) {
		if !slices.Contains(ctx.AllowedMethods, "publickey") {
			return nil, nil
		}
		if !agentTried {
			agentTried = true
			if agentClient != nil {
				keys, err := agentClient.Signers()
				if err != nil {
					return nil, fmt.Errorf("read SSH agent keys: %w", err)
				}
				if len(keys) != 0 {
					return ssh.PublicKeys(keys...), nil
				}
			}
		}
		for nextIdentity < len(identities) {
			identity := identities[nextIdentity]
			nextIdentity++
			signer, err := loadClientKey(identity)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			return ssh.PublicKeys(signer), nil
		}
		return nil, nil
	}
}

func promptSecret(prompt string) ([]byte, error) {
	if _, err := fmt.Fprint(os.Stderr, prompt); err != nil {
		return nil, err
	}
	value, err := term.ReadPassword(os.Stdin.Fd())
	if _, writeErr := fmt.Fprintln(os.Stderr); writeErr != nil {
		return nil, errors.Join(err, writeErr)
	}
	if err != nil {
		return nil, fmt.Errorf("read secret: %w", err)
	}
	return value, nil
}

func loadClientKey(path string) (ssh.Signer, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read SSH identity: %w", err)
	}
	defer clear(data)
	signer, err := ssh.ParsePrivateKey(data)
	var passphraseRequired *ssh.PassphraseMissingError
	if errors.As(err, &passphraseRequired) {
		passphrase, promptErr := promptSecret("SSH identity passphrase: ")
		if promptErr != nil {
			return nil, promptErr
		}
		defer clear(passphrase)
		signer, err = ssh.ParsePrivateKeyWithPassphrase(data, passphrase)
	}
	if err != nil {
		return nil, fmt.Errorf("parse SSH identity: %w", err)
	}
	return signer, nil
}

func hostKeyCallback(path string) ssh.HostKeyCallback {
	return func(hostname string, remote net.Addr, key ssh.PublicKey) (resultErr error) {
		lock := flock.New(path + ".lock")
		locked, err := lock.TryLock()
		if err != nil {
			return fmt.Errorf("lock known hosts: %w", err)
		}
		if !locked {
			return fmt.Errorf("known hosts file is in use")
		}
		defer func() {
			if err := lock.Close(); err != nil {
				resultErr = errors.Join(resultErr, fmt.Errorf("unlock known hosts: %w", err))
			}
		}()
		file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			return fmt.Errorf("open known hosts: %w", err)
		}
		defer func() {
			if err := file.Close(); err != nil {
				resultErr = errors.Join(resultErr, fmt.Errorf("close known hosts: %w", err))
			}
		}()
		info, err := os.Lstat(path)
		if err != nil {
			return fmt.Errorf("stat known hosts: %w", err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("known hosts path is not a regular file")
		}
		if runtime.GOOS != "windows" && info.Mode().Perm()&0o022 != 0 {
			return fmt.Errorf("known hosts file must not be writable by group or others")
		}
		check, err := knownhosts.New(path)
		if err != nil {
			return fmt.Errorf("read known hosts: %w", err)
		}
		err = check(hostname, remote, key)
		if err == nil {
			return nil
		}
		var keyErr *knownhosts.KeyError
		if !errors.As(err, &keyErr) || len(keyErr.Want) != 0 {
			return fmt.Errorf("SSH host key verification failed: %w", err)
		}
		if !term.IsTerminal(os.Stdin.Fd()) {
			return fmt.Errorf("unknown SSH host %s; verify and accept its host key in an interactive session", hostname)
		}
		if _, err := fmt.Fprintf(os.Stderr, "Unknown SSH host %s\nFingerprint: %s\nVerify this fingerprint independently. Trust this host? [yes/no] ", hostname, ssh.FingerprintSHA256(key)); err != nil {
			return err
		}
		answer, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil {
			return fmt.Errorf("read host key confirmation: %w", err)
		}
		if strings.TrimSpace(answer) != "yes" {
			return fmt.Errorf("SSH host key was not accepted")
		}
		if _, err := file.Seek(0, io.SeekEnd); err != nil {
			return fmt.Errorf("seek known hosts: %w", err)
		}
		if _, err := fmt.Fprintln(file, knownhosts.Line([]string{knownhosts.Normalize(hostname)}, key)); err != nil {
			return fmt.Errorf("save SSH host key: %w", err)
		}
		if err := file.Sync(); err != nil {
			return fmt.Errorf("sync known hosts: %w", err)
		}
		return nil
	}
}
