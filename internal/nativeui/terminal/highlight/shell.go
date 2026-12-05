package highlight

// Display-only syntax for PowerShell and cmd prompts (terminal-shell-syntax.js).

import (
	"regexp"
	"strings"
)

// ShellRoles are the roles with their labels, in the page's order.
var ShellRoles = [][2]string{{"command", "Command"}, {"keyword", "Keyword"}, {"parameter", "Parameter / switch"}, {"variable", "Variable"}, {"string", "String"}, {"operator", "Operator"}, {"number", "Number"}, {"type", "Type"}, {"comment", "Comment"}, {"outputHeading", "Output heading"}, {"outputField", "Output field"}, {"outputValue", "Output value"}, {"outputAddress", "Output address"}, {"outputSuccess", "Output success text"}, {"outputWarning", "Output warning text"}, {"outputError", "Output error text"}}

func wordSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

var psKeywords = wordSet("begin break catch class continue data define do dynamicparam else elseif end enum exit filter finally for foreach from function if in inlinescript parallel param process return sequence switch throw trap try until using var while workflow")
var cmdKeywords = wordSet("if else for in do not exist defined errorlevel cmdextversion equ neq lss leq gtr geq call set setlocal endlocal echo goto exit shift title prompt color chcp cd chdir dir copy del erase move ren rename type start pushd popd path pause cls assoc ftype verify vol ver md mkdir rd rmdir rem")

var (
	psOperators   = mki(`^-(?:[ic]?(?:eq|ne|ge|gt|le|lt|notcontains|contains|notin|in|notlike|like|notmatch|match|replace|split)|bnot|band|bor|bxor|and|or|xor|not|as|isnot|is|join|f|shl|shr)\b`)
	psPrompt      = mk(`^(?:\[[^\]\r\n]+\]:\s*)?PS [^\r\n]*?> ?`)
	cmdPrompt     = mk(`^(?:(?:[A-Za-z]:\\|\\\\)[^>\r\n]*>|>) ?`)
	remWord       = mki(`^rem(?:\s|$)`)
	psVariables   = mk(`\$(?:\{[^}\r\n]*\}|[\w?:^$]+(?::[\w]+)?)`)
	cmdVariables  = mk(`(?:%%[A-Za-z]|%~[^%\s]*[0-9]|%[0-9*]|%[^%\r\n]+%|%[A-Za-z]|![^!\r\n]+!)`)
	psVariable    = mk(`^\$(?:\{[^}\r\n]*\}|[\w?:^$]+(?::[\w]+)?)`)
	cmdVariable   = mk(`^(?:%%[A-Za-z]|%~[^%\s]*[0-9]|%[0-9*]|%[^%\r\n]+%|%[A-Za-z]|![^!\r\n]+!)`)
	psParameter   = mk(`^-{1,2}[A-Za-z][\w-]*`)
	cmdParameter  = mk(`^\/[A-Za-z?][\w:.-]*`)
	psType        = mk(`^\[[A-Za-z_][\w.\[\],+]*\]`)
	shellNumber   = mki(`^(?:0x[\da-f]+|\d+(?:\.\d+)?(?:e[+-]?\d+)?(?:kb|mb|gb|tb|l|d)?)(?![\w.])`)
	shellOperator = mk(`[|&;=(){}<>+*/!,\[\]-]`)
	commandStart  = mk(`[|&;=({]`)
	shellWord     = mk(`^[^\s|&;=(){}<>+*!,\[\]"']+`)
	keepsCommand  = mk(`^(?:return|throw|do|else|call|start)$`)
	psCmdlet      = mki(`^[a-z]+-[a-z][\w-]*$`)
)

// ShellSupported says whether a language has shell syntax.
func ShellSupported(language string) bool { return language == "powershell" || language == "cmd" }

func promptLength(t []rune, language string) int {
	re := cmdPrompt
	if language == "powershell" {
		re = psPrompt
	}
	if m := re.find(t); m != nil {
		return m.end()
	}
	return -1
}

// IsShellPrompt says whether a line starts with a PowerShell or cmd prompt.
func IsShellPrompt(text, language string) bool { return promptLength([]rune(text), language) >= 0 }

