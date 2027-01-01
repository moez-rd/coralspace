package api_test

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

func (p platform) postForm(t *testing.T, form url.Values, header http.Header) answer {
	t.Helper()
	return p.postTo(t, "/oauth/token", form, header)
}

func (p platform) postTo(t *testing.T, path string, form url.Values, header http.Header) answer {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, p.url+path, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	maps.Copy(req.Header, header)
	got, _ := do(t, http.DefaultClient, req)
	return got
}

func clientCredentials(id, secret string) url.Values {
	return url.Values{"grant_type": {"client_credentials"}, "client_id": {id}, "client_secret": {secret}, "scope": {"catalog"}}
}

func (p platform) token(t *testing.T, of newSecret) string {
	t.Helper()
	got := p.postForm(t, clientCredentials(of.Account.ID, of.Secret), nil)
	var issued struct {
		Token string `json:"access_token"`
	}
	if err := json.Unmarshal([]byte(got.body), &issued); err != nil || got.status != http.StatusOK {
		t.Fatalf("get a token = %d %s", got.status, got.body)
	}
	return issued.Token
}

func mustRefuseToken(t *testing.T, got answer, status int, reason string) {
	t.Helper()
	var refusal struct {
		Error       string
		Description string `json:"error_description"`
	}
	if err := json.Unmarshal([]byte(got.body), &refusal); err != nil || got.status != status || refusal.Error != reason || refusal.Description == "" {
		t.Errorf("answer = %d %s, want %d %s", got.status, got.body, status, reason)
	}
	if got.header.Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q", got.header.Get("Cache-Control"))
	}
}

func (p platform) publicKeys(t *testing.T) jose.JSONWebKeySet {
	t.Helper()
	got := request(t, http.MethodGet, p.url+"/.well-known/jwks.json")
	var keys jose.JSONWebKeySet
	if err := json.Unmarshal([]byte(got.body), &keys); err != nil || got.status != http.StatusOK {
		t.Fatalf("public keys = %d %s", got.status, got.body)
	}
	return keys
}

func (p platform) keyIDs(t *testing.T) []string {
	t.Helper()
	ids := []string{}
	for _, key := range p.publicKeys(t).Keys {
		ids = append(ids, key.KeyID)
	}
	slices.Sort(ids)
	return ids
}

