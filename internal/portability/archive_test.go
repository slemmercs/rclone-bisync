package portability

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func makeTestTarGz(t *testing.T, entries []struct {
	name     string
	typeflag byte
	body     []byte
}) []byte {
	t.Helper()
	var buf bytes.Buffer
	gzw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gzw)
	for _, e := range entries {
		tf := e.typeflag
		if tf == 0 {
			tf = tar.TypeReg
		}
		if err := tw.WriteHeader(&tar.Header{
			Name:     e.name,
			Mode:     0600,
			Size:     int64(len(e.body)),
			Typeflag: tf,
		}); err != nil {
			t.Fatalf("WriteHeader(%s): %v", e.name, err)
		}
		if tf == tar.TypeReg && len(e.body) > 0 {
			if _, err := tw.Write(e.body); err != nil {
				t.Fatalf("Write(%s): %v", e.name, err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestExtractAndVerifyTarGz_Rejections(t *testing.T) {
	if _, _, err := extractAndVerifyTarGz([]byte("not-gzip")); err == nil {
		t.Fatal("expected error for invalid gzip")
	}

	emptyManifest, _ := json.Marshal(Manifest{FormatVersion: FormatVersion, Files: []FileEntry{}})
	disallowedManifest, _ := json.Marshal(Manifest{FormatVersion: FormatVersion, Files: []FileEntry{{Name: "evil.txt", Size: 1, SHA256: "x"}}})
	missingFileManifest, _ := json.Marshal(Manifest{FormatVersion: FormatVersion, Files: []FileEntry{{Name: AllowedBackupFiles[0], Size: 1, SHA256: "x"}}})
	sizeMismatchManifest, _ := json.Marshal(Manifest{FormatVersion: FormatVersion, Files: []FileEntry{{Name: AllowedBackupFiles[0], Size: 99, SHA256: "x"}}})
	badHashManifest, _ := json.Marshal(Manifest{FormatVersion: FormatVersion, Files: []FileEntry{{Name: AllowedBackupFiles[0], Size: 3, SHA256: "deadbeef"}}})

	cases := []struct {
		name    string
		entries []struct {
			name     string
			typeflag byte
			body     []byte
		}
	}{
		{"unsafe traversal name", []struct {
			name     string
			typeflag byte
			body     []byte
		}{{"../evil", tar.TypeReg, []byte("x")}}},
		{"non-regular entry", []struct {
			name     string
			typeflag byte
			body     []byte
		}{{"dir", tar.TypeDir, nil}}},
		{"unexpected file", []struct {
			name     string
			typeflag byte
			body     []byte
		}{{"rogue.txt", tar.TypeReg, []byte("x")}}},
		{"missing manifest", []struct {
			name     string
			typeflag byte
			body     []byte
		}{{AllowedBackupFiles[0], tar.TypeReg, []byte("abc")}}},
		{"invalid manifest json", []struct {
			name     string
			typeflag byte
			body     []byte
		}{{manifestEntryName, tar.TypeReg, []byte("{bad")}}},
		{"empty manifest files", []struct {
			name     string
			typeflag byte
			body     []byte
		}{{manifestEntryName, tar.TypeReg, emptyManifest}}},
		{"disallowed manifest file", []struct {
			name     string
			typeflag byte
			body     []byte
		}{{manifestEntryName, tar.TypeReg, disallowedManifest}}},
		{"manifest file missing from archive", []struct {
			name     string
			typeflag byte
			body     []byte
		}{{manifestEntryName, tar.TypeReg, missingFileManifest}}},
		{"size mismatch", []struct {
			name     string
			typeflag byte
			body     []byte
		}{{AllowedBackupFiles[0], tar.TypeReg, []byte("abc")}, {manifestEntryName, tar.TypeReg, sizeMismatchManifest}}},
		{"checksum mismatch", []struct {
			name     string
			typeflag byte
			body     []byte
		}{{AllowedBackupFiles[0], tar.TypeReg, []byte("abc")}, {manifestEntryName, tar.TypeReg, badHashManifest}}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := makeTestTarGz(t, tc.entries)
			if _, _, err := extractAndVerifyTarGz(raw); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}

func TestWriteFileAtomic_AndBuildTarGzErrors(t *testing.T) {
	if err := writeFileAtomic(".", []byte("x"), 0600); err == nil {
		t.Fatal("expected error for unsafe base name '.'")
	}
	dir := t.TempDir()
	// Renaming temp file over an existing directory fails and cleans up temp file.
	existingDir := filepath.Join(dir, "target_dir")
	if err := os.MkdirAll(existingDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(existingDir, []byte("x"), 0600); err == nil {
		t.Fatal("expected rename error when destination is a directory")
	}
	// buildTarGz with empty BaseDir and no files returns error.
	if _, _, err := buildTarGz(BackupOptions{}, "2026-01-01T00:00:00Z"); err == nil {
		t.Fatal("expected error when no backupable files exist")
	}
}
