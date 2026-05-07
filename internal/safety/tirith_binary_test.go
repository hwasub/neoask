package safety

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sheeki03/neoask/internal/paths"
	"github.com/sheeki03/neoask/internal/platform"
	"github.com/stretchr/testify/require"
)

// stubHTTP is an HTTPClient that returns canned responses keyed by URL.
type stubHTTP struct {
	responses map[string]stubHTTPResponse
}

type stubHTTPResponse struct {
	status int
	body   []byte
}

func (s *stubHTTP) Do(req *http.Request) (*http.Response, error) {
	resp, ok := s.responses[req.URL.String()]
	if !ok {
		return nil, fmt.Errorf("stubHTTP: no response for %s", req.URL)
	}
	return &http.Response{
		StatusCode: resp.status,
		Body:       io.NopCloser(bytes.NewReader(resp.body)),
		Header:     make(http.Header),
		Request:    req,
	}, nil
}

func makeTarGz(t *testing.T, name string, content []byte) []byte {
	t.Helper()
	var gzBuf bytes.Buffer
	gz := gzip.NewWriter(&gzBuf)
	tw := tar.NewWriter(gz)
	hdr := &tar.Header{
		Name:     name,
		Mode:     0o755,
		Size:     int64(len(content)),
		Typeflag: tar.TypeReg,
	}
	require.NoError(t, tw.WriteHeader(hdr))
	_, err := tw.Write(content)
	require.NoError(t, err)
	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())
	return gzBuf.Bytes()
}

