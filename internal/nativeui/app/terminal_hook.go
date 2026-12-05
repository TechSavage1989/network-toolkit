package app

// The Terminal lives in package terminal, which imports this package; it
// sets these so other pages can open its connection form for a device
// (connectDeviceTerminal and openSeparateTerminal in index.html). Neither
// connects: the user reviews the form and signs in.

// TerminalRequest is terminalConfigForDevice's result for one device.
type TerminalRequest struct {
	// Type is "ssh" or "telnet".
	Type, Host string
	Port       int
	// SSHCompatibility is "auto" unless a terminal entry carried its own.
	SSHCompatibility    string
	AutoContinueNotices bool
}

// OpenTerminalConnect shows the Terminal page with its connection form
// prefilled (openTerminalConnect); nil until package terminal sets it.
var OpenTerminalConnect func(s *Shell, r TerminalRequest)

// OpenTerminalWindow opens a separate terminal window with the form
// prefilled (openSeparateTerminal); nil when there is none.
var OpenTerminalWindow func(s *Shell, r TerminalRequest)
