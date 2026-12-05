package highlight

import "strings"

// Universal recognizers: log severities, CLI error and success messages,
// ping results and routing/service states (universalHighlights), and the
// configuration roles (syntaxHighlights).

var severity = map[string]string{"fatal": "error", "emerg": "error", "emergency": "error", "alert": "error", "crit": "error", "critical": "error", "err": "error", "error": "error",
	"warn": "warning", "warning": "warning", "notice": "info", "info": "info", "information": "info", "informational": "info", "debug": "comment", "trace": "comment"}

var (
	tagRe       = mk(`(^|[\s:*])(%[A-Z][A-Z0-9_]*(?:-[A-Z0-9_]+)*-([0-7])-[A-Z][A-Z0-9_]*)(?=:|\s|$)`)
	keyedRe     = mki(`\b(?:level|lvl|severity|loglevel|log_level)"?\s*[=:]\s*"?(fatal|emerg|alert|crit|critical|err|error|warn|warning|notice|info|information|debug|trace)\b`)
	stampedRe   = mk(`^\s*\*?(?:\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(?:[.,]\d+)?(?:Z|[+-]\d{2}:?\d{2})?|[A-Z][a-z]{2}\s+\d{1,2}\s+\d{2}:\d{2}:\d{2}(?:\.\d+)?)\s+(?:\S+\s+){0,3}?\[?(FATAL|EMERG|ALERT|CRITICAL|CRIT|ERROR|ERR|WARNING|WARN|NOTICE|INFO|DEBUG|TRACE)\]?(?=[\s:]|$)`)
	bracketedRe = mk(`(^|\s)[\[<(](FATAL|EMERG|ALERT|CRITICAL|CRIT|ERROR|ERR|WARNING|WARN|NOTICE|INFO|DEBUG|TRACE)[\]>)](?=[\s:]|$)`)
	leadingRe   = mk(`^\s*(NOTICE|INFO|DEBUG|TRACE)(?=:\s)`)
	cliRe       = mki(`^\s*%\s*(Invalid input detected|Incomplete command|Ambiguous command|Unknown command|Unrecognized command|Invalid command|Bad (?:mask|IP address|command)|Authorization failed|Command authorization failed|Access denied|Login invalid|Connection refused by remote host|Unknown host|Unrecognized host or address|Error[^.:]{0,60})`)
	shellErrRe  = mki(`(?:^|:\s)(command not found|no such file or directory|operation not permitted|cannot access|not a directory|is a directory|syntax error[^,:]{0,40}|unknown command\.?|invalid input|not authorized|host key verification failed|too many authentication failures|segmentation fault|cannot allocate memory|no space left on device|read-only file system)(?=[\s,.:;]|$)`)
	windowsRe   = mk(`^'[^']{1,100}' is not recognized as an internal or external command`)
	okRe        = mki(`^\s*(\[OK\](?=\s*$)|commit complete|commit succeeded|configuration committed(?: successfully)?|configuration (?:saved|check succeeds)|copy complete(?:d)?(?:,|\.|$)|saved successfully|build successful)`)
	okTail      = mk(`[,.]$`)
	buildingRe  = mk(`^\s*(Building configuration\.\.\.|Destination filename \[)`)
	lossRe      = mki(`\b(\d{1,3}(?:\.\d+)?)% packet loss\b|\((\d{1,3})% loss\)`)
	rateRe      = mk(`\bSuccess rate is (\d{1,3}) percent\b`)
	bgpRe       = mk(`\s(Idle(?: \((?:Admin|PfxCt|NoNeigh)\))?|Active|Connect|OpenSent|OpenConfirm|Established|Establ)\s*$`)
	ospfRe      = mk(`\s((?:FULL|2WAY|INIT|EXSTART|EXCHANGE|LOADING|ATTEMPT|DOWN)\/(?:DR|BDR|DROTHER|\s*-)|Full|2Way|Init|ExStart|Exchange|Loading|Attempt)(?=\s)`)
	unitRe      = mk(`^\s*Active:\s+(active \((?:running|exited|listening|waiting)\)|activating(?: \([^)]*\))?|deactivating(?: \([^)]*\))?|inactive \(dead\)|failed)`)
)

