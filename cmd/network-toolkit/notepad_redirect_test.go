package main

import "testing"

func TestNotepadShimFileSkipsTheImageAndSwitches(t *testing.T) {
	cases := []struct {
		name   string
		tokens []string
		want   string
	}{
		{"no tokens", nil, ""},
		{"image only", []string{`C:\WINDOWS\system32\notepad.exe`}, ""},
		{"image and file", []string{`C:\WINDOWS\system32\notepad.exe`, `C:\Users\sam\notes.txt`}, `C:\Users\sam\notes.txt`},
		{"ansi switch before file", []string{`notepad.exe`, `/A`, `C:\log.txt`}, `C:\log.txt`},
		{"print switch", []string{`notepad.exe`, `/P`, `C:\page.txt`}, `C:\page.txt`},
		{"dash switch", []string{`notepad.exe`, `-foo`, `C:\a.txt`}, `C:\a.txt`},
		{"only switches", []string{`notepad.exe`, `/A`}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := notepadShimFile(c.tokens); got != c.want {
				t.Fatalf("notepadShimFile(%v) = %q, want %q", c.tokens, got, c.want)
			}
		})
	}
}

func TestNotepadShimArgsRewritesToStandaloneOpen(t *testing.T) {
	argv, err := notepadShimArgs([]string{`notepad.exe`, `C:\a.txt`}, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(argv) != 2 || argv[0] != "--"+standaloneEditorMode || argv[1] != `--open-file=C:\a.txt` {
		t.Fatalf("got %v", argv)
	}
	argv, err = notepadShimArgs([]string{`notepad.exe`}, standaloneEditorMode)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(argv) != 1 || argv[0] != "--"+standaloneEditorMode {
		t.Fatalf("empty open: got %v", argv)
	}
	if _, err := notepadShimArgs([]string{`notepad.exe`, `C:\a.txt`}, "terminal"); err == nil {
		t.Fatal("the Terminal edition must refuse the shim")
	}
}

func TestNotepadDebuggerIsNetworkToolkit(t *testing.T) {
	ours := []string{
		`"C:\Program Files\Network Toolkit\Network_Toolkit.exe" --notepad-shim`,
		`"C:\apps\Network_Toolkit_TextEditor.exe" --notepad-shim`,
		`"C:\apps\Network_Toolkit_Terminal.exe" --notepad-shim`,
	}
	for _, v := range ours {
		if !notepadDebuggerIsNetworkToolkit(v) {
			t.Fatalf("expected ours: %q", v)
		}
	}
	notOurs := []string{
		"",
		`"C:\Windows\System32\taskmgr.exe"`, // a real debugger
		`"C:\apps\Network_Toolkit.exe"`,     // our program but no shim switch
		`"C:\apps\notepad++.exe" -notepadStyleCmdline -z`, // another replacer
		`"C:\apps\Evil.exe" --notepad-shim`,               // shim switch but not our program
	}
	for _, v := range notOurs {
		if notepadDebuggerIsNetworkToolkit(v) {
			t.Fatalf("expected not ours: %q", v)
		}
	}
}

func TestNotepadDebuggerProgram(t *testing.T) {
	cases := map[string]string{
		`"C:\a b\Network_Toolkit.exe" --notepad-shim`: `C:\a b\Network_Toolkit.exe`,
		`C:\a\np.exe /x`:   `C:\a\np.exe`,
		`"C:\unterminated`: `C:\unterminated`,
		"":                 "",
	}
	for value, want := range cases {
		if got := notepadDebuggerProgram(value); got != want {
			t.Fatalf("notepadDebuggerProgram(%q) = %q, want %q", value, got, want)
		}
	}
}

func TestBuildNotepadRedirectStatus(t *testing.T) {
	const exe = `C:\Program Files\Network Toolkit\Network_Toolkit.exe`
	here := notepadRedirectCommand(exe)

	// Nothing set, safe folder: can set, cannot remove.
	s := buildNotepadRedirectStatus(exe, "", "", false)
	if s.Active || s.Managed || s.Here || s.Foreign || !s.CanSet || s.CanRemove {
		t.Fatalf("empty/safe: %+v", s)
	}

	// Already pointing here: cannot set again, can remove.
	s = buildNotepadRedirectStatus(exe, here, "", false)
	if !s.Active || !s.Managed || !s.Here || s.Foreign || s.CanSet || !s.CanRemove {
		t.Fatalf("here: %+v", s)
	}

	// Another Network Toolkit copy set it: managed and removable, not here,
	// and this copy can take it over ("use this copy instead").
	other := `"C:\other\Network_Toolkit.exe" --notepad-shim`
	s = buildNotepadRedirectStatus(exe, other, "", false)
	if !s.Managed || s.Here || s.Foreign || !s.CanRemove || !s.CanSet {
		t.Fatalf("other copy: %+v", s)
	}

	// A foreign debugger: never managed, never set, never removed.
	s = buildNotepadRedirectStatus(exe, `"C:\x\other.exe"`, "", false)
	if !s.Active || s.Managed || !s.Foreign || s.CanSet || s.CanRemove {
		t.Fatalf("foreign: %+v", s)
	}
	if s.Reason == "" {
		t.Fatal("foreign status should explain itself")
	}

	// Safe to point here, but the folder is writable by others: refused.
	s = buildNotepadRedirectStatus(exe, "", "the Users group", false)
	if s.CanSet || s.Reason == "" {
		t.Fatalf("writable: %+v", s)
	}

	// A path with a percent is refused.
	s = buildNotepadRedirectStatus(`C:\a%b\Network_Toolkit.exe`, "", "", true)
	if s.CanSet {
		t.Fatalf("percent should be refused: %+v", s)
	}
}
