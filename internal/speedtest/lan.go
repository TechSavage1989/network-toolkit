package speedtest

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The LAN test speaks a small protocol of its own between two copies of
// Network Toolkit. One copy runs the server; the other connects with the
// server's access code. Every connection begins with one line:
//
//	NTKSPEED/1 <ping|download|upload> <seconds> <access code>\n
//
// and the server answers "OK\n" or "ERR <message>\n". Then:
//   - ping: the client sends 8 bytes and the server returns them, repeatedly;
//   - download: the server sends data for the given seconds and closes;
//   - upload: the client sends data, closes its sending side, and the server
//     answers "DONE <bytes>\n".
const (
	DefaultLANPort    = 5299
	lanMagic          = "NTKSPEED/1"
	lanLineLimit      = 128
	lanHandshakeLimit = 5 * time.Second
	lanMaxConnections = 2*MaxStreams + 4
	lanCodeLength     = 6
	lanFailureLimit   = 10
	lanFailureWindow  = time.Minute
	lanHistory        = 20
)

// ServerEvent records one finished connection to the LAN server.
type ServerEvent struct {
	Time    string  `json:"time"`
	Remote  string  `json:"remote"`
	Mode    string  `json:"mode"`
	Bytes   int64   `json:"bytes"`
	Seconds float64 `json:"seconds"`
	Streams int     `json:"streams"`
	Refused string  `json:"refused,omitempty"`
	began   time.Time
}

// ServerStatus is what the page shows about a running server.
type ServerStatus struct {
	Port      int           `json:"port"`
	Code      string        `json:"code"`
	Started   string        `json:"started"`
	Active    int           `json:"active"`
	Addresses []string      `json:"addresses"`
	Events    []ServerEvent `json:"events"`
}

// Server answers LAN speed tests from other copies of Network Toolkit.
type Server struct {
	listener net.Listener
	code     string
	started  time.Time
	port     int
	ctx      context.Context
	cancel   context.CancelFunc
	wg       sync.WaitGroup

	mu       sync.Mutex
	active   int
	conns    map[net.Conn]struct{}
	events   []ServerEvent
	failures map[string][]time.Time
}

// NewAccessCode returns a random six digit code.
func NewAccessCode() string {
	limit := big.NewInt(1_000_000)
	n, err := rand.Int(rand.Reader, limit)
	if err != nil {
		panic("speedtest: no system randomness")
	}
	return fmt.Sprintf("%06d", n.Int64())
}

// Listen starts a server on every interface at port (0 picks a free port).
func Listen(ctx context.Context, address string, port int) (*Server, error) {
	if port < 0 || port > 65535 {
		return nil, userError("Choose a port from 1 to 65535.", nil)
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(address, strconv.Itoa(port)))
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "address already in use") || strings.Contains(strings.ToLower(err.Error()), "only one usage") {
			return nil, userError(fmt.Sprintf("Port %d is already in use on this computer. Choose another port.", port), err)
		}
		return nil, userError(fmt.Sprintf("Could not listen on port %d. Choose another port or check that this app may accept connections.", port), err)
	}
	ctx, cancel := context.WithCancel(ctx)
	s := &Server{listener: listener, code: NewAccessCode(), started: time.Now().UTC(), ctx: ctx, cancel: cancel, conns: map[net.Conn]struct{}{}, failures: map[string][]time.Time{}}
	if addr, ok := listener.Addr().(*net.TCPAddr); ok {
		s.port = addr.Port
	}
	s.wg.Add(1)
	go s.serve()
	go func() { <-ctx.Done(); listener.Close() }()
	return s, nil
}

// Code is the access code clients must send.
func (s *Server) Code() string { return s.code }

// Port is the port the server listens on.
func (s *Server) Port() int { return s.port }

// Close stops the server and every connection.
func (s *Server) Close() {
	s.cancel()
	s.listener.Close()
	s.mu.Lock()
	for c := range s.conns {
		c.Close()
	}
	s.mu.Unlock()
	s.wg.Wait()
}

// Status returns a snapshot for the page.
func (s *Server) Status() ServerStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	events := make([]ServerEvent, len(s.events))
	copy(events, s.events)
	return ServerStatus{Port: s.port, Code: s.code, Started: s.started.Format(time.RFC3339), Active: s.active, Addresses: LocalAddresses(), Events: events}
}

// Active reports how many tests are connected now.
func (s *Server) Active() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active
}

// record adds a finished connection. The parallel connections of one test
// (same computer, same direction, started together) become one entry.
func (s *Server) record(e ServerEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e.Streams = 1
	for i := range s.events {
		last := &s.events[i]
		if i > 2*MaxStreams {
			break
		}
		if e.Refused == "" && last.Refused == "" && last.Remote == e.Remote && last.Mode == e.Mode && e.began.Sub(last.began).Abs() < 3*time.Second {
			last.Bytes += e.Bytes
			last.Streams++
			if e.Seconds > last.Seconds {
				last.Seconds = e.Seconds
			}
			return
		}
	}
	s.events = append([]ServerEvent{e}, s.events...)
	if len(s.events) > lanHistory {
		s.events = s.events[:lanHistory]
	}
}

