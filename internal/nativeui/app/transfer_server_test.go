package app

import (
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/nativeuitest"
)

func TestTransferServerStartsAndListsSharedFiles(t *testing.T) {
	h := newTransferHarness(t, ui.Light)
	h.page.setMode("server")
	v := h.page.servers["sftp:server"].(*srvView)
	h.settle("the server status", func() bool { return v.status != nil })
	if v.running() || v.cfg.Root == "" {
		t.Fatalf("status %+v root %q", v.status, v.cfg.Root)
	}
	// Validation comes first: no username.
	v.start(false)
	if v.kind != "error" || !strings.Contains(v.note, "SSH username") {
		t.Fatalf("started without a username: %q", v.note)
	}
	v.cfg.Username, v.pass = "backup", "secret"
	v.start(false)
	h.settle("the server to start", func() bool { return v.running() && v.loaded })
	if v.pass != "" {
		t.Error("the session password is kept after starting")
	}
	var start map[string]any
	for _, p := range h.posts() {
		if p["action"] == "start" {
			start = p
		}
	}
	if start == nil || start["password"] != "secret" || start["username"] != "backup" || start["root"] != `C:\Shares\backups` {
		t.Errorf("start request %v", start)
	}
	if st := h.page.store; st != nil {
		if raw := st.Raw("transferServerSettings"); strings.Contains(string(raw), "secret") {
			t.Errorf("the password was saved: %s", raw)
		}
	}
	text := h.text()
	for _, want := range []string{"SFTP server", "Listening", "Stop server", "192.0.2.10:2222", "SHA256:serverserverserver", "Shared files", "core-sw1.cfg", "firmware", "Rename / move", "Live server activity", "edge-sw4.cfg", "ERROR", "SFTP settings"} {
		if !strings.Contains(text, want) {
			t.Errorf("server page does not show %q", want)
		}
	}
	h.settle("the adapters", func() bool { return len(v.bindSel.Options) == 3 })
	if o := v.bindSel.Options[2]; o.Value != "192.0.2.10" || o.Text != "Ethernet - Example Ethernet Adapter | 192.0.2.10" {
		t.Errorf("adapter option %+v", o)
	}
	nativeuitest.Render(t, h.ui, ui.Size{W: 1440, H: 900}, "transfer-server")
	// The sidebar's rail button is a toggle.
	v.toggleSidebar()
	if !v.sidebar().Collapsed {
		t.Error("the rail did not collapse the settings")
	}
	v.toggleSidebar()
	v.stop()
	h.settle("the server to stop", func() bool { return !v.running() && !v.pending })
}

func TestTransferServerConfirmsUnprotectedListener(t *testing.T) {
	h := newTransferHarness(t, ui.Dark)
	h.page.setProtocol("tftp")
	h.page.setMode("server")
	v := h.page.servers["tftp:server"].(*srvView)
	h.settle("the server status", func() bool { return v.status != nil })
	v.cfg.Bind = "0.0.0.0"
	v.start(false)
	for _, p := range h.posts() {
		if p["action"] == "start" {
			t.Fatal("TFTP on all adapters started without a confirmation")
		}
	}
	if !strings.Contains(h.text(), "no authentication protection or encryption") {
		t.Error("the confirmation dialog is not shown")
	}
	nativeuitest.Render(t, h.ui, ui.Size{W: 1440, H: 900}, "transfer-server-tftp-confirm")
}

