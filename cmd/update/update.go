package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	gobuildinfo "debug/buildinfo"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/wim-web/tnnl/cmd"
	"github.com/wim-web/tnnl/internal/buildinfo"
	"golang.org/x/mod/semver"
)

const (
	latestReleaseURL = "https://github.com/wim-web/tnnl/releases/latest"
	binaryName       = "tnnl"
)

type updateRunner func(context.Context, io.Writer) error

func newUpdateCommand(run updateRunner) *cobra.Command {
	return &cobra.Command{
		Use:   "update",
		Short: "Install the latest checksum-verified tnnl release",
		Long: "Install the latest tnnl release after verifying its SHA-256 checksum and\n" +
			"candidate version. Verification completes before replacement. The candidate is\n" +
			"staged beside the current executable for same-directory atomic replacement, so\n" +
			"write permission to the executable directory is required. Self-update is\n" +
			"supported on macOS and Linux only.\n\n" +
			"Update refuses downgrades. To roll back, install the desired release by tag.",
		Example: "  tnnl update",
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, args []string) error {
			return run(command.Context(), command.OutOrStdout())
		},
	}
}

var UpdateCmd = newUpdateCommand(func(ctx context.Context, out io.Writer) error {
	return productionUpdater().run(ctx, out)
})

type release struct {
	TagName         string
	DownloadBaseURL string
}

type updater struct {
	client         *http.Client
	latestURL      string
	goos           string
	goarch         string
	executablePath func() (string, error)
	limits         updateLimits
}

func init() {
	cmd.RootCmd.AddCommand(UpdateCmd)
}

func productionUpdater() updater {
	return updater{
		client:         http.DefaultClient,
		latestURL:      latestReleaseURL,
		goos:           runtime.GOOS,
		goarch:         runtime.GOARCH,
		executablePath: resolveTargetExecutablePath,
		limits:         defaultUpdateLimits(),
	}
}

