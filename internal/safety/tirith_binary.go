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
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	apperrors "github.com/sheeki03/neoask/internal/errors"
	"github.com/sheeki03/neoask/internal/i18n"
	"github.com/sheeki03/neoask/internal/paths"
	"github.com/sheeki03/neoask/internal/platform"
)

// Public URLs and release source.
const (
	TirithReleaseSource     = "https://github.com/sheeki03/tirith"
	TirithLatestReleaseURL  = "https://github.com/sheeki03/tirith/releases/latest"
	tirithLatestReleaseAPI  = "https://api.github.com/repos/sheeki03/tirith/releases/latest"
	httpsScheme             = "https://"
)

// HTTPClient is satisfied by `*http.Client` and any test stub.
type HTTPClient interface {
	Do(req *http.Request) (*http.Response, error)
}

// TirithInstallOptions configures install / update.
type TirithInstallOptions struct {
	HTTP     HTTPClient
	Exec     Exec
	Paths    *paths.Paths
	Platform platform.OS
	Arch     platform.Arch
	Now      func() time.Time
	PID      int
}

// TirithInstallResult is returned on success.
type TirithInstallResult struct {
	Path      string
	Version   string
	SHA256    string
	AssetName string
	SourceURL string
}

// gitHubReleaseAsset / gitHubRelease are the validated wire shapes.
type gitHubReleaseAsset struct {
	Name        string `json:"name"`
	DownloadURL string `json:"browser_download_url"`
}

type gitHubRelease struct {
	TagName string               `json:"tag_name"`
	Assets  []gitHubReleaseAsset `json:"assets"`
}

// InstallTirithBinary downloads the latest tirith release, verifies the
// SHA-256 against the published checksums file, and atomically installs the
// binary into the local data dir.
func InstallTirithBinary(opts TirithInstallOptions) (TirithInstallResult, error) {
	return installOrUpdate("install", opts)
}

// UpdateTirithBinary is install with rollback semantics: an existing binary
// is renamed to `.rollback-<pid>-<ts>` first, the new one moved into place,
// the smoke test run, and on smoke failure the rollback restores the original.
func UpdateTirithBinary(opts TirithInstallOptions) (TirithInstallResult, error) {
	return installOrUpdate("update", opts)
}

func installOrUpdate(mode string, opts TirithInstallOptions) (TirithInstallResult, error) {
	if err := assertHTTPS(TirithLatestReleaseURL); err != nil {
		return TirithInstallResult{}, err
	}
	if err := assertHTTPS(tirithLatestReleaseAPI); err != nil {
		return TirithInstallResult{}, err
	}

	httpClient := opts.HTTP
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	pid := opts.PID
	if pid == 0 {
		pid = os.Getpid()
	}
	plat := opts.Platform
	if plat == "" {
		plat = platform.DetectOS()
	}
	arch := opts.Arch
	if arch == "" {
		arch = platform.DetectArch()
	}
	pathsRef := paths.Default()
	if opts.Paths != nil {
		pathsRef = *opts.Paths
	}
	exe := opts.Exec
	if exe == nil {
		exe = realExec{}
	}

	release, err := fetchRelease(httpClient, tirithLatestReleaseAPI)
	if err != nil {
		return TirithInstallResult{}, err
	}

	assetName, err := assetNameForPlatform(plat, arch)
	if err != nil {
		return TirithInstallResult{}, err
	}
	asset, err := findAsset(release, assetName)
	if err != nil {
		return TirithInstallResult{}, err
	}
	checksums, err := findAsset(release, "checksums.txt")
	if err != nil {
		return TirithInstallResult{}, err
	}
	if err := assertHTTPS(asset.DownloadURL); err != nil {
		return TirithInstallResult{}, err
	}
	if err := assertHTTPS(checksums.DownloadURL); err != nil {
		return TirithInstallResult{}, err
	}

	checksumText, err := fetchText(httpClient, checksums.DownloadURL)
	if err != nil {
		return TirithInstallResult{}, apperrors.Safety("safety.binary.fetch_checksum_failed", err.Error()).WithCause(err)
	}
	expectedSHA, ok := parseChecksum(checksumText, asset.Name)
	if !ok {
		return TirithInstallResult{}, apperrors.Safety(
			"safety.binary.checksum_unavailable",
			asset.Name, TirithLatestReleaseURL,
		)
	}

	archiveBytes, err := fetchBytes(httpClient, asset.DownloadURL)
	if err != nil {
		return TirithInstallResult{}, apperrors.Safety("safety.binary.fetch_binary_failed", err.Error()).WithCause(err)
	}
	if !VerifySha256(archiveBytes, expectedSHA) {
		return TirithInstallResult{}, apperrors.Safety("safety.binary.checksum_mismatch", asset.Name, expectedSHA)
	}

	binaryBytes, err := extractBinaryBytes(asset.Name, archiveBytes, plat)
	if err != nil {
		return TirithInstallResult{}, err
	}

	if err := writeBinaryWithSmoke(mode, pathsRef, binaryBytes, exe, pid, now); err != nil {
		return TirithInstallResult{}, err
	}

	version := strings.TrimPrefix(release.TagName, "v")
	if err := writeMetadata(pathsRef, map[string]string{
		"name":        "tirith",
		"version":     version,
		"license":     "AGPL-3.0-only",
		"source":      TirithReleaseSource,
		"sha256":      expectedSHA,
		"installedAt": now().UTC().Format(time.RFC3339Nano),
	}); err != nil {
		return TirithInstallResult{}, err
	}

	return TirithInstallResult{
		Path:      pathsRef.TirithPath,
		Version:   version,
		SHA256:    expectedSHA,
		AssetName: asset.Name,
		SourceURL: TirithLatestReleaseURL,
	}, nil
}

