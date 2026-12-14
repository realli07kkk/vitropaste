package update

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func published(tag string, suffixes ...string) githubRelease {
	r := githubRelease{Tag: tag, Body: "Changes for " + tag}
	for _, suffix := range suffixes {
		name := "VitroPaste-" + strings.TrimPrefix(tag, "v") + "-" + suffix
		if suffix == "SHA256SUMS" {
			name = suffix
		}
		r.Assets = append(r.Assets, githubAsset{
			Name: name, State: "uploaded", Digest: "sha256:" + strings.Repeat("ab", 32),
			URL: "https://github.com/realli07kkk/vitropaste/releases/download/" + tag + "/" + name,
		})
	}
	return r
}

func githubClient(t *testing.T, target string, releases []githubRelease) Client {
	t.Helper()
	c, err := Configured()
	if err != nil {
		t.Fatal(err)
	}
	c.Target = target
	c.HTTP.Transport = transport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "api.github.com" || req.URL.Path != "/repos/realli07kkk/vitropaste/releases" ||
			req.URL.Query().Get("per_page") != "100" || req.Header.Get("User-Agent") == "" {
			t.Fatalf("unexpected request %v", req)
		}
		var page []githubRelease
		switch req.URL.Query().Get("page") {
		case "1":
			page = releases[:min(100, len(releases))]
		case "2":
			page = releases[100:]
		default:
			t.Fatal(req.URL)
		}
		raw, err := json.Marshal(page)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(raw)))}, err
	})
	return c
}

func TestGitHubInstallers(t *testing.T) {
	r := published("v0.2.0", "macOS.dmg", "windows-arm64-setup.exe", "windows-amd64-setup.exe", "SHA256SUMS")
	for _, tc := range []struct{ target, suffix string }{
		{"darwin-amd64", "macOS.dmg"}, {"darwin-arm64", "macOS.dmg"},
		{"windows-amd64", "windows-amd64-setup.exe"}, {"windows-arm64", "windows-arm64-setup.exe"},
	} {
		t.Run(tc.target, func(t *testing.T) {
			c := githubClient(t, tc.target, []githubRelease{r})
			v, err := c.CheckChannels(t.Context(), "0.1.3", false, false)
			if err != nil || v == nil || v.Version != "0.2.0" || v.Notes != r.Body || len(v.Assets) != 1 {
				t.Fatal(v, err)
			}
			a := v.Assets[tc.target]
			if !strings.HasSuffix(a.URL, "/VitroPaste-0.2.0-"+tc.suffix) || a.SHA256 != strings.Repeat("ab", 32) {
				t.Fatal(a)
			}
		})
	}
	r = published("0.2.0", "macOS.dmg", "macOS-arm64.dmg")
	if got := r.installer("darwin-arm64"); got == nil || got.Name != r.Assets[1].Name {
		t.Fatal("未优先匹配本机架构", got)
	}
	if got := r.installer("darwin-amd64"); got == nil || got.Name != r.Assets[0].Name {
		t.Fatal("未回退到通用包", got)
	}
}

func TestGitHubVersionsAndChannels(t *testing.T) {
	releases := make([]githubRelease, 100)
	releases[0] = published("v9.0.0", "macOS.dmg")
	releases[0].Draft = true
	releases[1] = published("bad-tag", "macOS.dmg")
	releases[2] = published("v4.0.0", "windows-amd64-setup.exe")
	releases[3] = published("v2.0.0-nightly.12", "macOS.dmg")
	releases[3].Prerelease = true
	releases[4] = published("v1.0.0", "macOS.dmg")
	releases[4].Prerelease = true
	releases[5] = published("0.11.0-beta.1", "macOS.dmg")
	releases[6] = published("v0.9.0", "macOS.dmg")
	releases = append(releases, published("0.10.0", "macOS.dmg"))
	c := githubClient(t, "darwin-arm64", releases)
	for _, tc := range []struct {
		beta, nightly bool
		want          string
	}{
		{false, false, "0.10.0"}, {true, false, "1.0.0"},
		{false, true, "2.0.0-nightly.12"}, {true, true, "2.0.0-nightly.12"},
	} {
		v, err := c.CheckChannels(t.Context(), "v0.1.3", tc.beta, tc.nightly)
		if err != nil || v == nil || v.Version != tc.want {
			t.Fatal(tc, v, err)
		}
	}
	for _, list := range [][]githubRelease{{}, {published("v0.1.3", "macOS.dmg"), published("0.1.1", "macOS.dmg")}} {
		c = githubClient(t, "darwin-arm64", list)
		if v, err := c.CheckChannels(t.Context(), "0.1.3", false, false); err != nil || v != nil {
			t.Fatal(v, err)
		}
	}
}

func TestGitHubRejectsUnusableAssets(t *testing.T) {
	r := published("v0.2.0", "macOS.dmg", "windows-arm64-setup.exe")
	c := githubClient(t, "windows-amd64", []githubRelease{r})
	if v, err := c.CheckChannels(t.Context(), "0.1.3", false, false); v != nil || !errors.Is(err, ErrNoInstaller) {
		t.Fatal(v, err)
	}
	c.Target = "darwin-amd64"
	for _, raw := range []string{
		"http://github.com/realli07kkk/vitropaste/releases/download/v0.2.0/VitroPaste-0.2.0-macOS.dmg",
		"https://github.com/other/app/releases/download/v0.2.0/VitroPaste-0.2.0-macOS.dmg",
		r.Assets[1].URL,
	} {
		r.Assets[0].URL = raw
		if v, err := c.CheckChannels(t.Context(), "0.1.3", false, false); v != nil || !errors.Is(err, ErrNoInstaller) {
			t.Fatal(raw, v, err)
		}
	}
	r = published("v0.2.0", "macOS.dmg")
	c = githubClient(t, "darwin-amd64", []githubRelease{r})
	for _, d := range []string{"", "sha256:xx", "sha512:" + strings.Repeat("ab", 32)} {
		r.Assets[0].Digest = d
		if v, err := c.CheckChannels(t.Context(), "0.1.3", false, false); v != nil || !errors.Is(err, ErrChecksum) {
			t.Fatal(d, v, err)
		}
	}
}

func TestGitHubChecksumFile(t *testing.T) {
	r := published("v0.2.0", "macOS.dmg", "SHA256SUMS")
	r.Assets[0].Digest = ""
	c := githubClient(t, "darwin-arm64", []githubRelease{r})
	api := c.HTTP.Transport
	sums := strings.Repeat("cd", 32) + "  VitroPaste-0.2.0-windows-arm64-setup.exe\n"
	c.HTTP.Transport = transport(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() == r.Assets[1].URL {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(sums))}, nil
		}
		return api.RoundTrip(req)
	})
	if v, err := c.CheckChannels(t.Context(), "0.1.3", false, false); v != nil || !errors.Is(err, ErrChecksum) {
		t.Fatal(v, err)
	}
	want := strings.Repeat("ab", 32)
	sums += want + "  VitroPaste-0.2.0-macOS.dmg\n"
	v, err := c.CheckChannels(t.Context(), "0.1.3", false, false)
	if err != nil || v == nil || v.Assets[c.Target].SHA256 != want {
		t.Fatal(v, err)
	}
}
