package app

// OpenFTPLibraryEntry is remote-browser.js openLibraryEntry('ftp', kind, id):
// the Terminal's Saved and Recent sidebars open an FTP / FTPS connection in
// the FTP client. It connects at once only with a protected credential
// (passwords are never saved); otherwise it shows the connection settings
// with the page's note.
func OpenFTPLibraryEntry(s *Shell, kind, id string) {
	if s == nil || (kind != "saved" && kind != "recent") || id == "" || len(id) > 128 {
		return
	}
	s.Show("sftp")
	p, _ := s.built["sftp"].(*transferPage)
	if p == nil {
		return
	}
	p.setProtocol("ftp")
	p.setMode("client")
	v := p.views["ftp"]
	if v == nil {
		return
	}
	var row map[string]any
	for _, r := range v.libraryRows(kind) {
		if str(r["id"]) == id {
			row = r
			break
		}
	}
	if row == nil {
		v.c.setNote("This connection no longer exists.", "error")
		return
	}
	v.c.cfg.password, v.c.cfg.passphrase = "", ""
	if id := str(row["credentialId"]); id != "" {
		// The client may not have read the credential list yet when the
		// Terminal opens it first: read it, then connect.
		if v.c.credential(id) != nil {
			v.useLibrary(row, true)
			return
		}
		v.useLibrary(row, false)
		v.c.withCredentials(func() {
			if v.c.profileID == str(row["id"]) && v.c.cfg.CredentialID == id {
				v.c.connect()
			}
		})
		return
	}
	v.useLibrary(row, false)
	v.c.setNote("Enter a password or select a protected credential, then connect.", "info")
}

// withCredentials reads the credential list (refreshCredentials) and then
// calls done on the UI thread.
func (c *rbClient) withCredentials(done func()) {
	if svc := c.credentials(); svc != nil {
		if !c.credHooked {
			c.credHooked = true
			svc.OnChange(func() { c.takeCredentials(svc) })
		}
		svc.Refresh(func() {
			c.takeCredentials(svc)
			done()
		})
		return
	}
	Go(c.page.shell, func() ([]rbCredential, error) {
		var v struct {
			Entries []rbCredential `json:"entries"`
		}
		ctx, cancel := c.ctx()
		defer cancel()
		err := c.page.shell.Engine.Get(ctx, "/api/credentials", &v)
		return v.Entries, err
	}, func(list []rbCredential, err error) {
		if err == nil {
			c.creds = list
			for _, v := range c.views {
				v.syncCredentials()
			}
		}
		done()
	})
}