func makeZip(t *testing.T, name string, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(name)
	require.NoError(t, err)
	_, err = w.Write(content)
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

// quickExec returns ExitCode=0 for `--version`, allowing the install path to
// pass its smoke test without invoking a real binary.
type quickExec struct{ exitCode int }

func (q quickExec) Run(_ context.Context, _ string, _ []string) (TirithProcessResult, error) {
	c := q.exitCode
	return TirithProcessResult{ExitCode: &c}, nil
}

// failingExec returns a non-zero exit; smoke test must fail and rollback.
type failingExec struct{}

func (failingExec) Run(_ context.Context, _ string, _ []string) (TirithProcessResult, error) {
	c := 1
	return TirithProcessResult{ExitCode: &c}, nil
}

func tempPaths(t *testing.T) paths.Paths {
	t.Helper()
	dir := t.TempDir()
	binDir := filepath.Join(dir, "bin")
	require.NoError(t, os.MkdirAll(binDir, 0o755))
	return paths.Paths{
		ConfigDir:          filepath.Join(dir, "config"),
		ConfigFile:         filepath.Join(dir, "config", "config.json"),
		DataDir:            dir,
		HistoryFile:        filepath.Join(dir, "history.jsonl"),
		TirithBinDir:       binDir,
		TirithPath:         filepath.Join(binDir, "tirith"),
		TirithMetadataFile: filepath.Join(dir, "tirith", "metadata.json"),
	}
}

func validRelease(t *testing.T, assetName, downloadURL, checksumsURL string) []byte {
	t.Helper()
	rel := gitHubRelease{
		TagName: "v1.2.3",
		Assets: []gitHubReleaseAsset{
			{Name: assetName, DownloadURL: downloadURL},
			{Name: "checksums.txt", DownloadURL: checksumsURL},
		},
	}
	body, err := json.Marshal(rel)
	require.NoError(t, err)
	return body
}

func TestInstall_B1_NonHTTPSAssertedAtConstants(t *testing.T) {
	// The TirithLatestReleaseURL constant must be HTTPS; the assertion in
	// installOrUpdate runs unconditionally on those URLs at start.
	require.NotPanics(t, func() {
		require.NoError(t, assertHTTPS(TirithLatestReleaseURL))
	})

	err := assertHTTPS("http://evil.example.com/tirith")
	require.Error(t, err)
}

func TestInstall_B1_RefusesNonHTTPSAssetURL(t *testing.T) {
	// Force a release whose asset has http:// URL — the install path must
	// refuse it via assertHTTPS.
	p := tempPaths(t)
	httpClient := &stubHTTP{responses: map[string]stubHTTPResponse{
		tirithLatestReleaseAPI: {
			status: 200,
			body:   validRelease(t, "tirith-x86_64-unknown-linux-gnu.tar.gz", "http://evil/asset", "https://example.com/checksums.txt"),
		},
	}}
	_, err := installOrUpdate("install", TirithInstallOptions{
		HTTP:     httpClient,
		Exec:     quickExec{},
		Paths:    &p,
		Platform: platform.OSLinux,
		Arch:     platform.ArchX64,
		Now:      time.Now,
	})
	require.Error(t, err)
}

func TestInstall_B2_MissingChecksumEntry(t *testing.T) {
	p := tempPaths(t)
	assetName := "tirith-x86_64-unknown-linux-gnu.tar.gz"
	binary := []byte("#!/bin/sh\necho stub\n")
	archive := makeTarGz(t, "tirith", binary)
	checksums := "0000000000000000000000000000000000000000000000000000000000000000  some-other-asset.tar.gz\n"

	httpClient := &stubHTTP{responses: map[string]stubHTTPResponse{
		tirithLatestReleaseAPI:                     {status: 200, body: validRelease(t, assetName, "https://example.com/asset", "https://example.com/checksums.txt")},
		"https://example.com/asset":                {status: 200, body: archive},
		"https://example.com/checksums.txt":        {status: 200, body: []byte(checksums)},
	}}
	_, err := installOrUpdate("install", TirithInstallOptions{
		HTTP:     httpClient,
		Exec:     quickExec{},
		Paths:    &p,
		Platform: platform.OSLinux,
		Arch:     platform.ArchX64,
		Now:      time.Now,
	})
	require.Error(t, err)
	require.NoFileExists(t, p.TirithPath)
}

func TestInstall_B3_BadSHA256NoFileWritten(t *testing.T) {
	p := tempPaths(t)
	assetName := "tirith-x86_64-unknown-linux-gnu.tar.gz"
	binary := []byte("#!/bin/sh\necho stub\n")
	archive := makeTarGz(t, "tirith", binary)
	wrong := "0000000000000000000000000000000000000000000000000000000000000000"
	checksums := wrong + "  " + assetName + "\n"

	httpClient := &stubHTTP{responses: map[string]stubHTTPResponse{
		tirithLatestReleaseAPI:                     {status: 200, body: validRelease(t, assetName, "https://example.com/asset", "https://example.com/checksums.txt")},
		"https://example.com/asset":                {status: 200, body: archive},
		"https://example.com/checksums.txt":        {status: 200, body: []byte(checksums)},
	}}
	_, err := installOrUpdate("install", TirithInstallOptions{
		HTTP:     httpClient,
		Exec:     quickExec{},
		Paths:    &p,
		Platform: platform.OSLinux,
		Arch:     platform.ArchX64,
		Now:      time.Now,
	})
	require.Error(t, err)
	require.NoFileExists(t, p.TirithPath)
}

func TestInstall_B4_TarGzExtraction(t *testing.T) {
	p := tempPaths(t)
	assetName := "tirith-x86_64-unknown-linux-gnu.tar.gz"
	binary := []byte("#!/bin/sh\necho stub\n")
	archive := makeTarGz(t, "tirith", binary)
	correctSHA := Sha256Hex(archive)
	checksums := correctSHA + "  " + assetName + "\n"

	httpClient := &stubHTTP{responses: map[string]stubHTTPResponse{
		tirithLatestReleaseAPI:                     {status: 200, body: validRelease(t, assetName, "https://example.com/asset", "https://example.com/checksums.txt")},
		"https://example.com/asset":                {status: 200, body: archive},
		"https://example.com/checksums.txt":        {status: 200, body: []byte(checksums)},
	}}
	res, err := installOrUpdate("install", TirithInstallOptions{
		HTTP:     httpClient,
		Exec:     quickExec{},
		Paths:    &p,
		Platform: platform.OSLinux,
		Arch:     platform.ArchX64,
		Now:      time.Now,
	})
	require.NoError(t, err)
	require.FileExists(t, p.TirithPath)
	require.Equal(t, "1.2.3", res.Version)
	require.Equal(t, correctSHA, res.SHA256)
	require.Equal(t, assetName, res.AssetName)

	got, err := os.ReadFile(p.TirithPath)
	require.NoError(t, err)
	require.Equal(t, binary, got)

	// Metadata file written.
	require.FileExists(t, p.TirithMetadataFile)
}

func TestInstall_B5_ZipExtractionWindows(t *testing.T) {
	p := tempPaths(t)
	assetName := "tirith-x86_64-pc-windows-msvc.zip"
	binary := []byte("MZstub-windows-binary")
	archive := makeZip(t, "tirith.exe", binary)
	correctSHA := Sha256Hex(archive)
	checksums := correctSHA + "  " + assetName + "\n"

	httpClient := &stubHTTP{responses: map[string]stubHTTPResponse{
		tirithLatestReleaseAPI:                     {status: 200, body: validRelease(t, assetName, "https://example.com/asset", "https://example.com/checksums.txt")},
		"https://example.com/asset":                {status: 200, body: archive},
		"https://example.com/checksums.txt":        {status: 200, body: []byte(checksums)},
	}}
	_, err := installOrUpdate("install", TirithInstallOptions{
		HTTP:     httpClient,
		Exec:     quickExec{},
		Paths:    &p,
		Platform: platform.OSWindows,
		Arch:     platform.ArchX64,
		Now:      time.Now,
	})
	require.NoError(t, err)
	require.FileExists(t, p.TirithPath)
	got, err := os.ReadFile(p.TirithPath)
	require.NoError(t, err)
	require.Equal(t, binary, got)
}

func TestInstall_B6_SmokeFailRollsBack(t *testing.T) {
	p := tempPaths(t)
	// Pre-populate with an existing binary and run in update mode so we can
	// observe rollback.
	originalBytes := []byte("#!/bin/sh\necho original\n")
	require.NoError(t, os.WriteFile(p.TirithPath, originalBytes, 0o755))

	assetName := "tirith-x86_64-unknown-linux-gnu.tar.gz"
	binary := []byte("#!/bin/sh\necho stub\n")
	archive := makeTarGz(t, "tirith", binary)
	correctSHA := Sha256Hex(archive)
	checksums := correctSHA + "  " + assetName + "\n"

	httpClient := &stubHTTP{responses: map[string]stubHTTPResponse{
		tirithLatestReleaseAPI:                     {status: 200, body: validRelease(t, assetName, "https://example.com/asset", "https://example.com/checksums.txt")},
		"https://example.com/asset":                {status: 200, body: archive},
		"https://example.com/checksums.txt":        {status: 200, body: []byte(checksums)},
	}}

	_, err := installOrUpdate("update", TirithInstallOptions{
		HTTP:     httpClient,
		Exec:     failingExec{},
		Paths:    &p,
		Platform: platform.OSLinux,
		Arch:     platform.ArchX64,
		Now:      time.Now,
	})
	require.Error(t, err)

	got, err := os.ReadFile(p.TirithPath)
	require.NoError(t, err)
	require.Equal(t, originalBytes, got, "original binary should be restored")
}

func TestParseChecksum(t *testing.T) {
	text := "abcdef0000000000000000000000000000000000000000000000000000000000  tirith-foo.tar.gz\n" +
		"DEADBEEF00000000000000000000000000000000000000000000000000000000  *tirith-bar.zip\r\n"
	v, ok := parseChecksum(text, "tirith-foo.tar.gz")
	require.True(t, ok)
	require.Equal(t, "abcdef0000000000000000000000000000000000000000000000000000000000", v)
	v2, ok := parseChecksum(text, "tirith-bar.zip")
	require.True(t, ok)
	require.Equal(t, "deadbeef00000000000000000000000000000000000000000000000000000000", v2)
	_, ok = parseChecksum(text, "nope.tar.gz")
	require.False(t, ok)
}

func TestAssetNameForPlatform_AllSupported(t *testing.T) {
	tests := []struct {
		os   platform.OS
		arch platform.Arch
		want string
	}{
		{platform.OSDarwin, platform.ArchARM64, "tirith-aarch64-apple-darwin.tar.gz"},
		{platform.OSDarwin, platform.ArchX64, "tirith-x86_64-apple-darwin.tar.gz"},
		{platform.OSLinux, platform.ArchARM64, "tirith-aarch64-unknown-linux-gnu.tar.gz"},
		{platform.OSLinux, platform.ArchX64, "tirith-x86_64-unknown-linux-gnu.tar.gz"},
		{platform.OSWindows, platform.ArchX64, "tirith-x86_64-pc-windows-msvc.zip"},
	}
	for _, tc := range tests {
		got, err := assetNameForPlatform(tc.os, tc.arch)
		require.NoError(t, err)
		require.Equal(t, tc.want, got)
	}
	_, err := assetNameForPlatform(platform.OSWindows, platform.ArchARM64)
	require.Error(t, err)
}

func TestExtractFromTarGz_BinaryNotFound(t *testing.T) {
	archive := makeTarGz(t, "not-tirith", []byte("foo"))
	_, err := extractFromTarGz(archive, "tirith")
	require.Error(t, err)
}

func TestExtractFromZip_BinaryNotFound(t *testing.T) {
	archive := makeZip(t, "other.exe", []byte("foo"))
	_, err := extractFromZip(archive, "tirith.exe")
	require.Error(t, err)
}

// Sanity: the test helpers actually round-trip through the extractor.
func TestExtractRoundTrip(t *testing.T) {
	binary := []byte("hello")
	archive := makeTarGz(t, "tirith", binary)
	got, err := extractFromTarGz(archive, "tirith")
	require.NoError(t, err)
	require.Equal(t, binary, got)

	zarchive := makeZip(t, "tirith.exe", binary)
	got2, err := extractFromZip(zarchive, "tirith.exe")
	require.NoError(t, err)
	require.Equal(t, binary, got2)
}

// Quiet unused-import warnings if testing-trim happens.
var _ = errors.New
var _ = url.Parse
