package updater

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/netproxy"

	"github.com/huagelong/devingPanel/internal/localstate"
)

const (
	DefaultRepo         = "huagelong/devingPanel"
	DefaultGitHubOrigin = "https://github.com"
	DefaultMirrorOrigin = "https://devingpanel-downloads.devinghub.com"

	SourceMirror = localstate.UpdateSourceMirror
	SourceGitHub = localstate.UpdateSourceGitHub

	maxManifestSize = 1 << 20
	maxRedirects    = 10
	headerTimeout   = 15 * time.Second
	stallTimeout    = 30 * time.Second
)

// ErrDevBuild is returned when checking for updates from a development build.
var ErrDevBuild = errors.New("updates are disabled in development builds")

// Info describes a newer available version returned by Check.
type Info struct {
	Version       string
	Current       string
	Notes         string
	Date          time.Time
	CanSelfUpdate bool
	Install       func(ctx context.Context, progress func(downloaded, total int64)) error
}

// DualSource serves MyGo update manifests and signed archives from either the
// official Cloudflare R2 mirror or GitHub Releases. Switching source takes
// effect for the next manifest check or download without replacing the source
// registered with mygo.Updater.
type DualSource struct {
	Repo         string
	GitHubOrigin string
	MirrorOrigin string
	Platform     string
	Client       *http.Client

	mu            sync.RWMutex
	source        string
	clientOnce    sync.Once
	defaultClient *http.Client
}

func NewDualSource(source string) *DualSource {
	return &DualSource{
		Repo:         DefaultRepo,
		GitHubOrigin: DefaultGitHubOrigin,
		MirrorOrigin: DefaultMirrorOrigin,
		Platform:     runtime.GOOS + "-" + runtime.GOARCH,
		source:       localstate.NormalizeUpdateSource(source),
	}
}

func (s *DualSource) SetSource(source string) {
	s.mu.Lock()
	s.source = localstate.NormalizeUpdateSource(source)
	s.mu.Unlock()
}

func (s *DualSource) Source() string {
	s.mu.RLock()
	source := s.source
	s.mu.RUnlock()
	return localstate.NormalizeUpdateSource(source)
}

func (s *DualSource) repo() string {
	if s.Repo != "" {
		return strings.Trim(s.Repo, "/")
	}
	return DefaultRepo
}

func (s *DualSource) githubOrigin() string {
	if s.GitHubOrigin != "" {
		return strings.TrimRight(s.GitHubOrigin, "/")
	}
	return DefaultGitHubOrigin
}

func (s *DualSource) mirrorOrigin() string {
	if s.MirrorOrigin != "" {
		return strings.TrimRight(s.MirrorOrigin, "/")
	}
	return DefaultMirrorOrigin
}

func (s *DualSource) platform() string {
	if s.Platform != "" {
		return s.Platform
	}
	return runtime.GOOS + "-" + runtime.GOARCH
}

func (s *DualSource) ManifestURL(source string) string {
	name := "update-" + s.platform() + ".json"
	if localstate.NormalizeUpdateSource(source) == SourceGitHub {
		return s.githubOrigin() + "/" + s.repo() + "/releases/latest/download/" + name
	}
	return s.mirrorOrigin() + "/latest/" + name
}

func (s *DualSource) DownloadPageURL(source, version string) string {
	_ = source
	base := s.githubOrigin() + "/" + s.repo() + "/releases"
	v := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if v == "" || !isSafeSegment(v) {
		return base + "/latest"
	}
	return base + "/tag/v" + url.PathEscape(v)
}

