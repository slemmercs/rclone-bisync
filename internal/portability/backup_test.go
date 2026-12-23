package portability

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBackup_ExportRestoreRoundTrip(t *testing.T) {
	srcDir := t.TempDir()
	dstDir := t.TempDir()
	const pass = "correct-horse-battery-staple"

	if err := os.WriteFile(filepath.Join(srcDir, "profiles.json"), []byte(`[{"id":"p1"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "bisync.env"), []byte("RC_PORT=5572\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "rc-secrets.env"), []byte("RC_PASS=supersecret\n"), 0600); err != nil {
		t.Fatal(err)
	}

	// Pre-populate destination to verify 0600 pre-restore safety snapshot.
	if err := os.WriteFile(filepath.Join(dstDir, "profiles.json"), []byte(`[{"id":"old"}]`), 0600); err != nil {
		t.Fatal(err)
	}

	archive, manifest, err := Export(BackupOptions{
		BaseDir:   srcDir,
		KDFTime:   1,
		KDFMemory: 8 * 1024,
		Now:       func() time.Time { return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC) },
	}, pass)
	if err != nil {
		t.Fatalf("Export failed: %v", err)
	}
	if len(manifest.Files) != 3 {
		t.Fatalf("expected 3 manifest files, got %d", len(manifest.Files))
	}

	// Verify plaintext header contains NO secrets or file hashes.
	if bytes.Contains(archive, []byte("supersecret")) {
		t.Fatal("secret leaked into encrypted archive")
	}
	prefixLen := len(MagicPrefix) + 4
	headerLen := int(binary.BigEndian.Uint32(archive[len(MagicPrefix):prefixLen]))
	headerBytes := archive[prefixLen : prefixLen+headerLen]
	if bytes.Contains(headerBytes, []byte("sha256")) || bytes.Contains(headerBytes, []byte("profiles.json")) {
		t.Fatalf("manifest metadata leaked into plaintext header: %s", string(headerBytes))
	}

	// Restore into dstDir.
	res, err := Restore(archive, pass, BackupOptions{
		BaseDir: dstDir,
		Now:     func() time.Time { return time.Date(2026, 12, 23, 12, 5, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if len(res.RestoredFiles) != 3 {
		t.Fatalf("expected 3 restored files, got %d", len(res.RestoredFiles))
	}

	// Check restored file contents and 0600 mode.
	got, err := os.ReadFile(filepath.Join(dstDir, "rc-secrets.env"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "RC_PASS=supersecret\n" {
		t.Fatalf("unexpected rc-secrets.env: %q", string(got))
	}
	fi, err := os.Stat(filepath.Join(dstDir, "rc-secrets.env"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0600 {
		t.Fatalf("expected mode 0600, got %o", fi.Mode().Perm())
	}

	// Check pre-restore snapshot preserved old profiles.json with mode 0600.
	snapFile := filepath.Join(res.SnapshotDir, "profiles.json")
	oldGot, err := os.ReadFile(snapFile)
	if err != nil {
		t.Fatalf("expected snapshot file %s: %v", snapFile, err)
	}
	if string(oldGot) != `[{"id":"old"}]` {
		t.Fatalf("unexpected snapshot content: %q", string(oldGot))
	}
	snapFI, err := os.Stat(snapFile)
	if err != nil {
		t.Fatal(err)
	}
	if snapFI.Mode().Perm() != 0600 {
		t.Fatalf("expected snapshot mode 0600, got %o", snapFI.Mode().Perm())
	}
}

func TestBackup_RejectsShortPassphrase(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "profiles.json"), []byte(`[]`), 0600)
	_, _, err := Export(BackupOptions{BaseDir: dir}, "short")
	if err == nil {
		t.Fatal("expected error for short passphrase")
	}
}

func TestBackup_RejectsWrongPassphraseAndTamperedHeaderAAD(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "profiles.json"), []byte(`[]`), 0600)

	archive, _, err := Export(BackupOptions{
		BaseDir:   dir,
		KDFTime:   1,
		KDFMemory: 8 * 1024,
	}, "correct-horse-battery-staple")
	if err != nil {
		t.Fatal(err)
	}

	// Wrong passphrase fails.
	if _, _, err := DecryptAndExtract(archive, "wrong-passphrase-12345"); err == nil {
		t.Fatal("expected error for wrong passphrase")
	}

	// Tampered header (created_at modified) MUST fail GCM AAD verification.
	prefixLen := len(MagicPrefix) + 4
	headerLen := int(binary.BigEndian.Uint32(archive[len(MagicPrefix):prefixLen]))
	var hdr Header
	if err := json.Unmarshal(archive[prefixLen:prefixLen+headerLen], &hdr); err != nil {
		t.Fatal(err)
	}
	hdr.CreatedAt = "2099-01-01T00:00:00Z"
	tamperedHdr, _ := json.Marshal(hdr)
	var tampered bytes.Buffer
	tampered.WriteString(MagicPrefix)
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(tamperedHdr)))
	tampered.Write(lenBuf[:])
	tampered.Write(tamperedHdr)
	tampered.Write(archive[prefixLen+headerLen:])

	if _, _, err := DecryptAndExtract(tampered.Bytes(), "correct-horse-battery-staple"); err == nil {
		t.Fatal("expected GCM AAD error for tampered header")
	}
}

func TestDecryptAndExtract_RejectsExcessiveMemoryKiB(t *testing.T) {
	hdr := Header{
		FormatVersion: FormatVersion,
		KDF:           "argon2id",
		Time:          1,
		MemoryKiB:     256 * 1024, // exceeds tightened 128 MiB cap
		Threads:       1,
		SaltB64:       "AAAAAAAAAAAAAAAAAAAAAA==",
		NonceB64:      "AAAAAAAAAAAAAAAA",
		CreatedAt:     "2026-12-23T00:00:00Z",
	}
	hdrBytes, _ := json.Marshal(hdr)
	var archive bytes.Buffer
	archive.WriteString(MagicPrefix)
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(hdrBytes)))
	archive.Write(lenBuf[:])
	archive.Write(hdrBytes)
	archive.Write([]byte("ciphertext-placeholder"))

	if _, _, err := DecryptAndExtract(archive.Bytes(), "correct-horse-battery-staple"); err == nil {
		t.Fatal("expected error for memory_kib exceeding 128 MiB cap")
	}
}
