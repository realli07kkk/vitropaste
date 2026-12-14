package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"golang.org/x/mod/semver"
)

const githubRepo = "realli07kkk/vitropaste"

var (
	ErrNoInstaller = errors.New("no installer for this platform and architecture")
	ErrChecksum    = errors.New("missing or invalid installer SHA-256")
)

type githubRelease struct {
	Tag        string `json:"tag_name"`
	Body       string
	Draft      bool
	Prerelease bool
	Assets     []githubAsset
}

type githubAsset struct {
	Name, State, Digest string
	URL                 string `json:"browser_download_url"`
}

func (r githubRelease) included(beta, nightly bool) bool {
	tag := version(r.Tag)
	if r.Draft || !semver.IsValid(tag) {
		return false
	}
	pre := strings.ToLower(semver.Prerelease(tag))
	if strings.HasPrefix(pre, "-nightly") {
		return nightly
	}
	return beta || (!r.Prerelease && pre == "")
}

// 只接受对应仓库、标签和文件名下已上传的附件，忽略源码包和正文中的链接。
func (r githubRelease) asset(name string) *githubAsset {
	for i := range r.Assets {
		a := &r.Assets[i]
		if a.Name != name || a.State != "uploaded" {
			continue
		}
		u, err := url.Parse(a.URL)
		if err == nil && u.Scheme == "https" && u.Host == "github.com" && u.User == nil &&
			u.Path == "/"+githubRepo+"/releases/download/"+r.Tag+"/"+name {
			return a
		}
	}
	return nil
}

func (r githubRelease) installer(target string) *githubAsset {
	prefix := "VitroPaste-" + strings.TrimPrefix(r.Tag, "v") + "-"
	switch target {
	case "darwin-amd64", "darwin-arm64":
		arch := strings.TrimPrefix(target, "darwin-")
		if a := r.asset(prefix + "macOS-" + arch + ".dmg"); a != nil {
			return a
		}
		// build/release.sh 目前发布同时包含 Apple Silicon 和 Intel 的通用包。
		return r.asset(prefix + "macOS.dmg")
	case "windows-amd64", "windows-arm64":
		return r.asset(prefix + target + "-setup.exe")
	}
	return nil
}

func (c Client) checkGitHub(ctx context.Context, current string, beta, nightly bool) (*Release, error) {
	const pageSize = 100
	best := version(current)
	var selected githubRelease
	var installer *githubAsset
	var newer bool
	for page := 1; ; page++ {
		address := fmt.Sprintf("https://api.github.com/repos/%s/releases?per_page=%d&page=%d", githubRepo, pageSize, page)
		raw, err := c.readMetadata(ctx, address, 8<<20)
		if err != nil {
			return nil, err
		}
		var releases []githubRelease
		if err := json.Unmarshal(raw, &releases); err != nil || releases == nil {
			return nil, errors.New("invalid GitHub releases response")
		}
		// 同一版本不一定同时发布所有平台的包，按可用安装包的版本号选取。
		for _, r := range releases {
			if !r.included(beta, nightly) || semver.Compare(version(r.Tag), best) <= 0 {
				continue
			}
			newer = true
			if a := r.installer(c.Target); a != nil {
				best, selected, installer = version(r.Tag), r, a
			}
		}
		if len(releases) < pageSize {
			break
		}
	}
	if installer == nil {
		if newer {
			return nil, ErrNoInstaller
		}
		return nil, nil
	}
	digest, err := c.githubChecksum(ctx, selected, installer)
	if err != nil {
		return nil, err
	}
	return &Release{
		Version: strings.TrimPrefix(best, "v"),
		Notes:   selected.Body,
		Assets:  map[string]Asset{c.Target: {URL: installer.URL, SHA256: digest}},
	}, nil
}

func (c Client) githubChecksum(ctx context.Context, release githubRelease, installer *githubAsset) (string, error) {
	digest, ok := strings.CutPrefix(installer.Digest, "sha256:")
	if installer.Digest == "" {
		// 旧附件可能没有 digest，此时只读取同一 Release 的校验文件。
		sums := release.asset("SHA256SUMS")
		if sums == nil {
			return "", ErrChecksum
		}
		data, err := c.readMetadata(ctx, sums.URL, 64<<10)
		if err != nil {
			return "", err
		}
		for line := range strings.Lines(string(data)) {
			fields := strings.Fields(line)
			if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == installer.Name {
				digest, ok = fields[0], true
				break
			}
		}
	}
	if decoded, err := hex.DecodeString(digest); !ok || err != nil || len(decoded) != sha256.Size {
		return "", ErrChecksum
	}
	return digest, nil
}
