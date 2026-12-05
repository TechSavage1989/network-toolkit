package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"networktoolkit/internal/desktop"
	"networktoolkit/internal/model"
)

// Own window on Windows Server (owner report on v1.21.105: "toolkit should not
// have to open as edge on server 2016 or 2019"). Windows Server never receives
// the Evergreen WebView2 Runtime, so the app opens in an Edge or Chrome app
// window there (browser_window_windows.go). When it does, the page offers to
// install Microsoft's runtime, on the user's click only:
//
//   - GET  /api/webview-runtime                 → state (offer, phase, …)
//   - POST /api/webview-runtime {"action":"install","confirm":true}
//     uses Microsoft's WebView2 installer from a file the user placed beside
//     the program or in Downloads (the offline Standalone Installer works
//     where a web filter blocks program downloads), otherwise downloads
//     Microsoft's small online installer (the Evergreen Bootstrapper) from its
//     fixed link. Either file runs only after Windows confirms it is signed by
//     Microsoft Corporation, checked on a handle that keeps it from changing
//     until it has started. It installs silently, per user without
//     administrator approval (per machine when the app already runs as
//     administrator); Windows' approval is asked only if the installer itself
//     demands it.
//   - POST {"action":"restart","confirm":true} then starts this program again
//     (the waiting copy of admin_restart.go, started normally) and the page
//     closes the app normally; {"action":"cancel"} tells that copy to give up.
//
// Setup carries the same online installer and runs it silently when the
// runtime is missing (windows.nsi, WEBVIEW2_BOOTSTRAPPER), so an installed
// copy normally opens in its own window from its first start.
const (
	webViewBootstrapperURL  = "https://go.microsoft.com/fwlink/p/?LinkId=2124703"
	webViewBootstrapperName = "MicrosoftEdgeWebview2Setup.exe"
	webViewStandaloneName   = "MicrosoftEdgeWebView2RuntimeInstallerX64.exe"
	webViewDownloadLimit    = 16 << 20
	webViewInstallWait      = 15 * time.Minute
	webViewDetectWait       = 45 * time.Second
	webViewMicrosoftSigner  = "Microsoft Corporation"
)

var (
	errWebViewDownloadBlocked = errors.New("The network blocked the download of Microsoft's WebView2 installer (some company web filters block program downloads). " +
		"On a computer that can download it, get the Evergreen Standalone Installer for x64 from Microsoft's WebView2 page (" + desktop.WebViewRuntimeDownloadPage + "), " +
		"copy " + webViewStandaloneName + " into the folder of Network_Toolkit.exe or into Downloads on this computer, then choose Open in its own window again. " +
		"Installing Network Toolkit with its Setup also installs the runtime.")
	errWebViewNotMicrosoft = errors.New("The WebView2 installer is not signed by Microsoft, so it was not started.")
)

// webViewRuntimeState is the one install of this process.
type webViewRuntimeState struct {
	mu       sync.Mutex
	phase    string // "", "downloading", "verifying", "installing", "done", "failed"
	message  string
	source   string // "file" or "download"
	received int64
	total    int64
}

type webViewRuntimeStatus struct {
	Supported bool   `json:"supported"`
	Offer     bool   `json:"offer"`
	Installed bool   `json:"installed"`
	Phase     string `json:"phase"`
	Message   string `json:"message,omitempty"`
	Source    string `json:"source,omitempty"`
	File      string `json:"file,omitempty"`
	Received  int64  `json:"received,omitempty"`
	Total     int64  `json:"total,omitempty"`
	Restart   bool   `json:"restartAvailable"`
	Embedded  bool   `json:"embedded,omitempty"`
}

