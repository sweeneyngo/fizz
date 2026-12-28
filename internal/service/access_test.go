package service

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	jose "github.com/go-jose/go-jose/v4"
)

func TestAccessOwner(t *testing.T) {
	path, key := testOwnerDB(t, t.TempDir())
	const site = "https://fizz.example.invalid"
	const issuer = "https://example.cloudflareaccess.com"
	const email = "owner@example.invalid"
	aud := strings.Repeat("a", 64)
	h, e := OpenOwner(path, key, site+"/")
	if e != nil {
		t.Fatal(e)
	}
	defer h.Close()
	if h.RequireAccess("example", "", email) == nil || h.RequireAccess("example", aud, email) != nil {
		t.Fatal("configuration")
	}
	private, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	h.access.verifier = oidc.NewVerifier(issuer, &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{private.Public()}}, &oidc.Config{ClientID: aud})
	sign := func(field string, value any) string {
		t.Helper()
		claims := map[string]any{"iss": issuer, "aud": []string{aud}, "sub": "owner", "type": "app", "email": email, "exp": time.Now().Add(time.Hour).Unix()}
		claims[field] = value
		data, _ := json.Marshal(claims)
		signer, e := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: private}, nil)
		if e != nil {
			t.Fatal(e)
		}
		signed, e := signer.Sign(data)
		if e != nil {
			t.Fatal(e)
		}
		raw, e := signed.CompactSerialize()
		if e != nil {
			t.Fatal(e)
		}
		return raw
	}
	request := func(raw, body, origin string, want int) string {
		t.Helper()
		method, url := "POST", site+"/api"
		if body == "" {
			method, url = "GET", site+"/"
		}
		r := httptest.NewRequest(method, url, strings.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Cf-Access-Authenticated-User-Email", email)
		if raw != "" {
			r.Header.Set("Cf-Access-Jwt-Assertion", raw)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("got %d want %d", w.Code, want)
		}
		return w.Body.String()
	}
	a, b := sign("nonce", "a"), sign("nonce", "b")
	const read = `{"Op":"read"}`
	for _, bad := range []string{"", "bad", a + "broken", sign("aud", "other"), sign("iss", "https://other.invalid"), sign("email", "other@example.invalid"), sign("exp", 1), sign("sub", ""), sign("type", "org")} {
		request(bad, "", site, 401)
		request(bad, read, site, 401)
	}
	if !strings.Contains(request(a, "", site, 200), "data-access") {
		t.Fatal("missing automatic sign-in")
	}
	request(a, read, "https://other.invalid", 403)
	request(a, read, site, 200)
	request(b, read, site, 200)
	request(a, `{"Op":"pair"}`, site, 400)
	var approval struct{ Ticket string }
	if json.Unmarshal([]byte(request(a, `{"Op":"prepare","Action":"refresh"}`, site, 200)), &approval) != nil || approval.Ticket == "" {
		t.Fatal("missing ticket")
	}
	request(b, `{"Op":"confirm","Ticket":"`+approval.Ticket+`"}`, site, 403)
	request(a, `{"Op":"confirm"}`, site, 403)
}
