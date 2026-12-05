package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
)

// The File Transfer client (web/assets/remote-browser.js with
// transfer-client-layout.js): connection sidebar, two file panes, toolbar,
// active session tools and the transfer queue. Requests are the page's own:
// POST /api/remote-browser, GET /api/transfer/local and
// POST /api/transfer/local-files.

type rbConfig struct {
	Host             string  `json:"host"`
	Port             int     `json:"port"`
	Username         string  `json:"username"`
	AuthMode         string  `json:"authMode"`
	KeyPath          string  `json:"keyPath"`
	Fingerprint      string  `json:"fingerprint"`
	SSHCompatibility string  `json:"sshCompatibility,omitempty"`
	AutoContinue     *bool   `json:"sshAutoContinueNotices,omitempty"`
	Security         string  `json:"security"`
	CredentialID     string  `json:"credentialId"`
	ProfileName      string  `json:"profileName"`
	LocalPath        string  `json:"localPath"`
	RemotePath       string  `json:"remotePath"`
	Split            float64 `json:"split"`

	password, passphrase, privateKey string
}

func defaultRBConfig(k string) rbConfig {
	if k == "ftp" {
		return rbConfig{Port: 21, AuthMode: "password", Security: "explicit", Split: 50}
	}
	on := true
	return rbConfig{Port: 22, AuthMode: "password", Security: "ssh", SSHCompatibility: "auto", AutoContinue: &on, Split: 50}
}

type rbPane struct {
	owner    *rbClient
	side     string
	path     string
	parent   string
	home     string
	entries  []rbEntry
	drives   []rbDrive
	history  []string
	index    int
	filter   string
	sort     string
	reverse  bool
	selected map[string]bool
	anchor   int
	cursor   int
	loading  bool
	loaded   bool
	request  int
	message  string
	lists    []*fileList
	paths    []*ui.TextField
	crumbs   *ui.Box
	count    *ui.Label
	selNote  *ui.Label
	drivesBx *ui.Box
	filterBx *ui.TextField
}

