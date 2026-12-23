package portability

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DecryptAndExtract decrypts an archive, verifies GCM AAD + SHA-256 manifest, and returns validated payloads.
func DecryptAndExtract(archive []byte, passphrase string) (map[string][]byte, Manifest, error) {
	if len(passphrase) == 0 {
		return nil, Manifest{}, errors.New("passphrase is required")
	}
	if len(archive) > MaxArchiveBytes {
		return nil, Manifest{}, fmt.Errorf("archive exceeds max size (%d bytes)", MaxArchiveBytes)
	}
	prefixLen := len(MagicPrefix) + 4
	if len(archive) < prefixLen || string(archive[:len(MagicPrefix)]) != MagicPrefix {
		return nil, Manifest{}, errors.New("invalid backup archive: unrecognized magic header")
	}
	headerLen := int(binary.BigEndian.Uint32(archive[len(MagicPrefix):prefixLen]))
	if headerLen <= 0 || headerLen > MaxHeaderBytes || prefixLen+headerLen >= len(archive) {
		return nil, Manifest{}, errors.New("invalid backup archive: malformed header length")
	}

	headerBytes := archive[prefixLen : prefixLen+headerLen]
	var header Header
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		return nil, Manifest{}, fmt.Errorf("invalid backup header: %w", err)
	}
	if !strings.HasPrefix(header.FormatVersion, "1.") || header.KDF != "argon2id" {
		return nil, Manifest{}, fmt.Errorf("unsupported format or KDF: %q / %q", header.FormatVersion, header.KDF)
	}
	if header.Time == 0 || header.MemoryKiB == 0 || header.MemoryKiB > 512*1024 || header.Threads == 0 {
		return nil, Manifest{}, errors.New("invalid backup header: KDF parameters out of bounds")
	}
	salt, err := base64.StdEncoding.DecodeString(header.SaltB64)
	if err != nil || len(salt) != saltLen {
		return nil, Manifest{}, errors.New("invalid backup header: bad salt")
	}
	nonce, err := base64.StdEncoding.DecodeString(header.NonceB64)
	if err != nil || len(nonce) != nonceLen {
		return nil, Manifest{}, errors.New("invalid backup header: bad nonce")
	}

	aead, err := newAEAD(passphrase, salt, header.Time, header.MemoryKiB, header.Threads)
	if err != nil {
		return nil, Manifest{}, err
	}
	plaintext, err := aead.Open(nil, nonce, archive[prefixLen+headerLen:], headerBytes)
	if err != nil {
		return nil, Manifest{}, errors.New("decryption failed: invalid passphrase or tampered archive")
	}
	return extractAndVerifyTarGz(plaintext)
}

// Restore decrypts, verifies SHA-256 digests, creates a 0600 pre-restore snapshot, and atomically replaces files.
func Restore(archive []byte, passphrase string, opts BackupOptions) (RestoreResult, error) {
	if opts.BaseDir == "" && len(opts.Files) == 0 {
		return RestoreResult{}, errors.New("base directory is required")
	}
	files, manifest, err := DecryptAndExtract(archive, passphrase)
	if err != nil {
		return RestoreResult{}, err
	}
	targets := resolveSources(opts)
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	var snapshotDir string
	if opts.BaseDir != "" {
		snapshotDir = filepath.Join(opts.BaseDir, "backups", fmt.Sprintf("pre-restore-%s", nowFn().UTC().Format("20060102T150405Z")))
		if err := os.MkdirAll(snapshotDir, 0700); err != nil {
			return RestoreResult{}, fmt.Errorf("create snapshot dir: %w", err)
		}
		for _, name := range AllowedBackupFiles {
			if _, ok := files[name]; !ok {
				continue
			}
			if dest := targets[name]; dest != "" {
				if existing, rerr := os.ReadFile(filepath.Clean(dest)); rerr == nil { // #nosec G304 -- dest resolved from host config and allowlisted AllowedBackupFiles
					if werr := writeFileAtomic(filepath.Join(snapshotDir, name), existing, 0600); werr != nil {
						return RestoreResult{}, fmt.Errorf("snapshot %s: %w", name, werr)
					}
				}
			}
		}
	}

	restored := make([]string, 0, len(files))
	for _, name := range AllowedBackupFiles {
		payload, ok := files[name]
		if !ok {
			continue
		}
		dest := targets[name]
		if dest == "" {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			return RestoreResult{}, fmt.Errorf("ensure dir for %s: %w", name, err)
		}
		if err := writeFileAtomic(dest, payload, 0600); err != nil {
			return RestoreResult{}, fmt.Errorf("restore %s: %w", name, err)
		}
		restored = append(restored, name)
	}
	return RestoreResult{RestoredFiles: restored, SnapshotDir: snapshotDir, Manifest: manifest}, nil
}
