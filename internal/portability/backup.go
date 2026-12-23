package portability

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"golang.org/x/crypto/argon2"
)

const (
	MagicPrefix      = "BHUB1"
	FormatVersion    = "1.0"
	MinPassphraseLen = 12
	MaxArchiveBytes  = 128 * 1024 * 1024
	MaxHeaderBytes   = 64 * 1024
	MaxFileBytes     = 64 * 1024 * 1024

	defaultArgonTime    uint32 = 3
	defaultArgonMemory  uint32 = 64 * 1024
	defaultArgonThreads uint8  = 4
	argonKeyLen         uint32 = 32
	saltLen                    = 16
	nonceLen                   = 12
	manifestEntryName          = "manifest.json"
)

var AllowedBackupFiles = []string{"profiles.json", "bisync.env", "rc-secrets.env", "audit.db"}

// Header holds non-secret envelope metadata authenticated via AES-256-GCM AAD.
// File hashes and contents are NEVER stored in the header.
type Header struct {
	FormatVersion string `json:"format_version"`
	KDF           string `json:"kdf"`
	Time          uint32 `json:"time"`
	MemoryKiB     uint32 `json:"memory_kib"`
	Threads       uint8  `json:"threads"`
	SaltB64       string `json:"salt_b64"`
	NonceB64      string `json:"nonce_b64"`
	CreatedAt     string `json:"created_at"`
}

// FileEntry records metadata and integrity digest for one archived file inside the ciphertext.
type FileEntry struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Manifest describes the encrypted archive payload.
type Manifest struct {
	FormatVersion string      `json:"format_version"`
	CreatedAt     string      `json:"created_at"`
	Files         []FileEntry `json:"files"`
}

// RestoreResult summarizes what was verified and restored.
type RestoreResult struct {
	RestoredFiles []string `json:"restored_files"`
	SnapshotDir   string   `json:"snapshot_dir,omitempty"`
	Manifest      Manifest `json:"manifest"`
}

// BackupOptions allows callers to override source/target file paths.
type BackupOptions struct {
	BaseDir   string
	Files     map[string]string
	Now       func() time.Time
	KDFTime   uint32
	KDFMemory uint32
}

// Export creates a single encrypted backup archive from configured host files.
func Export(opts BackupOptions, passphrase string) ([]byte, Manifest, error) {
	if len(passphrase) < MinPassphraseLen {
		return nil, Manifest{}, fmt.Errorf("passphrase must be at least %d characters", MinPassphraseLen)
	}
	if opts.BaseDir == "" && len(opts.Files) == 0 {
		return nil, Manifest{}, errors.New("base directory is required")
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	createdAt := nowFn().UTC().Format(time.RFC3339)

	tarPayload, manifest, err := buildTarGz(opts, createdAt)
	if err != nil {
		return nil, Manifest{}, err
	}

	salt, nonce := make([]byte, saltLen), make([]byte, nonceLen)
	if _, err := rand.Read(salt); err != nil {
		return nil, Manifest{}, fmt.Errorf("generate salt: %w", err)
	}
	if _, err := rand.Read(nonce); err != nil {
		return nil, Manifest{}, fmt.Errorf("generate nonce: %w", err)
	}

	kdfTime, kdfMem := opts.KDFTime, opts.KDFMemory
	if kdfTime == 0 {
		kdfTime = defaultArgonTime
	}
	if kdfMem == 0 {
		kdfMem = defaultArgonMemory
	}

	header := Header{
		FormatVersion: FormatVersion,
		KDF:           "argon2id",
		Time:          kdfTime,
		MemoryKiB:     kdfMem,
		Threads:       defaultArgonThreads,
		SaltB64:       base64.StdEncoding.EncodeToString(salt),
		NonceB64:      base64.StdEncoding.EncodeToString(nonce),
		CreatedAt:     createdAt,
	}
	headerBytes, err := json.Marshal(header)
	if err != nil {
		return nil, Manifest{}, fmt.Errorf("marshal header: %w", err)
	}
	if len(headerBytes) > MaxHeaderBytes {
		return nil, Manifest{}, fmt.Errorf("header exceeds max size (%d bytes)", MaxHeaderBytes)
	}

	aead, err := newAEAD(passphrase, salt, header.Time, header.MemoryKiB, header.Threads)
	if err != nil {
		return nil, Manifest{}, err
	}
	ciphertext := aead.Seal(nil, nonce, tarPayload, headerBytes)

	var out bytes.Buffer
	out.WriteString(MagicPrefix)
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(headerBytes))) // #nosec G115 -- bounded by MaxHeaderBytes (64 KiB) above
	out.Write(lenBuf[:])
	out.Write(headerBytes)
	out.Write(ciphertext)
	return out.Bytes(), manifest, nil
}

func newAEAD(passphrase string, salt []byte, timeCost, memKiB uint32, threads uint8) (cipher.AEAD, error) {
	key := argon2.IDKey([]byte(passphrase), salt, timeCost, memKiB, threads, argonKeyLen)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("init aes: %w", err)
	}
	return cipher.NewGCM(block)
}
