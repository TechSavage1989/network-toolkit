package main

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type webViewFake struct {
	installed atomic.Bool
	ran       atomic.Value // string
	runErr    error
	file      string
	response  func(*http.Request) (*http.Response, error)
}

type webViewTransport func(*http.Request) (*http.Response, error)

func (f webViewTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func webViewTestApp(t *testing.T, host string) (*application, *webViewFake) {
	t.Helper()
	a := testApplication(t)
	a.windowMode = "main"
	t.Setenv("NETWORK_TOOLKIT_WINDOW", "")
	previous := appUIHostOverride.Load()
	setAppUIHost(host)
	f := &webViewFake{}
	f.ran.Store("")
	root := t.TempDir()
	oldSupported, oldInstalled, oldFind, oldRoot, oldRun, oldClient := webViewInstallSupported, webViewRuntimeInstalled, webViewFindInstaller, webViewDownloadRoot, webViewRunInstaller, webViewHTTPClient
	t.Cleanup(func() {
		webViewInstallSupported, webViewRuntimeInstalled, webViewFindInstaller, webViewDownloadRoot, webViewRunInstaller, webViewHTTPClient = oldSupported, oldInstalled, oldFind, oldRoot, oldRun, oldClient
		appUIHostOverride.Store(previous)
	})
	webViewInstallSupported = func() bool { return true }
	webViewRuntimeInstalled = f.installed.Load
	webViewFindInstaller = func() (string, bool) { return f.file, f.file != "" }
	webViewDownloadRoot = func() (string, error) { return root, nil }
	webViewRunInstaller = func(_ context.Context, path string) error {
		f.ran.Store(path)
		if f.runErr != nil {
			return f.runErr
		}
		f.installed.Store(true)
		return nil
	}
	webViewHTTPClient = func() *http.Client {
		client := webViewClient()
		client.Transport = webViewTransport(func(r *http.Request) (*http.Response, error) {
			if !webViewSafeURL(r.URL.String()) {
				t.Errorf("requested %s", r.URL)
			}
			return f.response(r)
		})
		return client
	}
	return a, f
}

func webViewGet(t *testing.T, a *application) webViewRuntimeStatus {
	t.Helper()
	r := requestApp(a, http.MethodGet, "/api/webview-runtime", "", true)
	if r.Code != http.StatusOK {
		t.Fatalf("status: %d %s", r.Code, r.Body.String())
	}
	var s webViewRuntimeStatus
	if err := json.Unmarshal(r.Body.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func webViewWait(t *testing.T, a *application, phase string) webViewRuntimeStatus {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		s := webViewGet(t, a)
		if s.Phase == phase {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("phase %q, want %q (%s)", s.Phase, phase, s.Message)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestWebViewRuntimeOfferedOnlyInABrowserWindow(t *testing.T) {
	a, f := webViewTestApp(t, "browser-window")
	if s := webViewGet(t, a); !s.Offer || s.Installed || s.Restart {
		t.Fatalf("browser window without the runtime: %+v", s)
	}
	f.installed.Store(true)
	if s := webViewGet(t, a); s.Offer {
		t.Fatalf("offered with the runtime installed: %+v", s)
	}
	f.installed.Store(false)
	setAppUIHost("webview2")
	if s := webViewGet(t, a); s.Offer {
		t.Fatalf("offered in the native window: %+v", s)
	}
	setAppUIHost("browser-tab")
	for mode, want := range map[string]bool{"main": true, "terminal": true, standaloneEditorMode: true, "detached": false} {
		a.windowMode = mode
		if s := webViewGet(t, a); s.Offer != want {
			t.Fatalf("%s: offer %v", mode, s.Offer)
		}
	}
	a.windowMode = "main"
	t.Setenv("NETWORK_TOOLKIT_WINDOW", "browser")
	if s := webViewGet(t, a); s.Offer {
		t.Fatalf("offered while the browser window is forced: %+v", s)
	}
	t.Setenv("NETWORK_TOOLKIT_WINDOW", "")
	webViewInstallSupported = func() bool { return false }
	if s := webViewGet(t, a); s.Offer {
		t.Fatalf("offered where the runtime does not exist: %+v", s)
	}
	if r := requestApp(a, http.MethodPost, "/api/webview-runtime", `{"action":"install","confirm":true}`, true); r.Code != http.StatusConflict {
		t.Fatalf("install outside a browser window: %d", r.Code)
	}
	if r := requestApp(a, http.MethodGet, "/api/webview-runtime", "", false); r.Code != http.StatusUnauthorized {
		t.Fatalf("without the session token: %d", r.Code)
	}
}

func TestWebViewRuntimeNeedsConfirmationAndStrictJSON(t *testing.T) {
	a, f := webViewTestApp(t, "browser-window")
	for _, body := range []string{`{"action":"install"}`, `{"action":"install","confirm":false}`, `{"action":"install","confirm":true,"path":"C:\\x.exe"}`, `{"action":"run","confirm":true}`, `{"action":"restart"}`} {
		if r := requestApp(a, http.MethodPost, "/api/webview-runtime", body, true); r.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d", body, r.Code)
		}
	}
	if r := requestApp(a, http.MethodPost, "/api/webview-runtime", `{"action":"restart","confirm":true}`, true); r.Code != http.StatusConflict {
		t.Fatalf("restart before the runtime is installed: %d", r.Code)
	}
	if f.ran.Load().(string) != "" {
		t.Fatal("an installer ran without confirmation")
	}
}

func TestWebViewRuntimeUsesAFileTheUserPlaced(t *testing.T) {
	a, f := webViewTestApp(t, "browser-window")
	f.file = filepath.Join(t.TempDir(), webViewStandaloneName)
	f.response = func(*http.Request) (*http.Response, error) {
		t.Error("downloaded although a file was there")
		return nil, errors.New("no")
	}
	if s := webViewGet(t, a); s.File != f.file {
		t.Fatalf("the found file is not named: %+v", s)
	}
	if r := requestApp(a, http.MethodPost, "/api/webview-runtime", `{"action":"install","confirm":true}`, true); r.Code != http.StatusOK {
		t.Fatalf("install: %d %s", r.Code, r.Body.String())
	}
	s := webViewWait(t, a, "done")
	if f.ran.Load().(string) != f.file || s.Source != "file" || !s.Installed || !s.Restart || !s.Offer {
		t.Fatalf("after install: %+v ran %q", s, f.ran.Load())
	}
	if _, err := os.Stat(f.file); !errors.Is(err, os.ErrNotExist) {
		// The user's own file is never created or removed by the app.
		t.Fatalf("the user's file changed: %v", err)
	}
}

func TestWebViewRuntimeDownloadsMicrosoftsInstaller(t *testing.T) {
	a, f := webViewTestApp(t, "browser-window")
	program := append([]byte("MZ"), bytes.Repeat([]byte{1}, 4096)...)
	var hosts []string
	f.response = func(r *http.Request) (*http.Response, error) {
		hosts = append(hosts, r.URL.Host)
		if r.URL.Host == "go.microsoft.com" {
			return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {"https://msedge.sf.dl.delivery.mp.microsoft.com/filestreamingservice/files/x/MicrosoftEdgeWebview2Setup.exe"}}, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, ContentLength: int64(len(program)), Body: io.NopCloser(bytes.NewReader(program)), Request: r}, nil
	}
	var seen []byte
	webViewRunInstaller = func(_ context.Context, path string) error {
		var err error
		seen, err = os.ReadFile(path)
		f.installed.Store(true)
		return err
	}
	if r := requestApp(a, http.MethodPost, "/api/webview-runtime", `{"action":"install","confirm":true}`, true); r.Code != http.StatusOK {
		t.Fatalf("install: %d %s", r.Code, r.Body.String())
	}
	s := webViewWait(t, a, "done")
	if !bytes.Equal(seen, program) || s.Source != "download" || strings.Join(hosts, " ") != "go.microsoft.com msedge.sf.dl.delivery.mp.microsoft.com" {
		t.Fatalf("download: %+v hosts %v (%d bytes)", s, hosts, len(seen))
	}
	if entries, _ := os.ReadDir(mustWebViewRoot(t)); len(entries) != 0 {
		t.Fatalf("the download was left behind: %v", entries)
	}
}

func mustWebViewRoot(t *testing.T) string {
	root, err := webViewDownloadRoot()
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func TestWebViewRuntimeSaysWhenAFilterBlocksTheDownload(t *testing.T) {
	cases := map[string]func(*http.Request) (*http.Response, error){
		"filter page": func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("<html>Executable files blocked</html>")), Request: r}, nil
		},
		"forbidden": func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusForbidden, Body: io.NopCloser(strings.NewReader("blocked")), Request: r}, nil
		},
		"redirect elsewhere": func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {"https://filter.example.com/blocked"}}, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		},
		"unreachable": func(*http.Request) (*http.Response, error) { return nil, errors.New("connection reset") },
	}
	for name, response := range cases {
		t.Run(name, func(t *testing.T) {
			a, f := webViewTestApp(t, "browser-window")
			f.response = response
			if r := requestApp(a, http.MethodPost, "/api/webview-runtime", `{"action":"install","confirm":true}`, true); r.Code != http.StatusOK {
				t.Fatalf("install: %d", r.Code)
			}
			s := webViewWait(t, a, "failed")
			if !strings.Contains(s.Message, webViewStandaloneName) || !strings.Contains(s.Message, "Downloads") || f.ran.Load().(string) != "" {
				t.Fatalf("message: %q ran %q", s.Message, f.ran.Load())
			}
			if entries, _ := os.ReadDir(mustWebViewRoot(t)); len(entries) != 0 {
				t.Fatalf("a blocked download was left behind: %v", entries)
			}
		})
	}
}

