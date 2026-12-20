// Package pagination implements opaque, authenticated (AES-256-GCM) keyset cursor pagination.
package pagination

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"estetica/internal/platform/fault"
)

const (
	DefaultLimit   = 25
	MaxLimit       = 100
	DefaultTTL     = 30 * time.Minute
	MaxCursorBytes = 1024
)

type Request struct {
	Limit  int
	Sort   string
	Dir    string // "", "after", or "before"
	Cursor string
}

type Cursor struct {
	Time time.Time
	Text string
	ID   int64
}

type Scope struct {
	List       string
	ClinicID   int64
	RoleScope  string
	FilterHash string
	Sort       string
}

type payload struct {
	Time      time.Time `json:"t,omitempty"`
	Text      string    `json:"x,omitempty"`
	ID        int64     `json:"i"`
	ExpiresAt int64     `json:"e"`
}

type Codec struct {
	key []byte
	now func() time.Time
	ttl time.Duration
}

func NewCodec(key []byte, now func() time.Time) Codec {
	if now == nil {
		now = time.Now
	}
	copied := make([]byte, len(key))
	copy(copied, key)
	return Codec{key: copied, now: now, ttl: DefaultTTL}
}

func ParseRequest(rawLimit, rawSort, after, before string, allowedSorts []string) (Request, error) {
	const op = "pagination.parse_request"
	limit := DefaultLimit
	rawLimit = strings.TrimSpace(rawLimit)
	if rawLimit != "" {
		n, err := strconv.Atoi(rawLimit)
		if err != nil || (n != 25 && n != 50 && n != 100) || n > MaxLimit {
			return Request{}, fault.New(fault.CodeInvalidPageSize, op, 400, err)
		}
		limit = n
	}
	sortKey := strings.TrimSpace(rawSort)
	if sortKey == "" && len(allowedSorts) > 0 {
		sortKey = allowedSorts[0]
	}
	if !slices.Contains(allowedSorts, sortKey) {
		return Request{}, fault.New(fault.CodeInvalidSort, op, 400, nil)
	}
	after = strings.TrimSpace(after)
	before = strings.TrimSpace(before)
	if after != "" && before != "" {
		return Request{}, fault.New(fault.CodeInvalidCursor, op, 400, nil)
	}
	var dir, cursor string
	if after != "" {
		dir, cursor = "after", after
	} else if before != "" {
		dir, cursor = "before", before
	}
	return Request{Limit: limit, Sort: sortKey, Dir: dir, Cursor: cursor}, nil
}

func FilterHash(filters map[string]string) string {
	keys := make([]string, 0, len(filters))
	for k := range filters {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := sha256.New()
	for _, k := range keys {
		h.Write([]byte(k))
		h.Write([]byte{0})
		h.Write([]byte(strings.TrimSpace(filters[k])))
		h.Write([]byte{1})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (c Codec) aead() (cipher.AEAD, error) {
	material := make([]byte, 0, len("cursor-aead-v2:")+len(c.key))
	material = append(material, "cursor-aead-v2:"...)
	material = append(material, c.key...)
	derived := sha256.Sum256(material)
	block, err := aes.NewCipher(derived[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func scopeAAD(scope Scope) []byte {
	return []byte(fmt.Sprintf("v2|%s|%d|%s|%s|%s",
		scope.List, scope.ClinicID, scope.RoleScope, scope.Sort, scope.FilterHash))
}

func (c Codec) Encode(scope Scope, cur Cursor) (string, error) {
	const op = "pagination.encode"
	p := payload{
		Time:      cur.Time.UTC(),
		Text:      cur.Text,
		ID:        cur.ID,
		ExpiresAt: c.now().UTC().Add(c.ttl).Unix(),
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return "", fault.New(fault.CodeInvalidCursor, op, 500, err)
	}
	gcm, err := c.aead()
	if err != nil {
		return "", fault.New(fault.CodeInvalidCursor, op, 500, err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fault.New(fault.CodeInvalidCursor, op, 500, err)
	}
	sealed := gcm.Seal(nonce, nonce, raw, scopeAAD(scope))
	token := base64.RawURLEncoding.EncodeToString(sealed)
	if len(token) > MaxCursorBytes {
		return "", fault.New(fault.CodeInvalidCursor, op, 400, nil)
	}
	return token, nil
}

func (c Codec) Decode(scope Scope, token string) (Cursor, error) {
	const op = "pagination.decode"
	if token == "" || len(token) > MaxCursorBytes || strings.Contains(token, ".") {
		return Cursor{}, fault.New(fault.CodeInvalidCursor, op, 400, nil)
	}
	sealed, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return Cursor{}, fault.New(fault.CodeInvalidCursor, op, 400, err)
	}
	gcm, err := c.aead()
	if err != nil {
		return Cursor{}, fault.New(fault.CodeInvalidCursor, op, 500, err)
	}
	nonceSize := gcm.NonceSize()
	if len(sealed) < nonceSize+gcm.Overhead() {
		return Cursor{}, fault.New(fault.CodeInvalidCursor, op, 400, nil)
	}
	nonce, ciphertext := sealed[:nonceSize], sealed[nonceSize:]
	raw, err := gcm.Open(nil, nonce, ciphertext, scopeAAD(scope))
	if err != nil {
		return Cursor{}, fault.New(fault.CodeInvalidCursor, op, 400, nil)
	}
	var p payload
	if err := json.Unmarshal(raw, &p); err != nil {
		return Cursor{}, fault.New(fault.CodeInvalidCursor, op, 400, err)
	}
	if c.now().UTC().Unix() > p.ExpiresAt {
		return Cursor{}, fault.New(fault.CodeCursorExpired, op, 400, nil)
	}
	return Cursor{Time: p.Time, Text: p.Text, ID: p.ID}, nil
}
