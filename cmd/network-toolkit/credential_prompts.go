package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync"
)

// Approval prompts for saved credentials (owner request after v1.21.102:
// "i'd like approval for passwords or whatever to be optional/configurable").
// Every prompt is on by default. The choices are one small file of the data
// folder, shared by every app of it, and only the engine changes it: turning a
// prompt off takes one native confirmation, so a page alone can never switch a
// prompt off. Turning one back on asks nothing.
const (
	credentialPromptsFilename = "Network_Toolkit.credential-prompts.json"
	credentialPromptsLimit    = 4 << 10
)

type credentialPrompts struct {
	// The native approval before a password or key may be used for a new SSH
	// or FTPS destination.
	ApproveDestinations bool `json:"approveDestinations"`
	// The native approval, with its plain-text warning, before a password may
	// be used for a new Telnet destination.
	ApproveTelnet bool `json:"approveTelnet"`
	// The Terminal's question before it trusts an SSH host key it has never
	// seen. A changed host key always asks, whatever this says.
	AskNewHostKeys bool `json:"askNewHostKeys"`
}

func defaultCredentialPrompts() credentialPrompts {
	return credentialPrompts{ApproveDestinations: true, ApproveTelnet: true, AskNewHostKeys: true}
}

type credentialPromptFile struct {
	Version             int   `json:"version"`
	ApproveDestinations *bool `json:"approveDestinations,omitempty"`
	ApproveTelnet       *bool `json:"approveTelnet,omitempty"`
	AskNewHostKeys      *bool `json:"askNewHostKeys,omitempty"`
}

var credentialPromptsMu sync.Mutex

func (a *application) credentialPromptsPath() string {
	if a.shared != nil && a.shared.root != "" {
		return filepath.Join(a.shared.root, credentialPromptsFilename)
	}
	return filepath.Join(filepath.Dir(a.dataPath), credentialPromptsFilename)
}

// readCredentialPrompts never loosens a prompt on doubt: a missing file is the
// defaults, and a file that cannot be read or understood keeps every prompt on.
func readCredentialPrompts(path string) (credentialPrompts, []byte, error) {
	out := defaultCredentialPrompts()
	raw, err := readCredentialFile(path, credentialPromptsLimit)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil, nil
	}
	if err != nil {
		return out, nil, err
	}
	var file credentialPromptFile
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&file); err != nil || file.Version != 1 {
		return out, raw, errors.New("The approval prompt settings could not be read, so every prompt stays on.")
	}
	if file.ApproveDestinations != nil {
		out.ApproveDestinations = *file.ApproveDestinations
	}
	if file.ApproveTelnet != nil {
		out.ApproveTelnet = *file.ApproveTelnet
	}
	if file.AskNewHostKeys != nil {
		out.AskNewHostKeys = *file.AskNewHostKeys
	}
	return out, raw, nil
}

func (a *application) credentialPrompts() credentialPrompts {
	prompts, _, _ := readCredentialPrompts(a.credentialPromptsPath())
	return prompts
}

func credentialPromptSetting(p *credentialPrompts, name string) *bool {
	switch name {
	case "approveDestinations":
		return &p.ApproveDestinations
	case "approveTelnet":
		return &p.ApproveTelnet
	case "askNewHostKeys":
		return &p.AskNewHostKeys
	}
	return nil
}

func (a *application) setCredentialPrompt(ctx context.Context, name string, enabled bool) (credentialPrompts, error) {
	credentialPromptsMu.Lock()
	defer credentialPromptsMu.Unlock()
	path := a.credentialPromptsPath()
	current, raw, err := readCredentialPrompts(path)
	if err != nil && raw == nil {
		return current, err
	}
	next := current
	setting := credentialPromptSetting(&next, name)
	if setting == nil {
		return current, errors.New("Unknown approval prompt.")
	}
	if *setting == enabled && err == nil {
		return current, nil
	}
	*setting = enabled
	if !enabled {
		if a.confirmCredentialPrompt == nil {
			return current, errors.New("Native confirmation is unavailable, so the prompt stays on.")
		}
		allowed, err := a.confirmCredentialPrompt(ctx, name)
		if err != nil {
			return current, err
		}
		if err := ctx.Err(); err != nil {
			return current, err
		}
		if !allowed {
			return current, errors.New("The prompt stays on.")
		}
	}
	file := credentialPromptFile{Version: 1, ApproveDestinations: &next.ApproveDestinations, ApproveTelnet: &next.ApproveTelnet, AskNewHostKeys: &next.AskNewHostKeys}
	encoded, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return current, err
	}
	if err := writeCredentialAtomic(path, append(encoded, '\n'), raw, credentialPromptsLimit); err != nil {
		return current, errors.New("The approval prompt settings were not saved: " + err.Error())
	}
	return next, nil
}

func (a *application) handleCredentialPrompts(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		jsonResponse(w, http.StatusOK, map[string]any{"prompts": a.credentialPrompts()})
	case http.MethodPost:
		var input struct {
			Setting string `json:"setting"`
			Enabled bool   `json:"enabled"`
		}
		if err := decodeBody(w, r, 4<<10, &input); err != nil {
			jsonError(w, http.StatusBadRequest, err.Error())
			return
		}
		prompts, err := a.setCredentialPrompt(r.Context(), input.Setting, input.Enabled)
		if err != nil {
			jsonResponse(w, http.StatusBadRequest, map[string]any{"error": err.Error(), "prompts": prompts})
			return
		}
		jsonResponse(w, http.StatusOK, map[string]any{"ok": true, "prompts": prompts})
	default:
		methodError(w)
	}
}

// credentialDestinationNeedsApproval says whether a new destination asks the
// native approval under the current choices.
func (a *application) credentialDestinationNeedsApproval(protocol string) bool {
	prompts := a.credentialPrompts()
	if protocol == "telnet" {
		return prompts.ApproveTelnet
	}
	return prompts.ApproveDestinations
}
