package update

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

const testGitHubReleasesURL = "https://github.com/wim-web/tnnl/releases/"

func TestProductionReleaseDiscoveryRejectsUnexpectedTagLocations(t *testing.T) {
	for _, tc := range []struct{ name, location string }{
		{"plain HTTP", "http://github.com/wim-web/tnnl/releases/tag/v1.2.3"},
		{"CDN host", "https://release-assets.githubusercontent.com/wim-web/tnnl/releases/tag/v1.2.3"},
		{"alternate port", "https://github.com:8443/wim-web/tnnl/releases/tag/v1.2.3"},
		{"different owner", "https://github.com/example/tnnl/releases/tag/v1.2.3"},
		{"different repository", "https://github.com/wim-web/example/releases/tag/v1.2.3"},
		{"nested path", "https://github.com/wim-web/tnnl/docs/releases/tag/v1.2.3"},
		{"dot segment in tag", testGitHubReleasesURL + "tag/preview%2F.%2Fv1"},
		{"parent segment in tag", testGitHubReleasesURL + "tag/.."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.URL.String() != testGitHubReleasesURL+"latest" {
					t.Fatalf("unexpected discovery request to %s", req.URL)
				}
				w := httptest.NewRecorder()
				http.Redirect(w, req, tc.location, http.StatusFound)
				return w.Result(), nil
			})}
			if _, err := fetchLatestRelease(t.Context(), client, productionUpdater().latestURL); err == nil {
				t.Fatalf("discovery accepted tag URL %q", tc.location)
			}
		})
	}
}

func TestProductionUpdaterInstallsReleaseFromGitHubCDN(t *testing.T) {
	const cdn = "https://release-assets.githubusercontent.com/fixture/"
	const downloads = testGitHubReleasesURL + "download/" + testReleaseTag + "/"
	current := filepath.Join(t.TempDir(), binaryName)
	if err := os.WriteFile(current, versionScript("1.0.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	candidate := versionScript("1.2.3")
	archive := archiveWithBinary(t, candidate)
	manifest := checksumManifest(testAssetName, archive)
	var servedArchive, servedManifest bool

	u := productionUpdater()
	u.goos, u.goarch = "testos", "testarch"
	u.executablePath = func() (string, error) { return current, nil }
	u.client = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		switch req.URL.String() {
		case testGitHubReleasesURL + "latest":
			http.Redirect(w, req, testGitHubReleasesURL+"tag/"+testReleaseTag, http.StatusFound)
		case downloads + testAssetName:
			http.Redirect(w, req, cdn+"archive", http.StatusFound)
		case downloads + "checksums.txt":
			http.Redirect(w, req, cdn+"manifest", http.StatusFound)
		case cdn + "archive":
			servedArchive = true
			_, _ = w.Write(archive)
		case cdn + "manifest":
			servedManifest = true
			_, _ = w.Write(manifest)
		default:
			t.Fatalf("unexpected update request to %s", req.URL)
		}
		return w.Result(), nil
	})}

	if err := u.run(t.Context(), io.Discard); err != nil {
		t.Fatal(err)
	}
	if !servedArchive || !servedManifest {
		t.Fatalf("CDN served archive = %t, manifest = %t, want both", servedArchive, servedManifest)
	}
	installed, err := os.ReadFile(current)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(installed, candidate) {
		t.Fatal("installed executable differs from the CDN fixture")
	}
}
