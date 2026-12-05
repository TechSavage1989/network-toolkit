package terminal

import (
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// Config is a connection's settings (safeTerminalConfig in web/index.html).
// It never holds a secret.
type Config struct {
	Type                   string `json:"type"`
	Host                   string `json:"host"`
	Port                   int    `json:"port"`
	Username               string `json:"username"`
	AuthMethod             string `json:"authMethod"`
	CredentialID           string `json:"credentialId,omitempty"`
	SSHCompatibility       string `json:"sshCompatibility"`
	SSHAutoContinueNotices bool   `json:"sshAutoContinueNotices"`
	TimeoutMs              int    `json:"timeoutMs"`
	SerialPort             string `json:"serialPort"`
	BaudRate               int    `json:"baudRate"`
	DataBits               int    `json:"dataBits"`
	StopBits               string `json:"stopBits"`
	Parity                 string `json:"parity"`
	FlowControl            string `json:"flowControl"`
	LocalEcho              bool   `json:"localEcho"`
	LineEnding             string `json:"lineEnding"`
	SerialWidth            string `json:"serialWidth"`
	WorkingDirectory       string `json:"workingDirectory"`
	RunAsAdministrator     bool   `json:"runAsAdministrator"`
}

// safeFields is TERMINAL_SAFE_FIELDS.
var safeFields = []string{"type", "host", "port", "username", "authMethod", "credentialId", "sshCompatibility", "sshAutoContinueNotices", "timeoutMs", "serialPort", "baudRate", "dataBits", "stopBits", "parity", "flowControl", "localEcho", "lineEnding", "serialWidth", "workingDirectory", "runAsAdministrator"}

func oneOf(v string, list ...string) bool {
	for _, x := range list {
		if v == x {
			return true
		}
	}
	return false
}

func cut(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// SafeConfig normalizes a stored or typed connection exactly as
// safeTerminalConfig does; raw is a JSON object (missing keys get defaults).
func SafeConfig(raw json.RawMessage) Config {
	src := map[string]any{}
	_ = json.Unmarshal(raw, &src)
	out := Config{Type: "ssh", Port: 22, AuthMethod: "password", SSHCompatibility: "auto", SSHAutoContinueNotices: true, TimeoutMs: 10000, BaudRate: 9600, DataBits: 8, StopBits: "1", Parity: "none", FlowControl: "none", LineEnding: "crlf", SerialWidth: "80"}
	str := func(k string) (string, bool) {
		v, ok := src[k]
		if !ok || v == nil {
			return "", ok
		}
		switch t := v.(type) {
		case string:
			return t, true
		case float64:
			return strconv.FormatFloat(t, 'f', -1, 64), true
		case bool:
			return strconv.FormatBool(t), true
		}
		return "", true
	}
	if v, ok := str("type"); ok {
		out.Type = v
	}
	if !oneOf(out.Type, "ssh", "telnet", "serial", "cmd", "powershell") {
		out.Type = "ssh"
	}
	for _, k := range []string{"host", "username", "serialPort", "credentialId"} {
		v, _ := str(k)
		v = strings.TrimSpace(v)
		n := 256
		if k == "host" {
			n = 512
		}
		v = cut(v, n)
		switch k {
		case "host":
			out.Host = v
		case "username":
			out.Username = v
		case "serialPort":
			out.SerialPort = v
		case "credentialId":
			out.CredentialID = v
		}
	}
	if v, ok := str("authMethod"); ok {
		out.AuthMethod = v
	}
	if !oneOf(out.AuthMethod, "password", "key", "keyboard") {
		out.AuthMethod = "password"
	}
	if v, _ := str("sshCompatibility"); out.Type == "ssh" && v == "strict" {
		out.SSHCompatibility = "strict"
	}
	// Missing means the default (on); a literal false stays false; a
	// malformed value and every non-SSH connection are off.
	raw2, has := src["sshAutoContinueNotices"]
	b, isBool := raw2.(bool)
	out.SSHAutoContinueNotices = out.Type == "ssh" && (!has || isBool && b)
	num := func(k string, lo, hi, def int) int {
		v, ok := src[k]
		if !ok {
			return def
		}
		var f float64
		switch t := v.(type) {
		case float64:
			f = t
		case string:
			x, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
			if err != nil || strings.TrimSpace(t) == "" {
				return def
			}
			f = x
		default:
			return def
		}
		if f != float64(int(f)) || int(f) < lo || int(f) > hi {
			return def
		}
		return int(f)
	}
	defPort := 22
	if out.Type == "telnet" {
		defPort = 23
	}
	out.Port = num("port", 1, 65535, defPort)
	out.TimeoutMs = num("timeoutMs", 1000, 30000, 10000)
	out.BaudRate = num("baudRate", 1, 4000000, 9600)
	out.DataBits = num("dataBits", 5, 8, 8)
	if v, ok := str("stopBits"); ok && oneOf(v, "1", "1.5", "2") {
		out.StopBits = v
	}
	if v, _ := str("parity"); oneOf(v, "none", "odd", "even", "mark", "space") {
		out.Parity = v
	}
	if v, _ := str("flowControl"); oneOf(v, "none", "rtscts", "xonxoff") {
		out.FlowControl = v
	}
	if v, _ := str("lineEnding"); oneOf(v, "cr", "lf", "crlf") {
		out.LineEnding = v
	}
	if v, ok := str("serialWidth"); ok && oneOf(v, "80", "132", "fit") {
		out.SerialWidth = v
	}
	le, _ := src["localEcho"].(bool)
	out.LocalEcho = le
	wd, _ := str("workingDirectory")
	out.WorkingDirectory = cut(wd, 32760)
	ra, _ := src["runAsAdministrator"].(bool)
	out.RunAsAdministrator = ra
	if !out.Local() {
		out.WorkingDirectory, out.RunAsAdministrator = "", false
	} else {
		out.Host, out.Port, out.Username, out.SerialPort, out.CredentialID = "", 0, "", "", ""
		out.AuthMethod, out.LocalEcho, out.LineEnding = "password", false, "cr"
	}
	return out
}

// Normalize runs a Config through SafeConfig.
func (c Config) Normalize() Config {
	b, _ := json.Marshal(c)
	return SafeConfig(b)
}

// Local reports a Command Prompt or PowerShell tab.
func (c Config) Local() bool { return c.Type == "cmd" || c.Type == "powershell" }

var urlish = regexp.MustCompile(`^\w+://`)

// Validate is validateTerminalConfig: localShell says whether local shells
// can start on this computer.
func (c Config) Validate(localShell bool) error {
	switch {
	case c.Local():
		if !localShell {
			return errors.New("Local shells require Windows 10 version 1809 or later.")
		}
	case c.Type == "serial":
		if c.SerialPort == "" {
			return errors.New("Choose or enter a serial port.")
		}
		if c.StopBits == "1.5" && c.DataBits != 5 {
			return errors.New("1.5 stop bits requires 5 data bits.")
		}
		if c.StopBits == "2" && c.DataBits == 5 {
			return errors.New("2 stop bits requires 6, 7, or 8 data bits.")
		}
	default:
		if c.Host == "" || strings.ContainsAny(c.Host, " \t\r\n/@\\") || urlish.MatchString(c.Host) {
			return errors.New("Enter a hostname or IP address without a URL, CIDR, or username.")
		}
		if c.Type == "ssh" && c.Username == "" {
			return errors.New("Enter the SSH username.")
		}
	}
	return nil
}

// Secrets are typed into the connection form and sent only with the
// connect request (terminalConnectPayload), never saved.
type Secrets struct {
	Password, PrivateKey, Passphrase string
}

// Payload is terminalConnectPayload: the POST /api/terminals body.
func (c Config) Payload(s Secrets) map[string]any {
	c = c.Normalize()
	out := map[string]any{"type": c.Type, "cols": 80, "rows": 24, "terminal": "xterm-256color", "timeoutMs": c.TimeoutMs}
	if c.Local() {
		out["workingDirectory"] = c.WorkingDirectory
		out["runAsAdministrator"] = c.RunAsAdministrator
		return out
	}
	if c.Type == "serial" {
		out["serialPort"], out["baudRate"], out["dataBits"], out["stopBits"] = c.SerialPort, c.BaudRate, c.DataBits, c.StopBits
		out["parity"], out["flowControl"], out["lineEnding"] = c.Parity, c.FlowControl, c.LineEnding
		return out
	}
	out["host"] = strings.TrimSuffix(strings.TrimPrefix(c.Host, "["), "]")
	out["port"] = c.Port
	switch c.Type {
	case "ssh":
		out["username"], out["authMethod"] = c.Username, c.AuthMethod
		out["sshCompatibility"], out["sshAutoContinueNotices"] = c.SSHCompatibility, c.SSHAutoContinueNotices
		if c.CredentialID != "" {
			out["credentialId"] = c.CredentialID
		} else {
			if c.AuthMethod == "password" {
				out["password"] = s.Password
			}
			if c.AuthMethod == "key" {
				out["privateKey"], out["passphrase"] = s.PrivateKey, s.Passphrase
			}
		}
	case "telnet":
		if c.CredentialID != "" {
			out["username"], out["credentialId"] = c.Username, c.CredentialID
		}
	}
	return out
}

// ProtocolLabel is terminalProtocolLabel: the badge text.
func ProtocolLabel(t string) string {
	switch t {
	case "ssh":
		return "SSH"
	case "telnet":
		return "Telnet"
	case "serial":
		return "Serial"
	case "cmd":
		return "Command Prompt"
	case "powershell":
		return "PowerShell"
	}
	return strings.ToUpper(t)
}