func TestTransferLocations(t *testing.T) {
	path, local := "firmware/image 1.bin", `C:\Shares\backups\firmware\image 1.bin`
	snap, err := locCapture(locInput{scope: "server", protocol: "tftp", host: "192.0.2.10", port: 69, path: &path, localPath: &local, running: true})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	var order []string
	for _, r := range locValues(snap, "") {
		got[r.id] = r.value
		order = append(order, r.id)
	}
	if got["network"] != "192.0.2.10/firmware/image 1.bin" || got["url"] != "tftp://192.0.2.10/firmware%2Fimage%201.bin" || got["endpoint"] != "192.0.2.10:69" || got["local"] != local {
		t.Errorf("values %v", got)
	}
	if strings.Join(order, ",") != "network,url,path,local,host,endpoint" {
		t.Errorf("order %v", order)
	}
	// A wildcard listener needs a chosen adapter address.
	snap, _ = locCapture(locInput{scope: "server", protocol: "sftp", host: "0.0.0.0", port: 2222, candidates: []locCandidate{{"192.0.2.10", "Ethernet"}, {"127.0.0.1", "lo"}}})
	if len(snap.candidates) != 1 || len(locValues(snap, "")) != 0 || locValues(snap, "192.0.2.10")[0].value != "192.0.2.10" {
		t.Errorf("wildcard %+v", snap)
	}
	for _, bad := range []string{"224.0.0.1", "255.255.255.255", "a b", "ff02::1", "1.2.3", "01.2.3.4"} {
		if _, ok := parseLocHost(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
	if h, ok := parseLocHost("[2001:DB8::1]"); !ok || h.value != "2001:db8::1" || h.family != 6 {
		t.Errorf("ipv6 %+v", h)
	}
	if _, err := locCapture(locInput{scope: "server", protocol: "sftp", host: "fe80::1", port: 22}); err == nil {
		t.Error("an unscoped link-local address was accepted")
	}
	if p, ok := locJoinLocal(`C:\Shares\`, "a/b.cfg"); !ok || p != `C:\Shares\a\b.cfg` {
		t.Errorf("joinLocal %q", p)
	}
	if _, ok := locJoinLocal(`C:\Shares`, "../x"); ok {
		t.Error("traversal joined")
	}
	for _, bad := range []string{"CON", "a.", "a ", "a:b", "..", "lpt1.txt"} {
		if srvValidName(bad) {
			t.Errorf("%q is a valid name", bad)
		}
	}
}

func TestTransferTFTPClientRunsAndRemembers(t *testing.T) {
	h := newTransferHarness(t, ui.Light)
	h.page.setProtocol("tftp")
	h.page.setMode("client")
	c := h.page.servers["tftp:client"].(*tftpClient)
	if !strings.Contains(h.text(), "Transfer files using TFTP") {
		t.Error("the empty result guidance is missing")
	}
	c.run()
	if len(h.posts()) != 0 {
		t.Fatal("a transfer started without a target")
	}
	c.targetF.SetValue("192.0.2.30")
	c.form.RemotePath, c.form.LocalPath = "core-sw1.cfg", `C:\Users\operator\core-sw1.cfg`
	c.run()
	h.settle("the transfer", func() bool { j := c.job(); return j != nil && j.Result != nil })
	var got map[string]any
	for _, p := range h.posts() {
		if p["tool"] == "tftp" {
			got = p
		}
	}
	opts, _ := got["options"].(map[string]any)
	if got == nil || got["target"] != "192.0.2.30" || opts["remotePath"] != "core-sw1.cfg" || opts["blockSize"] != float64(1428) {
		t.Fatalf("job request %v", got)
	}
	if rec := c.rows("tftpRecent"); len(rec) != 1 || rec[0].Host != "192.0.2.30" || rec[0].Name != "192.0.2.30 - Download" {
		t.Errorf("recent %+v", rec)
	}
	text := h.text()
	for _, want := range []string{"TFTP client", "Transfer configurations", "Copy transfer location", "Completed", "Downloaded core-sw1.cfg", "18,234 bytes", "Requesting core-sw1.cfg", "Client activity", "Start TFTP transfer"} {
		if !strings.Contains(text, want) {
			t.Errorf("TFTP client does not show %q", want)
		}
	}
	nativeuitest.Render(t, h.ui, ui.Size{W: 1440, H: 900}, "transfer-tftp-client")
	// Recent entries load back into the form.
	c.form.RemotePath = "other.cfg"
	if !c.load("recent", c.rows("tftpRecent")[0].ID) || c.form.RemotePath != "core-sw1.cfg" {
		t.Error("the recent entry did not load")
	}
	c.selectTab("recent", false)
	if !strings.Contains(h.text(), "192.0.2.30:69 / download") {
		t.Error("the Recent tab does not list the transfer")
	}
}