func TestWebViewRuntimeReportsAFailedInstaller(t *testing.T) {
	a, f := webViewTestApp(t, "browser-window")
	f.file = filepath.Join(t.TempDir(), webViewStandaloneName)
	f.runErr = errWebViewNotMicrosoft
	requestApp(a, http.MethodPost, "/api/webview-runtime", `{"action":"install","confirm":true}`, true)
	if s := webViewWait(t, a, "failed"); s.Message != errWebViewNotMicrosoft.Error() || s.Restart {
		t.Fatalf("failed install: %+v", s)
	}
}

func TestWebViewSafeURL(t *testing.T) {
	for raw, want := range map[string]bool{
		webViewBootstrapperURL: true,
		"https://msedge.sf.dl.delivery.mp.microsoft.com/a/MicrosoftEdgeWebview2Setup.exe": true,
		"http://go.microsoft.com/fwlink/p/?LinkId=2124703":                                false,
		"https://go.microsoft.com:444/x":                                                  false,
		"https://user@go.microsoft.com/x":                                                 false,
		"https://dl.delivery.mp.microsoft.com.example.com/x":                              false,
		"https://example.com/MicrosoftEdgeWebview2Setup.exe":                              false,
	} {
		if webViewSafeURL(raw) != want {
			t.Fatalf("%s: %v", raw, !want)
		}
	}
}

