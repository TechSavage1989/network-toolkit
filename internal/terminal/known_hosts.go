package terminal

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"networktoolkit/internal/sharedfile"
)

const maxKnownHostFile = 4 * 1024 * 1024
const maxKnownHosts = 2048

type KnownHostInfo struct {
	Host        string `json:"host"`
	KeyType     string `json:"keyType"`
	Fingerprint string `json:"fingerprint"`
	AddedAt     string `json:"addedAt"`
	UpdatedAt   string `json:"updatedAt"`
}

type knownHostEntry struct {
	KnownHostInfo
	Key []byte `json:"key"`
}

type knownHostDocument struct {
	Version int              `json:"version"`
	Hosts   []knownHostEntry `json:"hosts"`
}

type knownHostStore struct {
	mu      sync.Mutex
	path    string
	entries map[string]knownHostEntry
	err     error
	// The trust file could not be loaded when the app started. As before, that
	// needs a repair and a restart; it is never retried.
	startErr error
	// The file as last read or written. Several apps of one data folder use
	// the same trust file, so it is read again whenever it has changed.
	seen [sha256.Size]byte
	// lock orders changes to the file between those apps (nil in tests of a
	// single store). It is held only while the file is read and replaced.
	lock func() (func(), error)
	// trustNew, when it says so, trusts and remembers a host key never seen
	// for its address without asking (the Password manager's "Ask before
	// trusting a new SSH host key" turned off). A changed key always asks.
	trustNew func() bool
}

func loadKnownHostStore(dataDir string) (*knownHostStore, error) {
	store := &knownHostStore{path: filepath.Join(dataDir, "Network_Toolkit.ssh_known_hosts.json"), entries: map[string]knownHostEntry{}}
	err := store.load()
	if err != nil {
		store.startErr = fmt.Errorf("SSH known-host trust file %s could not be loaded; repair or deliberately rename that file, then restart Network Toolkit before using SSH: %w", store.path, err)
		store.err = store.startErr
	}
	return store, store.err
}

func (s *knownHostStore) load() error {
	entries, seen, err := s.read()
	if err != nil {
		return err
	}
	s.entries, s.seen = entries, seen
	return nil
}

// refreshLocked reads the trust file again when another app changed it. While
// the file cannot be read, SSH is refused: trust is never guessed, reset or
// replaced. That lasts as long as the file is unreadable and no longer: the
// next call reads it again, so one failed read (another program held the file
// for a moment) does not disable SSH until the app is restarted. A file that
// was unreadable when the app started still needs a restart, as before.
// Callers hold s.mu.
func (s *knownHostStore) refreshLocked() {
	if s.startErr != nil {
		s.err = s.startErr
		return
	}
	entries, seen, err := s.read()
	if err != nil {
		s.err = fmt.Errorf("SSH known-host trust file %s cannot be read right now, so SSH is refused until it can be; if this stays, repair or deliberately rename that file: %w", s.path, err)
		return
	}
	if s.err != nil || seen != s.seen || s.entries == nil {
		s.entries, s.seen = entries, seen
	}
	s.err = nil
}

// transaction runs change with the cross-app lock held and the newest trust
// file loaded. Callers hold s.mu.
func (s *knownHostStore) transactionLocked(change func() error) error {
	if s.lock != nil {
		release, err := s.lock()
		if err != nil {
			return fmt.Errorf("SSH host trust is in use by another Network Toolkit app: %w", err)
		}
		defer release()
	}
	s.refreshLocked()
	if s.err != nil {
		return s.err
	}
	return change()
}

// read returns the entries of the trust file and a digest of its bytes.
func (s *knownHostStore) read() (map[string]knownHostEntry, [sha256.Size]byte, error) {
	entries := map[string]knownHostEntry{}
	var seen [sha256.Size]byte
	info, err := os.Lstat(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return entries, seen, nil
	}
	if err != nil {
		return nil, seen, err
	}
	if !info.Mode().IsRegular() {
		return nil, seen, errors.New("trust file must be a regular file")
	}
	if info.Size() > maxKnownHostFile {
		return nil, seen, errors.New("trust file exceeds the 4 MiB limit")
	}
	// Another app of the data folder may replace the file at this moment.
	file, err := sharedfile.Open(s.path)
	if err != nil {
		return nil, seen, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxKnownHostFile+1))
	if err != nil {
		return nil, seen, err
	}
	if len(raw) > maxKnownHostFile {
		return nil, seen, errors.New("trust file exceeds the 4 MiB limit")
	}
	seen = sha256.Sum256(raw)
	if seen == s.seen && s.entries != nil && s.err == nil {
		return s.entries, seen, nil // Unchanged since it was last read.
	}
	if err := decodeKnownHosts(raw, entries); err != nil {
		return nil, seen, err
	}
	return entries, seen, nil
}

