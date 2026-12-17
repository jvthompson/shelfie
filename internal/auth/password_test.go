package auth

import "testing"

func TestPasswordRoundTrip(t *testing.T) {
	h, err := HashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := VerifyPassword("correct horse", h); !ok {
		t.Error("expected correct password to verify")
	}
	if ok, _ := VerifyPassword("wrong", h); ok {
		t.Error("expected wrong password to fail")
	}
	if _, err := VerifyPassword("x", "garbage"); err == nil {
		t.Error("expected error for malformed hash")
	}
}

func TestSessionToken(t *testing.T) {
	tok, hash, err := NewSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	if string(HashToken(tok)) != string(hash) {
		t.Error("hash mismatch")
	}
	tok2, _, _ := NewSessionToken()
	if tok == tok2 {
		t.Error("tokens should be unique")
	}
}
