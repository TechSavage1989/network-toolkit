//go:build windows && ntk_webview2

package main

import _ "embed"

// Microsoft's WebView2 online installer (the Evergreen Bootstrapper, about
// 2 MB), carried inside the program so a server without the runtime needs no
// extra file and no program download (owner: "i can't have the app relying on
// something the system may not have"; "i cannot have it being too large").
// build.sh copies it here from NTK_WEBVIEW2_BOOTSTRAPPER for release builds;
// the release workflow downloads it from Microsoft and checks its Microsoft
// signature, and webViewRunVerified checks it again before it runs.
//
//go:embed webview2_bootstrapper.exe
var webViewEmbeddedBootstrapper []byte