// decodeKnownHosts strictly validates a trust file into entries.
func decodeKnownHosts(raw []byte, entries map[string]knownHostEntry) error {
	var document knownHostDocument
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&document); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("trust file contains trailing data")
	}
	if document.Version != 1 || len(document.Hosts) > maxKnownHosts {
		return errors.New("unsupported trust-file version or excessive host count")
	}
	for _, entry := range document.Hosts {
		host, portText, err := net.SplitHostPort(entry.Host)
		if err != nil {
			return errors.New("trust file contains an invalid host endpoint")
		}
		normalized, err := normalizeHost(host)
		port, portErr := strconv.Atoi(portText)
		if err != nil || portErr != nil || port < 1 || port > 65535 || entry.Host != net.JoinHostPort(normalized, strconv.Itoa(port)) {
			return errors.New("trust file contains a noncanonical host endpoint")
		}
		if len(entry.Key) == 0 || len(entry.Key) > 16*1024 {
			return errors.New("trust file contains an invalid public key size")
		}
		key, err := ssh.ParsePublicKey(entry.Key)
		if err != nil {
			return errors.New("trust file contains an invalid SSH public key")
		}
		if _, certificate := key.(*ssh.Certificate); certificate {
			return errors.New("SSH host certificate entries are not supported")
		}
		if entry.KeyType != key.Type() || entry.Fingerprint != ssh.FingerprintSHA256(key) {
			return errors.New("trust-file fingerprint does not match its public key")
		}
		if _, err := time.Parse(time.RFC3339Nano, entry.AddedAt); err != nil {
			return errors.New("trust file contains an invalid timestamp")
		}
		if _, err := time.Parse(time.RFC3339Nano, entry.UpdatedAt); err != nil {
			return errors.New("trust file contains an invalid timestamp")
		}
		if _, duplicate := entries[entry.Host]; duplicate {
			return errors.New("trust file repeats a host endpoint")
		}
		entries[entry.Host] = entry
	}
	return nil
}

// SetTrustNewHostKeys sets the choice of trusting new SSH host keys without
// asking. A changed host key is never affected.
func (m *Manager) SetTrustNewHostKeys(trust func() bool) {
	if m.known == nil {
		return
	}
	m.known.mu.Lock()
	m.known.trustNew = trust
	m.known.mu.Unlock()
}

// SetKnownHostLock supplies the lock that orders changes to the trust file
// between the apps of one data folder.
func (m *Manager) SetKnownHostLock(lock func() (func(), error)) {
	if m.known == nil {
		return
	}
	m.known.mu.Lock()
	m.known.lock = lock
	m.known.mu.Unlock()
}

// loadError reports whether the trust file can be used right now.
func (s *knownHostStore) loadError() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshLocked()
	return s.err
}

func (m *Manager) KnownHosts() ([]KnownHostInfo, error) {
	if m.known == nil {
		return []KnownHostInfo{}, nil
	}
	return m.known.list()
}

func (s *knownHostStore) list() ([]KnownHostInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshLocked()
	if s.err != nil {
		return nil, s.err
	}
	rows := make([]KnownHostInfo, 0, len(s.entries))
	for _, entry := range s.entries {
		rows = append(rows, entry.KnownHostInfo)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Host < rows[j].Host })
	return rows, nil
}

func (m *Manager) RemoveKnownHost(host string) error {
	if m.known == nil {
		return ErrNotFound
	}
	s := m.known
	s.mu.Lock()
	defer s.mu.Unlock()
	// Remove from the list as it is on disk now, so a host another app has
	// just trusted is kept.
	return s.transactionLocked(func() error {
		if _, exists := s.entries[host]; !exists {
			return ErrNotFound
		}
		next := make(map[string]knownHostEntry, len(s.entries)-1)
		for endpoint, entry := range s.entries {
			if endpoint != host {
				next[endpoint] = entry
			}
		}
		if err := s.persist(next); err != nil {
			return err
		}
		s.entries = next
		return nil
	})
}