func TestWebViewLocalInstallerNames(t *testing.T) {
	if webViewLooksLikeProgram([]byte("<h")) || !webViewLooksLikeProgram([]byte("MZ")) {
		t.Fatal("program check")
	}
}

func TestWebViewRuntimeRunsTheInstallerItCarries(t *testing.T) {
	a, f := webViewTestApp(t, "browser-window")
	carried := append([]byte("MZ"), bytes.Repeat([]byte{7}, 2048)...)
	oldEmbedded := webViewEmbedded
	t.Cleanup(func() { webViewEmbedded = oldEmbedded })
	webViewEmbedded = func() []byte { return carried }
	f.response = func(*http.Request) (*http.Response, error) {
		t.Error("downloaded although the program carries the installer")
		return nil, errors.New("no")
	}
	var seen []byte
	webViewRunInstaller = func(_ context.Context, path string) error {
		var err error
		seen, err = os.ReadFile(path)
		if filepath.Base(path) != webViewBootstrapperName {
			t.Errorf("written as %s", path)
		}
		f.installed.Store(true)
		return err
	}
	if s := webViewGet(t, a); !s.Embedded {
		t.Fatalf("the carried installer is not reported: %+v", s)
	}
	requestApp(a, http.MethodPost, "/api/webview-runtime", `{"action":"install","confirm":true}`, true)
	s := webViewWait(t, a, "done")
	if !bytes.Equal(seen, carried) || s.Source != "embedded" {
		t.Fatalf("carried install: %+v (%d bytes)", s, len(seen))
	}
	if entries, _ := os.ReadDir(mustWebViewRoot(t)); len(entries) != 0 {
		t.Fatalf("the written installer was left behind: %v", entries)
	}
	// A file the user placed still wins over the carried one.
	f.installed.Store(false)
	f.file = filepath.Join(t.TempDir(), webViewStandaloneName)
	webViewRunInstaller = func(_ context.Context, path string) error { f.ran.Store(path); f.installed.Store(true); return nil }
	requestApp(a, http.MethodPost, "/api/webview-runtime", `{"action":"install","confirm":true}`, true)
	if s := webViewWait(t, a, "done"); s.Source != "file" || f.ran.Load().(string) != f.file {
		t.Fatalf("user file: %+v", s)
	}
}

