package pagination

import (
	"bytes"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"estetica/internal/platform/fault"
)

func TestParseRequest(t *testing.T) {
	req, err := ParseRequest("", "recent", "", "", []string{"recent", "name"})
	if err != nil || req.Limit != DefaultLimit || req.Sort != "recent" || req.Dir != "" {
		t.Fatalf("unexpected default request: %+v err=%v", req, err)
	}
	for _, valid := range []string{"25", "50", "100"} {
		req, err := ParseRequest(valid, "", "tok", "", []string{"recent"})
		if err != nil || req.Dir != "after" || req.Cursor != "tok" || req.Sort != "recent" {
			t.Fatalf("valid limit %s failed: %+v err=%v", valid, req, err)
		}
	}
	for _, bad := range []string{"0", "-1", "10", "101", "100000", "abc"} {
		_, err := ParseRequest(bad, "recent", "", "", []string{"recent"})
		var issue *fault.Error
		if !errors.As(err, &issue) || issue.Code != fault.CodeInvalidPageSize {
			t.Errorf("limit %q: expected INVALID_PAGE_SIZE, got %v", bad, err)
		}
	}
	_, err = ParseRequest("25", "drop_table", "", "", []string{"recent", "name"})
	var issue *fault.Error
	if !errors.As(err, &issue) || issue.Code != fault.CodeInvalidSort {
		t.Fatalf("expected INVALID_SORT, got %v", err)
	}
	_, err = ParseRequest("25", "recent", "a", "b", []string{"recent"})
	if !errors.As(err, &issue) || issue.Code != fault.CodeInvalidCursor {
		t.Fatalf("expected INVALID_CURSOR for simultaneous after+before, got %v", err)
	}
}

func TestCodecRoundTripAndValidation(t *testing.T) {
	now := time.Date(2026, 12, 19, 15, 0, 0, 0, time.UTC)
	key := []byte("01234567890123456789012345678901")
	codec := NewCodec(key, func() time.Time { return now })
	scope := Scope{
		List:       "clients",
		ClinicID:   7,
		RoleScope:  "operator",
		FilterHash: FilterHash(map[string]string{"status": "active", "q": "ana"}),
		Sort:       "recent",
	}

	// Time + ID cursor round-trip.
	tokenTime, err := codec.Encode(scope, Cursor{Time: now.Add(-time.Hour), ID: 42})
	if err != nil {
		t.Fatal(err)
	}
	gotTime, err := codec.Decode(scope, tokenTime)
	if err != nil || !gotTime.Time.Equal(now.Add(-time.Hour)) || gotTime.ID != 42 {
		t.Fatalf("time cursor round-trip mismatch: %+v err=%v", gotTime, err)
	}

	// Text + ID cursor round-trip.
	nameScope := scope
	nameScope.Sort = "name"
	secretName := "Maria Silva Private"
	tokenText, err := codec.Encode(nameScope, Cursor{Text: secretName, ID: 99})
	if err != nil {
		t.Fatal(err)
	}
	// Cursor must be opaque: plaintext PII must never appear in the token or decoded bytes.
	if strings.Contains(tokenText, "Maria") || strings.Contains(tokenText, ".") {
		t.Fatalf("cursor token leaked structure or plaintext: %q", tokenText)
	}
	rawBytes, err := base64.RawURLEncoding.DecodeString(tokenText)
	if err != nil {
		t.Fatalf("cursor is not valid base64url: %v", err)
	}
	if bytes.Contains(rawBytes, []byte("Maria")) || bytes.Contains(rawBytes, []byte("Silva")) || bytes.Contains(rawBytes, []byte("clients")) {
		t.Fatalf("cursor decoded bytes leaked plaintext fields: %q", string(rawBytes))
	}
	// Single-bit flip in ciphertext/tag must fail decryption.
	flipped := append([]byte(nil), rawBytes...)
	flipped[len(flipped)-1] ^= 0x01
	if _, err := codec.Decode(nameScope, base64.RawURLEncoding.EncodeToString(flipped)); err == nil {
		t.Fatal("expected single-bit tampered cursor to be rejected")
	}
	gotText, err := codec.Decode(nameScope, tokenText)
	if err != nil || gotText.Text != secretName || gotText.ID != 99 {
		t.Fatalf("text cursor round-trip mismatch: %+v err=%v", gotText, err)
	}

	// Tampered signature, truncated, oversized tokens rejected.
	for _, badToken := range []string{
		tokenTime + "x",
		"not-a-valid-cursor",
		strings.Repeat("a", MaxCursorBytes+1),
	} {
		_, err := codec.Decode(scope, badToken)
		var issue *fault.Error
		if !errors.As(err, &issue) || issue.Code != fault.CodeInvalidCursor {
			t.Errorf("bad token len=%d: expected INVALID_CURSOR, got %v", len(badToken), err)
		}
	}

	// Scope mismatch rejections.
	mismatches := []struct {
		name  string
		scope Scope
	}{
		{"list", Scope{List: "sales", ClinicID: 7, RoleScope: "operator", FilterHash: scope.FilterHash, Sort: "recent"}},
		{"clinic", Scope{List: "clients", ClinicID: 8, RoleScope: "operator", FilterHash: scope.FilterHash, Sort: "recent"}},
		{"role", Scope{List: "clients", ClinicID: 7, RoleScope: "finance", FilterHash: scope.FilterHash, Sort: "recent"}},
		{"filter", Scope{List: "clients", ClinicID: 7, RoleScope: "operator", FilterHash: FilterHash(map[string]string{"status": "archived"}), Sort: "recent"}},
		{"sort", Scope{List: "clients", ClinicID: 7, RoleScope: "operator", FilterHash: scope.FilterHash, Sort: "name"}},
	}
	for _, tc := range mismatches {
		_, err := codec.Decode(tc.scope, tokenTime)
		var issue *fault.Error
		if !errors.As(err, &issue) || issue.Code != fault.CodeInvalidCursor {
			t.Errorf("mismatch %s: expected INVALID_CURSOR, got %v", tc.name, err)
		}
	}

	// Expiration check using injectable clock.
	later := now.Add(DefaultTTL + time.Second)
	expiredCodec := NewCodec(key, func() time.Time { return later })
	_, err = expiredCodec.Decode(scope, tokenTime)
	var issue *fault.Error
	if !errors.As(err, &issue) || issue.Code != fault.CodeCursorExpired {
		t.Fatalf("expected CURSOR_EXPIRED, got %v", err)
	}
}

func TestFilterHashDeterministicNoPII(t *testing.T) {
	h1 := FilterHash(map[string]string{"q": "maria@example.test", "status": "active"})
	h2 := FilterHash(map[string]string{"status": "active", "q": "maria@example.test"})
	if h1 != h2 || len(h1) != 64 || strings.Contains(h1, "maria") {
		t.Fatalf("unexpected filter hash: h1=%q h2=%q", h1, h2)
	}
}