func (s *knownHostStore) verify(ctx context.Context, endpoint string, key ssh.PublicKey, prompt func(context.Context, Prompt) (PromptReply, error)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, certificate := key.(*ssh.Certificate); certificate {
		return errors.New("SSH host certificates are not supported; a raw host key is required")
	}
	wire := append([]byte(nil), key.Marshal()...)
	if len(wire) > 16*1024 {
		return errors.New("SSH host public key exceeds its limit")
	}
	s.mu.Lock()
	s.refreshLocked() // A key another app of this data folder saved is trusted here too.
	previous, exists := s.entries[endpoint]
	loadErr := s.err
	s.mu.Unlock()
	if loadErr != nil {
		return loadErr
	}
	if exists && bytes.Equal(previous.Key, wire) {
		return nil
	}
	host, portText, err := net.SplitHostPort(endpoint)
	if err != nil {
		return errors.New("invalid SSH host-key endpoint")
	}
	port, _ := strconv.Atoi(portText)
	fingerprint := ssh.FingerprintSHA256(key)
	challenge := Prompt{Kind: "host-key", Title: "Verify SSH host key", Host: host, Port: port,
		Algorithm: key.Type(), Fingerprint: fingerprint, Changed: exists,
		Message: "This host key is not remembered. Compare the SHA256 fingerprint with a trusted source before accepting it.", Actions: []string{"reject", "once", "save"}}
	if exists {
		challenge.Title = "SSH host key changed"
		challenge.Message = "The server key differs from the remembered key. Verify the new fingerprint independently. Replacement requires typing the exact new SHA256 fingerprint."
		challenge.PreviousFingerprints = []string{previous.Fingerprint}
		challenge.Actions = []string{"reject", "replace"}
	}
	s.mu.Lock()
	trustNew := s.trustNew
	s.mu.Unlock()
	var reply PromptReply
	if !exists && trustNew != nil && trustNew() {
		reply = PromptReply{Action: "save"}
	} else if reply, err = prompt(ctx, challenge); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !exists && reply.Action != "once" && reply.Action != "save" {
		return errors.New("SSH host key was not accepted")
	}
	if exists && (reply.Action != "replace" || reply.Fingerprint != fingerprint) {
		return errors.New("changed SSH host key was not explicitly verified")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// The decision is checked against, and saved into, the trust file as it
	// is on disk now: this app or another one may have changed it while the
	// prompt was open.
	return s.transactionLocked(func() error {
		current, currentExists := s.entries[endpoint]
		if currentExists && bytes.Equal(current.Key, wire) {
			return nil
		}
		if currentExists != exists || currentExists && !bytes.Equal(current.Key, previous.Key) {
			return errors.New("the remembered SSH host key changed while confirmation was pending; reconnect and verify it again")
		}
		if reply.Action == "once" {
			return nil
		}
		if !exists && len(s.entries) >= maxKnownHosts {
			return errors.New("known-host store reached its 2048-host limit")
		}
		now := timestamp()
		entry := knownHostEntry{KnownHostInfo: KnownHostInfo{Host: endpoint, KeyType: key.Type(), Fingerprint: fingerprint, AddedAt: now, UpdatedAt: now}, Key: wire}
		if exists {
			entry.AddedAt = previous.AddedAt
		}
		next := make(map[string]knownHostEntry, len(s.entries)+1)
		for address, old := range s.entries {
			next[address] = old
		}
		next[endpoint] = entry
		if err := s.persist(next); err != nil {
			return fmt.Errorf("save verified SSH host key: %w", err)
		}
		s.entries = next
		return nil
	})
}

// persist writes a new complete document before replacing the old file. A
// failure leaves the in-memory trust and previous file intact.
func (s *knownHostStore) persist(entries map[string]knownHostEntry) error {
	document := knownHostDocument{Version: 1, Hosts: make([]knownHostEntry, 0, len(entries))}
	for _, entry := range entries {
		document.Hosts = append(document.Hosts, entry)
	}
	sort.Slice(document.Hosts, func(i, j int) bool { return document.Hosts[i].Host < document.Hosts[j].Host })
	raw, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if len(raw) > maxKnownHostFile {
		return errors.New("known-host file would exceed its 4 MiB limit")
	}
	directory := filepath.Dir(s.path)
	if err := os.MkdirAll(directory, 0700); err != nil {
		return err
	}
	if info, err := os.Lstat(s.path); err == nil && !info.Mode().IsRegular() {
		return errors.New("trust file must be a regular file")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	temporary, err := os.CreateTemp(directory, ".ssh-known-hosts-")
	if err != nil {
		return err
	}
	path := temporary.Name()
	defer os.Remove(path)
	if err := temporary.Chmod(0600); err != nil {
		temporary.Close()
		return err
	}
	if _, err := temporary.Write(raw); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	// Another app of the data folder may have the file open for reading.
	if err := sharedfile.Replace(path, s.path); err != nil {
		return err
	}
	s.seen = sha256.Sum256(raw)
	return nil
}