type rbDrive struct {
	Path  string `json:"path"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
}

func newRBPane(c *rbClient, side string) *rbPane {
	return &rbPane{owner: c, side: side, sort: "name", selected: map[string]bool{}, anchor: -1, cursor: -1, index: -1}
}

// visible is the filtered, sorted listing.
func (p *rbPane) visible() []rbEntry {
	f := strings.ToLower(strings.TrimSpace(p.filter))
	out := make([]rbEntry, 0, len(p.entries))
	for _, e := range p.entries {
		if f == "" || strings.Contains(strings.ToLower(e.Name), f) {
			out = append(out, e)
		}
	}
	sortEntries(out, p.sort, p.reverse)
	return out
}

func (p *rbPane) setSort(key string) {
	if p.sort == key {
		p.reverse = !p.reverse
	} else {
		p.sort, p.reverse = key, false
	}
	p.anchor, p.cursor = -1, -1
}

func (p *rbPane) chosen() []rbEntry {
	var out []rbEntry
	for _, e := range p.visible() {
		if p.selected[e.Path] {
			out = append(out, e)
		}
	}
	return out
}

type rbActivity struct{ time, text, kind string }

type rbClient struct {
	autoSession string
	page        *transferPage
	k           string // "ssh" or "ftp"
	cfg         rbConfig
	local       *rbPane
	remote      *rbPane
	active      string
	connected   bool
	connecting  bool
	connID      string
	sessionID   string
	busy        bool
	cancel      bool
	epoch       int
	activity    []rbActivity
	note        string
	noteKind    string
	source      string
	profileID   string
	sessions    []rbSession
	creds       []rbCredential
	clip        *rbClip
	overwrite   bool
	credHooked  bool
	savingCred  bool

	view       *rbView   // the File Transfer page's view
	views      []*rbView // every view showing this client (page, editor panels)
	settingsUI *ui.Box
}

type rbSession struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	// Revision is the session's ownership revision (revisionFor).
	Revision uint64 `json:"revision"`
}

type rbCredential struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Username string `json:"username"`
	Kind     string `json:"kind"`
}

type rbClip struct {
	side  string
	epoch int
	items []rbEntry
}

func newRBClient(p *transferPage, k string) *rbClient {
	c := &rbClient{page: p, k: k, cfg: defaultRBConfig(k), active: "remote", source: "manual"}
	c.local, c.remote = newRBPane(c, "local"), newRBPane(c, "remote")
	c.loadSaved()
	c.local.path, c.remote.path = c.cfg.LocalPath, c.cfg.RemotePath
	return c
}

func (c *rbClient) loadSaved() {
	st := c.page.store
	if st == nil {
		return
	}
	var all map[string]json.RawMessage
	if !st.Get("remoteBrowserSettings", &all) {
		return
	}
	raw, ok := all[c.k]
	if !ok {
		return
	}
	saved := defaultRBConfig(c.k)
	if json.Unmarshal(raw, &saved) != nil {
		return
	}
	if c.k == "ssh" {
		if saved.SSHCompatibility != "strict" {
			saved.SSHCompatibility = "auto"
		}
		if saved.AutoContinue == nil {
			on := true
			saved.AutoContinue = &on
		}
	}
	if saved.Split == 0 {
		saved.Split = 50
	}
	saved.Split = math.Max(26, math.Min(74, saved.Split))
	c.cfg = saved
}

// remember is remember(k): the connection settings without secrets.
func (c *rbClient) remember() {
	st := c.page.store
	if st == nil {
		return
	}
	all := map[string]any{}
	var existing map[string]json.RawMessage
	if st.Get("remoteBrowserSettings", &existing) {
		for k, v := range existing {
			all[k] = v
		}
	}
	c.cfg.LocalPath, c.cfg.RemotePath = c.local.path, c.remote.path
	cfg := c.cfg
	if c.k == "ftp" {
		cfg.AutoContinue, cfg.SSHCompatibility = nil, ""
	}
	all[c.k] = cfg
	st.Set("remoteBrowserSettings", all)
}

func (c *rbClient) proto() string {
	if c.k == "ssh" {
		return "SFTP"
	}
	return "FTP"
}

func (c *rbClient) log(text, kind string) {
	c.activity = append([]rbActivity{{resultTimeNoMillis(time.Now(), false), text, kind}}, c.activity...)
	if len(c.activity) > 120 {
		c.activity = c.activity[:120]
	}
	c.refreshView()
}

func (c *rbClient) setNote(text, kind string) {
	c.note, c.noteKind = text, kind
	c.refreshView()
}

func (c *rbClient) refreshView() {
	for _, v := range c.views {
		v.update()
	}
	c.page.layout()
}

// ---- Engine requests ----

func (c *rbClient) ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 10*time.Minute)
}

// payload is requestPayload: an open connection is named by its id; any
// other request carries the settings, a saved credential by reference only.
func (c *rbClient) payload(action string, extra map[string]any) (map[string]any, error) {
	body := map[string]any{"protocol": c.k, "action": action}
	if c.k == "ssh" && action != "connect" && action != "fingerprint" {
		switch {
		case c.connID != "":
			body["connectionId"] = c.connID
		case c.sessionID != "":
			body["sessionId"] = c.sessionID
		default:
			return nil, fmt.Errorf("Connect to an SSH/SFTP session before using remote files.")
		}
		for k, v := range extra {
			body[k] = v
		}
		return body, nil
	}
	cfg := c.cfg
	body["host"] = strings.TrimSpace(cfg.Host)
	body["port"] = cfg.Port
	body["username"] = strings.TrimSpace(cfg.Username)
	body["password"] = cfg.password
	body["keyPath"] = cfg.KeyPath
	body["privateKey"] = cfg.privateKey
	body["passphrase"] = cfg.passphrase
	body["authMode"] = cfg.AuthMode
	body["fingerprint"] = strings.TrimSpace(cfg.Fingerprint)
	body["security"] = cfg.Security
	if c.k == "ssh" {
		body["sshCompatibility"] = cfg.SSHCompatibility
		body["sshAutoContinueNotices"] = cfg.AutoContinue != nil && *cfg.AutoContinue
	}
	credential := cfg.CredentialID
	if c.k == "ftp" && cfg.password != "" {
		credential = ""
	}
	if credential != "" && action != "fingerprint" {
		cred := c.credential(credential)
		if cred == nil {
			return nil, fmt.Errorf("The saved credential is no longer available. Choose another one.")
		}
		if cred.Kind == "ssh-key" && c.k == "ftp" {
			return nil, fmt.Errorf("FTPS requires a saved password credential.")
		}
		body["credentialId"] = cred.ID
		if cred.Username != "" {
			body["username"] = cred.Username
		}
		body["authMode"] = "password"
		if cred.Kind == "ssh-key" {
			body["authMode"] = "key"
		}
		for _, f := range []string{"password", "privateKey", "passphrase", "keyPath"} {
			delete(body, f)
		}
	}
	if action == "fingerprint" {
		for _, f := range []string{"password", "privateKey", "passphrase", "keyPath", "credentialId"} {
			delete(body, f)
		}
	}
	for k, v := range extra {
		body[k] = v
	}
	return body, nil
}

var rbClosed = regexp.MustCompile(`(?i)SFTP connection (?:is |was )?(?:closed|not found|not connected)|SSH terminal is not available|SSH terminal is not connected|SSH connection (?:is )?closed|^EOF$|unexpected EOF|connection reset by peer|use of closed network connection|broken pipe`)

// remoteCall runs one /api/remote-browser request off the UI thread's
// caller (the caller is already off it).
func (c *rbClient) remoteCall(action string, extra map[string]any, out any) error {
	body, err := c.payload(action, extra)
	if err != nil {
		return err
	}
	ctx, cancel := c.ctx()
	defer cancel()
	err = c.page.shell.Engine.Post(ctx, "/api/remote-browser", body, out)
	if err != nil && c.k == "ssh" && action != "connect" && action != "fingerprint" && action != "open-terminal" && rbClosed.MatchString(err.Error()) {
		c.page.shell.Post(func() {
			c.invalidate(true)
			c.setNote("The SSH/SFTP connection closed. Use Reconnect to connect again.", "error")
		})
	}
	return err
}

func (c *rbClient) localGet(path string, out any) error {
	ctx, cancel := c.ctx()
	defer cancel()
	q := ""
	if path != "" {
		q = "?path=" + url.QueryEscape(path)
	}
	return c.page.shell.Engine.Get(ctx, "/api/transfer/local"+q, out)
}

func (c *rbClient) localAction(body map[string]any) error {
	ctx, cancel := c.ctx()
	defer cancel()
	return c.page.shell.Engine.Post(ctx, "/api/transfer/local-files", body, nil)
}

type rbListing struct {
	Path         string    `json:"path"`
	Parent       string    `json:"parent"`
	Separator    string    `json:"separator"`
	Drives       []rbDrive `json:"drives"`
	Entries      []rbEntry `json:"entries"`
	ConnectionID string    `json:"connectionId"`
	Fingerprint  string    `json:"fingerprint"`
	Content      string    `json:"content"`
	Binary       bool      `json:"binary"`
}

// load lists a folder on one side; history records it unless replace.
func (c *rbClient) load(side, path string, replace bool) {
	p := c.pane(side)
	p.request++
	req, epoch := p.request, c.epoch
	p.loading = true
	p.message = "Loading..."
	c.refreshView()
	Go(c.page.shell, func() (rbListing, error) {
		var l rbListing
		var err error
		if side == "local" {
			err = c.localGet(path, &l)
		} else {
			if path == "" {
				path = "."
			}
			err = c.remoteCall("list", map[string]any{"path": path}, &l)
		}
		return l, err
	}, func(l rbListing, err error) {
		if req != p.request || (side == "remote" && epoch != c.epoch) {
			return
		}
		p.loading = false
		if err != nil {
			p.message = err.Error()
			c.setNote(err.Error(), "error")
			return
		}
		c.accept(side, l, replace)
	})
}

func (c *rbClient) accept(side string, l rbListing, replace bool) {
	p := c.pane(side)
	first := !p.loaded
	p.entries, p.path, p.parent, p.loaded, p.message = l.Entries, l.Path, l.Parent, true, ""
	if side == "local" && len(l.Drives) > 0 {
		p.drives = l.Drives
	}
	if first && p.home == "" {
		p.home = l.Path
	}
	if !replace || len(p.history) == 0 {
		if p.index < len(p.history)-1 {
			p.history = p.history[:p.index+1]
		}
		if len(p.history) == 0 || p.history[len(p.history)-1] != l.Path {
			p.history = append(p.history, l.Path)
		}
		p.index = len(p.history) - 1
	}
	p.selected = map[string]bool{}
	p.anchor, p.cursor = -1, -1
	for _, list := range p.lists {
		list.offset = 0
	}
	for _, f := range p.paths {
		f.SetValue(l.Path)
	}
	c.remember()
	c.refreshView()
}

func (c *rbClient) pane(side string) *rbPane {
	if side == "local" {
		return c.local
	}
	return c.remote
}

func (c *rbClient) invalidate(clear bool) {
	owned := c.connID
	c.epoch++
	c.connID, c.sessionID, c.connected, c.connecting = "", "", false, false
	c.remote.request++
	c.remote.loading = false
	if clear {
		c.remote.entries, c.remote.loaded = nil, false
		c.remote.selected = map[string]bool{}
	}
	if owned != "" {
		go func() {
			ctx, cancel := c.ctx()
			defer cancel()
			_ = c.page.shell.Engine.Post(ctx, "/api/remote-browser", map[string]any{"protocol": "ssh", "action": "disconnect", "connectionId": owned}, nil)
		}()
	}
	c.refreshView()
}

// connect is connect(k): SFTP opens a retained connection; FTP lists.
func (c *rbClient) connect() {
	if c.connecting {
		return
	}
	cfg := c.cfg
	if strings.TrimSpace(cfg.Host) == "" || strings.TrimSpace(cfg.Username) == "" {
		c.setNote("Enter the server host and username.", "error")
		return
	}
	if c.k == "ssh" && strings.TrimSpace(cfg.Fingerprint) == "" {
		c.setNote("Inspect and independently verify the SSH host key, then enter its fingerprint.", "error")
		return
	}
	c.invalidate(true)
	c.connecting = true
	epoch := c.epoch
	action := "list"
	if c.k == "ssh" {
		action = "connect"
	}
	path := c.remote.path
	if path == "" {
		path = "."
	}
	secrets := [3]string{cfg.password, cfg.privateKey, cfg.passphrase}
	c.remote.message = "Connecting..."
	c.refreshView()
	Go(c.page.shell, func() (rbListing, error) {
		var l rbListing
		err := c.remoteCall(action, map[string]any{"path": path}, &l)
		return l, err
	}, func(l rbListing, err error) {
		if epoch != c.epoch {
			if l.ConnectionID != "" {
				c.connID = l.ConnectionID
				c.invalidate(false)
			}
			return
		}
		c.connecting = false
		if err != nil {
			c.remote.message = "Connect to a server to browse its files."
			c.setNote("Connect failed: "+err.Error(), "error")
			c.log("Connection failed: "+err.Error(), "error")
			return
		}
		if c.k == "ssh" {
			if l.ConnectionID == "" {
				c.setNote("The server did not return an authenticated SFTP connection.", "error")
				return
			}
			c.connID = l.ConnectionID
			// Secrets typed for this connection are not kept once it is open.
			if c.cfg.password == secrets[0] {
				c.cfg.password = ""
			}
			if c.cfg.privateKey == secrets[1] {
				c.cfg.privateKey = ""
			}
			if c.cfg.passphrase == secrets[2] {
				c.cfg.passphrase = ""
			}
		}
		c.connected = true
		c.accept("remote", l, true)
		c.rememberRecent()
		c.log("Connected "+strings.ToUpper(c.k)+" file browser to "+c.cfg.Host, "success")
		if c.k == "ssh" {
			c.setNote("SSH session connected. File operations reuse this authenticated connection.", "success")
		} else {
			c.setNote("Server verified. File browsing is available.", "success")
		}
		for _, v := range c.views {
			v.syncFields()
		}
	})
}

func (c *rbClient) disconnect() {
	borrowed := c.sessionID != ""
	c.invalidate(true)
	c.remote.message = "Connect to a server to browse its files."
	if borrowed {
		c.log("Disconnected browser from the terminal session. SSH terminal remains connected.", "info")
		c.setNote("Browser detached. The SSH terminal is still connected.", "info")
	} else {
		c.log("Disconnected from the file server.", "info")
		c.setNote("Disconnected. Reconnect uses the current connection settings.", "info")
	}
}

func (c *rbClient) reconnect() {
	if c.sessionID != "" {
		c.load("remote", c.remote.path, true)
		return
	}
	c.connect()
}

// inspect shows the server's host key or certificate fingerprint.
func (c *rbClient) inspect() {
	if strings.TrimSpace(c.cfg.Host) == "" {
		c.setNote("Enter the server host first.", "error")
		return
	}
	Go(c.page.shell, func() (rbListing, error) {
		var l rbListing
		err := c.remoteCall("fingerprint", nil, &l)
		return l, err
	}, func(l rbListing, err error) {
		if err != nil {
			c.setNote("Fingerprint inspection failed: "+err.Error(), "error")
			return
		}
		title := "Inspect FTPS certificate"
		if c.k == "ssh" {
			title = "Inspect SSH server fingerprint"
		}
		fp := ui.Text(l.Fingerprint, 12, ui.WeightNormal, ui.ToneText)
		fp.Mono, fp.Wrap = true, true
		box := styled(ui.AxisColumn, 0, func(t ui.Theme) ui.Style {
			return ui.Style{Background: t.Panel2, Border: t.Border, BorderW: 1, Radius: 6, Padding: ui.Sym(8, 10)}
		}, fp)
		body := ui.VBox(10,
			para("Verify this fingerprint with the server administrator or another trusted source before trusting the connection.", 12, ui.ToneText),
			box,
			para("Fingerprint inspection does not authenticate the server. Use the verified value in the connection settings.", 11, ui.ToneMuted))
		var d *ui.Dialog
		d = ui.NewDialog(title, body, ui.NewButton("Close", "", ui.BtnGhost, func() { d.Close() }))
		d.Wide = true
		d.Show(c.page.x)
		c.log("Inspected remote "+map[bool]string{true: "SSH key", false: "FTPS certificate"}[c.k == "ssh"]+" fingerprint", "info")
	})
}

// ---- File operations (perform) ----

func rbSimpleName(v string) bool {
	return v != "" && v != "." && v != ".." && len(v) < 256 && !strings.ContainsAny(v, "\\/\x00\r\n")
}

func rbJoinRemote(base, name string) string {
	if base == "" {
		base = "."
	}
	if base == "/" {
		return "/" + name
	}
	return strings.TrimSuffix(base, "/") + "/" + name
}

func rbJoinLocal(base, name string) string {
	sep := "/"
	if strings.Contains(base, "\\") {
		sep = "\\"
	}
	return strings.TrimRight(base, "\\/") + sep + name
}

func rbDirname(v, side string) string {
	if side != "remote" {
		return v
	}
	t := strings.TrimSuffix(v, "/")
	if t == "" || t == "/" {
		return "/"
	}
	if t == "." {
		return "."
	}
	i := strings.LastIndex(t, "/")
	if i == 0 {
		return "/"
	}
	if i < 0 {
		return "."
	}
	return t[:i]
}

type rbTally struct{ files, count int }

func (c *rbClient) copyRecursive(direction string, e rbEntry, target string, overwrite bool, t *rbTally) error {
	if c.cancel {
		return fmt.Errorf("Pending work stopped")
	}
	t.count++
	if t.count > 1500 {
		return fmt.Errorf("Transfer queue is limited to 1,500 files and directories")
	}
	if e.Directory {
		var err error
		if direction == "upload" {
			err = c.remoteCall("mkdir", map[string]any{"path": target}, nil)
		} else {
			err = c.localAction(map[string]any{"action": "mkdir", "path": target})
		}
		if err != nil && !regexp.MustCompile(`(?i)exist|already`).MatchString(err.Error()) {
			return err
		}
		var l rbListing
		if direction == "upload" {
			err = c.localGet(e.Path, &l)
		} else {
			err = c.remoteCall("list", map[string]any{"path": e.Path}, &l)
		}
		if err != nil {
			return err
		}
		for _, child := range l.Entries {
			if !rbSimpleName(child.Name) {
				return fmt.Errorf("Unsafe file name returned by server: %s", child.Name)
			}
			next := rbJoinRemote(target, child.Name)
			if direction == "download" {
				next = rbJoinLocal(target, child.Name)
			}
			if err := c.copyRecursive(direction, child, next, overwrite, t); err != nil {
				return err
			}
		}
		return nil
	}
	opts := map[string]any{"path": target, "localPath": e.Path, "overwrite": overwrite}
	if direction == "download" {
		opts = map[string]any{"path": e.Path, "localPath": target, "overwrite": overwrite}
	}
	if err := c.remoteCall(direction, opts, nil); err != nil {
		return err
	}
	t.files++
	verb := "Uploaded "
	if direction == "download" {
		verb = "Downloaded "
	}
	text := verb + e.Name + " (" + rbBytes(e.Size) + ")"
	c.page.shell.Post(func() { c.log(text, "success") })
	return nil
}

func (c *rbClient) remoteCopyTree(e rbEntry, target string, t *rbTally) error {
	if c.cancel {
		return fmt.Errorf("Pending paste cancelled")
	}
	t.count++
	if t.count > 1500 {
		return fmt.Errorf("Copy is limited to 1,500 items")
	}
	if !e.Directory {
		return c.remoteCall("copy", map[string]any{"path": e.Path, "newPath": target}, nil)
	}
	if err := c.remoteCall("mkdir", map[string]any{"path": target}, nil); err != nil {
		return err
	}
	var l rbListing
	if err := c.remoteCall("list", map[string]any{"path": e.Path}, &l); err != nil {
		return err
	}
	for _, child := range l.Entries {
		if !rbSimpleName(child.Name) {
			return fmt.Errorf("Unsafe file name returned by server: %s", child.Name)
		}
		if err := c.remoteCopyTree(child, rbJoinRemote(target, child.Name), t); err != nil {
			return err
		}
	}
	return nil
}

func (c *rbClient) removeTree(side string, e rbEntry, t *rbTally) error {
	t.count++
	if t.count > 1500 {
		return fmt.Errorf("Delete limit of 1,500 items reached")
	}
	if !e.Directory {
		if side == "local" {
			return c.localAction(map[string]any{"action": "delete", "path": e.Path, "confirm": true})
		}
		return c.remoteCall("remove", map[string]any{"path": e.Path, "confirm": true}, nil)
	}
	if e.Path == "/" || e.Path == "." || regexp.MustCompile(`(?i)^[A-Z]:\\?$`).MatchString(e.Path) {
		return fmt.Errorf("Cannot delete a filesystem root")
	}
	var l rbListing
	var err error
	if side == "local" {
		err = c.localGet(e.Path, &l)
	} else {
		err = c.remoteCall("list", map[string]any{"path": e.Path}, &l)
	}
	if err != nil {
		return err
	}
	for _, child := range l.Entries {
		if !rbSimpleName(child.Name) {
			return fmt.Errorf("Unsafe file name returned by server: %s", child.Name)
		}
		if err := c.removeTree(side, child, t); err != nil {
			return err
		}
	}
	if side == "local" {
		return c.localAction(map[string]any{"action": "delete", "path": e.Path, "confirm": true})
	}
	return c.remoteCall("rmdir", map[string]any{"path": e.Path, "confirm": true}, nil)
}

type rbOp struct {
	action  string
	side    string
	entries []rbEntry
	name    string
	// for paste: the destination side's folder
	dest string
}

// perform runs one confirmed operation (perform in remote-browser.js).
func (c *rbClient) perform(op rbOp) {
	if c.busy {
		return
	}
	overwrite := c.overwrite
	c.busy, c.cancel = true, false
	c.refreshView()
	type outcome struct{ completed, failed int }
	Go(c.page.shell, func() (outcome, error) {
		var o outcome
		var err error
		logf := func(text, kind string) { c.page.shell.Post(func() { c.log(text, kind) }) }
		switch op.action {
		case "mkdir":
			if op.side == "local" {
				path := rbJoinLocal(c.local.path, op.name)
				err = c.localAction(map[string]any{"action": "mkdir", "path": path})
				if err == nil {
					logf("Created "+path, "success")
				}
			} else {
				path := rbJoinRemote(c.remote.path, op.name)
				err = c.remoteCall("mkdir", map[string]any{"path": path}, nil)
				if err == nil {
					logf("Created "+path, "success")
				}
			}
		case "paste":
			for _, e := range op.entries {
				if c.cancel {
					o.failed++
					break
				}
				target := rbJoinRemote(c.remote.path, e.Name)
				if op.side == "local" {
					target = rbJoinLocal(c.local.path, e.Name)
				}
				if e.Path == target {
					o.failed++
					continue
				}
				var e2 error
				if op.side == "remote" {
					e2 = c.remoteCopyTree(e, target, &rbTally{})
				} else {
					e2 = c.localAction(map[string]any{"action": "copy", "path": e.Path, "newPath": target, "overwrite": false})
				}
				if e2 != nil {
					o.failed++
					logf("Paste "+e.Name+": "+e2.Error(), "error")
				} else {
					o.completed++
				}
			}
			kind := "success"
			text := fmt.Sprintf("Pasted %d item(s)", o.completed)
			if o.failed > 0 {
				kind = "error"
				text += fmt.Sprintf(", %d failed or stopped. Review Activity.", o.failed)
			}
			c.page.shell.Post(func() { c.setNote(text, kind) })
		case "rename":
			old := op.entries[0].Path
			if op.side == "local" {
				err = c.localAction(map[string]any{"action": "rename", "path": old, "newPath": op.name})
			} else {
				err = c.remoteCall("rename", map[string]any{"path": old, "newPath": op.name}, nil)
			}
			if err == nil {
				logf("Renamed "+old+" to "+op.name, "success")
			}
		case "delete":
			for _, e := range op.entries {
				if c.cancel {
					break
				}
				if e2 := c.removeTree(op.side, e, &rbTally{}); e2 != nil {
					o.failed++
					logf("Delete "+e.Path+": "+e2.Error(), "error")
				} else {
					o.completed++
					logf("Deleted "+e.Path, "success")
				}
			}
		case "upload", "download":
			t := &rbTally{}
			for _, e := range op.entries {
				if c.cancel {
					break
				}
				if !rbSimpleName(e.Name) {
					o.failed++
					logf(e.Name+": Unsafe file name returned by server: "+e.Name, "error")
					continue
				}
				target := rbJoinRemote(c.remote.path, e.Name)
				if op.action == "download" {
					target = rbJoinLocal(c.local.path, e.Name)
				}
				if e2 := c.copyRecursive(op.action, e, target, overwrite, t); e2 != nil {
					o.failed++
					logf(e.Name+": "+e2.Error(), "error")
				} else {
					o.completed++
				}
			}
			kind := "success"
			if o.failed > 0 {
				kind = "error"
			}
			logf(fmt.Sprintf("%s finished: %d items, %d files, %d errors", op.action, o.completed, t.files, o.failed), kind)
		}
		if err != nil {
			o.failed++
			logf(op.action+" failed: "+err.Error(), "error")
		}
		return o, err
	}, func(o outcome, err error) {
		c.busy = false
		if err != nil {
			c.setNote(err.Error(), "error")
		}
		c.load("local", c.local.path, true)
		if c.connected {
			c.load("remote", c.remote.path, true)
		}
		if o.failed == 0 {
			c.page.shell.Toast("File operation completed", "success")
		} else {
			c.page.shell.Toast(fmt.Sprintf("%d operation(s) failed. Review activity.", o.failed), "error")
		}
		c.refreshView()
	})
}

// preview shows one text file (preview in remote-browser.js).
func (c *rbClient) preview() {
	side := c.active
	items := c.pane(side).chosen()
	if len(items) != 1 || items[0].Directory {
		c.page.shell.Toast("Select exactly one text file.", "info")
		return
	}
	item := items[0]
	Go(c.page.shell, func() (rbListing, error) {
		var l rbListing
		var err error
		if side == "remote" {
			err = c.remoteCall("preview", map[string]any{"path": item.Path}, &l)
		} else {
			ctx, cancel := c.ctx()
			defer cancel()
			err = c.page.shell.Engine.Get(ctx, "/api/transfer/local?preview="+url.QueryEscape(item.Path), &l)
		}
		return l, err
	}, func(l rbListing, err error) {
		if err != nil {
			c.setNote("Preview failed: "+err.Error(), "error")
			return
		}
		if l.Binary {
			c.page.shell.Toast("Binary data cannot be previewed. Download or open in a suitable editor.", "info")
			return
		}
		var d *ui.Dialog
		d = ui.NewDialog("Preview "+item.Name, newMonoText(l.Content, 360), ui.NewButton("Close", "", ui.BtnPrimary, func() { d.Close() }))
		d.Wide = true
		d.Show(c.page.x)
	})
}

// paste transfers the copied files into the other side's folder, or the
// same side's (a local copy or a remote copy).
func (c *rbClient) paste() {
	if c.clip == nil || len(c.clip.items) == 0 {
		c.page.shell.Toast("Copy files first.", "info")
		return
	}
	dest := c.active
	if c.clip.side == dest {
		if dest == "remote" && (!c.connected || c.clip.epoch != c.epoch) {
			c.setNote("The copied files belong to a different SFTP connection. Copy them again from the current connection.", "error")
			return
		}
		c.perform(rbOp{action: "paste", side: dest, entries: c.clip.items})
		return
	}
	if dest == "remote" && !c.connected {
		c.page.shell.Toast("Connect before pasting files to the server.", "info")
		return
	}
	action := "upload"
	if dest == "local" {
		action = "download"
	}
	c.confirmTransfer(action, c.clip.items)
}

// rememberRecent keeps this connection in Recent (rememberSFTPRecent /
// rememberFTPRecent).
func (c *rbClient) rememberRecent() {
	st := c.page.store
	if st == nil || c.cfg.Host == "" || c.cfg.Username == "" || c.sessionID != "" {
		return
	}
	key := "sftpRecent"
	if c.k == "ftp" {
		key = "ftpRecent"
	}
	var rows []map[string]any
	st.Get(key, &rows)
	id := ""
	for _, r := range rows {
		if r["host"] == c.cfg.Host && fmt.Sprint(r["port"]) == strconv.Itoa(c.cfg.Port) && r["username"] == c.cfg.Username && (c.k != "ftp" || r["security"] == c.cfg.Security) {
			id, _ = r["id"].(string)
		}
	}
	if id == "" {
		id = c.k + "-recent-" + strconv.FormatInt(time.Now().UnixMilli(), 36)
		if c.k == "ssh" {
			id = "sftp-recent-" + strconv.FormatInt(time.Now().UnixMilli(), 36)
		}
	}
	item := map[string]any{"id": id, "name": c.cfg.Host, "host": c.cfg.Host, "port": c.cfg.Port, "username": c.cfg.Username, "fingerprint": c.cfg.Fingerprint, "credentialId": c.cfg.CredentialID, "lastUsed": time.Now().UnixMilli()}
	if c.k == "ssh" {
		item["type"] = "ssh"
		item["authMethod"] = map[bool]string{true: "key", false: "password"}[c.cfg.AuthMode == "key"]
		item["sshCompatibility"] = c.cfg.SSHCompatibility
		item["sshAutoContinueNotices"] = c.cfg.AutoContinue != nil && *c.cfg.AutoContinue
	} else {
		item["security"] = c.cfg.Security
	}
	out := []map[string]any{item}
	for _, r := range rows {
		if r["id"] != id {
			out = append(out, r)
		}
	}
	if len(out) > 50 {
		out = out[:50]
	}
	st.Set(key, out)
}

// credentials is the shared Password manager, when it is linked in.
func (c *rbClient) credentials() CredentialService {
	if CredentialsFor == nil || c.page.shell == nil {
		return nil
	}
	return CredentialsFor(c.page.shell)
}

func (c *rbClient) takeCredentials(svc CredentialService) {
	c.creds = nil
	for _, e := range svc.Entries() {
		c.creds = append(c.creds, rbCredential{ID: e.ID, Name: e.Name, Username: e.Username, Kind: e.Kind})
	}
	for _, v := range c.views {
		v.syncCredentials()
	}
}

func (c *rbClient) credentialTarget() CredentialTarget {
	return CredentialTarget{Protocol: c.k, Security: c.cfg.Security, Host: strings.TrimSpace(c.cfg.Host), Port: c.cfg.Port, Username: strings.TrimSpace(c.cfg.Username), Fingerprint: strings.TrimSpace(c.cfg.Fingerprint)}
}

// approveCredential is approveConnectionCredential(): Windows confirms the
// selected credential's new destination.
func (c *rbClient) approveCredential() {
	svc := c.credentials()
	if svc == nil {
		return
	}
	id := c.identity()
	svc.Approve(c.cfg.CredentialID, c.credentialTarget(), func(err error) {
		if id != c.identity() {
			return
		}
		if err != nil {
			c.setNote(err.Error(), "error")
			return
		}
		c.setNote("Credential destination approved. Connect when ready.", "success")
	})
}

// saveCredential is storeConnectionCredential(): the typed secret is saved
// (or updates the linked credential), approved for this destination, and
// then cleared.
func (c *rbClient) saveCredential() {
	svc := c.credentials()
	if svc == nil {
		return
	}
	cfg := &c.cfg
	if strings.TrimSpace(cfg.Username) == "" {
		c.setNote("Enter the username before saving a credential.", "error")
		return
	}
	if c.savingCred {
		return
	}
	id := c.identity()
	auth := "password"
	if c.k == "ssh" && cfg.AuthMode == "key" {
		auth = "key"
	}
	name := cfg.ProfileName
	if name == "" {
		name = cfg.Host
	}
	save := func(key string) {
		if id != c.identity() {
			c.savingCred = false
			c.setNote("Connection settings changed. Review the destination before saving a credential.", "error")
			return
		}
		svc.SaveConnection(cfg.CredentialID, name, auth, c.credentialTarget(), CredentialSecret{Password: cfg.password, PrivateKey: key, Passphrase: cfg.passphrase}, func(saved string, err error) {
			c.savingCred = false
			if err != nil {
				c.setNote(err.Error(), "error")
				return
			}
			if id != c.identity() {
				c.setNote("Connection settings changed. Select the saved credential for this connection.", "error")
				return
			}
			cfg.CredentialID = saved
			cfg.password, cfg.privateKey, cfg.passphrase = "", "", ""
			c.remember()
			for _, v := range c.views {
				v.clearSecretFields()
				v.syncCredentials()
			}
			c.setNote("Credential saved and linked to this connection. Save the profile to reuse these settings.", "success")
		})
	}
	c.savingCred = true
	if auth == "key" && cfg.privateKey == "" && cfg.KeyPath != "" {
		path := cfg.KeyPath
		Go(c.page.shell, func() (string, error) {
			var d struct {
				Content string `json:"content"`
			}
			ctx, cancel := c.ctx()
			defer cancel()
			err := c.page.shell.Engine.Post(ctx, "/api/file-editor/local", map[string]any{"action": "read-text", "path": path}, &d)
			return d.Content, err
		}, func(key string, err error) {
			if err != nil {
				c.savingCred = false
				c.setNote(err.Error(), "error")
				return
			}
			save(key)
		})
		return
	}
	save(cfg.privateKey)
}

func (c *rbClient) credential(id string) *rbCredential {
	for i := range c.creds {
		if c.creds[i].ID == id {
			return &c.creds[i]
		}
	}
	return nil
}

func (c *rbClient) refreshCredentials() {
	if svc := c.credentials(); svc != nil {
		if !c.credHooked {
			c.credHooked = true
			svc.OnChange(func() { c.takeCredentials(svc) })
		}
		svc.Refresh(nil)
		return
	}
	Go(c.page.shell, func() ([]rbCredential, error) {
		var v struct {
			Entries []rbCredential `json:"entries"`
		}
		ctx, cancel := c.ctx()
		defer cancel()
		err := c.page.shell.Engine.Get(ctx, "/api/credentials", &v)
		return v.Entries, err
	}, func(list []rbCredential, err error) {
		if err != nil {
			return
		}
		c.creds = list
		for _, v := range c.views {
			v.syncCredentials()
		}
	})
}

func (c *rbClient) refreshSessions() {
	if c.k != "ssh" {
		return
	}
	Go(c.page.shell, func() ([]rbSession, error) {
		var v struct {
			Sessions []rbSession `json:"sessions"`
		}
		ctx, cancel := c.ctx()
		defer cancel()
		err := c.page.shell.Engine.Get(ctx, "/api/remote-browser", &v)
		return v.Sessions, err
	}, func(list []rbSession, err error) {
		if err != nil {
			return
		}
		c.sessions = list
		for _, v := range c.views {
			v.syncSource()
		}
		if c.view != nil {
			if id := c.autoSession; id != "" {
				c.autoSession = ""
				c.view.sourceSel.Value = "session:" + id
				c.view.useSource()
				c.view.update()
				c.page.layout()
			}
		}
	})
}

// ---- Formatting ----

// rbBytes is bytes(): B, KB, MB, GB, TB with up to one decimal.
func rbBytes(v any) string {
	var n float64
	switch x := v.(type) {
	case float64:
		n = x
	case int64:
		n = float64(x)
	case int:
		n = float64(x)
	default:
		return "-"
	}
	for _, u := range []string{"B", "KB", "MB", "GB", "TB"} {
		if n < 1024 || u == "TB" {
			if u == "B" {
				return groupInt(int64(math.Round(n))) + " B"
			}
			return trimNumber(n, 1) + " " + u
		}
		n /= 1024
	}
	return "-"
}

// rbWhen is when(): the date and time without milliseconds, with the zone.
func rbWhen(v any) string {
	s, _ := v.(string)
	if s == "" {
		return "-"
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return s
	}
	return resultTimeNoMillis(t, true)
}

func resultTimeNoMillis(t time.Time, date bool) string {
	resultTimeMu.RLock()
	h24, loc := resultHour24, resultZone
	resultTimeMu.RUnlock()
	if loc != nil {
		t = t.In(loc)
	} else {
		t = t.Local()
	}
	layout := "03:04:05 PM"
	if h24 {
		layout = "15:04:05"
	}
	if date {
		layout = "01/02/2006, " + layout + " MST"
	}
	return t.Format(layout)
}
