package mcpauth

import (
	"testing"
	"time"
)

/*
 * Found by the review of the first version: a sign-in service elsewhere
 * named endpoints on this computer (http://127.0.0.1:<the assistant's own
 * port>/api/...), and registration, the token exchange and revocation were
 * posted there. Loopback addresses are for a service that is itself on this
 * computer, and for nothing else.
 */
func TestAServiceElsewhereCannotPointAtThisComputer(t *testing.T) {
	remote := AuthServer{Issuer: "https://auth.example", AuthorizationEndpoint: "https://auth.example/authorize",
		TokenEndpoint: "https://auth.example/token", CodeChallengeMethods: []string{"S256"}}

	if err := remote.check(); err != nil {
		t.Fatalf("a plain remote service: %v", err)
	}

	for _, at := range []string{"http://127.0.0.1:8090/api/terms", "https://127.0.0.1/x", "https://localhost/x", "http://localhost/x",
		"https://[::1]/x", "http://[::1]:80/x", "https://127.1.2.3/x"} {
		for _, field := range []func(*AuthServer){
			func(a *AuthServer) { a.AuthorizationEndpoint = at },
			func(a *AuthServer) { a.TokenEndpoint = at },
			func(a *AuthServer) { a.RegistrationEndpoint = at },
			func(a *AuthServer) { a.RevocationEndpoint = at },
		} {
			as := remote
			field(&as)

			if err := as.check(); err == nil {
				t.Errorf("a remote service could point at %s", at)
			}
		}
	}

	local := AuthServer{Issuer: "http://127.0.0.1:9000", AuthorizationEndpoint: "http://127.0.0.1:9000/authorize",
		TokenEndpoint: "http://127.0.0.1:9000/token", RevocationEndpoint: "http://localhost:9000/revoke", CodeChallengeMethods: []string{"S256"}}

	if err := local.check(); err != nil {
		t.Errorf("a service on this computer: %v", err)
	}

	// A server elsewhere cannot name a sign-in service on this computer.
	if issuerFits("https://mcp.example.com/mcp", "http://127.0.0.1:9000") {
		t.Error("a remote server named a local sign-in service")
	}

	if !issuerFits("http://127.0.0.1:8961/mcp", "http://127.0.0.1:8962") || !issuerFits("https://mcp.example.com/mcp", "https://auth.example") {
		t.Error("a fitting issuer was refused")
	}
}

// A lifetime past any sense is held to a year, not turned into the past.
func TestAHugeLifetimeIsHeld(t *testing.T) {
	for _, raw := range []string{"1e300", "9223372036854775807", "\"1e309\""} {
		got := expiresAfter(raw)
		if got.Before(time.Now().Add(300*24*time.Hour)) || got.After(time.Now().Add(400*24*time.Hour)) {
			t.Errorf("%s: %v", raw, got)
		}
	}

	if !expiresAfter("").IsZero() || !expiresAfter("-5").IsZero() || !expiresAfter("\"x\"").IsZero() {
		t.Error("no lifetime was given one")
	}
}
