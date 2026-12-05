package terminal

import (
	"context"
	"net/url"

	"networktoolkit/internal/macros"
)

// The macro runner lives in the engine (/api/terminal-automation/). This
// window never replays protocol replies, changes a running job's targets or
// owns a terminal's lifecycle, exactly as terminal-macros.js.

const macroBase = "/api/terminal-automation"

type macroBinding struct {
	ProfileID   string `json:"profileId"`
	MacroID     string `json:"macroId"`
	OnConnect   bool   `json:"onConnect"`
	OnReconnect bool   `json:"onReconnect"`
}

type macroLibrary struct {
	Version  int                 `json:"version,omitempty"`
	Macros   []macros.Definition `json:"macros"`
	Bindings []macroBinding      `json:"bindings"`
	Revision string              `json:"revision,omitempty"`
}

func (a API) macroLibrary(ctx context.Context) (macroLibrary, error) {
	var out macroLibrary
	err := a.E.Get(ctx, macroBase+"/library", &out)
	return out, err
}

// storeMacros saves the whole library against the revision it was read at
// (409 when another window saved first).
func (a API) storeMacros(ctx context.Context, next macroLibrary) (macroLibrary, error) {
	if next.Macros == nil {
		next.Macros = []macros.Definition{}
	}
	if next.Bindings == nil {
		next.Bindings = []macroBinding{}
	}
	var out macroLibrary
	err := a.E.Do(ctx, "PUT", macroBase+"/library", next, &out)
	if err == nil && out.Macros == nil {
		out.Macros = next.Macros
	}
	if err == nil && out.Bindings == nil {
		out.Bindings = next.Bindings
	}
	return out, err
}

func (a API) macroTargets(ctx context.Context) ([]macros.Target, error) {
	var out struct {
		Targets []macros.Target `json:"targets"`
	}
	err := a.E.Get(ctx, macroBase+"/targets", &out)
	return out.Targets, err
}

func (a API) macroRuns(ctx context.Context) ([]macros.Run, error) {
	var out struct {
		Runs []macros.Run `json:"runs"`
	}
	err := a.E.Get(ctx, macroBase+"/runs", &out)
	return out.Runs, err
}

func (a API) macroRun(ctx context.Context, id string) (macros.Run, error) {
	var out struct {
		Run macros.Run `json:"run"`
	}
	err := a.E.Get(ctx, macroBase+"/runs/"+url.PathEscape(id), &out)
	return out.Run, err
}

func (a API) startMacro(ctx context.Context, req macros.StartRequest) (macros.Run, error) {
	var out struct {
		Run macros.Run `json:"run"`
	}
	err := a.E.Post(ctx, macroBase+"/runs", req, &out)
	return out.Run, err
}

// sendResult is /send's answer: a run for a paced send, rows otherwise.
type sendResult struct {
	Run     *macros.Run               `json:"run,omitempty"`
	Targets []macros.SendTargetResult `json:"targets,omitempty"`
}

func (a API) sendMacro(ctx context.Context, req macros.SendRequest) (sendResult, error) {
	var out sendResult
	err := a.E.Post(ctx, macroBase+"/send", req, &out)
	return out, err
}

func (a API) pastePaced(ctx context.Context, req macros.PasteRequest) (macros.Run, error) {
	var out struct {
		Run *macros.Run `json:"run"`
	}
	err := a.E.Post(ctx, macroBase+"/paste", req, &out)
	if out.Run == nil {
		return macros.Run{}, err
	}
	return *out.Run, err
}

func (a API) controlRun(ctx context.Context, id, action string) (macros.Run, error) {
	var out struct {
		Run macros.Run `json:"run"`
	}
	err := a.E.Post(ctx, macroBase+"/runs/"+url.PathEscape(id)+"/control", map[string]string{"action": action}, &out)
	return out.Run, err
}

// clearRuns removes one finished run, or every finished run when id is "".
func (a API) clearRuns(ctx context.Context, id string) ([]string, error) {
	path := macroBase + "/runs"
	if id != "" {
		path += "/" + url.PathEscape(id)
	}
	var out struct {
		Cleared []string `json:"cleared"`
	}
	err := a.E.Do(ctx, "DELETE", path, nil, &out)
	return out.Cleared, err
}

func (a API) runOutput(ctx context.Context, id, sessionID string) (string, error) {
	path := macroBase + "/runs/" + url.PathEscape(id) + "/output?format=json"
	if sessionID != "" {
		path += "&sessionId=" + url.QueryEscape(sessionID)
	}
	var out struct {
		Text   string `json:"text"`
		Output string `json:"output"`
	}
	err := a.E.Get(ctx, path, &out)
	if out.Text == "" {
		out.Text = out.Output
	}
	return out.Text, err
}

func (a API) runCapture(ctx context.Context, id, sessionID string) (macros.PasteCapture, error) {
	var out struct {
		Capture macros.PasteCapture `json:"capture"`
	}
	err := a.E.Get(ctx, macroBase+"/runs/"+url.PathEscape(id)+"/capture?sessionId="+url.QueryEscape(sessionID), &out)
	return out.Capture, err
}
