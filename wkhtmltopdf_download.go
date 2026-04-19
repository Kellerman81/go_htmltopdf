package main

import (
	"archive/tar"
	"compress/bzip2"
	"compress/gzip"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/bodgit/sevenzip"
	"github.com/ulikunitz/xz"
)

// Each platform ships from a different release tag — the 0.12.6.1-3 release
// dropped Windows and macOS packages, so we pin each OS to the last release
// that actually includes it.
//
//	Windows : 0.12.6-1   msvc2015-win64.exe
//	macOS   : 0.12.6-2   macos-cocoa.pkg
//	Linux   : 0.12.6.1-3 jammy (Ubuntu 22.04) / bookworm (Debian 12) .deb
type wkhtmlPlatformRelease struct {
	version  string
	release  string
	cacheKey string // unique dir name so each platform binary is cached separately
	url      string
}

func wkhtmlPlatformInfo() (wkhtmlPlatformRelease, error) {
	const ghBase = "https://github.com/wkhtmltopdf/packaging/releases/download/"
	switch runtime.GOOS {
	case "windows":
		// Use the portable .7z archive — no installer, no UAC required.
		ver, rel := "0.12.6", "1"
		return wkhtmlPlatformRelease{
			version:  ver,
			release:  rel,
			cacheKey: ver + "-" + rel + "-windows",
			url:      ghBase + ver + "-" + rel + "/wkhtmltox-" + ver + "-" + rel + ".mxe-cross-win64.7z",
		}, nil
	case "darwin":
		ver, rel := "0.12.6", "2"
		return wkhtmlPlatformRelease{
			version:  ver,
			release:  rel,
			cacheKey: ver + "-" + rel + "-darwin",
			url:      ghBase + ver + "-" + rel + "/wkhtmltox-" + ver + "-" + rel + ".macos-cocoa.pkg",
		}, nil
	case "linux":
		ver, rel := "0.12.6.1", "3"
		arch := "amd64"
		distro := "jammy" // Ubuntu 22.04 — works on most modern Debian/Ubuntu
		if runtime.GOARCH == "arm64" {
			arch = "arm64"
			distro = "bookworm" // arm64 jammy not published; bookworm covers both
		}
		filename := fmt.Sprintf("wkhtmltox_%s-%s.%s_%s.deb", ver, rel, distro, arch)
		return wkhtmlPlatformRelease{
			version:  ver,
			release:  rel,
			cacheKey: ver + "-" + rel + "-linux-" + arch,
			url:      ghBase + ver + "-" + rel + "/" + filename,
		}, nil
	default:
		return wkhtmlPlatformRelease{}, fmt.Errorf(
			"auto-download not supported on %s; install wkhtmltopdf manually", runtime.GOOS)
	}
}

// downloadWkhtmltopdf ensures the wkhtmltopdf binary is available locally,
// downloading and installing it on first use. Returns the path to the binary.
func downloadWkhtmltopdf() (string, error) {
	pi, err := wkhtmlPlatformInfo()
	if err != nil {
		return "", err
	}

	cacheDir, err := wkhtmlCacheDir(pi.cacheKey)
	if err != nil {
		return "", fmt.Errorf("cannot create wkhtmltopdf cache dir: %w", err)
	}

	binPath := wkhtmlBinaryPath(cacheDir)
	if _, err := os.Stat(binPath); err == nil {
		log.Printf("Using cached wkhtmltopdf: %s", binPath)
		return binPath, nil
	}

	log.Printf("Downloading wkhtmltopdf %s-%s from %s ...", pi.version, pi.release, pi.url)
	// The temp file must carry the correct extension so the OS will execute it
	// (Windows requires .exe; macOS/Linux are extension-agnostic but we use the
	// real extension so extraction helpers can detect the archive format).
	ext := filepath.Ext(pi.url) // e.g. ".exe", ".deb", ".pkg"
	tmpFile, err := os.CreateTemp("", "wkhtmltopdf-download-*"+ext)
	if err != nil {
		return "", fmt.Errorf("cannot create temp file: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)

	if err := downloadFile(pi.url, tmpFile); err != nil {
		tmpFile.Close()
		return "", err
	}
	tmpFile.Close()

	log.Printf("Installing wkhtmltopdf to %s ...", cacheDir)
	switch runtime.GOOS {
	case "windows":
		err = extractWkhtmlWindows(tmpPath, cacheDir)
	case "linux":
		err = extractWkhtmlLinux(tmpPath, cacheDir)
	case "darwin":
		err = extractWkhtmlDarwin(tmpPath, cacheDir)
	default:
		err = fmt.Errorf("auto-download not supported on %s; install wkhtmltopdf manually", runtime.GOOS)
	}
	if err != nil {
		return "", err
	}

	if _, err := os.Stat(binPath); err != nil {
		return "", fmt.Errorf("wkhtmltopdf binary not found at %s after installation", binPath)
	}
	log.Printf("wkhtmltopdf ready: %s", binPath)
	return binPath, nil
}

// ─── paths ────────────────────────────────────────────────────────────────────

func wkhtmlCacheDir(cacheKey string) (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, "html-to-pdf", "wkhtmltopdf", cacheKey)
	return dir, os.MkdirAll(dir, 0755)
}

func wkhtmlBinaryPath(cacheDir string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(cacheDir, "bin", "wkhtmltopdf.exe")
	}
	return filepath.Join(cacheDir, "bin", "wkhtmltopdf")
}

