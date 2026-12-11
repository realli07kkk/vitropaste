// Package update verifies a signed release manifest and the digest of the selected installer.
package update

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/realli07kkk/vitropaste/internal/atomicfile"
	"golang.org/x/mod/semver"
)

// 发布方在构建时注入公钥及渠道地址，签名私钥不进入应用。
var PublicKey, StableURL, BetaURL, NightlyURL string

type Asset struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
}
type Release struct {
	Version string           `json:"version"`
	Notes   string           `json:"notes"`
	Assets  map[string]Asset `json:"assets"`
}
type Signed struct {
	Payload   json.RawMessage `json:"payload"`
	Signature string          `json:"signature"`
}
type Client struct {
	Key    ed25519.PublicKey
	HTTP   *http.Client
	Target string
}

func Configured() (Client, error) {
	key, err := base64.StdEncoding.DecodeString(PublicKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return Client{}, errors.New("release verification key is not configured")
	}
	return Client{key, &http.Client{Timeout: 3 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 8 || r.URL.Scheme != "https" {
			return errors.New("unsafe update redirect")
		}
		return nil
	}}, runtime.GOOS + "-" + runtime.GOARCH}, nil
}
func (c Client) get(ctx context.Context, address string) (io.ReadCloser, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return nil, errors.New("update URL must use HTTPS")
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(r)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		return nil, fmt.Errorf("update server returned %d", resp.StatusCode)
	}
	return resp.Body, nil
}
func version(s string) string { return "v" + strings.TrimPrefix(s, "v") }
func (c Client) Check(ctx context.Context, current string, feeds []string) (*Release, error) {
	var best *Release
	var failures []error
	successful := false
	for _, feed := range feeds {
		if feed == "" {
			continue
		}
		r, err := c.get(ctx, feed)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		raw, err := io.ReadAll(io.LimitReader(r, 1<<20+1))
		r.Close()
		if err != nil || len(raw) > 1<<20 {
			return nil, errors.New("invalid update manifest size")
		}
		var signed Signed
		if err = json.Unmarshal(raw, &signed); err != nil {
			return nil, err
		}
		sig, err := base64.StdEncoding.DecodeString(signed.Signature)
		if err != nil || len(c.Key) != ed25519.PublicKeySize || !ed25519.Verify(c.Key, signed.Payload, sig) {
			return nil, errors.New("release signature verification failed")
		}
		var v Release
		if err = json.Unmarshal(signed.Payload, &v); err != nil {
			return nil, err
		}
		if !semver.IsValid(version(v.Version)) {
			return nil, errors.New("invalid release version")
		}
		successful = true
		if _, ok := v.Assets[c.Target]; ok && semver.Compare(version(v.Version), version(current)) > 0 && (best == nil || semver.Compare(version(v.Version), version(best.Version)) > 0) {
			best = &v
		}
	}
	if !successful {
		if len(failures) > 0 {
			return nil, errors.Join(failures...)
		}
		return nil, errors.New("update channel is not configured")
	}
	return best, nil
}
func (c Client) Download(ctx context.Context, v Release, dir string) (string, error) {
	a, ok := v.Assets[c.Target]
	if !ok || !semver.IsValid(version(v.Version)) {
		return "", errors.New("unsupported update target")
	}
	want, err := hex.DecodeString(a.SHA256)
	if err != nil || len(want) != sha256.Size {
		return "", errors.New("invalid installer checksum")
	}
	ext := ".dmg"
	if strings.HasPrefix(c.Target, "windows-") {
		ext = ".exe"
	}
	path := filepath.Join(dir, "VitroPaste-"+v.Version+ext)
	r, err := c.get(ctx, a.URL)
	if err != nil {
		return "", err
	}
	defer r.Close()
	err = atomicfile.Write(path, func(w io.Writer) error {
		hash := sha256.New()
		if _, err := io.Copy(io.MultiWriter(hash, w), r); err != nil {
			return err
		}
		if !bytes.Equal(want, hash.Sum(nil)) {
			return errors.New("installer checksum mismatch")
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if ext == ".exe" {
		if err = os.Chmod(path, 0700); err != nil {
			return "", err
		}
	}
	return path, nil
}
