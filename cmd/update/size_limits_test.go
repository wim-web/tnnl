package update

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestUpdateSizeLimits(t *testing.T) {
	current := versionScript("1.0.0")
	candidate := []byte("#!/bin/sh\nprintf ran > \"$TNNL_UPDATE_PROBE\"\nprintf '1.2.3\\n'\n")
	archive := archiveWithBinary(t, candidate)
	manifest := checksumManifest(testAssetName, archive)
	archiveBytes := int64(len(archive))
	manifestBytes := int64(len(manifest))
	candidateBytes := int64(len(candidate))

	for _, tt := range []struct {
		name      string
		limits    updateLimits
		wantStage string
	}{
		{"production limits", productionUpdater().limits, ""},
		{"exact limits", updateLimits{archiveBytes, manifestBytes, candidateBytes}, ""},
		{"archive one byte over", updateLimits{archiveBytes - 1, manifestBytes, candidateBytes}, "download release archive"},
		{"manifest one byte over", updateLimits{archiveBytes, manifestBytes - 1, candidateBytes}, "download checksum manifest"},
		{"candidate one byte over", updateLimits{archiveBytes, manifestBytes, candidateBytes - 1}, "extract candidate executable"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			currentPath := filepath.Join(dir, binaryName)
			if err := os.WriteFile(currentPath, current, 0o755); err != nil {
				t.Fatal(err)
			}
			before := snapshotReplacementFile(t, currentPath)
			probePath := filepath.Join(t.TempDir(), "ran")
			t.Setenv("TNNL_UPDATE_PROBE", probePath)
			u := updater{
				client:         sizeTestReleaseClient(archive, manifest),
				latestURL:      "https://example.test/releases/latest",
				goos:           "testos",
				goarch:         "testarch",
				executablePath: func() (string, error) { return currentPath, nil },
				limits:         tt.limits,
			}
			command := newUpdateCommand(u.run)
			command.SetArgs([]string{})
			command.SetOut(io.Discard)
			command.SetErr(io.Discard)
			err := command.ExecuteContext(t.Context())
			after := snapshotReplacementFile(t, currentPath)

			wantInstalled := current
			if tt.wantStage == "" {
				if err != nil {
					t.Fatalf("update failed: %v", err)
				}
				if got, err := os.ReadFile(probePath); err != nil || string(got) != "ran" {
					t.Fatalf("candidate probe marker = %q, %v", got, err)
				}
				wantInstalled = candidate
			} else {
				if err == nil || !strings.Contains(err.Error(), tt.wantStage) || !strings.Contains(err.Error(), "limit") {
					t.Errorf("update error = %v, want size limit error during %s", err, tt.wantStage)
				}
				if _, err := os.Stat(probePath); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("candidate probe marker stat = %v, want absent", err)
				}
				if !os.SameFile(before.info, after.info) || before.info.Mode() != after.info.Mode() {
					t.Error("update replaced the installed file or changed its mode")
				}
			}
			if !bytes.Equal(after.content, wantInstalled) {
				t.Errorf("installed executable = %q, want %q", after.content, wantInstalled)
			}
			wantNames := []string{binaryName}
			if tt.wantStage == "" {
				wantNames = []string{".tnnl.update.lock", binaryName}
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, entry := range entries {
				names = append(names, entry.Name())
			}
			if !slices.Equal(names, wantNames) {
				t.Errorf("executable directory after update = %v, want %v", names, wantNames)
			}
		})
	}
}

func TestDownloadAssetStopsAtSizeLimit(t *testing.T) {
	const content = "small release asset"
	const limit = 4
	for _, tt := range []struct {
		name          string
		contentLength int64
		maxRead       int
	}{
		{"unknown length", -1, limit + 1},
		{"understated length", 1, limit + 1},
		{"declared over limit", int64(len(content)), 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			body := strings.NewReader(content)
			client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if got := req.Header.Get("Accept-Encoding"); got != "identity" {
					t.Errorf("Accept-Encoding = %q, want identity", got)
				}
				return &http.Response{
					StatusCode:    http.StatusOK,
					ContentLength: tt.contentLength,
					Body:          io.NopCloser(body),
				}, nil
			})}
			var dst bytes.Buffer
			err := downloadAsset(t.Context(), client, "https://example.test/asset", &dst, limit)
			if err == nil || !strings.Contains(err.Error(), "4-byte limit") {
				t.Fatalf("download error = %v, want 4-byte limit", err)
			}
			if read := len(content) - body.Len(); read > tt.maxRead || dst.Len() > limit {
				t.Errorf("read %d and stored %d bytes, limits are %d and %d", read, dst.Len(), tt.maxRead, limit)
			}
		})
	}
}

func TestExtractCandidateHonorsCancellation(t *testing.T) {
	dir := t.TempDir()
	archivePath := filepath.Join(dir, testAssetName)
	candidatePath := filepath.Join(dir, binaryName)
	candidate := versionScript("1.2.3")
	if err := os.WriteFile(archivePath, archiveWithBinary(t, candidate), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := extractBinaryFromArchive(ctx, archivePath, candidatePath, int64(len(candidate)))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("extract error = %v, want context.Canceled", err)
	}
	if _, err := os.Stat(candidatePath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("candidate stat = %v, want absent", err)
	}
}

func sizeTestReleaseClient(archive, manifest []byte) *http.Client {
	return &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		var body []byte
		switch req.URL.Path {
		case "/releases/latest":
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     http.Header{"Location": {"https://example.test/releases/tag/" + testReleaseTag}},
				Body:       http.NoBody,
			}, nil
		case "/releases/download/" + testReleaseTag + "/" + testAssetName:
			body = archive
		case "/releases/download/" + testReleaseTag + "/checksums.txt":
			body = manifest
		default:
			return nil, fmt.Errorf("unexpected release request %s", req.URL.Path)
		}
		return &http.Response{
			StatusCode:    http.StatusOK,
			ContentLength: -1,
			Body:          io.NopCloser(bytes.NewReader(body)),
		}, nil
	})}
}
