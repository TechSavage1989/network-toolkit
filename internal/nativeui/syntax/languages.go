package syntax

import (
	"encoding/json"
	"strings"
)

// Language is one entry of the editor's Language list.
type Language struct {
	ID    string
	Label string
}

// Languages is NTKEditorLanguages.languages: every language, sorted by label.
func Languages() []Language {
	g, err := data()
	if err != nil {
		return nil
	}
	return g.list
}

// Label is NTKEditorLanguages.label.
func Label(id string) string {
	if g, err := data(); err == nil {
		if l, ok := g.labels[id]; ok {
			return l
		}
	}
	return "Plain text"
}

// Valid is NTKEditorLanguages.valid: id when known, else "text".
func Valid(id string) string {
	if g, err := data(); err == nil {
		if _, ok := g.labels[id]; ok {
			return id
		}
	}
	return "text"
}

var (
	reCppHint     = mustRe(`\b(?:namespace|template|class)\b`, "")
	reObjCHint    = mustRe(`^\s*(?:#\s*(?:import|include)|@(?:interface|implementation|import))\b`, "m")
	reXMLHead     = mustRe(`^\s*<\?xml\b`, "i")
	rePHPHead     = mustRe(`^\s*<\?php\b`, "i")
	rePHPHeadCase = mustRe(`^\s*<\?php\b`, "")
	reInterp      = mustRe(`^#![^\n]*?\b(pwsh|powershell|python[\d.]*|ruby|perl|raku|node|deno|bash|sh|zsh|ksh|fish|lua|php|Rscript)\b`, "i")
	reHTMLHead    = mustRe(`^\s*(?:<!doctype\s+html|<html[\s>])`, "i")
	reRegHead     = mustRe(`^Windows Registry Editor Version 5\.00`, "")
	reJSONHead    = mustRe(`^[\s]*[\[{]`, "")
	reDockerName  = mustRe(`^(?:dockerfile|containerfile)\.`, "")
	reEnvName     = mustRe(`^\.env(?:\.|$)`, "")
)

// NameOf is the file name of a path (either separator).
func NameOf(path string) string {
	if i := strings.LastIndexAny(path, `\/`); i >= 0 {
		return path[i+1:]
	}
	return path
}

// Detect is NTKEditorLanguages.detect: the language of a file from its name
// and content.
func Detect(path, content string) string {
	g, err := data()
	if err != nil {
		return "text"
	}
	name := strings.ToLower(NameOf(path))
	c := []rune(content)
	headR := c
	if len(headR) > 0 && headR[0] == 0xFEFF {
		headR = headR[1:]
	}
	head := headR[:min(len(headR), 4096)]
	if id := settingsExport(c); id != "" {
		return id
	}
	if id, ok := g.filenames[name]; ok {
		return Valid(id)
	}
	if reDockerName.test([]rune(name)) {
		return "docker"
	}
	if reEnvName.test([]rune(name)) {
		return "bash"
	}
	ext := ""
	if i := strings.LastIndex(name, "."); i >= 0 {
		ext = name[i+1:]
	}
	_, known := g.byExt[ext]
	switch ext {
	case "", "txt", "cfg", "conf", "config", "cli", "ios", "aoscx", "procurve", "fortios", "xml", "exp":
		known = false
	}
	if !known {
		if id := networkDetect(c); id != "" {
			return id
		}
	}
	if ext == "h" && reCppHint.test(head) {
		return "cpp"
	}
	if ext == "m" && !reObjCHint.test(head) {
		return "matlab"
	}
	if (ext == "config" || ext == "conf" || ext == "cfg") && reXMLHead.test(head) {
		return "xml"
	}
	if ext == "inc" && rePHPHead.test(head) {
		return "php"
	}
	if id, ok := g.byExt[ext]; ok {
		return id
	}
	if m := reInterp.execAll(head, 0); m != nil {
		bin := strings.ToLower(string(head[m[2]:m[3]]))
		switch {
		case bin == "pwsh" || bin == "powershell":
			return "powershell"
		case strings.HasPrefix(bin, "python"):
			return "python"
		case bin == "node" || bin == "deno":
			return "javascript"
		case bin == "rscript":
			return "r"
		case bin == "raku":
			return "perl"
		case bin == "bash" || bin == "sh" || bin == "zsh" || bin == "ksh" || bin == "fish":
			return "bash"
		}
		return Valid(bin)
	}
	if reXMLHead.test(head) {
		return "xml"
	}
	if reHTMLHead.test(head) {
		return "html"
	}
	if rePHPHeadCase.test(head) {
		return "php"
	}
	if reRegHead.test(head) {
		return "registry"
	}
	if reJSONHead.test(head) && units(c) <= 250000 && json.Valid([]byte(content)) {
		return "json"
	}
	return "text"
}

// Paint colours text in a language as the editor shows it: network
// languages through their lexer, every other one through Prism. Plain text
// ("text", "") has no colours.
func Paint(text, language string) ([]Span, string, error) {
	if language == "" || language == "text" {
		return nil, "", nil
	}
	if IsNetwork(language) {
		s, reason := NetworkPaint(text, language)
		return s, reason, nil
	}
	s, err := Highlight(text, language)
	return s, "", err
}