func TestWebViewRuntimeNativeWindowInstallFailureLeavesNothingStarted(t *testing.T) {
	a, f := webViewTestApp(t, "webview2")
	f.file = filepath.Join(t.TempDir(), webViewStandaloneName)
	f.runErr = errWebViewNotMicrosoft
	if err := a.installRuntimeForNativeWindow(); !errors.Is(err, errWebViewNotMicrosoft) {
		t.Fatalf("native install: %v", err)
	}
	if adminRestartState.dir != "" {
		t.Fatal("a restart was prepared after a failed install")
	}
}

// TestWebViewPinnedRoots checks the pinned digests against copies of
// Microsoft's root certificates, and that the WebView2 installer's own chain
// (leaf and "Microsoft Code Signing PCA 2024", taken from the signed
// installer) is issued under the pinned 2011 root.
func TestWebViewPinnedRoots(t *testing.T) {
	for _, name := range []string{"microsoft-root-2010.cer", "microsoft-root-2011.cer", "microsoft-identity-verification-root-2020.cer"} {
		der, err := os.ReadFile(filepath.Join("testdata", "webview-roots", name))
		if err != nil {
			t.Fatal(err)
		}
		if !webViewPinnedRoot(der) {
			t.Fatalf("%s is not pinned", name)
		}
		root, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		if root.Subject.Organization[0] != "Microsoft Corporation" || root.CheckSignatureFrom(root) != nil {
			t.Fatalf("%s is not a self-signed Microsoft root: %v", name, root.Subject)
		}
	}
	der, _ := os.ReadFile(filepath.Join("testdata", "webview-roots", "microsoft-root-2011.cer"))
	if webViewPinnedRoot(append(append([]byte{}, der...), 0)) || webViewPinnedRoot(nil) {
		t.Fatal("a changed certificate must not match a pin")
	}
	root, _ := x509.ParseCertificate(der)
	chain, err := os.ReadFile(filepath.Join("testdata", "webview-roots", "bootstrapper-chain.pem"))
	if err != nil {
		t.Fatal(err)
	}
	var certs []*x509.Certificate
	for rest := chain; ; {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		c, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			t.Fatal(err)
		}
		certs = append(certs, c)
		if webViewPinnedRoot(block.Bytes) {
			t.Fatalf("%v must not be accepted as a root", c.Subject)
		}
	}
	if len(certs) != 2 || certs[0].Subject.CommonName != "Microsoft Corporation" {
		t.Fatalf("unexpected chain: %d certificates", len(certs))
	}
	if err := certs[0].CheckSignatureFrom(certs[1]); err != nil {
		t.Fatalf("leaf not signed by the PCA: %v", err)
	}
	if err := certs[1].CheckSignatureFrom(root); err != nil {
		t.Fatalf("PCA 2024 not signed by the pinned 2011 root: %v", err)
	}
}