func universalHighlights(t []rune, syntax *context, add func(int, int, string)) {
	tagRe.each(t, func(m *match) bool {
		start, level := m.index()+m.size(1), atoi(m.str(3))
		kind := "comment"
		switch {
		case level <= 3:
			kind = "error"
		case level == 4:
			kind = "warning"
		case level <= 6:
			kind = "info"
		}
		add(start, start+m.size(2), kind)
		return true
	})
	keyedRe.each(t, func(m *match) bool {
		start := m.end() - m.size(1)
		add(start, start+m.size(1), severity[strings.ToLower(m.str(1))])
		return true
	})
	if s := stampedRe.find(t); s != nil {
		end := s.end()
		if strings.HasSuffix(s.str(0), "]") {
			end--
		}
		add(end-s.size(1), end, severity[strings.ToLower(s.str(1))])
	}
	bracketedRe.each(t, func(m *match) bool {
		start := m.index() + m.size(1) + 1
		add(start, start+m.size(2), severity[strings.ToLower(m.str(2))])
		return true
	})
	if l := leadingRe.find(t); l != nil {
		start := l.size(0) - l.size(1)
		add(start, start+l.size(1), severity[strings.ToLower(l.str(1))])
	}
	if c := cliRe.find(t); c != nil {
		start := c.size(0) - c.size(1)
		add(start, start+c.size(1), "error")
	}
	shellErrRe.each(t, func(m *match) bool {
		start := m.end() - m.size(1)
		if !syntax.quoted(start, start+m.size(1)) {
			add(start, start+m.size(1), "error")
		}
		return true
	})
	if w := windowsRe.find(t); w != nil {
		add(indexRunes(t[:w.end()], " is not")+1, w.size(0), "error")
	}
	if ok := okRe.find(t); ok != nil {
		start := ok.size(0) - ok.size(1)
		add(start, start+runes(okTail.replace(ok.str(1))), "success")
	}
	if b := buildingRe.find(t); b != nil {
		start := b.size(0) - b.size(1)
		end := start + b.size(1)
		if strings.HasSuffix(b.str(1), "[") {
			end -= 2
		}
		add(start, end, "info")
	}
	lossRe.each(t, func(m *match) bool {
		text := m.str(1)
		if !m.ok(1) {
			text = m.str(2)
		}
		value := parseFloat(text)
		kind := "warning"
		if value == 0 {
			kind = "success"
		} else if value >= 100 {
			kind = "error"
		}
		add(m.index(), m.end(), kind)
		return true
	})
	if r := rateRe.find(t); r != nil {
		value := atoi(r.str(1))
		kind := "warning"
		if value == 100 {
			kind = "success"
		} else if value == 0 {
			kind = "error"
		}
		add(r.index(), r.end(), kind)
	}
	if first := syntax.tok(0); first != nil && addressKind(first.value) && len(syntax.tokens) >= 4 {
		if b := bgpRe.find(t); b != nil {
			start := b.index() + indexRunes(t[b.index():b.end()], b.str(1))
			kind := "warning"
			if strings.HasPrefix(b.str(1), "Establ") {
				kind = "success"
			}
			add(start, start+b.size(1), kind)
		}
		if o := ospfRe.find(t); o != nil {
			start, state := o.index()+1, strings.ToUpper(o.str(1))
			kind := "warning"
			if strings.HasPrefix(state, "FULL") || strings.HasPrefix(state, "2WAY") {
				kind = "success"
			} else if strings.HasPrefix(state, "DOWN") {
				kind = "error"
			}
			add(start, start+runes(trimEnd(o.str(1))), kind)
		}
	}
	if u := unitRe.find(t); u != nil {
		start, state := u.size(0)-u.size(1), u.str(1)
		kind := "warning"
		if strings.HasPrefix(state, "active") {
			kind = "success"
		} else if strings.HasPrefix(state, "failed") {
			kind = "error"
		}
		add(start, start+u.size(1), kind)
	}
}