// ResolveDownloadURL verifies that rawURL points to a release asset owned by
// this repository on either GitHub Releases or the official mirror, then maps
// it to the selected download source.
func (s *DualSource) ResolveDownloadURL(rawURL, source string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Host == "" {
		return "", errors.New("invalid update download URL")
	}
	if err := validateScheme(parsed); err != nil {
		return "", err
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return "", errors.New("unexpected query, fragment, or userinfo in update URL")
	}
	ghURL, err := url.Parse(s.githubOrigin())
	if err != nil || validateScheme(ghURL) != nil {
		return "", errors.New("invalid GitHub origin")
	}
	mirrorURL, err := url.Parse(s.mirrorOrigin())
	if err != nil || validateScheme(mirrorURL) != nil {
		return "", errors.New("invalid mirror origin")
	}

	escapedPath := parsed.EscapedPath()
	var tag, filename string
	switch {
	case sameOrigin(parsed, ghURL):
		prefix := "/" + s.repo() + "/releases/download/"
		rest, ok := strings.CutPrefix(escapedPath, prefix)
		if !ok {
			return "", fmt.Errorf("unexpected GitHub update path: %s", escapedPath)
		}
		tag, filename, ok = splitTwoSegments(rest)
		if !ok {
			return "", fmt.Errorf("invalid GitHub update asset path: %s", escapedPath)
		}
	case sameOrigin(parsed, mirrorURL):
		rest, ok := strings.CutPrefix(escapedPath, "/releases/")
		if !ok {
			return "", fmt.Errorf("unexpected mirror update path: %s", escapedPath)
		}
		tag, filename, ok = splitTwoSegments(rest)
		if !ok {
			return "", fmt.Errorf("invalid mirror update asset path: %s", escapedPath)
		}
	default:
		return "", fmt.Errorf("untrusted update host: %s", parsed.Host)
	}

	if localstate.NormalizeUpdateSource(source) == SourceGitHub {
		return s.githubOrigin() + "/" + s.repo() + "/releases/download/" + url.PathEscape(tag) + "/" + url.PathEscape(filename), nil
	}
	return s.mirrorOrigin() + "/releases/" + url.PathEscape(tag) + "/" + url.PathEscape(filename), nil
}

func (s *DualSource) Manifest(ctx context.Context, prereleases bool) (io.ReadCloser, error) {
	_ = prereleases
	return s.httpGet(ctx, s.ManifestURL(s.Source()))
}

func (s *DualSource) Open(ctx context.Context, rawURL string) (io.ReadCloser, error) {
	target, err := s.ResolveDownloadURL(rawURL, s.Source())
	if err != nil {
		return nil, err
	}
	return s.httpGet(ctx, target)
}

func (s *DualSource) httpClient() *http.Client {
	if s.Client != nil {
		return s.wrapRedirectPolicy(s.Client)
	}
	s.clientOnce.Do(func() {
		tr := netproxy.Transport().Clone()
		tr.ResponseHeaderTimeout = headerTimeout
		s.defaultClient = s.wrapRedirectPolicy(&http.Client{Transport: tr})
	})
	return s.defaultClient
}

func (s *DualSource) wrapRedirectPolicy(base *http.Client) *http.Client {
	client := *base
	client.Timeout = 0
	prevRedirect := client.CheckRedirect
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects {
			return errors.New("too many redirects")
		}
		if err := validateScheme(req.URL); err != nil {
			return err
		}
		if prevRedirect != nil {
			if err := prevRedirect(req, via); err != nil {
				return err
			}
		}
		return validateScheme(req.URL)
	}
	return &client
}