// Tests replace these.
var (
	webViewRuntimeInstalled = desktop.WebViewRuntimeAvailable
	webViewFindInstaller    = webViewLocalInstaller
	webViewDownloadRoot     = func() (string, error) { return fullInstallRoot() }
	webViewRunInstaller     = webViewRunVerified
	webViewHTTPClient       = webViewClient
	webViewEmbedded         = func() []byte { return webViewEmbeddedBootstrapper }
	// appWebViewInstall installs the runtime for the native window that
	// explains it is missing (desktop.Config.InstallRuntime); set in main.
	appWebViewInstall func() error
)

// webViewRuntimeWindow reports whether this window may offer the install: the
// main window or a standalone app shown in a browser window on Windows,
// without a window mode forced for checks.
func (a *application) webViewRuntimeWindow() bool {
	if !webViewInstallSupported() || windowModeChoice() != "" {
		return false
	}
	switch a.windowMode {
	case "main", "terminal", standaloneEditorMode:
	default:
		return false
	}
	host := a.currentUIHost()
	return host == "browser-window" || host == "browser-tab"
}

func (a *application) webViewRuntimeStatus() webViewRuntimeStatus {
	s := &a.webViewRuntime
	s.mu.Lock()
	out := webViewRuntimeStatus{Supported: webViewInstallSupported(), Phase: s.phase, Message: s.message, Source: s.source, Received: s.received, Total: s.total}
	s.mu.Unlock()
	if !a.webViewRuntimeWindow() {
		return out
	}
	out.Installed = webViewRuntimeInstalled()
	out.Offer = !out.Installed || out.Phase == "done"
	out.Restart = out.Installed
	if !out.Installed {
		if out.Phase == "" {
			if path, ok := webViewFindInstaller(); ok {
				out.File = path
			}
		}
		out.Embedded = len(webViewEmbedded()) > 0
	}
	return out
}

// webViewUntrustedRoot is CERT_E_UNTRUSTEDROOT: Windows checked the
// signature and its chain, but the root is not in this computer's list.
// Servers that cannot reach Windows Update never receive newer roots
// (owner report on v1.21.108: 0x800B0109 on Windows Server).
const webViewUntrustedRoot uint32 = 0x800B0109

// webViewMicrosoftRoots are the SHA-256 digests of Microsoft's code signing
// roots (the whole certificate): Microsoft Root Certificate Authority 2011,
// which signs "Microsoft Code Signing PCA 2024" and so the WebView2
// installers, Microsoft Root Certificate Authority 2010, which signs
// "Microsoft Time-Stamp PCA 2010" and so their time stamps, and Microsoft Identity Verification Root Certificate Authority
// 2020. Copies are in testdata/webview-roots for TestWebViewPinnedRoots.
var webViewMicrosoftRoots = [][32]byte{
	{0x84, 0x7D, 0xF6, 0xA7, 0x84, 0x97, 0x94, 0x3F, 0x27, 0xFC, 0x72, 0xEB, 0x93, 0xF9, 0xA6, 0x37, 0x32, 0x0A, 0x02, 0xB5, 0x61, 0xD0, 0xA9, 0x1B, 0x09, 0xE8, 0x7A, 0x78, 0x07, 0xED, 0x7C, 0x61},
	{0xDF, 0x54, 0x5B, 0xF9, 0x19, 0xA2, 0x43, 0x9C, 0x36, 0x98, 0x3B, 0x54, 0xCD, 0xFC, 0x90, 0x3D, 0xFA, 0x4F, 0x37, 0xD3, 0x99, 0x6D, 0x8D, 0x84, 0xB4, 0xC3, 0x1E, 0xEC, 0x6F, 0x3C, 0x16, 0x3E},
	{0x53, 0x67, 0xF2, 0x0C, 0x7A, 0xDE, 0x0E, 0x2B, 0xCA, 0x79, 0x09, 0x15, 0x05, 0x6D, 0x08, 0x6B, 0x72, 0x0C, 0x33, 0xC1, 0xFA, 0x2A, 0x26, 0x61, 0xAC, 0xF7, 0x87, 0xE3, 0x29, 0x2E, 0x12, 0x70},
}