func (u updater) run(ctx context.Context, out io.Writer) error {
	if err := checkUpdateSupported(); err != nil {
		return err
	}
	if u.executablePath == nil {
		return fmt.Errorf("resolve executable: resolver is nil")
	}
	executable, err := u.executablePath()
	if err != nil {
		return fmt.Errorf("resolve executable: %w", err)
	}

	// Pin the original inode until the update has committed or aborted.
	target, err := os.OpenFile(executable, targetIdentityFlags, 0)
	if err != nil {
		return fmt.Errorf("open installed executable: %w", err)
	}
	defer target.Close()
	original, err := target.Stat()
	if err != nil {
		return fmt.Errorf("stat installed executable: %w", err)
	}
	if !original.Mode().IsRegular() {
		return fmt.Errorf("installed executable %q is not a regular file", executable)
	}

	current, err := currentVersion(ctx, executable)
	if err != nil {
		return fmt.Errorf("determine current version: %w", err)
	}

	latest, err := fetchLatestRelease(ctx, u.client, u.latestURL)
	if err != nil {
		return err
	}
	order, err := compareUpdateVersions(current, normalizeVersion(latest.TagName))
	if err != nil {
		return err
	}
	if order > 0 {
		return fmt.Errorf("refusing to downgrade installed v%s to %s", current, latest.TagName)
	}
	if order == 0 {
		if _, err := fmt.Fprintf(out, "already latest version: %s\n", latest.TagName); err != nil {
			return fmt.Errorf("write update status: %w", err)
		}
		return nil
	}

	assetName := fmt.Sprintf("%s_%s_%s.tar.gz", binaryName, u.goos, u.goarch)
	archiveURL, err := latest.assetURL(assetName)
	if err != nil {
		return fmt.Errorf("resolve release archive URL: %w", err)
	}
	checksumURL, err := latest.assetURL("checksums.txt")
	if err != nil {
		return fmt.Errorf("resolve checksum manifest URL: %w", err)
	}

	tmpDir, err := os.MkdirTemp(filepath.Dir(executable), ".tnnl-update-*")
	if err != nil {
		return fmt.Errorf("create update directory: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	archivePath := filepath.Join(tmpDir, assetName)
	if err := downloadFile(ctx, u.client, archiveURL, archivePath, u.limits.archiveBytes); err != nil {
		return fmt.Errorf("download release archive: %w", err)
	}
	var manifest bytes.Buffer
	if err := downloadAsset(ctx, u.client, checksumURL, &manifest, u.limits.manifestBytes); err != nil {
		return fmt.Errorf("download checksum manifest: %w", err)
	}
	wantChecksum, err := checksumForAsset(manifest.Bytes(), assetName)
	if err != nil {
		return fmt.Errorf("select release archive checksum: %w", err)
	}
	if err := verifyFileSHA256(archivePath, wantChecksum); err != nil {
		return err
	}

	candidatePath := filepath.Join(tmpDir, binaryName)
	if err := extractBinaryFromArchive(ctx, archivePath, candidatePath, u.limits.candidateBytes); err != nil {
		return fmt.Errorf("extract candidate executable: %w", err)
	}
	if err := verifyCandidateVersion(ctx, candidatePath, latest.TagName); err != nil {
		return err
	}
	if err := installIfUnchanged(ctx, executable, original, current, candidatePath); err != nil {
		return err
	}

	if _, err := fmt.Fprintf(out, "updated: v%s -> %s\n", current, latest.TagName); err != nil {
		return fmt.Errorf("write update status: %w", err)
	}
	return nil
}

func fetchLatestRelease(ctx context.Context, client *http.Client, latestURL string) (release, error) {
	if client == nil {
		return release{}, fmt.Errorf("fetch latest release: HTTP client is nil")
	}
	latestEndpoint, err := parsePublicHTTPURL(latestURL, "latest release URL")
	if err != nil {
		return release{}, err
	}

	reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, latestURL, nil)
	if err != nil {
		return release{}, fmt.Errorf("create latest release request: %w", err)
	}
	req.Header.Set("User-Agent", fmt.Sprintf("%s/%s", binaryName, buildinfo.Current()))

	redirectClient := *client
	redirectClient.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	}

	res, err := redirectClient.Do(req)
	if err != nil {
		requestErr := fmt.Errorf("fetch latest release: %w", err)
		if contextErr := reqCtx.Err(); contextErr != nil {
			return release{}, errors.Join(requestErr, contextErr)
		}
		return release{}, requestErr
	}
	defer res.Body.Close()

	if res.StatusCode < http.StatusMultipleChoices || res.StatusCode >= http.StatusBadRequest {
		body, _ := io.ReadAll(io.LimitReader(res.Body, 4*1024))
		return release{}, fmt.Errorf("failed to fetch latest release redirect: status=%d body=%s", res.StatusCode, strings.TrimSpace(string(body)))
	}

	latest, err := releaseFromLatestLocation(latestEndpoint, res.Header.Get("Location"))
	if err != nil {
		return release{}, fmt.Errorf("parse latest release redirect: %w", err)
	}

	return latest, nil
}

func releaseFromLatestLocation(latestEndpoint *url.URL, location string) (release, error) {
	if location == "" {
		return release{}, fmt.Errorf("latest release redirect location is empty")
	}

	redirectURL, err := parsePublicHTTPURL(location, "latest release redirect location")
	if err != nil {
		return release{}, err
	}

	tagBase := latestEndpoint.ResolveReference(&url.URL{Path: "tag/"})
	escapedTagName, ok := strings.CutPrefix(redirectURL.EscapedPath(), tagBase.EscapedPath())
	if !ok || redirectURL.Scheme != tagBase.Scheme || !strings.EqualFold(redirectURL.Host, tagBase.Host) {
		return release{}, fmt.Errorf("latest release redirect must be under %s", tagBase)
	}

	if escapedTagName == "" {
		return release{}, fmt.Errorf("latest release tag is empty")
	}
	if strings.Contains(escapedTagName, "/") {
		return release{}, fmt.Errorf("latest release tag must be one escaped path segment: %s", location)
	}
	tagName, err := url.PathUnescape(escapedTagName)
	if err != nil {
		return release{}, fmt.Errorf("unescape latest release tag: %w", err)
	}
	for segment := range strings.SplitSeq(tagName, "/") {
		if segment == "." || segment == ".." {
			return release{}, fmt.Errorf("latest release tag contains a dot path segment")
		}
	}

	downloadURL := latestEndpoint.ResolveReference(&url.URL{
		Path:    "download/" + tagName,
		RawPath: "download/" + url.PathEscape(tagName),
	})

	return release{TagName: tagName, DownloadBaseURL: downloadURL.String()}, nil
}

