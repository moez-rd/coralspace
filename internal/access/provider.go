package access

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

type Provider struct {
	Issuer string
	// Where serve reaches the provider, if not at the issuer's URL. Browsers always use the issuer's.
	InternalURL  string
	ClientID     string
	ClientSecret string
}

type provider struct {
	Provider
	client *http.Client

	mu         sync.Mutex
	discovered *endpoints
}

type endpoints struct {
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
	signOut  string
}

type identity struct {
	issuer, subject, email, name string
	emailVerified                bool
}

// The provider is asked at the first sign-in, not when serve starts: it may start later than serve.
func (p *provider) endpoints(ctx context.Context) (*endpoints, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.discovered == nil {
		discovered, err := p.discover(ctx)
		if err != nil {
			return nil, fmt.Errorf("discover the identity provider: %w", err)
		}
		p.discovered = discovered
	}
	return p.discovered, nil
}

func (p *provider) discover(ctx context.Context) (*endpoints, error) {
	base := p.InternalURL
	if base == "" {
		base = p.Issuer
	}
	ctx = oidc.ClientContext(ctx, p.client)
	// The library compares the issuer with the URL it asks, which may be the internal one. It is compared below.
	found, err := oidc.NewProvider(oidc.InsecureIssuerURLContext(ctx, p.Issuer), base)
	if err != nil {
		return nil, err
	}
	var document struct {
		Issuer  string `json:"issuer"`
		JWKS    string `json:"jwks_uri"`
		SignOut string `json:"end_session_endpoint"`
	}
	if err := found.Claims(&document); err != nil {
		return nil, err
	}
	if document.Issuer != p.Issuer {
		return nil, fmt.Errorf("%s names the issuer %q, but oidc.issuer is %q", base, document.Issuer, p.Issuer)
	}

	endpoint := found.Endpoint()
	endpoint.TokenURL = p.internal(endpoint.TokenURL)
	endpoint.AuthStyle = oauth2.AuthStyleInHeader
	keys := oidc.NewRemoteKeySet(ctx, p.internal(document.JWKS))
	return &endpoints{
		oauth: oauth2.Config{
			ClientID:     p.ClientID,
			ClientSecret: p.ClientSecret,
			Endpoint:     endpoint,
			Scopes:       []string{oidc.ScopeOpenID, "profile", "email"},
		},
		verifier: oidc.NewVerifier(p.Issuer, keys, &oidc.Config{
			ClientID: p.ClientID,
			// Only algorithms whose signing key the provider alone holds.
			SupportedSigningAlgs: []string{
				oidc.RS256, oidc.RS384, oidc.RS512, oidc.PS256, oidc.PS384, oidc.PS512,
				oidc.ES256, oidc.ES384, oidc.ES512, oidc.EdDSA,
			},
		}),
		signOut: document.SignOut,
	}, nil
}

func (p *provider) internal(endpoint string) string {
	if path, ok := strings.CutPrefix(endpoint, strings.TrimSuffix(p.Issuer, "/")); ok && p.InternalURL != "" {
		return p.InternalURL + path
	}
	return endpoint
}

func (p *provider) signInURL(ctx context.Context, callbackURL string, attempt Attempt) (string, error) {
	found, err := p.endpoints(ctx)
	if err != nil {
		return "", err
	}
	oauth := found.oauth
	oauth.RedirectURL = callbackURL
	return oauth.AuthCodeURL(attempt.State,
		oidc.Nonce(attempt.Nonce),
		oauth2.S256ChallengeOption(attempt.Verifier),
		oauth2.SetAuthURLParam("prompt", "select_account"),
	), nil
}

func (p *provider) identify(ctx context.Context, callbackURL, code string, attempt Attempt) (identity, string, error) {
	found, err := p.endpoints(ctx)
	if err != nil {
		return identity{}, "", err
	}
	oauth := found.oauth
	oauth.RedirectURL = callbackURL
	tokens, err := oauth.Exchange(oidc.ClientContext(ctx, p.client), code, oauth2.VerifierOption(attempt.Verifier))
	if err != nil {
		return identity{}, "", fmt.Errorf("exchange the code: %w", err)
	}
	raw, ok := tokens.Extra("id_token").(string)
	if !ok {
		return identity{}, "", errors.New("the identity provider sent no ID token")
	}
	token, err := found.verifier.Verify(ctx, raw)
	if err != nil {
		return identity{}, "", fmt.Errorf("check the ID token: %w", err)
	}
	if token.Nonce != attempt.Nonce {
		return identity{}, "", errors.New("check the ID token: it was made for another sign-in")
	}
	var claims struct {
		AuthorizedParty string `json:"azp"`
		Email           string `json:"email"`
		EmailVerified   bool   `json:"email_verified"`
		Name            string `json:"name"`
	}
	if err := token.Claims(&claims); err != nil {
		return identity{}, "", fmt.Errorf("read the ID token: %w", err)
	}
	if claims.AuthorizedParty != "" && claims.AuthorizedParty != p.ClientID {
		return identity{}, "", fmt.Errorf("check the ID token: it was made for the client %q", claims.AuthorizedParty)
	}
	if token.Subject == "" {
		return identity{}, "", errors.New("check the ID token: it names no subject")
	}
	return identity{
		issuer:        p.Issuer,
		subject:       token.Subject,
		email:         claims.Email,
		emailVerified: claims.EmailVerified,
		name:          claims.Name,
	}, raw, nil
}

func (p *provider) signOutURL(ctx context.Context, idToken, returnURL, state string) (string, error) {
	found, err := p.endpoints(ctx)
	if err != nil {
		return "", err
	}
	if found.signOut == "" {
		return "", nil
	}
	signOut, err := url.Parse(found.signOut)
	if err != nil {
		return "", fmt.Errorf("read the identity provider's end_session_endpoint: %w", err)
	}
	query := signOut.Query()
	query.Set("client_id", p.ClientID)
	query.Set("id_token_hint", idToken)
	query.Set("post_logout_redirect_uri", returnURL)
	query.Set("state", state)
	signOut.RawQuery = query.Encode()
	return signOut.String(), nil
}

func newProvider(p Provider) *provider {
	p.InternalURL = strings.TrimSuffix(p.InternalURL, "/")
	return &provider{Provider: p, client: &http.Client{Timeout: 10 * time.Second}}
}