func webViewPinnedRoot(der []byte) bool {
	sum := sha256.Sum256(der)
	for _, root := range webViewMicrosoftRoots {
		if sum == root {
			return true
		}
	}
	return false
}

// webViewChainAcceptable: a chain Windows trusts, or one whose only problem
// is an untrusted root that is pinned in webViewMicrosoftRoots.
func webViewChainAcceptable(status uint32, root []byte) bool {
	const ignored = 0x00000040 | 0x01000000 // revocation unknown, offline revocation
	if status&^ignored == 0 {
		return true
	}
	return webViewOnlyUntrustedRoot(status) && webViewPinnedRoot(root)
}

// webViewIsCarried reports whether the file holds exactly the installer
// this program carries. Those bytes are covered by this program's own
// signature and were checked for Microsoft's signature when the release was
// built, so they need no second check by this computer, whose certificate
// list may be out of date (owner report on v1.21.109). The digest is read
// from the held handle that is then used to start the installer.
func webViewIsCarried(file io.ReadSeeker) (bool, error) {
	embedded := webViewEmbedded()
	if len(embedded) == 0 {
		return false, nil
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return false, err
	}
	digest := sha256.New()
	if _, err := io.Copy(digest, io.LimitReader(file, webViewDownloadLimit+1)); err != nil {
		return false, err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return false, err
	}
	want := sha256.Sum256(embedded)
	return string(digest.Sum(nil)) == string(want[:]), nil
}

// webViewOnlyUntrustedRoot accepts a chain whose only error is the untrusted
// root (CERT_TRUST_IS_UNTRUSTED_ROOT); revocation was not checked, so its
// "unknown" bits are ignored. Any other problem (a bad signature, an expired
// or partial chain, a wrong use) refuses.
func webViewOnlyUntrustedRoot(status uint32) bool {
	const (
		untrustedRoot     = 0x00000020
		revocationUnknown = 0x00000040
		offlineRevocation = 0x01000000
	)
	return status&^(revocationUnknown|offlineRevocation) == untrustedRoot
}