// ─── download ─────────────────────────────────────────────────────────────────

func downloadFile(url string, dest *os.File) error {
	resp, err := http.Get(url) //nolint:gosec // URL is constructed from constants
	if err != nil {
		return fmt.Errorf("download failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download failed: HTTP %d for %s", resp.StatusCode, url)
	}

	// Log progress for large files.
	total := resp.ContentLength
	var written int64
	buf := make([]byte, 32*1024)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, writeErr := dest.Write(buf[:n]); writeErr != nil {
				return fmt.Errorf("download write failed: %w", writeErr)
			}
			written += int64(n)
			if total > 0 {
				log.Printf("  %.1f / %.1f MB", float64(written)/1e6, float64(total)/1e6)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return fmt.Errorf("download read failed: %w", readErr)
		}
	}
	return nil
}

// ─── Windows ──────────────────────────────────────────────────────────────────

// extractWkhtmlWindows extracts the portable .7z archive using pure Go —
// no installer, no UAC elevation required.
func extractWkhtmlWindows(archivePath, destDir string) error {
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return fmt.Errorf("cannot create dest dir: %w", err)
	}
	r, err := sevenzip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("cannot open .7z archive: %w", err)
	}
	defer r.Close()

	for _, f := range r.File {
		// The archive contains a top-level directory (e.g. wkhtmltox/).
		// We strip that first path component so files land directly in destDir.
		parts := strings.SplitN(filepath.ToSlash(f.Name), "/", 2)
		if len(parts) < 2 || parts[1] == "" {
			continue // skip the root directory entry itself
		}
		target := filepath.Join(destDir, filepath.FromSlash(parts[1]))

		if f.FileInfo().IsDir() {
			os.MkdirAll(target, 0755)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("cannot open archive entry %q: %w", f.Name, err)
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, f.Mode())
		if err != nil {
			rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		out.Close()
		rc.Close()
		if copyErr != nil {
			return fmt.Errorf("extracting %q: %w", f.Name, copyErr)
		}
	}
	return nil
}

// ─── Linux (.deb) ─────────────────────────────────────────────────────────────

// extractWkhtmlLinux extracts the wkhtmltopdf binary from a .deb package.
// It tries dpkg first, falls back to a pure-Go ar+tar extraction.
func extractWkhtmlLinux(debPath, destDir string) error {
	if dpkg, err := exec.LookPath("dpkg"); err == nil {
		out, err := exec.Command(dpkg, "-x", debPath, destDir).CombinedOutput()
		if err != nil {
			return fmt.Errorf("dpkg -x failed: %w\n%s", err, string(out))
		}
		// binary lands at destDir/usr/bin/wkhtmltopdf — move to expected location
		return relocateLinuxBinary(destDir)
	}
	// Pure-Go fallback: parse the .deb (ar) archive and extract data.tar.*
	if err := extractDebPureGo(debPath, destDir); err != nil {
		return err
	}
	return relocateLinuxBinary(destDir)
}

// relocateLinuxBinary moves usr/bin/wkhtmltopdf → bin/wkhtmltopdf inside destDir.
func relocateLinuxBinary(destDir string) error {
	src := filepath.Join(destDir, "usr", "bin", "wkhtmltopdf")
	dst := filepath.Join(destDir, "bin", "wkhtmltopdf")
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	if err := os.Rename(src, dst); err != nil {
		// os.Rename fails across devices — fall back to copy
		return copyFile(src, dst, 0755)
	}
	return os.Chmod(dst, 0755)
}

