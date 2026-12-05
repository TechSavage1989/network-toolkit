// Package prettier runs the Text Editor's Format document natively: the same
// Prettier bundles the page's language worker loads (web/assets/
// editor-vendor/prettier*.js, already embedded in the program) run in goja,
// a JavaScript engine written in Go, so nothing else is installed or
// downloaded. The script sees only the document's text and its options: it
// has no file, network or process access.
package prettier

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/dop251/goja"

	networktoolkit "networktoolkit"
)

// bundles are loaded in the worker's order (importScripts in
// editor-language-worker.js).
var bundles = []string{"prettier.js", "prettier-babel.js", "prettier-estree.js", "prettier-typescript.js", "prettier-html.js", "prettier-postcss.js", "prettier-markdown.js", "prettier-yaml.js", "prettier-graphql.js"}

// Limit is the worker's limit (250,000 characters).
const Limit = 250000

// timeout stops a format that runs away (the page's worker would be
// terminated with its page); the engine is then built again.
const timeout = 30 * time.Second

var (
	mu  sync.Mutex
	run *goja.Runtime
	fn  goja.Callable
)

const glue = `(function(text, parser, width, useTabs){
  var out = {done:false, text:"", error:""};
  prettier.format(text, {parser:parser, plugins:Object.values(prettierPlugins), tabWidth:width, useTabs:useTabs, printWidth:100, endOfLine:'lf', embeddedLanguageFormatting:'auto'})
    .then(function(t){ out.done = true; out.text = t; }, function(e){ out.done = true; out.error = String(e && e.message || e); });
  return out;
})`

func load() error {
	if fn != nil {
		return nil
	}
	r := goja.New()
	r.SetFieldNameMapper(goja.TagFieldNameMapper("json", true))
	g := r.GlobalObject()
	_ = g.Set("self", g)
	_ = g.Set("global", g)
	for _, name := range bundles {
		src, err := networktoolkit.Web.ReadFile("web/assets/editor-vendor/" + name)
		if err != nil {
			return err
		}
		if _, err := r.RunScript(name, string(src)); err != nil {
			return fmt.Errorf("the formatter could not start (%s): %w", name, err)
		}
	}
	v, err := r.RunString(glue)
	if err != nil {
		return err
	}
	f, ok := goja.AssertFunction(v)
	if !ok {
		return errors.New("the formatter could not start")
	}
	run, fn = r, f
	return nil
}

// Format formats text with Prettier's parser (the page's NTKEditorLanguages
// parser names), indenting by width spaces or with tabs, as the page does.
func Format(text, parser string, width int, useTabs bool) (string, error) {
	if len(text) > Limit*3 || utf16Len(text) > Limit {
		return "", errors.New("Language tools support documents up to 250,000 characters.")
	}
	mu.Lock()
	defer mu.Unlock()
	if err := load(); err != nil {
		run, fn = nil, nil
		return "", err
	}
	stop := time.AfterFunc(timeout, func() { run.Interrupt("timeout") })
	v, err := fn(goja.Undefined(), run.ToValue(text), run.ToValue(parser), run.ToValue(width), run.ToValue(useTabs))
	stop.Stop()
	if err != nil {
		var interrupted *goja.InterruptedError
		if errors.As(err, &interrupted) {
			run, fn = nil, nil
			return "", errors.New("Formatting took too long and was stopped.")
		}
		return "", err
	}
	run.ClearInterrupt()
	o := v.ToObject(run)
	if !o.Get("done").ToBoolean() {
		return "", errors.New("The formatter did not finish.")
	}
	if msg := o.Get("error").String(); msg != "" {
		return "", errors.New(msg)
	}
	return o.Get("text").String(), nil
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n++
		if r > 0xFFFF {
			n++
		}
	}
	return n
}
