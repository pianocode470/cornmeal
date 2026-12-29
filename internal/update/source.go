package update

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Source is the GitHub repository whose releases hold the downloads. It can
// be a different repository from the one with the code.
type Source struct {
	repo   string // owner/name
	api    string // https://api.github.com
	web    string // https://github.com
	key    string // public key, base64
	client *http.Client
}

var repoPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9._-]{1,100}$`)

// NewSource returns the source for a repository ("owner/name") and public
// key, or nil when either is missing: such a copy can't check for updates.
//
// Tests pass a web address ending in the repository
// ("http://127.0.0.1:9000/owner/name") to use a pretend GitHub.
func NewSource(where, key string) *Source {
	if where == "" || key == "" {
		return nil
	}
	s := &Source{repo: where, api: "https://api.github.com", web: "https://github.com", key: key}
	if u, err := url.Parse(where); err == nil && u.Host != "" {
		s.repo = strings.Trim(u.Path, "/")
		s.api = u.Scheme + "://" + u.Host
		s.web = s.api
	}
	if !repoPattern.MatchString(s.repo) {
		return nil
	}
	s.client = &http.Client{
		Timeout: 15 * time.Minute, // a slow connection may need a while for 20 MB
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			// GitHub sends downloads on to its file servers.
			if len(via) > 5 {
				return errors.New("too many redirects")
			}
			if strings.HasPrefix(s.web, "https://") && req.URL.Scheme != "https" {
				return errors.New("refusing to leave HTTPS")
			}
			return nil
		},
	}
	return s
}

// Page is the web page of a release: what's new, and its downloads.
func (s *Source) Page(version string) string {
	if version == "" {
		return s.web + "/" + s.repo + "/releases"
	}
	return s.web + "/" + s.repo + "/releases/tag/" + url.PathEscape(version)
}

// Latest returns the newest release, or ok=false when there is none. Test
// builds only count when tests is true.
func (s *Source) Latest(ctx context.Context, tests bool) (m Manifest, ok bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	b, err := s.get(ctx, s.api+"/repos/"+s.repo+"/releases?per_page=100", 8<<20)
	if err != nil {
		return Manifest{}, false, err
	}
	var releases []struct {
		Tag    string `json:"tag_name"`
		Draft  bool   `json:"draft"`
		Pre    bool   `json:"prerelease"`
		Assets []struct {
			Name string `json:"name"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(b, &releases); err != nil {
		return Manifest{}, false, fmt.Errorf("list of releases: %w", err)
	}
	var newest string
	var newestV Version
	for _, r := range releases {
		v, isVersion := ParseVersion(r.Tag)
		if !isVersion || r.Draft || ((v.Test() || r.Pre) && !tests) {
			continue
		}
		// A release appears before its downloads are built, and older ones
		// have no update.json at all.
		names := make([]string, len(r.Assets))
		for i, a := range r.Assets {
			names[i] = a.Name
		}
		if !slices.Contains(names, ManifestName) || !slices.Contains(names, SignatureName) {
			continue
		}
		if newest == "" || v.Compare(newestV) > 0 {
			newest, newestV = r.Tag, v
		}
	}
	if newest == "" {
		return Manifest{}, false, nil
	}
	manifest, err := s.get(ctx, s.download(newest, ManifestName), 1<<20)
	if err != nil {
		return Manifest{}, false, err
	}
	sig, err := s.get(ctx, s.download(newest, SignatureName), 4<<10)
	if err != nil {
		return Manifest{}, false, err
	}
	m, err = Open(s.key, manifest, sig)
	if err != nil {
		return Manifest{}, false, err
	}
	if m.Version != newest {
		return Manifest{}, false, fmt.Errorf("release %s holds the files of %s", newest, m.Version)
	}
	return m, true, nil
}

func (s *Source) download(version, name string) string {
	return s.web + "/" + s.repo + "/releases/download/" + url.PathEscape(version) + "/" + url.PathEscape(name)
}

func (s *Source) open(ctx context.Context, address string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	// GitHub wants a program name. Nothing about the person or their
	// computer is sent.
	req.Header.Set("User-Agent", "Cornmeal-updater")
	res, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("%s answered %s", req.URL.Host, res.Status)
	}
	return res, nil
}

func (s *Source) get(ctx context.Context, address string, limit int64) ([]byte, error) {
	res, err := s.open(ctx, address)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err == nil && int64(len(b)) > limit {
		err = errors.New("the answer is too large")
	}
	return b, err
}

// Fetch downloads a release's file into dir, checks it against the signed
// manifest and leaves the ready-to-run program at dst. progress gets the
// bytes so far.
func (s *Source) Fetch(ctx context.Context, version string, f File, dst string, progress func(int64)) error {
	tmp := dst + ".download"
	defer os.Remove(tmp)
	if err := s.save(ctx, s.download(version, f.Name), f, tmp, progress); err != nil {
		return err
	}
	return unpack(tmp, f, dst)
}

func (s *Source) save(ctx context.Context, address string, f File, path string, progress func(int64)) error {
	res, err := s.open(ctx, address)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	out, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, sum, &counter{report: progress}), io.LimitReader(res.Body, f.Size+1))
	if err != nil {
		return err
	}
	if n != f.Size || hex.EncodeToString(sum.Sum(nil)) != strings.ToLower(f.SHA256) {
		return errDamaged
	}
	return out.Close()
}

var errDamaged = errors.New("the download does not match the signed list")

type counter struct {
	n      int64
	report func(int64)
}

func (c *counter) Write(b []byte) (int, error) {
	c.n += int64(len(b))
	if c.report != nil {
		c.report(c.n)
	}
	return len(b), nil
}

// unpack puts the program inside a checked download at dst. Only the one
// named file is taken out, so an archive can't write anywhere else.
func unpack(path string, f File, dst string) error {
	switch {
	case f.Program == "":
		if err := os.Chmod(path, 0o755); err != nil {
			return err
		}
		return os.Rename(path, dst)
	case strings.HasSuffix(f.Name, ".zip"):
		zr, err := zip.OpenReader(path)
		if err != nil {
			return err
		}
		defer zr.Close()
		in, err := zr.Open(f.Program)
		if err != nil {
			return err
		}
		defer in.Close()
		return writeProgram(dst, in)
	case strings.HasSuffix(f.Name, ".tar.gz"):
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		gz, err := gzip.NewReader(in)
		if err != nil {
			return err
		}
		tr := tar.NewReader(gz)
		for {
			h, err := tr.Next()
			if err != nil {
				return fmt.Errorf("no %s in %s: %w", f.Program, f.Name, err)
			}
			if h.Name == f.Program && h.Typeflag == tar.TypeReg {
				return writeProgram(dst, tr)
			}
		}
	}
	return fmt.Errorf("don't know how to unpack %s", filepath.Base(f.Name))
}

func writeProgram(dst string, in io.Reader) error {
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(in, maxDownload+1))
	if err == nil && n > maxDownload {
		err = errors.New("the program is too large")
	}
	return errors.Join(err, out.Close())
}
