package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

type accessGate struct {
	verifier *oidc.IDTokenVerifier
	email    string
	sessions map[[32]byte]*browserAccess // protected by Server.mu
}
type verifiedOwner struct {
	gate    *accessGate
	id      [32]byte
	expires time.Time
}

// RequireAccess is configured once before serving. No trusted email headers
// or network locations substitute for the signed application token.
func (h *OwnerHost) RequireAccess(team, aud, email string) error {
	if !strings.HasPrefix(h.origin, "https://") ||
		!regexp.MustCompile("^[a-z0-9][a-z0-9-]{0,62}$").MatchString(team) ||
		!regexp.MustCompile("^[0-9a-f]{64}$").MatchString(aud) ||
		!regexp.MustCompile("^[^@ ,]+@[^@ ,]+$").MatchString(email) {
		return errors.New("invalid Access configuration")
	}
	issuer := "https://" + team + ".cloudflareaccess.com"
	ctx := oidc.ClientContext(context.Background(), &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }})
	keys := oidc.NewRemoteKeySet(ctx, issuer+"/cdn-cgi/access/certs")
	h.access = &accessGate{verifier: oidc.NewVerifier(issuer, keys, &oidc.Config{ClientID: aud, SupportedSigningAlgs: []string{oidc.RS256}}), email: email, sessions: make(map[[32]byte]*browserAccess)}
	return nil
}

func (g *accessGate) verify(r *http.Request) *verifiedOwner {
	values := r.Header.Values("Cf-Access-Jwt-Assertion")
	if len(values) != 1 || values[0] == "" {
		return nil
	}
	tok, err := g.verifier.Verify(r.Context(), values[0])
	if err != nil || tok.Subject == "" || !tok.Expiry.After(time.Now()) {
		return nil
	}
	var claims struct{ Email, Type string }
	if tok.Claims(&claims) != nil || claims.Type != "app" || !strings.EqualFold(claims.Email, g.email) {
		return nil
	}
	return &verifiedOwner{g, sha256.Sum256([]byte(values[0])), tok.Expiry}
}

// Each signed session owns its approval ticket. Never share tickets across devices.
func (o *verifiedOwner) session(now time.Time) *browserAccess {
	sessions := o.gate.sessions
	for k, a := range sessions {
		if !now.Before(a.expires) {
			delete(sessions, k)
		}
	}
	if !now.Before(o.expires) {
		return nil
	}
	if a := sessions[o.id]; a != nil {
		return a
	}
	if len(sessions) >= 32 {
		return nil
	}
	a := &browserAccess{expires: o.expires, thumbnails: true}
	sessions[o.id] = a
	return a
}
