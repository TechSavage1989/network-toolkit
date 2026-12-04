package terminal

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestTelnetSavedLoginRequestRules(t *testing.T) {
	req := ConnectRequest{Type: "telnet", Host: "127.0.0.1", Port: 23, CredentialID: "saved", Username: "operator", Password: "fixture-telnet-secret", PrivateKey: "k", Passphrase: "p"}
	got, err := normalizeRequest(req)
	if err != nil || got.Password != "fixture-telnet-secret" || got.Username != "operator" || got.CredentialID != "saved" || got.PrivateKey != "" || got.Passphrase != "" || got.AuthMethod != "password" {
		t.Fatalf("saved Telnet login not kept for the opener: %v %#v", err, got)
	}
	assertNoRetainedAuthentication(t, reconnectSettings(got))
	for _, bad := range []ConnectRequest{
		{Type: "telnet", Host: "127.0.0.1", CredentialID: "saved", Username: "op\x00", Password: "x"},
		{Type: "telnet", Host: "127.0.0.1", CredentialID: "saved", Username: "op", Password: "x\ry"},
		{Type: "telnet", Host: "127.0.0.1", CredentialID: "saved", Username: "op", Password: strings.Repeat("x", 16*1024+1)},
	} {
		if _, err := normalizeRequest(bad); err == nil {
			t.Fatalf("unsafe Telnet login accepted: %#v", bad)
		}
	}
	if newTelnetLogin(ConnectRequest{Password: "x"}, time.Now()) != nil {
		t.Fatal("a typed password started an automatic Telnet login")
	}
}

func TestTelnetPromptRecognition(t *testing.T) {
	for line, want := range map[string]string{
		"login: ":                  "username",
		"Username:":                "username",
		"User Name:":               "username",
		"\x1b[1mUser:\x1b[0m ":     "username",
		"Password:":                "password",
		"password: ":               "password",
		"PASSCODE:":                "password",
		"Last login: Mon":          "",
		"Enter your password now":  "",
		"switch#":                  "",
		"User Access Verification": "",
		"Last login:":              "",
		"switch login: ":           "username",
		"operator's password:":     "password",
		"Please enter the login:":  "",
	} {
		if got := telnetPromptKind([]byte(line)); got != want {
			t.Errorf("%q = %q, want %q", line, got, want)
		}
	}
}

// telnetLoginServer is a loopback stand-in for a device: it shows a banner,
// asks for a username and a password, and records what it received.
type telnetLoginServer struct {
	addr     string
	mu       sync.Mutex
	received []string
	prompts  []string
}

func newTelnetLoginServer(t *testing.T, prompts []string, split bool) *telnetLoginServer {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	s := &telnetLoginServer{addr: listener.Addr().String(), prompts: prompts}
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		if split {
			// "Last login:" arrives first and the rest later: never a prompt.
			conn.Write([]byte("Welcome\r\nLast login:"))
			time.Sleep(400 * time.Millisecond)
			conn.Write([]byte(" Mon from 192.0.2.10\r\n"))
			// Anything sent before the first prompt is an answer to the banner.
			conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
			if early, _ := readTelnetLine(bufio.NewReader(conn)); early != "" {
				s.mu.Lock()
				s.received = append(s.received, "early:"+early)
				s.mu.Unlock()
			}
			conn.SetReadDeadline(time.Time{})
		} else {
			conn.Write([]byte("Welcome\r\n"))
		}
		reader := bufio.NewReader(conn)
		for _, prompt := range s.prompts {
			conn.Write([]byte(prompt))
			line, err := readTelnetLine(reader)
			if err != nil {
				return
			}
			s.mu.Lock()
			s.received = append(s.received, line)
			s.mu.Unlock()
		}
		conn.Write([]byte("\r\nswitch# "))
		time.Sleep(2 * time.Second)
	}()
	return s
}

// readTelnetLine reads up to CR NUL / CR LF, skipping Telnet negotiation.
func readTelnetLine(r *bufio.Reader) (string, error) {
	var out []byte
	for {
		b, err := r.ReadByte()
		if err != nil {
			return string(out), err
		}
		switch {
		case b == tnIAC:
			cmd, _ := r.ReadByte()
			if cmd == tnSB {
				for {
					x, _ := r.ReadByte()
					if x == tnIAC {
						if y, _ := r.ReadByte(); y == tnSE {
							break
						}
					}
				}
			} else if cmd >= tnWILL && cmd <= tnDONT {
				r.ReadByte()
			}
		case b == '\r':
			r.ReadByte() // NUL or LF
			return string(out), nil
		default:
			out = append(out, b)
		}
	}
}