// ShellAnalyze colors a command line typed at a PowerShell or cmd prompt.
func ShellAnalyze(text, language string) []Hit {
	t := []rune(text)
	if !ShellSupported(language) || utf16Len(text) > 4096 {
		return nil
	}
	i := promptLength(t, language)
	if i < 0 {
		return nil
	}
	var found []Hit
	powershell, command := language == "powershell", true
	add := func(start, end int, role string) {
		if end > start && len(found) < 256 {
			found = append(found, Hit{start, end, "shell-" + role})
		}
	}
	escape := '^'
	if powershell {
		escape = '`'
	}
	for i < len(t) && len(found) < 256 {
		start, ch := i, t[i]
		if jsSpace(ch) {
			i++
			continue
		}
		if powershell && ch == '#' || !powershell && command && (string(slice(t, i, i+2)) == "::" || remWord.test(t[i:])) {
			add(i, len(t), "comment")
			break
		}
		if ch == escape {
			i = min(len(t), i+2)
			continue
		}
		if ch == '"' || powershell && ch == '\'' {
			quote, closed := ch, false
			i++
			for i < len(t) {
				if t[i] == escape && quote != '\'' {
					i += 2
					continue
				}
				if t[i] == quote {
					if powershell && quote == '\'' && i+1 < len(t) && t[i+1] == '\'' {
						i += 2
						continue
					}
					i++
					closed = true
					break
				}
				i++
			}
			end := min(i, len(t))
			if quote == '"' {
				variables := cmdVariables
				if powershell {
					variables = psVariables
				}
				innerEnd := end
				if closed {
					innerEnd--
				}
				inner := slice(t, start+1, innerEnd)
				last := start
				variables.each(inner, func(m *match) bool {
					pos := start + 1 + m.index()
					escapes := 0
					for back := pos - 1; back > start && t[back] == escape; back-- {
						escapes++
					}
					if escapes%2 == 1 {
						return true
					}
					add(last, pos, "string")
					add(pos, pos+m.size(0), "variable")
					last = pos + m.size(0)
					return true
				})
				add(last, end, "string")
			} else {
				add(start, end, "string")
			}
			command = false
			continue
		}
		rest := t[i:]
		if powershell {
			if m := psVariable.find(rest); m != nil {
				i += m.size(0)
				add(start, i, "variable")
				command = false
				continue
			}
		} else if m := cmdVariable.find(rest); m != nil {
			i += m.size(0)
			add(start, i, "variable")
			command = false
			continue
		}
		if powershell {
			if m := psOperators.find(rest); m != nil {
				i += m.size(0)
				add(start, i, "operator")
				command = false
				continue
			}
		}
		param := cmdParameter
		if powershell {
			param = psParameter
		}
		if m := param.find(rest); m != nil {
			i += m.size(0)
			add(start, i, "parameter")
			command = false
			continue
		}
		if powershell {
			if m := psType.find(rest); m != nil {
				i += m.size(0)
				add(start, i, "type")
				continue
			}
		}
		if m := shellNumber.find(rest); m != nil {
			i += m.size(0)
			add(start, i, "number")
			command = false
			continue
		}
		if shellOperator.test([]rune{ch}) {
			for i < len(t) && shellOperator.test(t[i:i+1]) {
				i++
			}
			add(start, i, "operator")
			command = commandStart.test(t[start:i])
			continue
		}
		m := shellWord.find(rest)
		if m == nil {
			i++
			continue
		}
		i += m.size(0)
		word := strings.ToLower(m.str(0))
		keywords := cmdKeywords
		if powershell {
			keywords = psKeywords
		}
		if keywords[word] {
			add(start, i, "keyword")
			command = keepsCommand.tests(word)
		} else {
			if command || powershell && psCmdlet.tests(m.str(0)) {
				add(start, i, "command")
			}
			command = false
		}
	}
	return found
}

var (
	outputCandidates = mk(`[A-Za-z0-9_.:%/~-]+`)
	trailingDots     = regexp.MustCompile(`\.+$`)
	outputStatuses   = mki(`\b(?:Request timed out|Destination (?:host|net(?:work)?) unreachable|Access is denied|Permission denied|not recognized as (?:an internal|the name)|(?:FullyQualifiedErrorId|CategoryInfo)\s*:|Exception|ERROR|FAILED|WARNING|Media disconnected|Disconnected|Stopped|Running|Established|Reply from|Successfully)\b`)
	warningStatus    = mki(`warning|disconnected|stopped`)
	successStatus    = mki(`running|established|reply from|successfully`)
	outputField      = mk(`^(\s*)([A-Za-z][A-Za-z0-9 ._()\/-]{0,100}?)\s*:\s*(.*)$`)
	adapterLine      = mki(`^\s*(?:Ethernet|Wireless LAN|Unknown|Tunnel|PPP|Bluetooth Network Connection) adapter .+:\s*$`)
	labelTail        = mk(`[.\s]+$`)
	outputHeading    = mki(`^\s*(?:Windows IP Configuration|(?:Ethernet|Wireless LAN|Unknown|Tunnel|PPP|Bluetooth Network Connection) adapter .+:|Directory(?: of|:) .+|(?:Status\s+Name\s+DisplayName|Mode\s+LastWriteTime\s+Length\s+Name|Handles\s+NPM\(K\)|Proto\s+Local Address|Image Name\s+PID|Name\s+InterfaceDescription|InterfaceAlias\s+InterfaceIndex).*)\s*$`)
)

