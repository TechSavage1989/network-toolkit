//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var (
	webViewWintrust          = syscall.NewLazyDLL(filepath.Join(localSystemDirectory, "wintrust.dll"))
	webViewWinVerifyTrust    = webViewWintrust.NewProc("WinVerifyTrust")
	webViewProvDataFromState = webViewWintrust.NewProc("WTHelperProvDataFromStateData")
	webViewProvSignerChain   = webViewWintrust.NewProc("WTHelperGetProvSignerFromChain")
	webViewCertGetNameString = syscall.NewLazyDLL(filepath.Join(localSystemDirectory, "crypt32.dll")).NewProc("CertGetNameStringW")
)

// WINTRUST_ACTION_GENERIC_VERIFY_V2
var webViewVerifyV2 = syscall.GUID{Data1: 0x00AAC56B, Data2: 0xCD44, Data3: 0x11d0, Data4: [8]byte{0x8C, 0xC2, 0x00, 0xC0, 0x4F, 0xC2, 0x95, 0xEE}}

type webViewTrustFileInfo struct {
	Size         uint32
	FilePath     *uint16
	File         syscall.Handle
	KnownSubject *syscall.GUID
}

type webViewTrustData struct {
	Size               uint32
	PolicyCallbackData uintptr
	SIPClientData      uintptr
	UIChoice           uint32
	RevocationChecks   uint32
	UnionChoice        uint32
	File               *webViewTrustFileInfo
	StateAction        uint32
	StateData          syscall.Handle
	URLReference       *uint16
	ProvFlags          uint32
	UIContext          uint32
	SignatureSettings  uintptr
}

