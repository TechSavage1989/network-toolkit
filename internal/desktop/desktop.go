// Package desktop hosts the local application in a native Windows WebView2 window.
package desktop

import "context"

// Linked group icon resource IDs (ICON_GROUPS in scripts/build_windows_resources.py).
// Windows numbers them from zero in this order, so Setup's "Network_Toolkit.exe",N
// values use the ID minus one. New groups are appended, never inserted.
const (
	IconToolkit  = 1
	IconEditor   = 2
	IconTerminal = 3
	// IconDocument is the paper sheet shown for files associated with the
	// Text Editor (index 3). No window uses it.
	IconDocument = 4
)

// Config describes one app window. DataDir is the portable application's folder.
// The embedded UI uses the Microsoft WebView2 Runtime installed on Windows.
type Config struct {
	Title string
	// IconResource is the linked Windows group icon. Zero uses IconToolkit.
	IconResource uint16
	// Minimum window tracking dimensions in logical pixels. Zero uses the main-window default.
	MinWidth  int32
	MinHeight int32
	URL       string
	DataDir   string
	Stop      context.CancelFunc
	// SessionToken is an in-memory capability, delivered only to this native
	// WebView. Never put it in the URL, process arguments, profile or HTTP HTML.
	SessionToken string
	// RequireCloseApproval never treats a ready renderer invocation or timeout
	// as approval to discard editor work. Only context cancellation closes it.
	// The default terminal close behavior remains unchanged.
	RequireCloseApproval bool
	// Activate requests that an existing window be restored and brought forward.
	// Sends may be coalesced; closing the channel disables further requests.
	Activate <-chan struct{}
	// OnClosing is called once on the UI thread when the window starts its
	// close handshake or immediate shutdown. Approval-required hosts defer it
	// until approved shutdown. It must return promptly and cannot shorten
	// the final save wait.
	OnClosing func()
	// OnReady is called once on the UI thread after interface startup succeeds
	// and the native main window is verified visible. An error screen does not
	// qualify. The callback must return promptly.
	OnReady func()
	// InstallRuntime, when set, lets the window that explains a missing
	// WebView2 Runtime install it on the user's click (a button named for
	// that action). It runs off the UI thread, may take minutes, installs
	// the runtime and arranges this program's restart; on success the window
	// closes so the restarted copy can open. Nil keeps the page button.
	InstallRuntime func() error
	// NativeFileDragObserver is an optional in-process diagnostic sink. Events
	// contain only fixed kinds and numeric COM metadata, never source contents,
	// paths or capabilities. The native host bounds each drag to 128 events.
	NativeFileDragObserver func(NativeFileDragObservation)
	// Package-private native acceptance instrumentation. It observes decisions
	// but cannot alter the document policy or supply a capability.
	navigationObserver func(nativeNavigationObservation)
}

func cfgIconResource(cfg Config) uintptr {
	if cfg.IconResource != 0 {
		return uintptr(cfg.IconResource)
	}
	return IconToolkit
}

type nativeNavigationObservation struct {
	Kind                  string
	URI                   string
	Blocked               bool
	CancelResult          uint32
	CancelReadResult      uint32
	Cancelled             bool
	InitialDocumentPermit bool
	ResourceContext       int32
	ResourceContextResult uint32
	ResponseResult        uint32
	ProtocolMethod        string
	ProtocolSession       string
	RuntimeVersion        string
}

// Rect has the layout of a Win32 RECT. Coordinates are physical screen pixels
// for window state and client pixels for the WebView controller.
type Rect struct {
	Left   int32 `json:"left"`
	Top    int32 `json:"top"`
	Right  int32 `json:"right"`
	Bottom int32 `json:"bottom"`
}

// WebViewConfig connects the COM browser with the native window. All callbacks
// except Post execute on the window's STA thread. Post may be called from any
// goroutine and returns false once the window starts shutting down.
type WebViewConfig struct {
	AppURL             string
	SessionToken       string
	UserDataPath       string
	SaveDownload       func(suggestedName string) (path string, ok bool)
	Post               func(func()) bool
	OnError            func(error)
	navigationObserver func(nativeNavigationObservation)
}

// NativeFileDragObservation describes a native drag decision without user data.
type NativeFileDragObservation struct {
	Kind     string `json:"kind"`
	TickMS   uint64 `json:"tickMS,omitempty"`
	Sequence uint64 `json:"sequence,omitempty"`
	Flags    uint32 `json:"flags,omitempty"`
	Status   uint32 `json:"status,omitempty"`
	Dropped  uint32 `json:"dropped,omitempty"`
	Keys     uint32 `json:"keys,omitempty"`
	DeltaX   int32  `json:"deltaX,omitempty"`
	DeltaY   int32  `json:"deltaY,omitempty"`
	Format   uint32 `json:"format,omitempty"`
	Aspect   uint32 `json:"aspect,omitempty"`
	Medium   uint32 `json:"medium,omitempty"`
	HRESULT  uint32 `json:"hresult,omitempty"`
	Effect   uint32 `json:"effect,omitempty"`
}

// cfgMinimumWidth and cfgMinimumHeight preserve existing callers while enforcing
// the owner's native minimum sizes. Explicit detached-window sizes are supplied
// by the lifecycle host; missing values default to the main window.
func cfgMinimumWidth(cfg Config) int32 {
	if cfg.MinWidth > 0 {
		return cfg.MinWidth
	}
	return 960
}
func cfgMinimumHeight(cfg Config) int32 {
	if cfg.MinHeight > 0 {
		return cfg.MinHeight
	}
	return 600
}

// SaveFileRequest asks the native host for a Windows Save As dialog. The
// returned path is validated by the caller before any write happens.
type SaveFileRequest struct {
	Title     string
	Suggested string
	Directory string
}

// SaveFileResponse carries the chosen absolute path, or Cancelled when the
// user dismissed the dialog without choosing.
type SaveFileResponse struct {
	Path      string
	Cancelled bool
}