func parse(t *testing.T, token string) *jwt.JSONWebToken {
	t.Helper()
	parsed, err := jwt.ParseSigned(token, []jose.SignatureAlgorithm{jose.RS256})
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func signedBy(t *testing.T, token string) string {
	t.Helper()
	return parse(t, token).Headers[0].KeyID
}

func (p platform) asCatalogClient(t *testing.T, token, path string) answer {
	t.Helper()
	return p.sendToCatalog(t, token, http.MethodGet, path, "")
}

func (p platform) sendToCatalog(t *testing.T, token, method, path, body string) answer {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, p.url+"/iceberg/v1/"+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	got, _ := do(t, http.DefaultClient, req)
	return got
}

// The catalog takes the token if it answers that there is no such warehouse.
func (p platform) takes(t *testing.T, token string) bool {
	t.Helper()
	switch got := p.asCatalogClient(t, token, "config?warehouse=sales/nothing"); got.status {
	case http.StatusNotFound:
		return true
	case http.StatusUnauthorized:
		return false
	default:
		t.Fatalf("answer = %d %s", got.status, got.body)
		return false
	}
}

func startWithAccount(t *testing.T) (platform, *browser, newSecret) {
	t.Helper()
	platform, owner, _, _ := startWithMember(t, "sales")
	return platform, owner, owner.createAccount("sales", "spark")
}

func TestServiceAccountGetsATokenForItsCredentials(t *testing.T) {
	platform, _, spark := startWithAccount(t)
	basic := http.Header{"Authorization": {"Basic " + base64.StdEncoding.EncodeToString([]byte(spark.Account.ID+":"+spark.Secret))}}
	grantType := url.Values{"grant_type": {"client_credentials"}}
	for how, got := range map[string]answer{
		"in the form":                      platform.postForm(t, clientCredentials(spark.Account.ID, spark.Secret), nil),
		"in the header":                    platform.postForm(t, grantType, basic),
		"in the header, id also in a form": platform.postForm(t, url.Values{"grant_type": {"client_credentials"}, "client_id": {spark.Account.ID}}, basic),
	} {
		t.Run(how, func(t *testing.T) {
			var issued struct {
				Token     string `json:"access_token"`
				Type      string `json:"token_type"`
				ExpiresIn int    `json:"expires_in"`
			}
			if err := json.Unmarshal([]byte(got.body), &issued); err != nil || got.status != http.StatusOK {
				t.Fatalf("answer = %d %s", got.status, got.body)
			}
			if issued.Type != "Bearer" || issued.ExpiresIn != 3600 || got.header.Get("Cache-Control") != "no-store" {
				t.Errorf("answer = %v %s", got.header, got.body)
			}
			if !platform.takes(t, issued.Token) {
				t.Error("the catalog refuses the token")
			}
		})
	}
}

func TestTokenNamesItsServiceAccountAndIsCheckedWithThePublishedKey(t *testing.T) {
	platform, owner, spark := startWithAccount(t)
	before := time.Now().Truncate(time.Second)
	token := platform.token(t, spark)
	keys := platform.publicKeys(t)
	if len(keys.Keys) != 1 {
		t.Fatalf("%d keys are published", len(keys.Keys))
	}
	key := keys.Keys[0]
	if !key.IsPublic() || key.Algorithm != "RS256" || key.Use != "sig" || key.KeyID != signedBy(t, token) {
		t.Errorf("published %+v", key)
	}
	var said struct {
		jwt.Claims
		Project string `json:"project"`
		Kind    string `json:"kind"`
	}
	if err := parse(t, token).Claims(key, &said); err != nil {
		t.Fatal(err)
	}
	if said.Issuer != platform.url || said.Subject != spark.Account.ID || said.Kind != "service_account" {
		t.Errorf("claims = %+v", said)
	}
	if issued := said.IssuedAt.Time(); issued.Before(before) || said.Expiry.Time().Sub(issued) != time.Hour {
		t.Errorf("issued at %s, expires at %s", issued, said.Expiry.Time())
	}
	var ofLoader struct {
		Project string `json:"project"`
	}
	loader := platform.token(t, owner.createAccount("sales", "loader"))
	if err := parse(t, loader).Claims(key, &ofLoader); err != nil || ofLoader.Project == "" || ofLoader.Project != said.Project {
		t.Errorf("the projects of two accounts of one project = %q, %q, %v", said.Project, ofLoader.Project, err)
	}
}

func TestWrongCredentialsGetNoToken(t *testing.T) {
	platform, owner, spark := startWithAccount(t)
	loader := owner.createAccount("sales", "loader")
	want := platform.postForm(t, clientCredentials(spark.Account.ID, "wrong"), nil)
	if want.header.Get("WWW-Authenticate") == "" {
		t.Error("the refusal names no way to sign in")
	}
	for name, form := range map[string]url.Values{
		"a wrong secret":              clientCredentials(spark.Account.ID, "wrong"),
		"a secret in another case":    clientCredentials(spark.Account.ID, strings.ToLower(spark.Secret)),
		"only the end of the secret":  clientCredentials(spark.Account.ID, spark.Account.Secrets[0].Ending),
		"the id of the secret":        clientCredentials(spark.Account.ID, spark.Account.Secrets[0].ID),
		"a secret of another account": clientCredentials(spark.Account.ID, loader.Secret),
		"an unknown account":          clientCredentials("00000000-0000-0000-0000-000000000000", spark.Secret),
		"the name of the account":     clientCredentials("spark", spark.Secret),
	} {
		t.Run(name, func(t *testing.T) {
			got := platform.postForm(t, form, nil)
			mustRefuseToken(t, got, 401, "invalid_client")
			if got.body != want.body {
				t.Errorf("the refusal %s can be told from %s", got.body, want.body)
			}
		})
	}
}

func TestTokenRequestFollowsOAuth(t *testing.T) {
	platform, _, spark := startWithAccount(t)
	good := clientCredentials(spark.Account.ID, spark.Secret)
	with := func(name string, values ...string) url.Values {
		form := maps.Clone(good)
		form[name] = values
		return form
	}
	basic := http.Header{"Authorization": {"Basic " + base64.StdEncoding.EncodeToString([]byte(spark.Account.ID+":"+spark.Secret))}}
	badBasic := http.Header{"Authorization": {"Basic " + base64.StdEncoding.EncodeToString([]byte("%zz:"+spark.Secret))}}
	for name, test := range map[string]struct {
		form   url.Values
		header http.Header
		reason string
	}{
		"no grant type":                {with("grant_type"), nil, "invalid_request"},
		"token exchange":               {with("grant_type", "urn:ietf:params:oauth:grant-type:token-exchange"), nil, "unsupported_grant_type"},
		"a password":                   {with("grant_type", "password"), nil, "unsupported_grant_type"},
		"no client id":                 {with("client_id"), nil, "invalid_request"},
		"no secret":                    {with("client_secret"), nil, "invalid_request"},
		"two client ids":               {with("client_id", spark.Account.ID, spark.Account.ID), nil, "invalid_request"},
		"the secret in two places":     {good, basic, "invalid_request"},
		"a header that cannot be read": {with("client_secret"), badBasic, "invalid_request"},
		"another content type":         {good, http.Header{"Content-Type": {"application/json"}}, "invalid_request"},
		"a form that is too large":     {with("scope", strings.Repeat("x", 100_000)), nil, "invalid_request"},
	} {
		t.Run(name, func(t *testing.T) { mustRefuseToken(t, platform.postForm(t, test.form, test.header), 400, test.reason) })
	}

	mustRefuseToken(t, platform.postTo(t, "/oauth/token?"+good.Encode(), nil, nil), 400, "invalid_request")
	if got := request(t, http.MethodGet, platform.url+"/oauth/token?"+good.Encode()); got.status != http.StatusNotFound {
		t.Errorf("GET = %d %s", got.status, got.body)
	}
}

func TestSecretIsReplacedWithoutAGap(t *testing.T) {
	platform, owner, old := startWithAccount(t)
	next := owner.createSecret("sales", old.Account.ID)
	token := platform.token(t, old)
	platform.token(t, next)

	owner.revoke("sales", old.Account.ID, old.Account.Secrets[0].ID)
	mustRefuseToken(t, platform.postForm(t, clientCredentials(old.Account.ID, old.Secret), nil), 401, "invalid_client")
	platform.token(t, next)
	if !platform.takes(t, token) {
		t.Error("a token that the revoked secret got is refused before it expires")
	}
	platform.clock.advance(time.Hour + time.Second)
	if platform.takes(t, token) {
		t.Error("a token that the revoked secret got works after an hour")
	}
}

func TestLastUseOfASecretIsRecorded(t *testing.T) {
	platform, owner, first := startWithAccount(t)
	account := first.Account.ID
	second := owner.createSecret("sales", account)
	platform.postForm(t, clientCredentials(account, "wrong"), nil)
	owner.enableAccount("sales", account, false)
	platform.postForm(t, clientCredentials(account, second.Secret), nil)
	owner.enableAccount("sales", account, true)
	for _, secret := range owner.account("sales", account).Secrets {
		if secret.LastUsedAt != nil {
			t.Errorf("after refused tries only, secret %s was used at %s", secret.Ending, secret.LastUsedAt)
		}
	}

	platform.token(t, second)
	secrets := owner.account("sales", account).Secrets
	if secrets[0].LastUsedAt != nil || secrets[1].LastUsedAt == nil || secrets[1].LastUsedAt.Before(secrets[1].CreatedAt) {
		t.Fatalf("after the second was used, secrets = %+v", secrets)
	}
	platform.token(t, second)
	if again := owner.account("sales", account).Secrets[1].LastUsedAt; !again.After(*secrets[1].LastUsedAt) {
		t.Errorf("used again at %s, before that at %s", again, secrets[1].LastUsedAt)
	}
}

func TestTokenExpiresAfterAnHour(t *testing.T) {
	platform, _, spark := startWithAccount(t)
	token := platform.token(t, spark)
	platform.clock.advance(59 * time.Minute)
	if !platform.takes(t, token) {
		t.Error("the token is refused before an hour is over")
	}
	platform.clock.advance(time.Minute + time.Second)
	if platform.takes(t, token) {
		t.Error("the token works after an hour")
	}
}

func TestDisabledServiceAccountIsRefusedAtTheNextRequest(t *testing.T) {
	platform, owner, spark := startWithAccount(t)
	loader := owner.createAccount("sales", "loader")
	token, other := platform.token(t, spark), platform.token(t, loader)

	owner.enableAccount("sales", spark.Account.ID, false)
	if platform.takes(t, token) {
		t.Error("the token of a disabled account works")
	}
	mustRefuseToken(t, platform.postForm(t, clientCredentials(spark.Account.ID, spark.Secret), nil), 401, "invalid_client")
	if !platform.takes(t, other) {
		t.Error("the token of another account is refused")
	}
	owner.enableAccount("sales", spark.Account.ID, true)
	if !platform.takes(t, token) {
		t.Error("the token is refused once the account is enabled again")
	}
	platform.token(t, spark)
}

func TestDeletedServiceAccountIsRefusedAtTheNextRequest(t *testing.T) {
	platform, owner, spark := startWithAccount(t)
	token := platform.token(t, spark)
	owner.deleteAccount("sales", spark.Account.ID)
	owner.createAccount("sales", "spark")
	if platform.takes(t, token) {
		t.Error("the token of a deleted account works")
	}
	mustRefuseToken(t, platform.postForm(t, clientCredentials(spark.Account.ID, spark.Secret), nil), 401, "invalid_client")
}

func TestDeletedProjectTakesItsServiceAccounts(t *testing.T) {
	platform, _, spark := startWithAccount(t)
	token := platform.token(t, spark)
	admin := platform.signIn(t, citra)
	if got := admin.call("DELETE", "/api/platform/projects/sales", nil, nil); got.status != http.StatusNoContent {
		t.Fatalf("delete the project = %d %s", got.status, got.body)
	}
	if platform.takes(t, token) {
		t.Error("the token works")
	}
	mustRefuseToken(t, platform.postForm(t, clientCredentials(spark.Account.ID, spark.Secret), nil), 401, "invalid_client")
	admin.create("sales", "ana@example.test")
	if got := platform.signIn(t, ana).accounts("sales"); len(got) != 0 {
		t.Errorf("a new project of that name has %+v", got)
	}
}

func TestPlatformAPIRefusesTokensOfServiceAccounts(t *testing.T) {
	platform, _, spark := startWithAccount(t)
	header := http.Header{"Authorization": {"Bearer " + platform.token(t, spark)}, "Origin": {platform.url}}
	client := platform.browser(t)
	for _, path := range []string{"/api/me", "/api/projects/sales", "/api/projects/sales/catalogs", accountsOfSales, "/api/projects/sales/grants"} {
		if got := client.send("GET", path, header); got.status != http.StatusUnauthorized {
			t.Errorf("GET %s = %d %s", path, got.status, got.body)
		}
	}
	client.setCookie(&http.Cookie{Name: "coralspace_session", Value: platform.token(t, spark)})
	if got := client.open("/api/me"); got.status != http.StatusUnauthorized {
		t.Errorf("with the token as session = %d %s", got.status, got.body)
	}
}

func sign(t *testing.T, algorithm jose.SignatureAlgorithm, key any, keyID string, said any) string {
	t.Helper()
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: algorithm, Key: jose.JSONWebKey{Key: key, KeyID: keyID}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	token, err := jwt.Signed(signer).Claims(said).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestForgedTokenIsRefused(t *testing.T) {
	platform, owner, spark := startWithAccount(t)
	token := platform.token(t, spark)
	published := platform.publicKeys(t).Keys[0]
	var said map[string]any
	if err := parse(t, token).Claims(published, &said); err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(token, ".")
	encode := base64.RawURLEncoding.EncodeToString
	own, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	loader := maps.Clone(said)
	loader["sub"] = owner.createAccount("sales", "loader").Account.ID
	asLoader, err := json.Marshal(loader)
	if err != nil {
		t.Fatal(err)
	}
	public := x509.MarshalPKCS1PublicKey(published.Key.(*rsa.PublicKey))

	if !platform.takes(t, token) {
		t.Fatal("the token that is forged from does not work")
	}
	for name, forged := range map[string]string{
		"text":                     "token",
		"the secret":               spark.Secret,
		"other claims":             parts[0] + "." + encode(asLoader) + "." + parts[2],
		"no signature":             parts[0] + "." + parts[1] + ".",
		"no algorithm":             encode([]byte(`{"alg":"none"}`)) + "." + parts[1] + ".",
		"another key":              sign(t, jose.RS256, own, "another", said),
		"another key by our id":    sign(t, jose.RS256, own, published.KeyID, said),
		"the public key as secret": sign(t, jose.HS256, public, published.KeyID, said),
	} {
		t.Run(name, func(t *testing.T) {
			if platform.takes(t, forged) {
				t.Error("the catalog takes it")
			}
		})
	}
}

func TestTokensOutliveARestart(t *testing.T) {
	platform, _, spark := startWithAccount(t)
	token := platform.token(t, spark)
	keys := platform.keyIDs(t)

	restarted := start(t, settings{databaseURL: platform.databaseURL, publicURL: platform.url})
	if !restarted.takes(t, token) || !restarted.takes(t, restarted.token(t, spark)) {
		t.Error("a token is refused after a restart")
	}
	if got := restarted.keyIDs(t); !slices.Equal(got, keys) {
		t.Errorf("keys = %q, before the restart %q", got, keys)
	}
}

func TestTokenOfAnotherIssuerIsRefused(t *testing.T) {
	platform, _, spark := startWithAccount(t)
	moved := start(t, settings{databaseURL: platform.databaseURL, publicURL: "https://lake.example.test"})
	if moved.takes(t, platform.token(t, spark)) {
		t.Error("the token that names another issuer works")
	}
	if !moved.takes(t, moved.token(t, spark)) {
		t.Error("its own token is refused")
	}
}

func TestSigningKeyOpensOnlyWithTheSecretsKey(t *testing.T) {
	platform, _, spark := startWithAccount(t)
	platform.token(t, spark)
	other := start(t, settings{
		databaseURL: platform.databaseURL, publicURL: platform.url, secretsKey: base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32))),
	})
	mustRefuseToken(t, other.postForm(t, clientCredentials(spark.Account.ID, spark.Secret), nil), 500, "server_error")
}