func (s *Server) serve() {
	defer s.wg.Done()
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			if s.ctx.Err() != nil {
				return
			}
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				time.Sleep(50 * time.Millisecond)
				continue
			}
			return
		}
		s.mu.Lock()
		if s.active >= lanMaxConnections {
			s.mu.Unlock()
			_, _ = conn.Write([]byte("ERR The server is busy. Try again shortly.\n"))
			conn.Close()
			continue
		}
		s.active++
		s.conns[conn] = struct{}{}
		s.mu.Unlock()
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			defer func() {
				conn.Close()
				s.mu.Lock()
				s.active--
				delete(s.conns, conn)
				s.mu.Unlock()
			}()
			s.handle(conn)
		}()
	}
}

func remoteHost(conn net.Conn) string {
	host, _, err := net.SplitHostPort(conn.RemoteAddr().String())
	if err != nil {
		return conn.RemoteAddr().String()
	}
	return host
}

func (s *Server) tooManyFailures(host string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	cut := time.Now().Add(-lanFailureWindow)
	kept := s.failures[host][:0]
	for _, t := range s.failures[host] {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	s.failures[host] = kept
	return len(kept) >= lanFailureLimit
}

func (s *Server) fail(host string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.failures) > 1024 {
		s.failures = map[string][]time.Time{}
	}
	s.failures[host] = append(s.failures[host], time.Now())
}

// parseHello reads the first line of a connection.
func parseHello(line string) (mode string, seconds int, code string, err error) {
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) != 4 || fields[0] != lanMagic {
		return "", 0, "", errors.New("This is not a Network Toolkit speed test.")
	}
	mode = fields[1]
	if mode != "ping" && mode != "download" && mode != "upload" {
		return "", 0, "", errors.New("Unknown test.")
	}
	seconds, convErr := strconv.Atoi(fields[2])
	if convErr != nil || seconds < 1 || seconds > int(MaxDuration/time.Second)+5 {
		return "", 0, "", errors.New("Unsupported test length.")
	}
	return mode, seconds, fields[3], nil
}

func readLine(r *bufio.Reader) (string, error) {
	var b strings.Builder
	for b.Len() <= lanLineLimit {
		c, err := r.ReadByte()
		if err != nil {
			return "", err
		}
		if c == '\n' {
			return b.String(), nil
		}
		b.WriteByte(c)
	}
	return "", errors.New("line too long")
}

func (s *Server) handle(conn net.Conn) {
	host := remoteHost(conn)
	began := time.Now()
	event := ServerEvent{Time: began.UTC().Format(time.RFC3339), Remote: host, began: began}
	if s.tooManyFailures(host) {
		_, _ = conn.Write([]byte("ERR Too many wrong access codes. Wait a minute and try again.\n"))
		return
	}
	_ = conn.SetDeadline(time.Now().Add(lanHandshakeLimit))
	reader := bufio.NewReaderSize(conn, 64<<10)
	line, err := readLine(reader)
	if err != nil {
		return
	}
	mode, seconds, code, err := parseHello(line)
	if err != nil {
		_, _ = conn.Write([]byte("ERR " + err.Error() + "\n"))
		return
	}
	event.Mode = mode
	if subtle.ConstantTimeCompare([]byte(code), []byte(s.code)) != 1 {
		s.fail(host)
		event.Refused = "wrong access code"
		s.record(event)
		time.Sleep(300 * time.Millisecond)
		_, _ = conn.Write([]byte("ERR The access code is not right. Use the code shown on the other computer.\n"))
		return
	}
	if _, err := conn.Write([]byte("OK\n")); err != nil {
		return
	}
	limit := time.Duration(seconds)*time.Second + 5*time.Second
	_ = conn.SetDeadline(time.Now().Add(limit))
	var moved int64
	switch mode {
	case "ping":
		buf := make([]byte, 8)
		for s.ctx.Err() == nil {
			if _, err := io.ReadFull(reader, buf); err != nil {
				break
			}
			if _, err := conn.Write(buf); err != nil {
				break
			}
			moved += 8
		}
	case "download":
		end := time.Now().Add(time.Duration(seconds) * time.Second)
		offset := 0
		for s.ctx.Err() == nil && time.Now().Before(end) {
			n, err := conn.Write(payload[offset : offset+64<<10])
			moved += int64(n)
			if err != nil {
				break
			}
			offset = (offset + 64<<10) % len(payload)
		}
	case "upload":
		n, _ := io.Copy(io.Discard, reader)
		moved = n
		_, _ = fmt.Fprintf(conn, "DONE %d\n", n)
	}
	event.Bytes = moved
	event.Seconds = round2(time.Since(began).Seconds())
	if mode != "ping" {
		s.record(event)
	}
}

// LocalAddresses lists this computer's addresses that others can reach.
func LocalAddresses() []string {
	var out []string
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok || ipnet.IP.IsLoopback() || ipnet.IP.IsLinkLocalMulticast() {
				continue
			}
			if ip4 := ipnet.IP.To4(); ip4 != nil {
				if ip4.IsLinkLocalUnicast() {
					continue
				}
				out = append(out, ip4.String())
			}
		}
		if len(out) >= 16 {
			break
		}
	}
	return out
}

