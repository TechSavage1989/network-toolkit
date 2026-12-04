package main

import (
	"context"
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
	if out.Phase == "" && !out.Installed {
		if path, ok := webViewFindInstaller(); ok {
			out.File = path
		}
		out.Embedded = len(webViewEmbedded()) > 0
	}
	return out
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
