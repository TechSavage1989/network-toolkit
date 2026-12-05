//go:build !(windows && ntk_webview2)

package main

// Builds without NTK_WEBVIEW2_BOOTSTRAPPER (local and most hosted checks, and
// Linux) carry no installer; the app then downloads Microsoft's.
var webViewEmbeddedBootstrapper []byte
