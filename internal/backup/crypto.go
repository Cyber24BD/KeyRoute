package backup

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const (
	fileMagic   = "KRBK1"
	headerMax   = 64 * 1024
	maxFileSize = 1 << 30 // 1 GiB
	saltSize    = 16
	nonceSize   = 12
	keySize     = 32
	minPassword = 12
	maxPassword = 1024
)

// Argon2id parameters used for new backups. They are stored in each file's
// header so old backups remain readable if these defaults change later.
const (
	kdfTime      = 3
	kdfMemoryKiB = 256 * 1024 // 256 MiB
	kdfThreads   = 4
)

var (
	// ErrWrongPassword is returned for a bad password or a corrupted ciphertext.
	// The two cases are intentionally indistinguishable.
	ErrWrongPassword = errors.New("wrong password or corrupted backup file")
	// ErrNotBackup is returned when a file is not a KeyRoute backup container.
	ErrNotBackup = errors.New("not a KeyRoute backup file")
	// ErrUnsupported is returned for a backup written by a newer format.
	ErrUnsupported = errors.New("unsupported KeyRoute backup format")
)

// fileHeader is authenticated as GCM additional data. It deliberately holds
// only cryptography parameters, never data about the user's configuration.
type fileHeader struct {
	Format        string `json:"format"`
	FormatVersion int    `json:"formatVersion"`
	KDF           string `json:"kdf"`
	Time          uint32 `json:"time"`
	MemoryKiB     uint32 `json:"memoryKiB"`
	Threads       uint8  `json:"threads"`
	Salt          string `json:"salt"`
	Nonce         string `json:"nonce"`
}

// ValidatePassword enforces the minimum export/import password policy.
func ValidatePassword(password string) error {
	if strings.TrimSpace(password) == "" {
		return errors.New("password is required")
	}
	if utf8.RuneCountInString(password) < minPassword {
		return fmt.Errorf("password must be at least %d characters", minPassword)
	}
	if len(password) > maxPassword {
		return fmt.Errorf("password must be at most %d bytes", maxPassword)
	}
	return nil
}

func wipe(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

func encryptPayload(payload *Payload, password string) ([]byte, error) {
	plain, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode backup: %w", err)
	}
	defer wipe(plain)

	salt := make([]byte, saltSize)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("generate salt: %w", err)
	}
	nonce := make([]byte, nonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("generate nonce: %w", err)
	}

	header := fileHeader{
		Format:        FormatName,
		FormatVersion: FormatVersion,
		KDF:           "argon2id",
		Time:          kdfTime,
		MemoryKiB:     kdfMemoryKiB,
		Threads:       kdfThreads,
		Salt:          base64.StdEncoding.EncodeToString(salt),
		Nonce:         base64.StdEncoding.EncodeToString(nonce),
	}
	headerBytes, err := json.Marshal(header)
	if err != nil {
		return nil, fmt.Errorf("encode backup header: %w", err)
	}
	if len(headerBytes) > headerMax {
		return nil, errors.New("backup header too large")
	}

	key := argon2.IDKey([]byte(password), salt, header.Time, header.MemoryKiB, header.Threads, keySize)
	defer wipe(key)

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	sealed := gcm.Seal(nil, nonce, plain, headerBytes)

	out := make([]byte, 0, len(fileMagic)+4+len(headerBytes)+len(sealed))
	out = append(out, fileMagic...)
	var sizeBuf [4]byte
	binary.BigEndian.PutUint32(sizeBuf[:], uint32(len(headerBytes)))
	out = append(out, sizeBuf[:]...)
	out = append(out, headerBytes...)
	out = append(out, sealed...)
	return out, nil
}

func decryptFile(path, password string) (*Payload, int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, 0, err
	}
	if info.IsDir() {
		return nil, 0, errors.New("backup path is a directory")
	}
	if info.Size() > maxFileSize {
		return nil, 0, errors.New("backup file is too large")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, err
	}
	if len(data) < len(fileMagic)+4 || string(data[:len(fileMagic)]) != fileMagic {
		return nil, 0, ErrNotBackup
	}
	off := len(fileMagic)
	headerLen := int(binary.BigEndian.Uint32(data[off : off+4]))
	off += 4
	if headerLen <= 0 || headerLen > headerMax || off+headerLen > len(data) {
		return nil, 0, ErrNotBackup
	}
	headerBytes := data[off : off+headerLen]
	off += headerLen

	var header fileHeader
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		return nil, 0, ErrNotBackup
	}
	if header.Format != FormatName {
		return nil, 0, ErrNotBackup
	}
	if header.FormatVersion != FormatVersion {
		return nil, 0, fmt.Errorf("%w: file version %d", ErrUnsupported, header.FormatVersion)
	}
	if header.KDF != "argon2id" {
		return nil, 0, ErrNotBackup
	}
	// Bound attacker-controlled KDF parameters so a malicious file cannot make
	// the app consume unbounded memory or CPU.
	if header.Time < 1 || header.Time > 10 {
		return nil, 0, ErrNotBackup
	}
	if header.MemoryKiB < 64*1024 || header.MemoryKiB > 1024*1024 {
		return nil, 0, ErrNotBackup
	}
	if header.Threads < 1 || header.Threads > 16 {
		return nil, 0, ErrNotBackup
	}

	salt, err := base64.StdEncoding.DecodeString(header.Salt)
	if err != nil || len(salt) < 16 || len(salt) > 64 {
		return nil, 0, ErrNotBackup
	}
	nonce, err := base64.StdEncoding.DecodeString(header.Nonce)
	if err != nil || len(nonce) != nonceSize {
		return nil, 0, ErrNotBackup
	}
	ciphertext := data[off:]
	if len(ciphertext) < 16 {
		return nil, 0, ErrWrongPassword
	}

	key := argon2.IDKey([]byte(password), salt, header.Time, header.MemoryKiB, header.Threads, keySize)
	defer wipe(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, 0, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, 0, err
	}
	plain, err := gcm.Open(nil, nonce, ciphertext, headerBytes)
	if err != nil {
		return nil, 0, ErrWrongPassword
	}
	defer wipe(plain)

	var payload Payload
	if err := json.Unmarshal(plain, &payload); err != nil {
		return nil, 0, ErrWrongPassword
	}
	if err := validatePayload(&payload); err != nil {
		return nil, 0, err
	}
	return &payload, info.Size(), nil
}

// writeFileAtomic writes data to a private temporary file in the destination
// directory, fsyncs it, then renames it into place so a partial/corrupt export
// can never be left behind under the final name.
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".keyroute-backup-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		// Windows cannot rename over an existing file. Remove the old target
		// only after the complete new file is safely on disk.
		if removeErr := os.Remove(path); removeErr == nil {
			if renameErr := os.Rename(tmpName, path); renameErr == nil {
				cleanup = false
				_ = os.Chmod(path, 0o600)
				return nil
			}
		}
		return err
	}
	cleanup = false
	_ = os.Chmod(path, 0o600)
	return nil
}

func randomToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func expandPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if path == "~" || strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			if path == "~" {
				return home
			}
			return filepath.Join(home, path[2:])
		}
	}
	return path
}