// ShellOutput colors a line a PowerShell or cmd command printed.
func ShellOutput(text string) []Hit {
	t := []rune(text)
	if len(t) == 0 || utf16Len(text) > 4096 {
		return nil
	}
	var found []Hit
	add := func(start, end int, role string) {
		if end > start && len(found) < 256 && !overlaps(found, start, end) {
			found = append(found, Hit{start, end, "shell-" + role})
		}
	}
	outputCandidates.each(t, func(m *match) bool {
		value := trailingDots.ReplaceAllString(m.str(0), "")
		if addressKind(value) || isMAC(value) {
			add(m.index(), m.index()+runes(value), "outputAddress")
		}
		return true
	})
	outputStatuses.each(t, func(m *match) bool {
		word := m.str(0)
		role := "outputError"
		if warningStatus.tests(word) {
			role = "outputWarning"
		} else if successStatus.tests(word) {
			role = "outputSuccess"
		}
		add(m.index(), m.end(), role)
		return true
	})
	if field := outputField.find(t); field != nil && !adapterLine.test(t) {
		start := field.size(1)
		label := field.str(2)
		if lm := labelTail.find([]rune(label)); lm != nil {
			label = string([]rune(label)[:lm.index()])
		}
		add(start, start+runes(label), "outputField")
		valueAt := len(t) - field.size(3)
		cursor := valueAt
		sorted := append([]Hit{}, found...)
		sortHits(sorted)
		for _, token := range sorted {
			if token.End <= valueAt {
				continue
			}
			if cursor < token.Start {
				add(cursor, token.Start, "outputValue")
			}
			cursor = max(cursor, token.End)
		}
		if cursor < len(t) {
			add(cursor, len(t), "outputValue")
		}
	} else if outputHeading.test(t) {
		add(0, len(t), "outputHeading")
	}
	sortHits(found)
	return found
}

// ShellPalette is the shell roles' colors from the terminal theme (slot
// name to #rrggbb), with the user's overrides.
func ShellPalette(theme map[string]string, light bool, overrides map[string]string) map[string]string {
	c := map[string]string{"foreground": "#dce6f6", "yellow": "#eec16f", "brightYellow": "#ffda91", "green": "#6aca9e", "brightGreen": "#8ce2b6", "cyan": "#67cdd1", "brightBlack": "#73829a", "blue": "#7baaff"}
	if light {
		c = map[string]string{"foreground": "#20324c", "yellow": "#916400", "brightYellow": "#a87400", "green": "#17734a", "brightGreen": "#208d5e", "cyan": "#07847e", "brightBlack": "#6c7f96", "blue": "#2465bc"}
	}
	for k, v := range theme {
		if hexColor.MatchString(v) {
			c[k] = v
		}
	}
	or := func(v ...string) string {
		for _, s := range v {
			if s != "" {
				return s
			}
		}
		return ""
	}
	out := map[string]string{"shell-outputHeading": c["brightYellow"], "shell-outputField": c["cyan"], "shell-outputValue": c["brightGreen"], "shell-outputAddress": or(c["magenta"], c["blue"]), "shell-outputSuccess": c["brightGreen"], "shell-outputWarning": c["yellow"], "shell-outputError": or(c["brightRed"], c["red"], "#ff7d88"), "shell-command": c["brightYellow"], "shell-keyword": c["brightGreen"], "shell-parameter": c["brightBlack"], "shell-variable": c["brightGreen"], "shell-string": c["cyan"], "shell-operator": c["foreground"], "shell-number": c["foreground"], "shell-type": c["cyan"], "shell-comment": c["green"]}
	for _, role := range ShellRoles {
		if v := overrides[role[0]]; hexColor.MatchString(v) {
			out["shell-"+role[0]] = strings.ToLower(v)
		}
	}
	return out
}
