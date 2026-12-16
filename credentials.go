package majsoul

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"runtime"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yueli-games/majsoul-go/internal/wire"
)

// Credentials holds a password-equivalent login digest. Keep it private.
// Ordinary formatting is redacted, and JSON exposes no credential fields.
type Credentials struct {
	email  string
	digest string
}

// String redacts the login details.
func (Credentials) String() string { return "majsoul.Credentials{redacted}" }

// GoString also redacts Go-syntax formatting.
func (c Credentials) GoString() string { return c.String() }

// ExportLoginRecord returns the email and reusable hexadecimal login digest
// on separate lines. This explicit export is as sensitive as a password.
// Protect it in private storage and clear the returned bytes after use.
// Invalid credentials have no record.
func (c Credentials) ExportLoginRecord() []byte {
	if c.email == "" || c.digest == "" {
		return nil
	}
	buf := make([]byte, 0, len(c.email)+1+len(c.digest))
	buf = append(buf, c.email...)
	buf = append(buf, '\n')
	return append(buf, c.digest...)
}

// ParseLoginRecord reads a private record from [Credentials.ExportLoginRecord].
// The caller owns the input buffer and may clear it immediately.
func ParseLoginRecord(record []byte) (Credentials, error) {
	if len(record) > 512 {
		return Credentials{}, ErrCredentials
	}
	email, digest, ok := bytes.Cut(bytes.TrimSuffix(record, []byte("\n")), []byte("\n"))
	if !ok {
		return Credentials{}, ErrCredentials
	}
	return NewCredentialsFromDigest(string(email), digest)
}

// NewCredentials derives the game's login digest. The caller retains
// ownership of password and can clear it immediately after the call.
func NewCredentials(email string, password []byte) (Credentials, error) {
	if len(password) == 0 {
		return Credentials{}, ErrCredentials
	}
	h := hmac.New(sha256.New, []byte("lailai"))
	h.Write(password)
	return credentials(email, hex.EncodeToString(h.Sum(nil)))
}

// NewCredentialsFromDigest accepts a 64-character hexadecimal digest previously
// saved by the caller. Treat the digest like a password.
func NewCredentialsFromDigest(email string, digest []byte) (Credentials, error) {
	if len(digest) != sha256.Size*2 {
		return Credentials{}, ErrCredentials
	}
	var raw [sha256.Size]byte
	defer clear(raw[:])
	if _, err := hex.Decode(raw[:], digest); err != nil {
		return Credentials{}, ErrCredentials
	}
	return credentials(email, hex.EncodeToString(raw[:]))
}

func credentials(email, digest string) (Credentials, error) {
	email = strings.TrimSpace(email)
	local, domain, ok := strings.Cut(email, "@")
	if !ok || local == "" || domain == "" || strings.Contains(domain, "@") || len(email) > 254 || !utf8.ValidString(email) ||
		strings.IndexFunc(email, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) != -1 {
		return Credentials{}, ErrCredentials
	}
	return Credentials{email: email, digest: digest}, nil
}

func (c Credentials) request(v Version) *wire.ReqLogin {
	var nonce [16]byte
	rand.Read(nonce[:])
	nonce[6] = nonce[6]&0x0f | 0x40
	nonce[8] = nonce[8]&0x3f | 0x80
	key := fmt.Sprintf("%x-%x-%x-%x-%x", nonce[:4], nonce[4:6], nonce[6:8], nonce[8:10], nonce[10:])
	osName, version := runtime.GOOS, runtime.GOOS
	if runtime.GOOS == "darwin" {
		osName, version = "mac", "macOS"
	}
	return &wire.ReqLogin{
		Account: c.email, Password: c.digest, RandomKey: key,
		Device:              &wire.ClientDeviceInfo{Platform: "pc", Hardware: "pc", Os: osName, OsVersion: version, IsBrowser: true, SalePlatform: "web"},
		ClientVersion:       &wire.ClientVersionInfo{Resource: v.Resource, Package: v.Package},
		ClientVersionString: v.ClientString(), Tag: "cn",
	}
}
