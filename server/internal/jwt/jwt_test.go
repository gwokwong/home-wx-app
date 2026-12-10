package jwt

import (
	"strings"
	"testing"
	"time"
)

func TestSignParseExpiryAndTampering(t *testing.T) {
	now := time.Unix(1000, 0)
	token, _, e := Sign("test-secret", "family-user", now, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	c, e := Parse("test-secret", token, now)
	if e != nil || c.OpenID != "family-user" {
		t.Fatal(c, e)
	}
	if _, e = Parse("another-secret", token, now); e != ErrSignature {
		t.Fatal(e)
	}
	if _, e = Parse("test-secret", token, now.Add(time.Hour)); e != ErrExpired {
		t.Fatal(e)
	}
	p := strings.Split(token, ".")
	p[1] = "e30"
	if _, e = Parse("test-secret", strings.Join(p, "."), now); e != ErrSignature {
		t.Fatal(e)
	}
}
