package api_test

import (
	"bytes"
	"cmp"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/coreos/go-oidc/v3/oidc/oidctest"
	"golang.org/x/oauth2"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/api"
	"github.com/moez-rd/coralspace/internal/catalog"
	"github.com/moez-rd/coralspace/internal/connection"
	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/db/dbtest"
	"github.com/moez-rd/coralspace/internal/egress"
	"github.com/moez-rd/coralspace/internal/memory"
	"github.com/moez-rd/coralspace/internal/project"
	"github.com/moez-rd/coralspace/internal/run"
	"github.com/moez-rd/coralspace/internal/sql"
	"github.com/moez-rd/coralspace/internal/storage"
	"github.com/moez-rd/coralspace/internal/tool"
)

const (
	// Only the test's browser can resolve this host. serve must use the internal URL.
	providerHost = "id.example.test"
	issuer       = "http://" + providerHost + "/realms/lake"
	clientID     = "lake"
	clientSecret = "client-secret"
)

type claims map[string]any

var (
	ana = claims{"sub": "1", "email": "ana@example.test", "email_verified": true, "name": "Ana Wijaya"}
	// Ana's email, but another account at the provider.
	otherAna = claims{"sub": "3", "email": "Ana@example.test", "email_verified": true, "name": "Ana Lestari"}
	budi     = claims{"sub": "2", "email": "budi@example.test", "email_verified": true, "name": "Budi Santoso"}
)

func (c claims) with(more claims) claims {
	all := maps.Clone(c)
	maps.Copy(all, more)
	return all
}

type provider struct {
	server *httptest.Server
	key    *ecdsa.PrivateKey
	keyID  string

	// Who presses "sign in" on its page.
	user claims
	// Set to change what it says about itself.
	document claims
	down     bool
	codes    map[string]url.Values
	signOuts []url.Values
}

