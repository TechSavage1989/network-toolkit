package main

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// The repository moves from TechSavage1989 to the TechSavageWorks
// organization. Copies released before and after the move must keep updating:
// the feed URLs stay on the old owner (GitHub redirects them), and release
// metadata may name either owner. No other owner or repository is trusted.
func movedOwner(s string) string {
	return strings.ReplaceAll(s, "github.com/TechSavage1989/network-toolkit/", "github.com/TechSavageWorks/network-toolkit/")
}

func TestOrgMoveFeedStaysOnTheOldOwner(t *testing.T) {
	if updateRepository != "TechSavage1989/network-toolkit" || updateRepositoryMoved != "TechSavageWorks/network-toolkit" {
		t.Fatal("feed must stay on the current owner until the move is done")
	}
}

func TestOrgMoveAcceptsBothOwnersOnly(t *testing.T) {
	old := string(feedFixture("1.21.114"))
	moved := movedOwner(old)
	if moved == old {
		t.Fatal("fixture did not change owner")
	}
	for name, body := range map[string]string{"old owner": old, "TechSavageWorks": moved} {
		r, err := updateParseRelease([]byte(body))
		if err != nil || r.Version != "1.21.114" || !strings.HasPrefix(r.packageURL, "https://github.com/") {
			t.Fatalf("%s refused: %+v %v", name, r, err)
		}
	}
	for _, bad := range []string{
		strings.ReplaceAll(old, "github.com/TechSavage1989/", "github.com/evil/"),
		strings.ReplaceAll(old, "github.com/TechSavage1989/", "github.com/TechSavageWorksEvil/"),
		strings.ReplaceAll(old, "github.com/TechSavage1989/", "github.com/techsavageworks.evil/"),
		strings.ReplaceAll(moved, "TechSavageWorks/network-toolkit/", "TechSavageWorks/other-repo/"),
		strings.ReplaceAll(moved, "github.com/TechSavageWorks", "evil.example/TechSavageWorks"),
		strings.ReplaceAll(moved, "https://github.com/", "http://github.com/"),
		strings.ReplaceAll(moved, "/download/v1.21.114/", "/download/v1.21.113/"),
	} {
		if _, err := updateParseRelease([]byte(bad)); err == nil {
			t.Fatalf("untrusted assets accepted: %s", bad)
		}
	}
}

func TestOrgMoveBetaFeedAcceptsTheNewOwner(t *testing.T) {
	data := movedOwner(string(betaFixture(t, "1.21.113", "1.21.114")))
	r, err := updateParseReleaseFeed([]byte(data), "beta")
	if err != nil || r == nil || r.Version != "1.21.114" || !strings.Contains(r.packageURL, "/TechSavageWorks/network-toolkit/") {
		t.Fatalf("beta feed after the move: %+v %v", r, err)
	}
	evil := strings.ReplaceAll(data, "github.com/TechSavageWorks/", "github.com/evil/")
	if _, err := updateParseReleaseFeed([]byte(evil), "beta"); err == nil {
		t.Fatal("another owner's beta assets accepted")
	}
}

func TestOrgMoveFullInstallAcceptsBothOwnersOnly(t *testing.T) {
	good := fullInstallReleaseJSON("1.2.3", false, map[string]int{fullInstallSetupName("1.2.3"): 100, "SHA256SUMS": 100})
	for name, body := range map[string]string{"old owner": good, "TechSavageWorks": movedOwner(good)} {
		if r, err := fullInstallParseRelease([]byte(body), false); err != nil || r.Version != "1.2.3" {
			t.Fatalf("%s refused: %+v %v", name, r, err)
		}
	}
	if _, err := fullInstallParseRelease([]byte(strings.ReplaceAll(good, "github.com/TechSavage1989/", "github.com/evil/")), false); err == nil {
		t.Fatal("another owner's Setup accepted")
	}
}

// After the move api.github.com answers the old owner's URL with a 301 to
// /repositories/<id>/..., and github.com download links redirect to the new
// owner. The redirect check stays host-only, so both are followed; other
// hosts and plain http are still refused.
func TestOrgMoveRedirectsAreFollowed(t *testing.T) {
	client := updateHTTPClient()
	moved := string(feedFixture("1.21.114"))
	moved = movedOwner(moved)
	var seen []string
	client.Transport = updateRoundTrip(func(r *http.Request) (*http.Response, error) {
		seen = append(seen, r.URL.String())
		switch r.URL.String() {
		case updateAPIURL:
			return updatePollResponse(http.StatusMovedPermanently, nil, map[string]string{"Location": "https://api.github.com/repositories/123456789/releases/latest"}), nil
		case "https://api.github.com/repositories/123456789/releases/latest":
			return updatePollResponse(http.StatusOK, []byte(moved), map[string]string{"ETag": `"moved"`}), nil
		}
		t.Fatalf("unexpected request %s", r.URL)
		return nil, nil
	})
	latest, _, err := updateFetchRelease(context.Background(), client, updateFeedCache{})
	if err != nil || latest == nil || latest.Version != "1.21.114" || len(seen) != 2 {
		t.Fatalf("redirected feed: %+v %v %v", latest, err, seen)
	}
	check := updateHTTPClient().CheckRedirect
	for _, target := range []string{
		"https://api.github.com/repositories/123456789/releases/latest",
		"https://github.com/TechSavageWorks/network-toolkit/releases/download/v1.21.114/SHA256SUMS",
	} {
		r, _ := http.NewRequest(http.MethodGet, target, nil)
		if err := check(r, []*http.Request{r}); err != nil {
			t.Fatalf("%s refused: %v", target, err)
		}
	}
	for _, target := range []string{"https://evil.example/repositories/1/releases/latest", "http://api.github.com/repositories/1/releases/latest"} {
		r, _ := http.NewRequest(http.MethodGet, target, nil)
		if err := check(r, []*http.Request{r}); err == nil {
			t.Fatalf("%s followed", target)
		}
	}
}