var (
	namedIfaceFields = mk(`^(?:interface|interfaces|srcintf|dstintf|source-interface|parent-interface|tunnel-interface|tunnel-source|tunnel-destination|aggregate|members|member|tagged|untagged|trunk)$`)
	pathFieldWord    = mk(`^(?:vlan|access|trunk|native|tagged|untagged|aggregate)$`)
	modeType         = mk(`^(?:mode|type)$`)
	setLike          = mk(`^(?:set|unset|append|select|unselect|config|configure|conf)$`)
	numberRe         = mki(`^(?:[+-]?\d+(?:\.\d+)?(?:[-,:]\d+)*)(?:ms|s|sec|kbps|mbps|gbps|[kmgt]?(?:bit|bits|bps|byte|bytes)|[kmgt]|%)?$`)
	propertiesRe     = mk(`\b([A-Za-z][A-Za-z0-9_-]*)\s*[:=]\s*`)
	statusProperty   = mki(`^(?:status|state|link|mtu|speed|duplex|operstate|carrier|protocol|address|netmask|gateway)$`)
	nonSpace         = mk(`\S`)
)

func syntaxHighlights(t []rune, syntax *context, found *[]Hit, add func(int, int, string)) {
	fill := func(start, end int, kind string) {
		var occupied []Hit
		for _, h := range *found {
			if h.Start < end && h.End > start {
				occupied = append(occupied, h)
			}
		}
		sortByStart(occupied)
		cursor := start
		for _, h := range occupied {
			if cursor < h.Start && nonSpace.test(slice(t, cursor, min(h.Start, end))) {
				add(cursor, min(h.Start, end), kind)
			}
			cursor = max(cursor, h.End)
		}
		if cursor < end && nonSpace.test(slice(t, cursor, end)) {
			add(cursor, end, kind)
		}
	}
	tokens, first := syntax.tokens, syntax.tok(0)
	if first == nil {
		return
	}
	for _, c := range syntax.comments {
		if c.start <= first.start {
			return
		}
	}
	if syntax.ifaceTable {
		add(first.start, first.end, "interface")
	}
	if syntax.verb {
		add(first.start, first.end, "command")
	}
	for i, tk := range tokens {
		previous, next, word := syntax.tok(i-1), syntax.tok(i+1), tk.word
		inComment := false
		for _, c := range syntax.comments {
			if tk.start >= c.start {
				inComment = true
			}
		}
		if inComment {
			continue
		}
		prevWord := ""
		if previous != nil {
			prevWord = previous.word
		}
		parameter := syntax.isConfig && i > 0
		if parameter && previous != nil && namedIfaceFields.tests(previous.word) && !fields[word] && !protocols[word] && !values[word] {
			add(tk.start, tk.end, "interface")
		}
		pathField := pathFieldWord.tests(word) && !modeType.tests(prevWord) && next != nil && (fields[next.word] || digitFirst.tests(next.value))
		valueLen := runes(tk.value)
		if syntax.isConfig && !tk.quoted && (i == 0 && !syntax.verb || pathField || fields[word] && !values[word] && !protocols[word] || i == 1 && setLike.tests(first.word)) {
			add(tk.start, tk.start+valueLen, "field")
		}
		if !tk.quoted && (syntax.isConfig || syntax.ifaceTable) && protocols[word] {
			add(tk.start, tk.start+valueLen, "protocol")
		}
		if !tk.quoted && (syntax.isConfig || syntax.ifaceTable) && numberRe.tests(word) {
			add(tk.start, tk.end, "number")
		}
		if tk.quoted && syntax.isConfig || parameter && (!fields[word] || values[word]) || syntax.ifaceTable && values[word] {
			fill(tk.start, tk.end, "value")
		}
	}
	propertiesRe.each(t, func(m *match) bool {
		if (syntax.isConfig || statusProperty.tests(m.str(1))) && fields[strings.ToLower(m.str(1))] && !syntax.quoted(m.index(), m.index()+m.size(1)) {
			add(m.index(), m.index()+m.size(1), "field")
		}
		return true
	})
}

func sortByStart(h []Hit) {
	for i := 1; i < len(h); i++ {
		for j := i; j > 0 && h[j].Start < h[j-1].Start; j-- {
			h[j], h[j-1] = h[j-1], h[j]
		}
	}
}

func parseFloat(s string) float64 {
	var v float64
	var frac float64 = 0
	div := 1.0
	for _, r := range s {
		if r == '.' {
			frac = 1
			continue
		}
		if frac > 0 {
			div *= 10
			v += float64(r-'0') / div
		} else {
			v = v*10 + float64(r-'0')
		}
	}
	return v
}
