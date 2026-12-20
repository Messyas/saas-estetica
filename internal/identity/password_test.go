package identity

import (
	"bytes"
	"testing"
)

func TestPasswordPolicy(t *testing.T) {
	for _, tc := range []struct {
		password string
		allowed  bool
	}{
		{"long unique test phrase", true},
		{"short", false},
		{"aaaaaaaaaaaaaaaa", false},
		{"test-account@example.test", false},
		{"passwordpassword", false},
	} {
		if got := ValidPassword(tc.password, "test-account@example.test"); got != tc.allowed {
			t.Errorf("unexpected password policy result for fixture %q", tc.password)
		}
	}
}

func TestPasswordDerivation(t *testing.T) {
	a := bytes.Repeat([]byte{1}, 16)
	b := bytes.Repeat([]byte{2}, 16)
	first := Derive("fixture password", a)
	if len(first) != 32 || !bytes.Equal(first, Derive("fixture password", a)) {
		t.Fatal("derivation is not deterministic for the same input")
	}
	if bytes.Equal(first, Derive("fixture password", b)) || bytes.Equal(first, Derive("different password", a)) {
		t.Fatal("derivation ignored salt or password")
	}
}