func TestSigningKeyIsReplacedEverySevenDays(t *testing.T) {
	platform, _, spark := startWithAccount(t)
	const day = 24 * time.Hour
	old := signedBy(t, platform.token(t, spark))

	platform.clock.advance(7*day - time.Hour - time.Minute)
	if got := platform.keyIDs(t); !slices.Equal(got, []string{old}) {
		t.Errorf("more than an hour before the change, keys = %q", got)
	}
	platform.clock.advance(2 * time.Minute)
	published := platform.keyIDs(t)
	if len(published) != 2 || !slices.Contains(published, old) {
		t.Fatalf("within an hour of the change, keys = %q, the old one is %s", published, old)
	}
	next := published[0]
	if next == old {
		next = published[1]
	}

	platform.clock.advance(58 * time.Minute)
	last := platform.token(t, spark)
	if got := signedBy(t, last); got != old {
		t.Error("the new key signs before it was published for an hour")
	}
	platform.clock.advance(2 * time.Minute)
	first := platform.token(t, spark)
	if got := signedBy(t, first); got != next {
		t.Errorf("after seven days, %s signs, want %s", got, next)
	}
	if !platform.takes(t, first) || !platform.takes(t, last) {
		t.Error("a token is refused around the change")
	}

	platform.clock.advance(57 * time.Minute)
	if got := platform.keyIDs(t); !slices.Equal(got, published) || !platform.takes(t, last) {
		t.Errorf("while a token of the old key lives, keys = %q", got)
	}
	// The token of a run lives up to 12 h and 10 min.
	platform.clock.advance(11*time.Hour + 9*time.Minute)
	if got := platform.keyIDs(t); !slices.Equal(got, published) {
		t.Errorf("while the token of a run may live, keys = %q", got)
	}
	platform.clock.advance(4 * time.Minute)
	if got := platform.keyIDs(t); !slices.Equal(got, []string{next}) {
		t.Errorf("once the tokens of the old key have expired, keys = %q, want %s", got, next)
	}
	platform.clock.advance(7*day - 13*time.Hour)
	if got := platform.keyIDs(t); len(got) != 2 || !slices.Contains(got, next) || slices.Contains(got, old) {
		t.Errorf("a week later, keys = %q", got)
	}
}

func TestSigningKeyWaitsForItsHourAfterALongBreak(t *testing.T) {
	platform, _, spark := startWithAccount(t)
	old := signedBy(t, platform.token(t, spark))
	platform.clock.advance(30 * 24 * time.Hour)
	token := platform.token(t, spark)
	if got := signedBy(t, token); got != old || !platform.takes(t, token) {
		t.Errorf("%s signs, want the published %s", got, old)
	}
	if got := platform.keyIDs(t); len(got) != 2 {
		t.Errorf("keys = %q", got)
	}
	platform.clock.advance(time.Hour)
	if got := signedBy(t, platform.token(t, spark)); got == old {
		t.Error("the old key still signs an hour later")
	}
}

func TestFirstTokensAskedForAtOnceShareOneKey(t *testing.T) {
	platform, _, spark := startWithAccount(t)
	var requests sync.WaitGroup
	for range 6 {
		requests.Go(func() {
			if !platform.takes(t, platform.token(t, spark)) {
				t.Error("a token is refused")
			}
		})
	}
	requests.Wait()
	if got := platform.keyIDs(t); len(got) != 1 {
		t.Errorf("keys = %q", got)
	}
}