func assetNameForPlatform(plat platform.OS, arch platform.Arch) (string, error) {
	switch {
	case plat == platform.OSDarwin && arch == platform.ArchARM64:
		return "tirith-aarch64-apple-darwin.tar.gz", nil
	case plat == platform.OSDarwin && arch == platform.ArchX64:
		return "tirith-x86_64-apple-darwin.tar.gz", nil
	case plat == platform.OSLinux && arch == platform.ArchARM64:
		return "tirith-aarch64-unknown-linux-gnu.tar.gz", nil
	case plat == platform.OSLinux && arch == platform.ArchX64:
		return "tirith-x86_64-unknown-linux-gnu.tar.gz", nil
	case plat == platform.OSWindows && arch == platform.ArchX64:
		return "tirith-x86_64-pc-windows-msvc.zip", nil
	}
	return "", apperrors.Safety("safety.binary.unsupported_platform", string(plat), string(arch))
}

func findAsset(release gitHubRelease, name string) (gitHubReleaseAsset, error) {
	for _, asset := range release.Assets {
		if asset.Name == name {
			return asset, nil
		}
	}
	return gitHubReleaseAsset{}, apperrors.Safety("safety.binary.asset_missing", name, TirithLatestReleaseURL)
}

func fetchRelease(client HTTPClient, url string) (gitHubRelease, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return gitHubRelease{}, apperrors.Safety("safety.binary.fetch_metadata_failed", err.Error()).WithCause(err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return gitHubRelease{}, apperrors.Safety("safety.binary.fetch_metadata_failed", err.Error()).WithCause(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return gitHubRelease{}, apperrors.Safety("safety.binary.fetch_metadata_failed", fmt.Sprintf("HTTP %d", resp.StatusCode))
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return gitHubRelease{}, apperrors.Safety("safety.binary.fetch_metadata_failed", err.Error()).WithCause(err)
	}
	var release gitHubRelease
	if err := json.Unmarshal(body, &release); err != nil {
		return gitHubRelease{}, apperrors.Safety("safety.binary.metadata_schema_invalid", url, err.Error()).WithCause(err)
	}
	if strings.TrimSpace(release.TagName) == "" || len(release.Assets) == 0 {
		return gitHubRelease{}, apperrors.Safety("safety.binary.metadata_schema_invalid", url, "missing tag_name or empty assets")
	}
	for _, asset := range release.Assets {
		if strings.TrimSpace(asset.Name) == "" || strings.TrimSpace(asset.DownloadURL) == "" {
			return gitHubRelease{}, apperrors.Safety("safety.binary.metadata_schema_invalid", url, "asset missing name or download URL")
		}
	}
	return release, nil
}

func fetchText(client HTTPClient, url string) (string, error) {
	body, err := fetchBytes(client, url)
	if err != nil {
		return "", err
	}
	return string(body), nil
}

func fetchBytes(client HTTPClient, url string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

var checksumLineRE = regexp.MustCompile(`(?i)^([a-f0-9]{64})\s+\*?(.+)$`)

func parseChecksum(text, assetName string) (string, bool) {
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(strings.TrimRight(line, "\r"))
		m := checksumLineRE.FindStringSubmatch(trimmed)
		if m == nil {
			continue
		}
		if m[2] == assetName {
			return strings.ToLower(m[1]), true
		}
	}
	return "", false
}

func extractBinaryBytes(assetName string, archiveBytes []byte, plat platform.OS) ([]byte, error) {
	if strings.HasSuffix(assetName, ".tar.gz") {
		return extractFromTarGz(archiveBytes, "tirith")
	}
	if strings.HasSuffix(assetName, ".zip") {
		binaryName := "tirith"
		if plat == platform.OSWindows {
			binaryName = "tirith.exe"
		}
		return extractFromZip(archiveBytes, binaryName)
	}
	return archiveBytes, nil
}

func extractFromTarGz(archiveBytes []byte, binaryName string) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archiveBytes))
	if err != nil {
		return nil, apperrors.Safety("safety.binary.tar_invalid_size", err.Error()).WithCause(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, apperrors.Safety("safety.binary.tar_invalid_size", err.Error()).WithCause(err)
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			continue
		}
		if path.Base(hdr.Name) != binaryName {
			continue
		}
		buf := &bytes.Buffer{}
		if _, err := io.Copy(buf, tr); err != nil {
			return nil, apperrors.Safety("safety.binary.tar_invalid_size", err.Error()).WithCause(err)
		}
		return buf.Bytes(), nil
	}
	return nil, apperrors.Safety("safety.binary.tar_binary_not_found", binaryName)
}

