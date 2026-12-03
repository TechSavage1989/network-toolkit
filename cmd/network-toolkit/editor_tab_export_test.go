package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"networktoolkit/internal/editorbuffer"
)

func exportDocument(t *testing.T, a *application, owner string, src explorerDocumentSource) (*explorerTransferJob, int, string) {
	t.Helper()
	w := exportRequest(a, owner, "POST", "/api/explorer-transfer", map[string]any{"action": "document", "document": src})
	if w.Code != 202 {
		return nil, w.Code, w.Body.String()
	}
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	return waitExport(t, a, out["id"].(string)), w.Code, w.Body.String()
}

func TestTabFileExportWritesThePageBytesUnderTheTabName(t *testing.T) {
	a := &application{}
	data := []byte("hostname edge\r\ninterface 1/1/1\r\n")
	j, code, body := exportDocument(t, a, "", explorerDocumentSource{Name: "edge switch.cfg", Data: data})
	if j == nil {
		t.Fatal(code, body)
	}
	if j.state != "ready" || len(j.paths) != 1 || filepath.Base(j.paths[0]) != "edge switch.cfg" || j.bytes != int64(len(data)) {
		t.Fatal(j.state, j.note, j.paths, j.bytes)
	}
	raw, err := os.ReadFile(j.paths[0])
	if err != nil || string(raw) != string(data) {
		t.Fatalf("staged %q %v", raw, err)
	}
	// The native window accepts only a staged copy in a private export folder.
	if !validNativeStagePath(j.paths[0]) {
		t.Fatal("stage is not a private export folder", j.paths[0])
	}
	stage := j.stage
	if got := exportRequest(a, "", "POST", "/api/explorer-transfer", map[string]any{"action": "cancel", "id": j.id}); got.Code != 200 {
		t.Fatal(got.Body.String())
	}
	if _, err := os.Stat(stage); !os.IsNotExist(err) {
		t.Fatal("cancel left the copy behind", err)
	}
}

func validNativeStagePath(p string) bool {
	parent := filepath.Dir(p)
	return filepath.Dir(parent) == filepath.Clean(os.TempDir()) && len(filepath.Base(parent)) > len("ntk-explorer-copy-") && filepath.Base(parent)[:len("ntk-explorer-copy-")] == "ntk-explorer-copy-"
}

func TestTabFileExportRefusesWhatItCannotWrite(t *testing.T) {
	a := &application{}
	for _, src := range []explorerDocumentSource{
		{Name: "../escape.txt", Data: []byte("x")},
		{Name: "a/b.txt", Data: []byte("x")},
		{Name: "CON", Data: []byte("x")},
		{Name: "shortcut.lnk", Data: []byte("x")},
		{Name: "", Data: []byte("x")},
		{Name: "both.txt", Data: []byte("x"), UID: editorFixtureUID},
		{Name: "format.txt", Data: []byte("x"), Format: editorbuffer.Format{Encoding: "UTF-8", EOL: "LF"}},
	} {
		if j, code, _ := exportDocument(t, a, "", src); j != nil || code != 400 {
			t.Fatalf("%q accepted (%d)", src.Name, code)
		}
	}
	r := exportRequest(a, terminalExplorerOwnerPrefix+"x", "POST", "/api/explorer-transfer", map[string]any{"action": "document", "document": explorerDocumentSource{Name: "a.txt", Data: []byte("x")}})
	if r.Code == 202 {
		t.Fatal("a terminal window exported an editor document")
	}
	if r := exportRequest(a, "", "POST", "/api/explorer-transfer", map[string]any{"action": "prepare", "binding": map[string]any{"kind": "local"}, "paths": []string{"/x"}, "document": explorerDocumentSource{Name: "a.txt"}}); r.Code != 400 {
		t.Fatal("a document rode along on a file copy", r.Code)
	}
}

func TestTabFileExportEncodesTheDiskBufferWithUnsavedEdits(t *testing.T) {
	a, _, path, lease := diskFixture(t)
	r := diskCall(a, a.token, lease, map[string]any{"action": "edit", "revision": 1, "from": 0, "to": 6, "text": "after"})
	if r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	var meta editorbuffer.Metadata
	json.Unmarshal(r.Body.Bytes(), &meta)
	format := editorbuffer.Format{Encoding: "UTF-8", EOL: "CRLF"}
	if _, code, _ := exportDocument(t, a, "", explorerDocumentSource{Name: "source.txt", UID: editorFixtureUID, Lease: lease + 1, Revision: meta.Revision, Format: format}); code != 409 {
		t.Fatal("stale lease accepted", code)
	}
	if _, code, _ := exportDocument(t, a, "", explorerDocumentSource{Name: "source.txt", UID: editorFixtureUID, Lease: lease, Revision: meta.Revision - 1, Format: format}); code != 409 {
		t.Fatal("old revision accepted", code)
	}
	j, code, body := exportDocument(t, a, "", explorerDocumentSource{Name: "source.txt", UID: editorFixtureUID, Lease: lease, Revision: meta.Revision, Format: format})
	if j == nil {
		t.Fatal(code, body)
	}
	t.Cleanup(func() { os.RemoveAll(j.stage) })
	raw, _ := os.ReadFile(j.paths[0])
	if j.state != "ready" || string(raw) != "after\r\nλ😀\r\n" {
		t.Fatalf("%s %q", j.state, raw)
	}
	if original, _ := os.ReadFile(path); string(original) != "before\r\nλ😀\r\n" {
		t.Fatal("the original file changed", string(original))
	}
}