func (s *DualSource) httpGet(ctx context.Context, rawURL string) (io.ReadCloser, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Host == "" {
		return nil, fmt.Errorf("invalid URL: %s", rawURL)
	}
	if err := validateScheme(parsed); err != nil {
		return nil, err
	}

	reqCtx, cancel := context.WithCancel(ctx)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		cancel()
		return nil, err
	}
	// Keep User-Agent strictly ASCII for GitHub release asset redirects.
	req.Header.Set("User-Agent", "devingPanel-updater")

	headerTimer := time.AfterFunc(headerTimeout, cancel)
	resp, err := s.httpClient().Do(req)
	headerTimer.Stop()
	if err != nil {
		cancel()
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		cancel()
		return nil, fmt.Errorf("HTTP %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	return &stallBody{rc: resp.Body, cancel: cancel, timeout: stallTimeout}, nil
}

type stallBody struct {
	rc      io.ReadCloser
	cancel  context.CancelFunc
	timeout time.Duration
	once    sync.Once
}

func (b *stallBody) Read(p []byte) (int, error) {
	timer := time.AfterFunc(b.timeout, b.cancel)
	n, err := b.rc.Read(p)
	timer.Stop()
	return n, err
}

func (b *stallBody) Close() error {
	err := b.rc.Close()
	b.once.Do(b.cancel)
	return err
}

type manifest struct {
	Version   string `json:"version"`
	Notes     string `json:"notes,omitempty"`
	Date      string `json:"date,omitempty"`
	URL       string `json:"url"`
	Signature string `json:"signature"`
}

// Check queries the configured update source. Self-updatable builds delegate
// to mygo.Updater so signed archive/delta installation works directly; read-only
// builds (e.g. Linux /opt packages) still parse the manifest and return Info
// with CanSelfUpdate set to false.
func Check(ctx context.Context, src *DualSource, currentVersion string) (*Info, error) {
	if mygo.IsDev() {
		return nil, ErrDevBuild
	}
	if mygo.Updater.Enabled() {
		up, err := mygo.Updater.Check(ctx)
		if err != nil || up == nil {
			return nil, err
		}
		return &Info{
			Version:       up.Version,
			Current:       currentVersion,
			Notes:         up.Notes,
			Date:          up.Date,
			CanSelfUpdate: true,
			Install:       up.Install,
		}, nil
	}
	return checkManifestReadOnly(ctx, src, currentVersion)
}

func checkManifestReadOnly(ctx context.Context, src *DualSource, currentVersion string) (*Info, error) {
	body, err := src.Manifest(ctx, false)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	var m manifest
	if err := json.NewDecoder(io.LimitReader(body, maxManifestSize)).Decode(&m); err != nil {
		return nil, fmt.Errorf("invalid update manifest: %w", err)
	}
	if m.Version == "" || m.URL == "" || m.Signature == "" {
		return nil, errors.New("incomplete update manifest")
	}
	if _, err := src.ResolveDownloadURL(m.URL, src.Source()); err != nil {
		return nil, err
	}
	if CompareVersions(m.Version, currentVersion) <= 0 {
		return nil, nil
	}
	date, _ := time.Parse(time.RFC3339, m.Date)
	return &Info{
		Version:       m.Version,
		Current:       currentVersion,
		Notes:         m.Notes,
		Date:          date,
		CanSelfUpdate: false,
	}, nil
}

// CompareVersions compares semantic version strings (matching MyGo's rules).
func CompareVersions(a, b string) int {
	a = strings.TrimPrefix(strings.TrimSpace(a), "v")
	b = strings.TrimPrefix(strings.TrimSpace(b), "v")
	a, _, _ = strings.Cut(a, "+")
	b, _, _ = strings.Cut(b, "+")
	ar, apre, _ := strings.Cut(a, "-")
	br, bpre, _ := strings.Cut(b, "-")
	if c := compareFields(ar, br); c != 0 {
		return c
	}
	switch {
	case apre == bpre:
		return 0
	case apre == "":
		return 1
	case bpre == "":
		return -1
	}
	return compareFields(apre, bpre)
}

func compareFields(a, b string) int {
	af, bf := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(af) || i < len(bf); i++ {
		var x, y string
		if i < len(af) {
			x = af[i]
		}
		if i < len(bf) {
			y = bf[i]
		}
		switch {
		case x == y:
			continue
		case x == "":
			return -1
		case y == "":
			return 1
		}
		xnum, ynum := isDecimal(x), isDecimal(y)
		switch {
		case xnum && ynum:
			return compareDecimal(x, y)
		case xnum:
			return -1
		case ynum:
			return 1
		}
		return strings.Compare(x, y)
	}
	return 0
}

func isDecimal(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func compareDecimal(a, b string) int {
	a = strings.TrimLeft(a, "0")
	b = strings.TrimLeft(b, "0")
	if a == "" {
		a = "0"
	}
	if b == "" {
		b = "0"
	}
	if len(a) != len(b) {
		if len(a) < len(b) {
			return -1
		}
		return 1
	}
	return strings.Compare(a, b)
}

func validateScheme(u *url.URL) error {
	if u.Scheme == "https" {
		return nil
	}
	if u.Scheme == "http" && isLoopback(u.Hostname()) {
		return nil
	}
	return fmt.Errorf("updates require HTTPS: %s", u.Redacted())
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func sameOrigin(a, b *url.URL) bool {
	return strings.EqualFold(a.Scheme, b.Scheme) &&
		strings.EqualFold(a.Hostname(), b.Hostname()) &&
		normalizedPort(a) == normalizedPort(b)
}

func normalizedPort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if u.Scheme == "https" {
		return "443"
	}
	if u.Scheme == "http" {
		return "80"
	}
	return ""
}

func splitTwoSegments(escaped string) (string, string, bool) {
	firstEnc, secondEnc, ok := strings.Cut(escaped, "/")
	if !ok || strings.Contains(secondEnc, "/") {
		return "", "", false
	}
	first, err := url.PathUnescape(firstEnc)
	if err != nil || !isSafeSegment(first) {
		return "", "", false
	}
	second, err := url.PathUnescape(secondEnc)
	if err != nil || !isSafeSegment(second) {
		return "", "", false
	}
	return first, second, true
}

func isSafeSegment(seg string) bool {
	if seg == "" || seg == "." || seg == ".." {
		return false
	}
	if strings.ContainsAny(seg, "/\\\x00\r\n") {
		return false
	}
	return true
}
