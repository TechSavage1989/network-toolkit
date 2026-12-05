package editor

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// A fake of the engine's editor window registry (editor_views.go) for two
// windows sharing one fake engine: viewsBackend names the caller.

type fakeTransfer struct {
	info  transferInfo
	acked bool
}

type fakeViews struct {
	transfers map[string]*fakeTransfer
	order     []string
	owner     map[string]string
	views     int
	released  map[string]bool
	explorer  map[string]*explorerRequest
	saved     []savedRequest
}

type viewsBackend struct {
	*fakeBackend
	caller string
}

func (f *fakeBackend) Views(ctx context.Context, method, path string, body, out any) error {
	return viewsBackend{f, ""}.Views(ctx, method, path, body, out)
}

func (b viewsBackend) Views(_ context.Context, method, path string, body, out any) error {
	f := b.fakeBackend
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.views == nil {
		f.views = &fakeViews{transfers: map[string]*fakeTransfer{}, owner: map[string]string{}, released: map[string]bool{}}
	}
	v := f.views
	reply := func(x any) error {
		if out == nil {
			return nil
		}
		raw, _ := json.Marshal(x)
		return json.Unmarshal(raw, out)
	}
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if v.explorer == nil {
		v.explorer = map[string]*explorerRequest{}
	}
	switch {
	case path == "/current/explorer":
		r := v.explorer[b.caller]
		if method == "POST" && (r == nil || !r.Pending) {
			r = &explorerRequest{ViewID: b.caller, Name: "Editor 2", RequestID: "req-" + b.caller, Pending: true}
			v.explorer[b.caller] = r
		}
		st := accessState{}
		if r != nil {
			st = accessState{Allowed: r.Allowed, Pending: r.Pending}
		}
		return reply(st)
	case method == "POST" && len(parts) == 2 && parts[0] == "explorer":
		r := v.explorer[parts[1]]
		var req struct {
			RequestID string `json:"requestId"`
			Allow     bool   `json:"allow"`
		}
		raw, _ := json.Marshal(body)
		_ = json.Unmarshal(raw, &req)
		if b.caller != "" || r == nil || r.RequestID != req.RequestID {
			return errors.New("The file explorer request is no longer current.")
		}
		r.Pending, r.Allowed = false, req.Allow
		return reply(map[string]any{})
	case method == "POST" && path == "/saved-connections/review":
		var req struct {
			ViewID, RequestID string
			Connect           bool
		}
		raw, _ := json.Marshal(body)
		_ = json.Unmarshal(raw, &req)
		for i, r := range v.saved {
			if b.caller == "" && r.ViewID == req.ViewID && r.RequestID == req.RequestID {
				v.saved = append(v.saved[:i], v.saved[i+1:]...)
				return reply(map[string]any{"ok": true, "profile": r.Profile, "connect": req.Connect})
			}
		}
		return errors.New("The request expired, was cancelled, or its explorer approval changed.")
	case method == "GET" && path == "/current":
		st := viewsState{Available: true, Self: b.caller, Owned: map[string]uint64{}}
		if b.caller == "" {
			st.SavedConnectionRequests = append(st.SavedConnectionRequests, v.saved...)
			for _, r := range v.explorer {
				if r.Pending || r.Allowed {
					st.ExplorerRequests = append(st.ExplorerRequests, *r)
				}
			}
		}
		for _, id := range v.order {
			t := v.transfers[id]
			if t.info.Source == b.caller {
				row := t.info
				row.Batch = nil
				st.Outgoing = append(st.Outgoing, row)
			}
			if t.info.Destination == b.caller && t.info.State == "offered" {
				st.Incoming = append(st.Incoming, t.info)
			}
		}
		for uid, d := range f.docs {
			if v.owner[uid] == b.caller {
				st.Owned[uid] = d.lease
			}
		}
		return reply(st)
	case method == "POST" && path == "/transfers":
		raw, _ := json.Marshal(body)
		var req struct {
			ID, Destination string
			Batch           Batch
			Leases          map[string]uint64
		}
		_ = json.Unmarshal(raw, &req)
		for _, s := range req.Batch.Documents {
			d := f.docs[s.UID]
			if d == nil || d.lease != req.Leases[s.UID] || v.owner[s.UID] != b.caller || s.Content != "" || !s.Disk {
				return errors.New("The document owner or revision changed.")
			}
		}
		dest := req.Destination
		if dest == "new" {
			v.views++
			dest = "view" + string(rune('0'+v.views))
		}
		if dest == "main" {
			dest = ""
		}
		batch := req.Batch
		t := &fakeTransfer{info: transferInfo{ID: req.ID, Source: b.caller, Destination: dest, State: "offered", Leases: req.Leases, Batch: &batch}}
		v.transfers[req.ID] = t
		v.order = append(v.order, req.ID)
		info := t.info
		info.Batch = nil
		return reply(info)
	case len(parts) == 3 && parts[0] == "transfers" && parts[2] == "accept":
		t := v.transfers[parts[1]]
		if t == nil || t.info.Destination != b.caller || t.info.State != "offered" {
			return errors.New("The document owner or revision changed.")
		}
		leases := map[string]uint64{}
		for _, s := range t.info.Batch.Documents {
			d := f.docs[s.UID]
			d.lease++
			leases[s.UID] = d.lease
			v.owner[s.UID] = b.caller
		}
		t.info.State, t.info.Leases, t.info.Batch = "accepted", leases, nil
		return reply(t.info)
	case len(parts) == 3 && parts[0] == "transfers" && parts[2] == "complete":
		if t := v.transfers[parts[1]]; t != nil {
			t.acked = true
		}
		return nil
	case path == "/current/release":
		for uid, o := range v.owner {
			if o == b.caller && f.docs[uid] != nil {
				return errors.New("Return or close every owned document before releasing this editor window.")
			}
		}
		v.released[b.caller] = true
		return nil
	}
	return errors.New("unknown views route " + method + " " + path)
}