func parsePublicHTTPURL(rawURL, description string) (*url.URL, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", description, err)
	}
	if !parsed.IsAbs() || (!strings.EqualFold(parsed.Scheme, "http") && !strings.EqualFold(parsed.Scheme, "https")) {
		return nil, fmt.Errorf("%s must be an absolute HTTP(S) URL", description)
	}
	if parsed.Host == "" || parsed.Hostname() == "" {
		return nil, fmt.Errorf("%s must include a host", description)
	}
	if parsed.User != nil {
		return nil, fmt.Errorf("%s must not contain userinfo", description)
	}
	return parsed, nil
}

func (r release) assetURL(assetName string) (string, error) {
	if r.DownloadBaseURL != "" {
		return strings.TrimRight(r.DownloadBaseURL, "/") + "/" + url.PathEscape(assetName), nil
	}

	return "", fmt.Errorf("release asset not found: %s", assetName)
}

func downloadFile(ctx context.Context, client *http.Client, assetURL, destPath string, maxBytes int64) error {
	f, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create downloaded release asset %q: %w", destPath, err)
	}
	downloadErr := downloadAsset(ctx, client, assetURL, f, maxBytes)
	if err := errors.Join(downloadErr, f.Close()); err != nil {
		_ = os.Remove(destPath)
		return err
	}
	return nil
}

func downloadAsset(ctx context.Context, client *http.Client, assetURL string, dest io.Writer, maxBytes int64) error {
	if client == nil {
		return fmt.Errorf("download release asset: HTTP client is nil")
	}
	if _, err := parsePublicHTTPURL(assetURL, "release asset URL"); err != nil {
		return err
	}

	reqCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, assetURL, nil)
	if err != nil {
		return fmt.Errorf("create release asset request: %w", err)
	}
	// Count the response bytes before any transparent HTTP decompression.
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("User-Agent", fmt.Sprintf("%s/%s", binaryName, buildinfo.Current()))

	res, err := client.Do(req)
	if err != nil {
		downloadErr := fmt.Errorf("download release asset: %w", err)
		if contextErr := reqCtx.Err(); contextErr != nil {
			return errors.Join(downloadErr, contextErr)
		}
		return downloadErr
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(res.Body, min(maxBytes, 4*1024)))
		return fmt.Errorf("failed to download release asset: status=%d body=%s", res.StatusCode, strings.TrimSpace(string(body)))
	}
	if res.ContentLength > maxBytes {
		return fmt.Errorf("content length %d exceeds %d-byte limit", res.ContentLength, maxBytes)
	}
	return copyLimited(dest, contextReader{reqCtx, res.Body}, maxBytes)
}

func extractBinaryFromArchive(ctx context.Context, archivePath, destPath string, maxBytes int64) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gzr.Close()

	tr := tar.NewReader(contextReader{ctx, gzr})
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}

		if header.Typeflag != tar.TypeReg {
			continue
		}
		if filepath.Base(header.Name) != binaryName {
			continue
		}
		if header.Size > maxBytes {
			return fmt.Errorf("candidate size %d exceeds %d-byte limit", header.Size, maxBytes)
		}

		out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			return err
		}

		copyErr := copyLimited(out, tr, maxBytes)
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}

		return nil
	}

	return fmt.Errorf("binary not found in archive: %s", binaryName)
}

func normalizeVersion(v string) string {
	return strings.TrimPrefix(strings.TrimSpace(v), "v")
}

func compareUpdateVersions(current, latest string) (int, error) {
	release := "v" + latest
	if !semver.IsValid(release) {
		return 0, fmt.Errorf("invalid release version %q, expected a semantic version", latest)
	}
	if current == "dev" {
		return -1, nil
	}
	installed := "v" + current
	if !semver.IsValid(installed) {
		return 0, fmt.Errorf("unrecognized installed version %q, expected a semantic version or dev", current)
	}
	return semver.Compare(installed, release), nil
}