func newProvider(t *testing.T) *provider {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	p := &provider{key: key, keyID: "1", user: ana, codes: map[string]url.Values{}}
	keys := &oidctest.Server{PublicKeys: []oidctest.PublicKey{{PublicKey: key.Public(), KeyID: "1", Algorithm: oidc.ES256}}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /realms/lake/.well-known/openid-configuration", p.discovery)
	mux.HandleFunc("GET /realms/lake/auth", p.signIn)
	mux.HandleFunc("POST /realms/lake/token", p.token)
	mux.Handle("GET /realms/lake/keys", http.StripPrefix("/realms/lake", keys))
	mux.HandleFunc("GET /realms/lake/logout", p.signOut)
	p.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p.down {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(p.server.Close)
	return p
}

func (p *provider) discovery(w http.ResponseWriter, _ *http.Request) {
	_ = json.NewEncoder(w).Encode(claims{
		"issuer":                 issuer,
		"authorization_endpoint": issuer + "/auth",
		"token_endpoint":         issuer + "/token",
		"jwks_uri":               issuer + "/keys",
		"end_session_endpoint":   issuer + "/logout",
	}.with(p.document))
}

func (p *provider) signIn(w http.ResponseWriter, r *http.Request) {
	asked := r.URL.Query()
	answer := url.Values{"state": {asked.Get("state")}}
	if p.user == nil {
		answer.Set("error", "access_denied")
	} else {
		code := rand.Text()
		p.codes[code] = asked
		answer.Set("code", code)
	}
	http.Redirect(w, r, asked.Get("redirect_uri")+"?"+answer.Encode(), http.StatusFound)
}

func (p *provider) token(w http.ResponseWriter, r *http.Request) {
	id, secret, _ := r.BasicAuth()
	asked, known := p.codes[r.PostFormValue("code")]
	delete(p.codes, r.PostFormValue("code"))
	if id != clientID || secret != clientSecret || !known ||
		r.PostFormValue("redirect_uri") != asked.Get("redirect_uri") ||
		asked.Get("code_challenge_method") != "S256" ||
		oauth2.S256ChallengeFromVerifier(r.PostFormValue("code_verifier")) != asked.Get("code_challenge") {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(claims{"error": "invalid_grant"})
		return
	}
	token, err := json.Marshal(claims{
		"iss": issuer, "aud": clientID, "azp": clientID, "nonce": asked.Get("nonce"),
		"iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix(),
	}.with(p.user))
	if err != nil {
		panic(err)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(claims{
		"access_token": "unused", "token_type": "Bearer",
		"id_token": oidctest.SignIDToken(p.key, p.keyID, oidc.ES256, string(token)),
	})
}

func (p *provider) signOut(w http.ResponseWriter, r *http.Request) {
	asked := r.URL.Query()
	p.signOuts = append(p.signOuts, asked)
	http.Redirect(w, r, asked.Get("post_logout_redirect_uri")+"?state="+asked.Get("state"), http.StatusFound)
}

type settings struct {
	console         fs.FS
	publicURL       string
	sessionLifetime time.Duration
	platformAdmins  []string
	// Empty for a new database.
	databaseURL string
	// Empty for one that does not answer.
	storage storage.BuiltIn
	// Empty for the same key at every start.
	secretsKey string
	// Empty for one without a server.
	outside *outside
	tools   []tool.Declaration
	// 0 for more than any test gives.
	totalMemory memory.Amount
	// Nil for the time as it is.
	clock *clock
	// Empty for a free port.
	address string
	// Nil for one that does not answer.
	query http.Handler
	// 0 for two minutes.
	queryTimeLimit time.Duration
	// 0 for two and for three.
	queriesPerPrincipal, queriesPerProject int
}

// The time of tokens and runs.
type clock struct{ ahead atomic.Int64 }

func (c *clock) now() time.Time          { return time.Now().Add(time.Duration(c.ahead.Load())) }
func (c *clock) advance(d time.Duration) { c.ahead.Add(int64(d)) }

type platform struct {
	clock       *clock
	url         string
	database    *db.DB
	databaseURL string
	provider    *provider
	tokens      *access.Tokens
	// Where launchers reach it, and the containers in the network data.
	launcherURL, dataURL string
	stop                 func()
}

const (
	internalURL   = "http://serve:8080"
	launcherToken = "launcher-token"
)

func start(t *testing.T, s settings) platform {
	t.Helper()
	if s.databaseURL == "" {
		s.databaseURL = dbtest.New(t)
	}
	database, err := db.Open(t.Context(), s.databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(database.Close)

	server := httptest.NewUnstartedServer(nil)
	if s.address != "" {
		listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", s.address)
		if err != nil {
			t.Fatal(err)
		}
		_ = server.Listener.Close()
		server.Listener = listener
	}
	address := "http://" + server.Listener.Addr().String()
	if s.publicURL == "" {
		s.publicURL = address
	}
	if s.sessionLifetime == 0 {
		s.sessionLifetime = 12 * time.Hour
	}
	if s.console == nil {
		s.console = builtConsole
	}
	if s.storage.Endpoint == nil {
		nowhere := &url.URL{Scheme: "http", Host: "127.0.0.1:1"}
		s.storage = storage.BuiltIn{Endpoint: nowhere, RunsEndpoint: nowhere, PublishedEndpoint: nowhere}
	}
	if s.secretsKey == "" {
		s.secretsKey = base64.StdEncoding.EncodeToString(make([]byte, 32))
	}
	if s.outside == nil {
		s.outside = &outside{}
	}
	publicURL, err := url.Parse(s.publicURL)
	if err != nil {
		t.Fatal(err)
	}
	sealer, err := db.NewSealer(s.secretsKey)
	if err != nil {
		t.Fatal(err)
	}
	guard := egress.NewGuard([]netip.Prefix{netip.MustParsePrefix(platformSubnet)}, s.outside.resolve, s.outside.dial)
	storages, err := storage.Open(t.Context(), database, sealer, guard, s.storage)
	if err != nil {
		t.Fatal(err)
	}
	idp := newProvider(t)
	users := access.New(database, access.Provider{
		Issuer:       issuer,
		InternalURL:  idp.server.URL + "/realms/lake",
		ClientID:     clientID,
		ClientSecret: clientSecret,
	}, s.sessionLifetime)
	if s.totalMemory == 0 {
		s.totalMemory = 1024 * 1024
	}
	if s.clock == nil {
		s.clock = &clock{}
	}
	tokens := access.NewTokens(database, sealer, s.publicURL, s.clock.now)
	projects := project.New(database, storages, s.platformAdmins, s.totalMemory)
	catalogs := catalog.New(database, projects, storages)
	connections := connection.New(database, projects, sealer, guard)
	tools, err := tool.New(s.tools, tool.Bounds{Memory: 8 * 1024, TimeLimit: tool.TimeLimit(12 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	targets := run.NewTargets(database, projects, connections, tools)
	inside, err := url.Parse(internalURL)
	if err != nil {
		t.Fatal(err)
	}
	runs := run.New(database, projects, catalogs, connections, targets, tokens, inside, s.clock.now)
	if s.query == nil {
		s.query = http.NotFoundHandler()
	}
	query := httptest.NewServer(s.query)
	t.Cleanup(query.Close)
	queryURL, err := url.Parse(query.URL)
	if err != nil {
		t.Fatal(err)
	}
	queries := sql.New(catalogs, tokens, sql.Settings{
		URL: queryURL, TimeLimit: cmp.Or(s.queryTimeLimit, queryTime),
		PerPrincipal: cmp.Or(s.queriesPerPrincipal, 2), PerProject: cmp.Or(s.queriesPerProject, 3),
	})
	server.Config.Handler = checkContract(t, api.Public(database, users, tokens, projects, catalogs, connections, targets, runs, queries, publicURL, s.console))
	server.Start()
	launchers := httptest.NewServer(runs.LauncherAPI(launcherToken))
	watching, stopWatching := context.WithCancel(context.Background())
	data := httptest.NewServer(api.Data(watching, database, tokens, storages))
	var watch sync.WaitGroup
	watch.Go(func() { runs.Watch(watching) })
	stop := sync.OnceFunc(func() {
		stopWatching()
		watch.Wait()
		server.Close()
		launchers.Close()
		data.Close()
	})
	t.Cleanup(stop)
	return platform{s.clock, address, database, s.databaseURL, idp, tokens, launchers.URL, data.URL, stop}
}

type browser struct {
	t        *testing.T
	platform platform
	client   *http.Client
}

func (p platform) browser(t *testing.T) *browser {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	transport := &http.Transport{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		if strings.HasPrefix(address, providerHost+":") {
			address = p.provider.server.Listener.Addr().String()
		}
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}}
	t.Cleanup(transport.CloseIdleConnections)
	return &browser{t, p, &http.Client{Jar: jar, Transport: transport}}
}

type page struct {
	answer
	// Where the browser is after every redirect, without the platform's address.
	at string
}

func (b *browser) send(method, target string, header http.Header) page {
	b.t.Helper()
	return b.sendBody(method, target, header, nil)
}

func (b *browser) sendBody(method, target string, header http.Header, body io.Reader) page {
	b.t.Helper()
	if strings.HasPrefix(target, "/") {
		target = b.platform.url + target
	}
	req, err := http.NewRequestWithContext(b.t.Context(), method, target, body)
	if err != nil {
		b.t.Fatal(err)
	}
	maps.Copy(req.Header, header)
	got, at := do(b.t, b.client, req)
	return page{got, strings.TrimPrefix(at, b.platform.url)}
}

func (b *browser) open(target string) page {
	b.t.Helper()
	return b.send(http.MethodGet, target, nil)
}

// The answer itself, without following where it redirects to.
func (b *browser) step(target string) page {
	b.t.Helper()
	b.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	defer func() { b.client.CheckRedirect = nil }()
	return b.open(target)
}

func (b *browser) signOut() page {
	b.t.Helper()
	return b.send(http.MethodPost, "/auth/logout", http.Header{"Origin": {b.platform.url}})
}

func (b *browser) cookie(name string) *http.Cookie {
	b.t.Helper()
	at, err := url.Parse(b.platform.url + "/auth/callback")
	if err != nil {
		b.t.Fatal(err)
	}
	for _, cookie := range b.client.Jar.Cookies(at) {
		if cookie.Name == name {
			return cookie
		}
	}
	return nil
}

func (b *browser) setCookie(cookie *http.Cookie) {
	b.t.Helper()
	at, err := url.Parse(b.platform.url)
	if err != nil {
		b.t.Fatal(err)
	}
	b.client.Jar.SetCookies(at, []*http.Cookie{cookie})
}

// Sends the body as the console does, and reads a good answer into `into`, unless that is nil.
func (b *browser) call(method, target string, body, into any) page {
	b.t.Helper()
	text, err := json.Marshal(body)
	if err != nil {
		b.t.Fatal(err)
	}
	header := http.Header{"Origin": {b.platform.url}, "Content-Type": {"application/json"}}
	got := b.sendBody(method, target, header, bytes.NewReader(text))
	if into != nil && got.status < 300 {
		if err := json.Unmarshal([]byte(got.body), into); err != nil {
			b.t.Fatalf("%s %s = %d %q: %v", method, target, got.status, got.body, err)
		}
	}
	return got
}

type me struct{ ID, Email, Name string }

func (b *browser) me() (status int, user me) {
	b.t.Helper()
	got := b.open("/api/me")
	if got.status == http.StatusOK {
		if err := json.Unmarshal([]byte(got.body), &user); err != nil {
			b.t.Fatal(err)
		}
	}
	return got.status, user
}

func (b *browser) mustBeSignedIn() me {
	b.t.Helper()
	status, user := b.me()
	if status != http.StatusOK {
		b.t.Fatalf("GET /api/me = %d, want 200", status)
	}
	return user
}

func (b *browser) mustBeSignedOut() {
	b.t.Helper()
	if status, _ := b.me(); status != http.StatusUnauthorized {
		b.t.Fatalf("GET /api/me = %d, want 401", status)
	}
}