// webViewSigner checks the Authenticode signature of the open file through
// Windows (a valid signature that chains to a trusted root) and returns the
// signer's name. Revocation is not checked online: servers often cannot reach
// the revocation lists.
func webViewSigner(path string, handle syscall.Handle) (string, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return "", err
	}
	file := webViewTrustFileInfo{FilePath: name, File: handle}
	file.Size = uint32(unsafe.Sizeof(file))
	const (
		uiNone         = 2
		revokeNone     = 0
		choiceFile     = 1
		stateVerify    = 1
		stateClose     = 2
		revocationNone = 0x10
		safer          = 0x100
	)
	data := webViewTrustData{UIChoice: uiNone, RevocationChecks: revokeNone, UnionChoice: choiceFile, File: &file, StateAction: stateVerify, ProvFlags: revocationNone | safer}
	data.Size = uint32(unsafe.Sizeof(data))
	invalid := ^uintptr(0) // INVALID_HANDLE_VALUE: no window
	status, _, _ := webViewWinVerifyTrust.Call(invalid, uintptr(unsafe.Pointer(&webViewVerifyV2)), uintptr(unsafe.Pointer(&data)))
	defer func() {
		data.StateAction = stateClose
		webViewWinVerifyTrust.Call(invalid, uintptr(unsafe.Pointer(&webViewVerifyV2)), uintptr(unsafe.Pointer(&data)))
		runtime.KeepAlive(&file)
		runtime.KeepAlive(name)
	}()
	refused := fmt.Errorf("Windows did not accept the signature of %s (code 0x%08X).", filepath.Base(path), uint32(status))
	if status != 0 && uint32(status) != webViewUntrustedRoot {
		return "", refused
	}
	provider, _, _ := webViewProvDataFromState.Call(uintptr(data.StateData))
	if provider == 0 {
		if status != 0 {
			return "", refused
		}
		return "", errors.New("Windows did not report who signed the WebView2 installer.")
	}
	signer, _, _ := webViewProvSignerChain.Call(provider, 0, 0, 0)
	if signer == 0 {
		if status != 0 {
			return "", refused
		}
		return "", errors.New("Windows did not report who signed the WebView2 installer.")
	}
	// CRYPT_PROVIDER_SGNR: cbStruct, sftVerifyAsOf (FILETIME), csCertChain,
	// pasCertChain, dwSignerType, psSigner, dwError, csCounterSigners,
	// pasCounterSigners, pChainContext.
	type providerSigner struct {
		Size           uint32
		VerifyAs       [2]uint32
		CertCount      uint32
		Certs          uintptr
		SignerType     uint32
		Signer         uintptr
		Error          uint32
		CounterCount   uint32
		CounterSigners uintptr
		Chain          uintptr
	}
	if webViewObserveChain != nil {
		sgnr := (*providerSigner)(unsafe.Pointer(signer))
		if sgnr.Size >= uint32(unsafe.Sizeof(*sgnr)) {
			webViewObserveChain(webViewChainRoot(sgnr.Chain))
		}
	}
	if status != 0 {
		// The signature and every certificate checked out, but a chain ends
		// in a root this computer does not list (a server that cannot reach
		// Windows Update's root list). The signer's chain and the time
		// stamp's chain (Microsoft Root Certificate Authority 2010) are both
		// checked: each must be trusted, or have only that problem with a
		// root pinned in this program.
		sgnr := (*providerSigner)(unsafe.Pointer(signer))
		if sgnr.Size < uint32(unsafe.Sizeof(*sgnr)) {
			return "", refused
		}
		chains := []uintptr{sgnr.Chain}
		if sgnr.CounterCount > 0 && sgnr.CounterCount <= 8 && sgnr.CounterSigners != 0 {
			for _, counter := range unsafe.Slice((*providerSigner)(unsafe.Pointer(sgnr.CounterSigners)), sgnr.CounterCount) {
				if counter.Size < uint32(unsafe.Sizeof(counter)) {
					return "", refused
				}
				chains = append(chains, counter.Chain)
			}
		}
		var states []string
		accepted := true
		for i, chain := range chains {
			root, chainStatus, ok := webViewChainRoot(chain)
			label := "signer"
			if i > 0 {
				label = "time stamp"
			}
			states = append(states, fmt.Sprintf("%s chain 0x%X", label, chainStatus))
			if !ok || !webViewChainAcceptable(chainStatus, root) {
				accepted = false
			}
		}
		if !accepted {
			return "", fmt.Errorf("Windows did not accept the signature of %s (code 0x%08X; %s).", filepath.Base(path), uint32(status), strings.Join(states, ", "))
		}
	}
	// CRYPT_PROVIDER_CERT: cbStruct, then pCert.
	type providerCert struct {
		Size uint32
		Cert uintptr
	}
	sgnr := (*providerSigner)(unsafe.Pointer(signer))
	if sgnr.CertCount == 0 || sgnr.Certs == 0 {
		return "", errors.New("The WebView2 installer has no signing certificate.")
	}
	leaf := (*providerCert)(unsafe.Pointer(sgnr.Certs))
	if leaf.Cert == 0 {
		return "", errors.New("The WebView2 installer has no signing certificate.")
	}
	buffer := make([]uint16, 512)
	const simpleDisplay = 4 // CERT_NAME_SIMPLE_DISPLAY_TYPE
	n, _, _ := webViewCertGetNameString.Call(leaf.Cert, simpleDisplay, 0, 0, uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)))
	if n <= 1 {
		return "", errors.New("Windows did not report who signed the WebView2 installer.")
	}
	return syscall.UTF16ToString(buffer[:n]), nil
}

// webViewObserveChain lets the hosted check read the chain Windows built.
var webViewObserveChain func(root []byte, status uint32, ok bool)