func (a *application) handleWebViewRuntime(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		jsonResponse(w, http.StatusOK, a.webViewRuntimeStatus())
		return
	case http.MethodPost:
	default:
		methodError(w)
		return
	}
	var body struct {
		Action  string `json:"action"`
		Confirm bool   `json:"confirm"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil {
		jsonError(w, http.StatusBadRequest, "Invalid request.")
		return
	}
	if !a.webViewRuntimeWindow() {
		jsonError(w, http.StatusConflict, "Network Toolkit already opens in its own window here.")
		return
	}
	switch body.Action {
	case "install":
		if !body.Confirm {
			jsonError(w, http.StatusBadRequest, "Confirm the installation first.")
			return
		}
		if err := a.startWebViewInstall(); err != nil {
			jsonError(w, http.StatusConflict, err.Error())
			return
		}
		jsonResponse(w, http.StatusOK, a.webViewRuntimeStatus())
	case "restart":
		if !body.Confirm {
			jsonError(w, http.StatusBadRequest, "Confirm the restart first.")
			return
		}
		if !webViewRuntimeInstalled() {
			jsonError(w, http.StatusConflict, "The WebView2 Runtime is not installed yet.")
			return
		}
		if err := a.startPlainRestart(); err != nil {
			jsonError(w, http.StatusConflict, err.Error())
			return
		}
		jsonResponse(w, http.StatusOK, map[string]any{"started": true})
	case "cancel":
		adminRestartState.cancel()
		jsonResponse(w, http.StatusOK, map[string]any{"cancelled": true})
	default:
		jsonError(w, http.StatusBadRequest, "Invalid request.")
	}
}

func (a *application) setWebViewPhase(phase, message string) {
	s := &a.webViewRuntime
	s.mu.Lock()
	s.phase, s.message = phase, message
	s.mu.Unlock()
}

func (a *application) startWebViewInstall() error {
	s := &a.webViewRuntime
	s.mu.Lock()
	switch s.phase {
	case "downloading", "verifying", "installing":
		s.mu.Unlock()
		return errors.New("The WebView2 Runtime is already being installed.")
	}
	if webViewRuntimeInstalled() {
		s.phase, s.message = "done", ""
		s.mu.Unlock()
		return nil
	}
	s.phase, s.message, s.source, s.received, s.total = "verifying", "", "", 0, 0
	s.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), webViewInstallWait)
		defer cancel()
		if err := a.installWebViewRuntime(ctx); err != nil {
			a.setWebViewPhase("failed", err.Error())
			return
		}
		a.setWebViewPhase("done", "")
	}()
	return nil
}

func (a *application) installWebViewRuntime(ctx context.Context) error {
	path, local := webViewFindInstaller()
	cleanup := func() {}
	if local {
		a.webViewRuntime.mu.Lock()
		a.webViewRuntime.source = "file"
		a.webViewRuntime.mu.Unlock()
	} else if embedded := webViewEmbedded(); len(embedded) > 0 {
		a.webViewRuntime.mu.Lock()
		a.webViewRuntime.source = "embedded"
		a.webViewRuntime.mu.Unlock()
		written, dir, err := webViewWriteEmbedded(embedded)
		if err != nil {
			return err
		}
		path = written
		cleanup = func() {
			_ = os.Remove(written)
			_ = os.Remove(dir)
		}
	} else {
		a.webViewRuntime.mu.Lock()
		a.webViewRuntime.source, a.webViewRuntime.phase = "download", "downloading"
		a.webViewRuntime.mu.Unlock()
		if err := a.fullInstallReserveNetwork(); err != nil {
			return err
		}
		downloaded, dir, err := a.downloadWebViewBootstrapper(ctx)
		a.fullInstallReleaseNetwork()
		if err != nil {
			return err
		}
		path = downloaded
		cleanup = func() {
			_ = os.Remove(downloaded)
			_ = os.Remove(dir)
		}
	}
	defer cleanup()
	a.setWebViewPhase("installing", "")
	if err := webViewRunInstaller(ctx, path); err != nil {
		return err
	}
	// A per-user install may be replaced by a per-machine one through
	// Microsoft's updater; wait until either registration is usable.
	deadline := time.Now().Add(webViewDetectWait)
	for !webViewRuntimeInstalled() {
		if time.Now().After(deadline) || ctx.Err() != nil {
			return errors.New("Microsoft's installer finished, but the WebView2 Runtime is not registered yet. Close Network Toolkit and open it again in a few minutes.")
		}
		time.Sleep(time.Second)
	}
	return nil
}

// webViewSafeURL accepts Microsoft's link service and its download network only.
func webViewSafeURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "go.microsoft.com" || strings.HasSuffix(host, ".dl.delivery.mp.microsoft.com")
}

func webViewClient() *http.Client {
	return &http.Client{Timeout: 5 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) >= 5 || !webViewSafeURL(r.URL.String()) {
			return errWebViewDownloadBlocked
		}
		return nil
	}}
}

// webViewLooksLikeProgram is the first sign that a web filter answered with a
// page instead of the file: a Windows program starts with "MZ".
func webViewLooksLikeProgram(head []byte) bool {
	return len(head) >= 2 && head[0] == 'M' && head[1] == 'Z'
}

func (a *application) downloadWebViewBootstrapper(ctx context.Context) (string, string, error) {
	root, err := webViewDownloadRoot()
	if err != nil {
		return "", "", err
	}
	dir, err := fullInstallNewDir(root)
	if err != nil {
		return "", "", err
	}
	fail := func(err error) (string, string, error) {
		_ = os.Remove(filepath.Join(dir, webViewBootstrapperName))
		_ = os.Remove(dir)
		return "", "", err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, webViewBootstrapperURL, nil)
	if err != nil {
		return fail(err)
	}
	request.Header.Set("User-Agent", "Network-Toolkit/"+model.Version)
	response, err := webViewHTTPClient().Do(request)
	if err != nil {
		if errors.Is(err, errWebViewDownloadBlocked) {
			return fail(errWebViewDownloadBlocked)
		}
		return fail(errors.New("Microsoft's WebView2 installer could not be downloaded: " + err.Error() + ". " + errWebViewDownloadBlocked.Error()))
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.ContentLength > webViewDownloadLimit {
		return fail(errWebViewDownloadBlocked)
	}
	a.webViewRuntime.mu.Lock()
	a.webViewRuntime.total = max(response.ContentLength, 0)
	a.webViewRuntime.mu.Unlock()
	path := filepath.Join(dir, webViewBootstrapperName)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fail(err)
	}
	reader := &updateProgressReader{reader: io.LimitReader(response.Body, webViewDownloadLimit+1), total: max(response.ContentLength, 0), report: func(received, total int64) {
		a.webViewRuntime.mu.Lock()
		a.webViewRuntime.received, a.webViewRuntime.total = received, total
		a.webViewRuntime.mu.Unlock()
	}}
	head := make([]byte, 2)
	n, err := io.ReadFull(reader, head)
	if err != nil || !webViewLooksLikeProgram(head[:n]) {
		file.Close()
		return fail(errWebViewDownloadBlocked)
	}
	if _, err = file.Write(head); err == nil {
		var written int64
		written, err = io.Copy(file, reader)
		if err == nil && written+2 > webViewDownloadLimit {
			err = errors.New("Microsoft's WebView2 installer is larger than expected")
		}
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fail(err)
	}
	return path, dir, nil
}

// webViewLocalInstaller finds a WebView2 installer the user placed beside the
// program or in Downloads: the offline Standalone Installer first, then the
// online one. Only these exact names are considered.
func webViewLocalInstaller() (string, bool) {
	var folders []string
	if exe, err := updateCurrentExecutable(); err == nil {
		folders = append(folders, filepath.Dir(exe))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		folders = append(folders, filepath.Join(home, "Downloads"))
	}
	for _, name := range []string{webViewStandaloneName, webViewBootstrapperName} {
		for _, folder := range folders {
			path := filepath.Join(folder, name)
			if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
				return path, true
			}
		}
	}
	return "", false
}

// webViewInstallSupported: the runtime exists for 64-bit Windows (tests replace it).
var webViewInstallSupported = func() bool { return runtime.GOOS == "windows" && runtime.GOARCH == "amd64" }

// webViewWriteEmbedded writes the installer this program carries into a new
// owner-only folder, from where it runs after the same signature check.
func webViewWriteEmbedded(data []byte) (string, string, error) {
	root, err := webViewDownloadRoot()
	if err != nil {
		return "", "", err
	}
	dir, err := fullInstallNewDir(root)
	if err != nil {
		return "", "", err
	}
	path := filepath.Join(dir, webViewBootstrapperName)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		_ = os.Remove(path)
		_ = os.Remove(dir)
		return "", "", err
	}
	return path, dir, nil
}

// installRuntimeForNativeWindow serves the native window that explains the
// runtime is missing (no Edge or Chrome either): the user's click on its
// Install button is the consent. It installs, then starts the waiting copy
// that opens once this process has exited.
func (a *application) installRuntimeForNativeWindow() error {
	s := &a.webViewRuntime
	s.mu.Lock()
	switch s.phase {
	case "downloading", "verifying", "installing":
		s.mu.Unlock()
		return errors.New("The WebView2 Runtime is already being installed.")
	}
	s.phase, s.message, s.source, s.received, s.total = "verifying", "", "", 0, 0
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), webViewInstallWait)
	defer cancel()
	if !webViewRuntimeInstalled() {
		if err := a.installWebViewRuntime(ctx); err != nil {
			a.setWebViewPhase("failed", err.Error())
			return err
		}
	}
	a.setWebViewPhase("done", "")
	return a.startPlainRestart()
}
