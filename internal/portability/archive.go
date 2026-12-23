package portability

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func buildTarGz(opts BackupOptions, createdAt string) ([]byte, Manifest, error) {
	sources := resolveSources(opts)
	var tarBuf bytes.Buffer
	gzw := gzip.NewWriter(&tarBuf)
	tw := tar.NewWriter(gzw)

	manifest := Manifest{
		FormatVersion: FormatVersion,
		CreatedAt:     createdAt,
		Files:         make([]FileEntry, 0, len(AllowedBackupFiles)),
	}

	for _, name := range AllowedBackupFiles {
		srcPath, ok := sources[name]
		if !ok || srcPath == "" {
			continue
		}
		data, err := os.ReadFile(filepath.Clean(srcPath)) // #nosec G304 -- srcPath comes from host config or allowlisted AllowedBackupFiles
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, Manifest{}, fmt.Errorf("read %s: %w", name, err)
		}
		if int64(len(data)) > MaxFileBytes {
			return nil, Manifest{}, fmt.Errorf("file %s exceeds maximum allowed size (%d bytes)", name, MaxFileBytes)
		}
		sum := sha256.Sum256(data)
		manifest.Files = append(manifest.Files, FileEntry{
			Name:   name,
			Size:   int64(len(data)),
			SHA256: hex.EncodeToString(sum[:]),
		})
		if err := writeTarFile(tw, name, data); err != nil {
			return nil, Manifest{}, fmt.Errorf("archive %s: %w", name, err)
		}
	}

	if len(manifest.Files) == 0 {
		return nil, Manifest{}, errors.New("no backupable files found in base directory")
	}

	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		return nil, Manifest{}, fmt.Errorf("marshal manifest: %w", err)
	}
	if err := writeTarFile(tw, manifestEntryName, manifestBytes); err != nil {
		return nil, Manifest{}, fmt.Errorf("archive manifest: %w", err)
	}
	if err := tw.Close(); err != nil {
		return nil, Manifest{}, fmt.Errorf("close tar: %w", err)
	}
	if err := gzw.Close(); err != nil {
		return nil, Manifest{}, fmt.Errorf("close gzip: %w", err)
	}
	return tarBuf.Bytes(), manifest, nil
}

func resolveSources(opts BackupOptions) map[string]string {
	out := make(map[string]string, len(AllowedBackupFiles))
	if opts.BaseDir != "" {
		for _, name := range AllowedBackupFiles {
			out[name] = filepath.Join(opts.BaseDir, name)
		}
	}
	for k, v := range opts.Files {
		if isAllowedFile(k) && v != "" {
			out[k] = v
		}
	}
	return out
}

func canonicalAllowedFile(name string) (string, bool) {
	for _, a := range AllowedBackupFiles {
		if name == a {
			return a, true
		}
	}
	return "", false
}

func isAllowedFile(name string) bool {
	_, ok := canonicalAllowedFile(name)
	return ok
}

func writeTarFile(tw *tar.Writer, name string, data []byte) error {
	hdr := &tar.Header{
		Name: name,
		Mode: 0600,
		Size: int64(len(data)),
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	_, err := tw.Write(data)
	return err
}

func extractAndVerifyTarGz(data []byte) (map[string][]byte, Manifest, error) {
	gzr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, Manifest{}, fmt.Errorf("open gzip: %w", err)
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)
	rawFiles := make(map[string][]byte)
	var manifestBytes []byte

	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, Manifest{}, fmt.Errorf("read tar entry: %w", err)
		}
		name := hdr.Name
		if name == "" || strings.Contains(name, "..") || strings.ContainsAny(name, `/\`) {
			return nil, Manifest{}, fmt.Errorf("unsafe tar entry name rejected: %q", name)
		}
		if hdr.Typeflag != tar.TypeReg {
			return nil, Manifest{}, fmt.Errorf("unexpected non-regular tar entry rejected: %q", name)
		}
		if hdr.Size < 0 || hdr.Size > MaxFileBytes {
			return nil, Manifest{}, fmt.Errorf("tar entry %q exceeds size limit", name)
		}
		content, err := io.ReadAll(io.LimitReader(tr, MaxFileBytes+1))
		if err != nil {
			return nil, Manifest{}, fmt.Errorf("read tar content %q: %w", name, err)
		}
		if int64(len(content)) > MaxFileBytes {
			return nil, Manifest{}, fmt.Errorf("tar entry %q exceeded read limit", name)
		}
		if name == manifestEntryName {
			manifestBytes = content
			continue
		}
		canonName, ok := canonicalAllowedFile(name)
		if !ok {
			return nil, Manifest{}, fmt.Errorf("unexpected file %q in backup archive", name)
		}
		rawFiles[canonName] = content
	}

	if len(manifestBytes) == 0 {
		return nil, Manifest{}, errors.New("backup archive missing manifest.json")
	}
	var manifest Manifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return nil, Manifest{}, fmt.Errorf("parse manifest: %w", err)
	}
	if len(manifest.Files) == 0 {
		return nil, Manifest{}, errors.New("backup manifest contains no files")
	}

	verified := make(map[string][]byte, len(manifest.Files))
	for _, entry := range manifest.Files {
		canonName, ok := canonicalAllowedFile(entry.Name)
		if !ok {
			return nil, Manifest{}, fmt.Errorf("manifest references disallowed file %q", entry.Name)
		}
		content, ok := rawFiles[canonName]
		if !ok {
			return nil, Manifest{}, fmt.Errorf("manifest file %q missing from archive", canonName)
		}
		if int64(len(content)) != entry.Size {
			return nil, Manifest{}, fmt.Errorf("size mismatch for %q", canonName)
		}
		sum := sha256.Sum256(content)
		if hex.EncodeToString(sum[:]) != entry.SHA256 {
			return nil, Manifest{}, fmt.Errorf("sha256 checksum mismatch for %q", canonName)
		}
		verified[canonName] = content
	}
	return verified, manifest, nil
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	cleanPath := filepath.Clean(path)
	dir := filepath.Dir(cleanPath)
	base := filepath.Base(cleanPath)
	if base == "" || base == "." || base == ".." || strings.ContainsAny(base, `/\`) {
		return fmt.Errorf("unsafe destination filename: %q", base)
	}
	target := filepath.Join(dir, base)
	rel, err := filepath.Rel(dir, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("destination escapes parent directory: %q", target)
	}
	tmpPath := fmt.Sprintf("%s.tmp.%d", target, os.Getpid())
	if err := os.WriteFile(tmpPath, data, perm); err != nil { // #nosec G703 -- target confined to dir via filepath.Rel
		return err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}