// extractDebPureGo parses the .deb ar-archive and extracts the data.tar.*
// payload into destDir without relying on dpkg or ar being installed.
func extractDebPureGo(debPath, destDir string) error {
	f, err := os.Open(debPath)
	if err != nil {
		return err
	}
	defer f.Close()

	// .deb is an ar(1) archive.  Magic header: "!<arch>\n"
	magic := make([]byte, 8)
	if _, err := io.ReadFull(f, magic); err != nil || string(magic) != "!<arch>\n" {
		return fmt.Errorf("not a valid ar archive (unexpected magic bytes)")
	}

	for {
		// Each ar entry has a 60-byte header.
		hdr := make([]byte, 60)
		if _, err := io.ReadFull(f, hdr); err == io.EOF || err == io.ErrUnexpectedEOF {
			break
		} else if err != nil {
			return fmt.Errorf("ar header read error: %w", err)
		}
		name := strings.TrimSpace(string(hdr[0:16]))
		sizeStr := strings.TrimSpace(string(hdr[48:58]))
		size, _ := strconv.ParseInt(sizeStr, 10, 64)

		_ = binary.BigEndian // imported for documentation purposes

		lr := io.LimitReader(f, size)
		if strings.HasPrefix(name, "data.tar") {
			if err := extractArTar(name, lr, destDir); err != nil {
				return fmt.Errorf("data.tar extraction failed: %w", err)
			}
			return nil
		}
		// Skip this entry (pad to even byte boundary).
		skip := size
		if size%2 != 0 {
			skip++
		}
		if _, err := io.CopyN(io.Discard, f, skip); err != nil {
			return err
		}
	}
	return fmt.Errorf("no data.tar.* found in .deb archive")
}

// extractArTar decompresses and untars data.tar.{gz,xz,bz2} into destDir.
func extractArTar(name string, r io.Reader, destDir string) error {
	var tr *tar.Reader
	switch {
	case strings.HasSuffix(name, ".gz"):
		gr, err := gzip.NewReader(r)
		if err != nil {
			return err
		}
		defer gr.Close()
		tr = tar.NewReader(gr)
	case strings.HasSuffix(name, ".xz"):
		xr, err := xz.NewReader(r)
		if err != nil {
			return err
		}
		tr = tar.NewReader(xr)
	case strings.HasSuffix(name, ".bz2"):
		tr = tar.NewReader(bzip2.NewReader(r))
	default:
		tr = tar.NewReader(r)
	}

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		// Clean the path (strip leading ./)
		target := filepath.Join(destDir, filepath.Clean("/"+hdr.Name))
		switch hdr.Typeflag {
		case tar.TypeDir:
			os.MkdirAll(target, 0755)
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(hdr.Mode))
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(out, tr)
			out.Close()
			if copyErr != nil {
				return copyErr
			}
		}
	}
	return nil
}

// ─── macOS (.pkg) ─────────────────────────────────────────────────────────────

// extractWkhtmlDarwin expands the .pkg and extracts the binary from the gzipped
// cpio payload using system tools (pkgutil, cpio) that ship with macOS.
func extractWkhtmlDarwin(pkgPath, destDir string) error {
	expandDir, err := os.MkdirTemp("", "wkhtmltopdf-pkg-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(expandDir)

	if out, err := exec.Command("pkgutil", "--expand", pkgPath, expandDir).CombinedOutput(); err != nil {
		return fmt.Errorf("pkgutil --expand failed: %w\n%s", err, string(out))
	}

	// Locate the Payload file (usually at <expand>/wkhtmltox.pkg/Payload)
	var payloadPath string
	_ = filepath.Walk(expandDir, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && filepath.Base(p) == "Payload" {
			payloadPath = p
		}
		return nil
	})
	if payloadPath == "" {
		return fmt.Errorf("Payload not found inside .pkg")
	}

	// Payload is a gzipped cpio archive.
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return err
	}
	// gunzip | cpio -id  (cpio ships with macOS)
	cmd := exec.Command("sh", "-c",
		fmt.Sprintf("gunzip -c %q | cpio -id", payloadPath))
	cmd.Dir = destDir
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("cpio extraction failed: %w\n%s", err, string(out))
	}

	return relocateDarwinBinary(destDir)
}

func relocateDarwinBinary(destDir string) error {
	// Binary lands at usr/local/bin/wkhtmltopdf after cpio extraction.
	src := filepath.Join(destDir, "usr", "local", "bin", "wkhtmltopdf")
	dst := filepath.Join(destDir, "bin", "wkhtmltopdf")
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	if err := os.Rename(src, dst); err != nil {
		return copyFile(src, dst, 0755)
	}
	return os.Chmod(dst, 0755)
}

// ─── helpers ─────────────────────────────────────────────────────────────────

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}