func (s *telnetLoginServer) lines() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.received...)
}

func connectTelnetLogin(t *testing.T, addr string, credential bool) (*Manager, SessionInfo) {
	t.Helper()
	host, portText, _ := net.SplitHostPort(addr)
	port := 0
	for _, c := range portText {
		port = port*10 + int(c-'0')
	}
	m := sshManager(t, t.TempDir())
	req := ConnectRequest{Type: "telnet", Host: host, Port: port, Cols: 80, Rows: 24}
	if credential {
		req.CredentialID, req.Username, req.Password = "fixture-saved-telnet", "operator", "fixture-telnet-secret"
	}
	info, err := m.Connect(req)
	if err != nil {
		t.Fatal(err)
	}
	return m, info
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func assertTelnetSecretHidden(t *testing.T, m *Manager, id string) {
	t.Helper()
	batch, err := m.Events(context.Background(), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(batch)
	if bytes.Contains(raw, []byte("fixture-telnet-secret")) {
		t.Fatal("the saved Telnet password reached the session events")
	}
	for _, event := range batch.Events {
		if bytes.Contains(event.Data, []byte("fixture-telnet-secret")) {
			t.Fatal("the saved Telnet password reached the terminal output")
		}
	}
	m.mu.Lock()
	retained := m.sessions[id].request
	m.mu.Unlock()
	assertNoRetainedAuthentication(t, retained)
}

func TestTelnetSavedLoginAnswersUsernameAndPassword(t *testing.T) {
	server := newTelnetLoginServer(t, []string{"Username: ", "Password: "}, true)
	m, info := connectTelnetLogin(t, server.addr, true)
	waitFor(t, "both answers", func() bool { return len(server.lines()) == 2 })
	if got := server.lines(); got[0] != "operator" || got[1] != "fixture-telnet-secret" {
		t.Fatalf("device received %q", got)
	}
	assertTelnetSecretHidden(t, m, info.ID)
}

func TestTelnetSavedLoginAnswersPasswordOnlyDevices(t *testing.T) {
	server := newTelnetLoginServer(t, []string{"\r\nUser Access Verification\r\n\r\nPassword: "}, false)
	m, info := connectTelnetLogin(t, server.addr, true)
	waitFor(t, "the password", func() bool { return len(server.lines()) == 1 })
	if got := server.lines(); got[0] != "fixture-telnet-secret" {
		t.Fatalf("device received %q", got)
	}
	assertTelnetSecretHidden(t, m, info.ID)
}

func TestTelnetSavedLoginNeverRepeatsARejectedLogin(t *testing.T) {
	server := newTelnetLoginServer(t, []string{"login: ", "Password: ", "\r\nLogin incorrect\r\nlogin: "}, false)
	m, info := connectTelnetLogin(t, server.addr, true)
	waitFor(t, "the first attempt", func() bool { return len(server.lines()) == 2 })
	time.Sleep(3 * telnetLoginSettle)
	if got := server.lines(); len(got) != 2 {
		t.Fatalf("the login was repeated after a rejection: %q", got)
	}
	assertTelnetSecretHidden(t, m, info.ID)
}

func TestTelnetWithoutSavedCredentialAnswersNothing(t *testing.T) {
	server := newTelnetLoginServer(t, []string{"login: "}, false)
	connectTelnetLogin(t, server.addr, false)
	time.Sleep(4 * telnetLoginSettle)
	if got := server.lines(); len(got) != 0 {
		t.Fatalf("a Telnet session without a saved credential answered %q", got)
	}
}

func TestTelnetSavedLoginForgetsTheSecret(t *testing.T) {
	login := newTelnetLogin(ConnectRequest{CredentialID: "saved", Username: "u", Password: "fixture-telnet-secret"}, time.Now())
	password := login.password
	login.observe([]byte("Password: "))
	answer, done := login.answer(time.Now())
	if answer == nil || !done || answer.echo {
		t.Fatalf("password answer wrong: %#v %v", answer, done)
	}
	login.clear()
	if !bytes.Equal(password, make([]byte, len(password))) || login.password != nil {
		t.Fatal("the saved password stayed in memory after the login")
	}
	late := newTelnetLogin(ConnectRequest{CredentialID: "saved", Username: "u", Password: "x"}, time.Now().Add(-2*telnetLoginWindow))
	late.observe([]byte("Password: "))
	if answer, done := late.answer(time.Now()); answer != nil || !done {
		t.Fatal("a prompt after the login window was answered")
	}
}