func currentVersion(ctx context.Context, exePath string) (string, error) {
	version, err := installedVersion(ctx, exePath)
	if errors.Is(err, os.ErrNotExist) && ctx.Err() == nil {
		// With no installation to inspect, report the running binary's version.
		if _, statErr := os.Lstat(exePath); errors.Is(statErr, os.ErrNotExist) {
			return normalizeVersion(buildinfo.Current()), nil
		}
	}
	return version, err
}

func installedVersion(ctx context.Context, exePath string) (string, error) {
	version, probeErr := readBinaryVersion(ctx, exePath)
	if probeErr == nil || errors.Is(probeErr, context.Canceled) || errors.Is(probeErr, context.DeadlineExceeded) {
		return version, probeErr
	}

	// Releases predating the version command can still be identified by the
	// main module stamped by go install module@version.
	const modulePath = "github.com/wim-web/tnnl"
	info, err := gobuildinfo.ReadFile(exePath)
	if err != nil {
		return "", errors.Join(probeErr, fmt.Errorf("read installed Go build info: %w", err))
	}
	if info.Path != modulePath || info.Main.Path != modulePath || info.Main.Replace != nil || !semver.IsValid(info.Main.Version) {
		return "", fmt.Errorf("%w (no installed %s module version)", probeErr, modulePath)
	}
	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" {
			return "", fmt.Errorf("%w (installed version was stamped from a local checkout)", probeErr)
		}
	}
	return normalizeVersion(info.Main.Version), nil
}

func readBinaryVersion(ctx context.Context, exePath string) (string, error) {
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	probe := exec.CommandContext(probeCtx, exePath, "version")
	probe.WaitDelay = candidateVersionWaitDelay
	output, err := probe.Output()
	if err != nil {
		probeErr := fmt.Errorf("run installed binary version: %w", err)
		if contextErr := probeCtx.Err(); contextErr != nil {
			return "", errors.Join(probeErr, contextErr)
		}
		return "", probeErr
	}

	version := normalizeVersion(string(output))
	if version == "" {
		return "", fmt.Errorf("version output is empty")
	}

	return version, nil
}

func resolveTargetExecutablePath() (string, error) {
	exePath, err := os.Executable()
	if err != nil {
		return "", err
	}
	self, err := canonicalExecutablePath(exePath)
	if err != nil {
		return "", fmt.Errorf("resolve running executable %q: %w", exePath, err)
	}
	if !isGoRunExecutable(self) {
		return self, nil
	}

	entry, err := exec.LookPath(binaryName)
	if err != nil {
		return "", fmt.Errorf("go run executable %q requires an installed %s on PATH: %w", self, binaryName, err)
	}
	target, err := canonicalExecutablePath(entry)
	if err != nil {
		return "", fmt.Errorf("go run executable %q: resolve PATH entry %q: %w", self, entry, err)
	}
	if isGoRunExecutable(target) {
		return "", fmt.Errorf("go run executable %q requires an installed %s on PATH, but %q resolves to Go build output %q", self, binaryName, entry, target)
	}
	return target, nil
}

func canonicalExecutablePath(path string) (string, error) {
	if !filepath.IsAbs(path) {
		absolute, err := filepath.Abs(path)
		if err != nil {
			return "", err
		}
		path = absolute
	}
	return filepath.EvalSymlinks(path)
}

// go run can launch a freshly linked executable from its work directory or
// reuse one from the build cache. Both roots are configurable.
var (
	goRunWorkDir    = regexp.MustCompile(`/go-build[0-9]+/b[0-9]{3,}/exe$`)
	goRunCacheEntry = regexp.MustCompile(`^[0-9a-f]{64}-d$`)
)

func isGoRunExecutable(exePath string) bool {
	dir := filepath.Dir(exePath)
	if goRunWorkDir.MatchString(filepath.ToSlash(dir)) {
		return true
	}
	entry := filepath.Base(dir)
	shard := filepath.Base(filepath.Dir(dir))
	return goRunCacheEntry.MatchString(entry) && shard == entry[:2]
}
