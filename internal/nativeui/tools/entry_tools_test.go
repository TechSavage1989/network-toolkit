package tools

import "testing"

func TestEntryLaunchMatchesDeviceConnectionLaunch(t *testing.T) {
	en := targetEntry("192.0.2.10", "discover")
	en.OpenPorts = []int{8080, 9443}
	cases := map[string]string{"http": "http://192.0.2.10:8080/", "https": "https://192.0.2.10:9443/", "rdp": "192.0.2.10:3389"}
	for p, want := range cases {
		if l := en.launch(p); !l.ok || l.target != want {
			t.Errorf("%s: got %+v, want %s", p, l, want)
		}
	}
	for _, bad := range []string{"224.0.0.1", "255.255.255.255", "ff02::1"} {
		if l := targetEntry(bad, "").launch("http"); l.ok {
			t.Errorf("%s should not open a connection", bad)
		}
	}
	sel := targetEntry("[2001:db8::5]:8443", "tcp")
	if l := sel.launch("https"); l.target != "https://[2001:db8::5]:8443/" {
		t.Errorf("selected endpoint: %+v", l)
	}
	if r := targetEntry("192.0.2.1", "").terminalRequest("telnet"); r.Port != 23 || r.Host != "192.0.2.1" {
		t.Errorf("telnet request %+v", r)
	}
}