// webViewChainRoot returns the encoded last certificate of a chain context
// with exactly one simple chain of at least two certificates, and the trust
// errors of the context and that chain together.
func webViewChainRoot(chain uintptr) ([]byte, uint32, bool) {
	if chain == 0 {
		return nil, 0, false
	}
	type trustStatus struct{ Error, Info uint32 }
	type certContext struct {
		EncodingType uint32
		Encoded      *byte
		Length       uint32
	}
	type chainElement struct {
		Size uint32
		Cert *certContext
	}
	type simpleChain struct {
		Size     uint32
		Trust    trustStatus
		Count    uint32
		Elements **chainElement
	}
	type chainContext struct {
		Size   uint32
		Trust  trustStatus
		Count  uint32
		Chains **simpleChain
	}
	context := (*chainContext)(unsafe.Pointer(chain))
	if context.Count != 1 || context.Chains == nil {
		return nil, 0, false
	}
	simple := *context.Chains
	if simple == nil || simple.Count < 2 || simple.Elements == nil {
		return nil, 0, false
	}
	last := unsafe.Slice(simple.Elements, simple.Count)[simple.Count-1]
	if last == nil || last.Cert == nil {
		return nil, 0, false
	}
	cert := last.Cert
	if cert.Encoded == nil || cert.Length == 0 || cert.Length > 1<<16 {
		return nil, 0, false
	}
	return append([]byte(nil), unsafe.Slice(cert.Encoded, cert.Length)...), context.Trust.Error | simple.Trust.Error, true
}

// webViewRunVerified opens the installer once without write or delete
// sharing, checks Microsoft's signature on that handle and starts it, with
// "/silent /install", while the handle is still open, then waits for it.
func webViewRunVerified(ctx context.Context, path string) error {
	held, err := fullInstallOpenHeld(path)
	if err != nil {
		return fmt.Errorf("The WebView2 installer could not be opened: %w", err)
	}
	defer held.Close()
	carried, err := webViewIsCarried(held)
	if err != nil {
		return fmt.Errorf("The WebView2 installer could not be read: %w", err)
	}
	if !carried {
		signer, err := webViewSigner(path, syscall.Handle(held.Fd()))
		if err != nil {
			return err
		}
		if signer != webViewMicrosoftSigner {
			return errWebViewNotMicrosoft
		}
	}
	process, err := webViewStart(path)
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(process)
	for {
		result, err := syscall.WaitForSingleObject(process, 500)
		if err != nil {
			return err
		}
		if result == 0 {
			break
		}
		if ctx.Err() != nil {
			return errors.New("Microsoft's WebView2 installer did not finish in time. Close Network Toolkit and open it again later.")
		}
	}
	var code uint32
	if err := syscall.GetExitCodeProcess(process, &code); err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("Microsoft's WebView2 installer stopped with code 0x%08X. A company policy may block it; installing Network Toolkit with its Setup, which runs as administrator, may work.", code)
	}
	return nil
}

// webViewStart starts the installer as this user; only if Windows says it
// needs administrator rights is it started through Windows' approval.
func webViewStart(path string) (syscall.Handle, error) {
	arguments := []string{"/silent", "/install"}
	application, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	commandLine, err := syscall.UTF16PtrFromString(syscall.EscapeArg(path) + " " + strings.Join(arguments, " "))
	if err != nil {
		return 0, err
	}
	directory, err := syscall.UTF16PtrFromString(filepath.Dir(path))
	if err != nil {
		return 0, err
	}
	var startup syscall.StartupInfo
	startup.Cb = uint32(unsafe.Sizeof(startup))
	var process syscall.ProcessInformation
	const createNewProcessGroup = 0x00000200
	err = syscall.CreateProcess(application, commandLine, nil, nil, false, createNewProcessGroup, nil, directory, &startup, &process)
	if err == nil {
		syscall.CloseHandle(process.Thread)
		return process.Process, nil
	}
	if !errors.Is(err, syscall.Errno(740)) { // ERROR_ELEVATION_REQUIRED
		return 0, err
	}
	handle, err := adminRestartLaunch(path, arguments, filepath.Dir(path))
	if errors.Is(err, errAdminRestartDeclined) {
		return 0, errors.New("Windows administrator approval was cancelled, so the WebView2 Runtime was not installed.")
	}
	return handle, err
}