// LAN measures against another copy of Network Toolkit.
type LAN struct {
	Host string
	Port int
	Code string
}

func (l *LAN) address() string { return net.JoinHostPort(l.Host, strconv.Itoa(l.Port)) }

func (l *LAN) open(ctx context.Context, mode string, seconds int) (net.Conn, *bufio.Reader, error) {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", l.address())
	if err != nil {
		var netErr net.Error
		switch {
		case ctx.Err() != nil:
			return nil, nil, ctx.Err()
		case errors.As(err, &netErr) && netErr.Timeout():
			return nil, nil, userError(fmt.Sprintf("%s did not answer on port %d. Check the address, that its LAN speed test server is on, and that a firewall allows the port.", l.Host, l.Port), err)
		default:
			return nil, nil, userError(fmt.Sprintf("Could not connect to %s on port %d. Check the address and that its LAN speed test server is on.", l.Host, l.Port), err)
		}
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(lanHandshakeLimit))
	if _, err := fmt.Fprintf(conn, "%s %s %d %s\n", lanMagic, mode, seconds, l.Code); err != nil {
		stop()
		conn.Close()
		return nil, nil, userError("The connection closed before the test could start.", err)
	}
	reader := bufio.NewReaderSize(conn, 64<<10)
	line, err := readLine(reader)
	if err != nil {
		stop()
		conn.Close()
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		return nil, nil, userError(fmt.Sprintf("%s:%d is not a Network Toolkit LAN speed test server.", l.Host, l.Port), err)
	}
	if msg, ok := strings.CutPrefix(line, "ERR "); ok {
		stop()
		conn.Close()
		return nil, nil, userError(sanitizeMessage(msg), nil)
	}
	if line != "OK" {
		stop()
		conn.Close()
		return nil, nil, userError(fmt.Sprintf("%s:%d is not a Network Toolkit LAN speed test server.", l.Host, l.Port), nil)
	}
	_ = conn.SetDeadline(time.Time{})
	return &stoppingConn{Conn: conn, stop: stop}, reader, nil
}

type stoppingConn struct {
	net.Conn
	stop func() bool
}

func (c *stoppingConn) Close() error {
	c.stop()
	return c.Conn.Close()
}

// sanitizeMessage keeps a server's refusal readable and short.
func sanitizeMessage(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 0x20 && r != 0x7f {
			b.WriteRune(r)
		}
		if b.Len() >= 160 {
			break
		}
	}
	if b.Len() == 0 {
		return "The server refused the test."
	}
	return b.String()
}

func (l *LAN) Describe(context.Context) Info {
	return Info{Server: l.address()}
}

type lanPinger struct {
	conn   net.Conn
	reader *bufio.Reader
	buf    [8]byte
	seq    uint64
}

func (l *LAN) NewPinger(ctx context.Context) (Pinger, error) {
	conn, reader, err := l.open(ctx, "ping", int(MaxDuration/time.Second)+5)
	if err != nil {
		return nil, err
	}
	return &lanPinger{conn: conn, reader: reader}, nil
}

func (p *lanPinger) Ping(ctx context.Context) (time.Duration, error) {
	p.seq++
	for i := range 8 {
		p.buf[i] = byte(p.seq >> (8 * i))
	}
	deadline := time.Now().Add(2 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = p.conn.SetDeadline(deadline)
	began := time.Now()
	if _, err := p.conn.Write(p.buf[:]); err != nil {
		return 0, err
	}
	var echo [8]byte
	if _, err := io.ReadFull(p.reader, echo[:]); err != nil {
		return 0, err
	}
	rtt := time.Since(began)
	if echo != p.buf {
		return 0, errors.New("unexpected reply")
	}
	return rtt, nil
}

func (p *lanPinger) Close() { p.conn.Close() }

func secondsUntil(deadline time.Time) int {
	s := int(time.Until(deadline)/time.Second) + 1
	if s < 1 {
		s = 1
	}
	return s
}

func (l *LAN) Download(ctx context.Context, deadline time.Time, count func(int)) error {
	conn, reader, err := l.open(ctx, "download", secondsUntil(deadline))
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(deadline)
	buf := make([]byte, 64<<10)
	for {
		n, err := reader.Read(buf)
		if n > 0 {
			count(n)
		}
		if err != nil {
			return nil
		}
	}
}

func (l *LAN) Upload(ctx context.Context, deadline time.Time, count func(int)) error {
	conn, reader, err := l.open(ctx, "upload", secondsUntil(deadline))
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetWriteDeadline(deadline)
	offset := 0
	for ctx.Err() == nil && time.Now().Before(deadline) {
		n, err := conn.Write(payload[offset : offset+64<<10])
		if n > 0 {
			count(n)
		}
		if err != nil {
			break
		}
		offset = (offset + 64<<10) % len(payload)
	}
	if tcp, ok := conn.(*stoppingConn).Conn.(*net.TCPConn); ok {
		_ = tcp.CloseWrite()
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		_, _ = readLine(reader)
	}
	return nil
}

func (l *LAN) Close() {}