func extractFromZip(archiveBytes []byte, binaryName string) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
	if err != nil {
		return nil, apperrors.Safety("safety.binary.tar_invalid_size", err.Error()).WithCause(err)
	}
	for _, f := range zr.File {
		base := path.Base(filepath.ToSlash(f.Name))
		if base != binaryName {
			continue
		}
		switch f.Method {
		case zip.Store, zip.Deflate:
			rc, err := f.Open()
			if err != nil {
				return nil, apperrors.Safety("safety.binary.zip_unsupported_method", fmt.Sprintf("%d", f.Method)).WithCause(err)
			}
			defer rc.Close()
			buf := &bytes.Buffer{}
			if _, err := io.Copy(buf, rc); err != nil {
				return nil, err
			}
			return buf.Bytes(), nil
		default:
			return nil, apperrors.Safety("safety.binary.zip_unsupported_method", fmt.Sprintf("%d", f.Method))
		}
	}
	return nil, apperrors.Safety("safety.binary.zip_binary_not_found", binaryName)
}

func writeBinaryWithSmoke(mode string, p paths.Paths, binaryBytes []byte, ex Exec, pid int, now func() time.Time) error {
	if err := os.MkdirAll(p.TirithBinDir, 0o755); err != nil {
		return err
	}
	stamp := now().UnixMilli()
	tempPath := fmt.Sprintf("%s.tmp-%d-%d", p.TirithPath, pid, stamp)
	backupPath := fmt.Sprintf("%s.rollback-%d-%d", p.TirithPath, pid, stamp)
	backupCreated := false

	if err := os.WriteFile(tempPath, binaryBytes, 0o755); err != nil {
		return err
	}

	cleanup := func(restoreBackup bool) {
		_ = os.Remove(tempPath)
		_ = os.Remove(p.TirithPath)
		if restoreBackup && backupCreated {
			_ = os.Rename(backupPath, p.TirithPath)
		}
	}

	if mode == "update" {
		if _, err := os.Stat(p.TirithPath); err == nil {
			if err := os.Rename(p.TirithPath, backupPath); err != nil {
				_ = os.Remove(tempPath)
				return err
			}
			backupCreated = true
		}
	}

	if err := os.Rename(tempPath, p.TirithPath); err != nil {
		cleanup(true)
		return err
	}

	if err := smokeTest(p.TirithPath, ex); err != nil {
		cleanup(true)
		return err
	}

	if backupCreated {
		_ = os.Remove(backupPath)
	}
	return nil
}

func smokeTest(executable string, ex Exec) error {
	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()
	res, err := ex.Run(ctx, executable, []string{"--version"})
	if err != nil {
		return apperrors.Safety("safety.binary.smoke_failed").WithCause(err)
	}
	if res.TimedOut {
		return apperrors.Safety("safety.binary.smoke_failed")
	}
	if res.ExitCode == nil || *res.ExitCode != 0 {
		return apperrors.Safety("safety.binary.smoke_failed")
	}
	return nil
}

func writeMetadata(p paths.Paths, metadata map[string]string) error {
	if err := os.MkdirAll(filepath.Dir(p.TirithMetadataFile), 0o755); err != nil {
		return err
	}
	body, err := json.MarshalIndent(metadata, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')
	return os.WriteFile(p.TirithMetadataFile, body, 0o600)
}

func assertHTTPS(url string) error {
	if !strings.HasPrefix(url, httpsScheme) {
		return apperrors.Safety("safety.binary.non_https", url)
	}
	return nil
}

// keep i18n import used even when only error keys reference it indirectly
var _ = i18n.T