func TestWebViewOnlyUntrustedRoot(t *testing.T) {
	for status, want := range map[uint32]bool{
		0x20:              true,
		0x20 | 0x40:       true,
		0x20 | 0x01000000: true,
		0:                 false, // a trusted chain never reaches this path
		0x20 | 0x01:       false, // not time valid
		0x20 | 0x08:       false, // signature not valid
		0x20 | 0x04:       false, // revoked
		0x20 | 0x10:       false, // not valid for this use
		0x20 | 0x10000:    false, // partial chain
		0x10000:           false,
	} {
		if got := webViewOnlyUntrustedRoot(status); got != want {
			t.Fatalf("status 0x%X: got %v want %v", status, got, want)
		}
	}
}

// The time stamp on Microsoft's installer chains to Microsoft Root
// Certificate Authority 2010 (owner report on v1.21.109: the untrusted root
// was not only the signer's).
func TestWebViewTimeStampChainEndsAtAPinnedRoot(t *testing.T) {
	der, err := os.ReadFile(filepath.Join("testdata", "webview-roots", "microsoft-root-2010.cer"))
	if err != nil {
		t.Fatal(err)
	}
	root, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	chain, err := os.ReadFile(filepath.Join("testdata", "webview-roots", "timestamp-chain.pem"))
	if err != nil {
		t.Fatal(err)
	}
	var certs []*x509.Certificate
	for rest := chain; ; {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		c, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			t.Fatal(err)
		}
		certs = append(certs, c)
	}
	if len(certs) != 2 || certs[0].CheckSignatureFrom(certs[1]) != nil || certs[1].CheckSignatureFrom(root) != nil {
		t.Fatal("the time stamp chain does not lead to the pinned 2010 root")
	}
}

func TestWebViewChainAcceptable(t *testing.T) {
	pinned, _ := os.ReadFile(filepath.Join("testdata", "webview-roots", "microsoft-root-2010.cer"))
	other := []byte("not a Microsoft root")
	cases := []struct {
		status uint32
		root   []byte
		want   bool
	}{
		{0, other, true},
		{0x40, other, true},
		{0x20, pinned, true},
		{0x20 | 0x01000000, pinned, true},
		{0x20, other, false},
		{0x20 | 0x08, pinned, false},
		{0x01, pinned, false},
		{0x10000, pinned, false},
	}
	for _, c := range cases {
		if got := webViewChainAcceptable(c.status, c.root); got != c.want {
			t.Fatalf("status 0x%X pinned=%v: got %v", c.status, webViewPinnedRoot(c.root), got)
		}
	}
}

// The installer this program carries is recognised by its exact bytes,
// read from the held file, which is left at its start for the run.
func TestWebViewIsCarried(t *testing.T) {
	old := webViewEmbedded
	defer func() { webViewEmbedded = old }()
	carried := append([]byte("MZ"), bytes.Repeat([]byte{7}, 4096)...)
	write := func(data []byte) *os.File {
		path := filepath.Join(t.TempDir(), webViewBootstrapperName)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	webViewEmbedded = func() []byte { return nil }
	if ok, err := webViewIsCarried(write(carried)); ok || err != nil {
		t.Fatalf("without a carried installer: %v %v", ok, err)
	}
	webViewEmbedded = func() []byte { return carried }
	f := write(carried)
	if ok, err := webViewIsCarried(f); !ok || err != nil {
		t.Fatalf("same bytes: %v %v", ok, err)
	}
	if pos, _ := f.Seek(0, io.SeekCurrent); pos != 0 {
		t.Fatalf("left at %d", pos)
	}
	changed := append([]byte{}, carried...)
	changed[100] ^= 1
	if ok, _ := webViewIsCarried(write(changed)); ok {
		t.Fatal("changed bytes were taken for the carried installer")
	}
	if ok, _ := webViewIsCarried(write(append(append([]byte{}, carried...), 0))); ok {
		t.Fatal("a longer file was taken for the carried installer")
	}
}
