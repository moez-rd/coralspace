package api_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/moez-rd/coralspace/internal/api"
)

func TestUserSignsInAndLandsWhereTheyWanted(t *testing.T) {
	browser := start(t, settings{}).browser(t)
	browser.mustBeSignedOut()

	if got := browser.open("/auth/login?next=/alpha/runs%3Fstate%3Dfailed"); got.at != "/alpha/runs?state=failed" || got.body != consolePage {
		t.Errorf("landed on %q", got.at)
	}
	user := browser.mustBeSignedIn()
	if user.Email != "ana@example.test" || user.Name != "Ana Wijaya" || user.ID == "" {
		t.Errorf("me = %+v", user)
	}
}

func TestSignInBegunAtAnotherAddressEndsAtThePublicOne(t *testing.T) {
	platform := start(t, settings{})
	browser := platform.browser(t)
	other := strings.Replace(platform.url, "127.0.0.1", "localhost", 1)
	if got := browser.open(other + "/auth/login?next=/alpha"); got.at != "/alpha" {
		t.Errorf("landed on %q", got.at)
	}
	browser.mustBeSignedIn()
}

func TestSignInWorksBehindAProxyThatChangesTheHost(t *testing.T) {
	var serve *url.URL
	proxy := httptest.NewServer(&httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) { r.SetURL(serve) }})
	defer proxy.Close()
	platform := start(t, settings{publicURL: proxy.URL})
	var err error
	if serve, err = url.Parse(platform.url); err != nil {
		t.Fatal(err)
	}
	browser := platform.browser(t)
	if got := browser.open(proxy.URL + "/auth/login?next=/alpha"); got.at != proxy.URL+"/alpha" {
		t.Errorf("landed on %q", got.at)
	}
	browser.mustBeSignedIn()
}

func TestSignInsBegunInTwoTabsBothWork(t *testing.T) {
	browser := start(t, settings{}).browser(t)
	callbacks := map[string]string{}
	for _, next := range []string{"/alpha", "/beta"} {
		callbacks[next] = browser.step(browser.step("/auth/login?next=" + next).header.Get("Location")).header.Get("Location")
	}
	for next, callback := range callbacks {
		if got := browser.open(callback); got.at != next {
			t.Errorf("landed on %q, want %q", got.at, next)
		}
	}
	browser.mustBeSignedIn()
}

func TestSignInAsksTheProviderForACodeWithPKCEAndTheAccount(t *testing.T) {
	platform := start(t, settings{})
	got := platform.browser(t).step("/auth/login")
	target, err := url.Parse(got.header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if at := target.Scheme + "://" + target.Host + target.Path; at != issuer+"/auth" {
		t.Errorf("sent to %s, want the provider's public address", at)
	}
	query := target.Query()
	for name, want := range map[string]string{
		"response_type":         "code",
		"client_id":             clientID,
		"redirect_uri":          platform.url + "/auth/callback",
		"scope":                 "openid profile email",
		"code_challenge_method": "S256",
		"prompt":                "select_account",
	} {
		if got := query.Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	for _, name := range []string{"state", "nonce", "code_challenge"} {
		if query.Get(name) == "" {
			t.Errorf("%s is empty", name)
		}
	}
}

func TestUserStaysTheSameWhenTheirEmailAndNameChange(t *testing.T) {
	platform := start(t, settings{})
	browser := platform.browser(t)
	browser.open("/auth/login")
	before := browser.mustBeSignedIn()

	platform.provider.user = ana.with(claims{"email": "ana.putri@example.test", "name": "Ana Putri"})
	browser.open("/auth/login")
	after := browser.mustBeSignedIn()
	if want := (me{before.ID, "ana.putri@example.test", "Ana Putri"}); after != want {
		t.Errorf("me = %+v, want %+v", after, want)
	}

	platform.provider.user = budi
	other := platform.browser(t)
	other.open("/auth/login")
	if got := other.mustBeSignedIn(); got.ID == before.ID {
		t.Error("two users have one id")
	}
}

func TestUserWithoutANameGoesByTheirEmail(t *testing.T) {
	platform := start(t, settings{})
	platform.provider.user = ana.with(claims{"name": nil})
	browser := platform.browser(t)
	browser.open("/auth/login")
	if got := browser.mustBeSignedIn(); got.Name != "ana@example.test" {
		t.Errorf("name = %q", got.Name)
	}
}

func TestUnverifiedEmailIsRefused(t *testing.T) {
	for name, user := range map[string]claims{
		"not verified":     ana.with(claims{"email_verified": false}),
		"nothing about it": ana.with(claims{"email_verified": nil}),
		"no email":         ana.with(claims{"email": nil}),
	} {
		t.Run(name, func(t *testing.T) {
			platform := start(t, settings{})
			platform.provider.user = user
			browser := platform.browser(t)
			if got := browser.open("/auth/login"); got.at != "/sign-in?state=email-unverified" {
				t.Errorf("landed on %q", got.at)
			}
			browser.mustBeSignedOut()
			if len(platform.provider.signOuts) != 1 {
				t.Error("still signed in at the provider, so another account cannot be picked")
			}
		})
	}
}

func TestEmailOfAnotherUserIsRefused(t *testing.T) {
	platform := start(t, settings{})
	platform.browser(t).open("/auth/login")

	platform.provider.user = otherAna
	browser := platform.browser(t)
	if got := browser.open("/auth/login"); got.at != "/sign-in?state=email-taken" {
		t.Errorf("landed on %q", got.at)
	}
	browser.mustBeSignedOut()
}

func TestSignInThatThisBrowserDidNotStartIsRefused(t *testing.T) {
	// Changes one value that the browser keeps between the start and the end of a sign-in.
	change := func(key string) func(*browser, string) string {
		return func(b *browser, callback string) string {
			cookie := b.cookie("coralspace_sign_in_" + stateIn(t, callback))
			text, err := base64.RawURLEncoding.DecodeString(cookie.Value)
			if err != nil {
				t.Fatal(err)
			}
			var kept map[string]string
			if err := json.Unmarshal(text, &kept); err != nil {
				t.Fatal(err)
			}
			if kept[key] == "" {
				t.Fatalf("the browser keeps no %s: %v", key, kept)
			}
			kept[key] = strings.Repeat("x", len(kept[key]))
			if text, err = json.Marshal(kept); err != nil {
				t.Fatal(err)
			}
			b.setCookie(&http.Cookie{
				Name: cookie.Name, Value: base64.RawURLEncoding.EncodeToString(text), Path: "/auth/callback",
			})
			return callback
		}
	}
	for name, test := range map[string]struct {
		tamper func(*browser, string) string
		want   string
	}{
		"nothing changed": {func(_ *browser, callback string) string { return callback }, "/"},
		"wrong state in the address": {func(_ *browser, callback string) string {
			return strings.Replace(callback, "state=", "state=x", 1)
		}, "/sign-in?state=expired"},
		"wrong state in the browser": {change("State"), "/sign-in?state=expired"},
		"wrong PKCE verifier":        {change("Verifier"), "/sign-in?state=failed"},
		"wrong nonce":                {change("Nonce"), "/sign-in?state=failed"},
		"wrong code": {func(_ *browser, callback string) string {
			return strings.Replace(callback, "code=", "code=x", 1)
		}, "/sign-in?state=failed"},
		"another browser": {func(b *browser, callback string) string {
			b.client.Jar = b.platform.browser(t).client.Jar
			return callback
		}, "/sign-in?state=expired"},
		"finished before": {func(b *browser, callback string) string {
			b.step(callback)
			b.signOut()
			return callback
		}, "/sign-in?state=expired"},
	} {
		t.Run(name, func(t *testing.T) {
			browser := start(t, settings{}).browser(t)
			callback := browser.step(browser.step("/auth/login").header.Get("Location")).header.Get("Location")
			if got := browser.open(test.tamper(browser, callback)); got.at != test.want {
				t.Errorf("landed on %q, want %q", got.at, test.want)
			}
			if test.want == "/" {
				browser.mustBeSignedIn()
			} else {
				browser.mustBeSignedOut()
			}
		})
	}
}

func TestIDTokenNotMadeForThisSignInIsRefused(t *testing.T) {
	otherKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*provider){
		"another issuer":  func(p *provider) { p.user = ana.with(claims{"iss": "http://other.example.test"}) },
		"another client":  func(p *provider) { p.user = ana.with(claims{"aud": "other"}) },
		"made for others": func(p *provider) { p.user = ana.with(claims{"aud": []string{clientID, "other"}, "azp": "other"}) },
		"expired":         func(p *provider) { p.user = ana.with(claims{"exp": time.Now().Add(-time.Hour).Unix()}) },
		"no subject":      func(p *provider) { p.user = ana.with(claims{"sub": ""}) },
		"another key":     func(p *provider) { p.key = otherKey },
		"unknown key id":  func(p *provider) { p.keyID = "2" },
	} {
		t.Run(name, func(t *testing.T) {
			platform := start(t, settings{})
			change(platform.provider)
			browser := platform.browser(t)
			if got := browser.open("/auth/login"); got.at != "/sign-in?state=failed" {
				t.Errorf("landed on %q", got.at)
			}
			browser.mustBeSignedOut()
		})
	}
}

func TestCancellingAtTheProviderReturnsToSignIn(t *testing.T) {
	platform := start(t, settings{})
	platform.provider.user = nil
	if got := platform.browser(t).open("/auth/login"); got.at != "/sign-in?state=cancelled" {
		t.Errorf("landed on %q", got.at)
	}
}

func TestSignInWorksOnceTheProviderIsUp(t *testing.T) {
	platform := start(t, settings{})
	browser := platform.browser(t)
	platform.provider.down = true
	if got := browser.open("/auth/login"); got.at != "/sign-in?state=failed" {
		t.Errorf("landed on %q", got.at)
	}
	platform.provider.down = false
	browser.open("/auth/login")
	browser.mustBeSignedIn()
}

func TestProviderThatNamesAnotherIssuerIsRefused(t *testing.T) {
	platform := start(t, settings{})
	platform.provider.document = claims{"issuer": "http://other.example.test"}
	if got := platform.browser(t).open("/auth/login"); got.at != "/sign-in?state=failed" {
		t.Errorf("landed on %q", got.at)
	}
}

func TestSignInDoesNotLeadToAnotherSite(t *testing.T) {
	browser := start(t, settings{}).browser(t)
	for _, next := range []string{
		"https://evil.example.test", "//evil.example.test", `/\evil.example.test`, "/\t/evil.example.test",
		"javascript:alert(1)", "evil", "",
	} {
		callback := browser.step(browser.step("/auth/login?next=" + url.QueryEscape(next)).header.Get("Location"))
		if got := browser.step(callback.header.Get("Location")).header.Get("Location"); got != "/" {
			t.Errorf("next=%q leads to %q", next, got)
		}
	}
}

func TestCookiesAreOutOfReachOfScriptsAndOtherSites(t *testing.T) {
	for publicURL, secure := range map[string]bool{
		"http://lake.example.test":  false,
		"https://lake.example.test": true,
	} {
		t.Run(publicURL, func(t *testing.T) {
			platform := start(t, settings{publicURL: publicURL})
			browser := platform.browser(t)
			// Nothing answers at the public address here, so the test asks the platform for what the browser would there.
			atPublic := func(target string) string { return strings.TrimPrefix(target, publicURL) }
			begun := browser.step(atPublic(browser.step("/auth/login").header.Get("Location")))
			callback := browser.step(begun.header.Get("Location")).header.Get("Location")
			// The jar keeps a Secure cookie from this plain HTTP address, so the test carries it.
			attempt := setCookies(t, begun)["coralspace_sign_in_"+stateIn(t, callback)]
			browser.client.Jar = nil
			browser.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
			finished := browser.send(http.MethodGet, atPublic(callback),
				http.Header{"Cookie": {attempt.Name + "=" + attempt.Value}})
			session := setCookies(t, finished)["coralspace_session"]

			for _, cookie := range []*http.Cookie{attempt, session} {
				if cookie == nil {
					t.Fatalf("a cookie is missing: %v, %v", begun.header, finished.header)
				}
				if !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Secure != secure || cookie.Domain != "" {
					t.Errorf("cookie = %s", cookie)
				}
			}
			if session.Path != "/" || session.MaxAge != 12*60*60 {
				t.Errorf("session cookie = %s", session)
			}
		})
	}
}

func stateIn(t *testing.T, callback string) string {
	t.Helper()
	target, err := url.Parse(callback)
	if err != nil {
		t.Fatal(err)
	}
	return target.Query().Get("state")
}

func setCookies(t *testing.T, from page) map[string]*http.Cookie {
	t.Helper()
	cookies := map[string]*http.Cookie{}
	for _, line := range from.header.Values("Set-Cookie") {
		cookie, err := http.ParseSetCookie(line)
		if err != nil {
			t.Fatal(err)
		}
		cookies[cookie.Name] = cookie
	}
	return cookies
}

func TestSessionEndsWhenItsTimeIsOver(t *testing.T) {
	const lifetime = 2 * time.Second
	browser := start(t, settings{sessionLifetime: lifetime}).browser(t)
	browser.open("/auth/login")
	session := browser.cookie("coralspace_session")
	browser.mustBeSignedIn()

	time.Sleep(lifetime)
	// The browser drops the cookie by itself, so it is given back.
	browser.setCookie(&http.Cookie{Name: session.Name, Value: session.Value, Path: "/"})
	browser.mustBeSignedOut()
}

func TestSignOutEndsTheSessionHereAndAtTheProvider(t *testing.T) {
	platform := start(t, settings{})
	browser := platform.browser(t)
	browser.open("/auth/login")
	session := browser.cookie("coralspace_session")

	if got := browser.signOut(); got.at != "/sign-in?state=signed-out" {
		t.Errorf("landed on %q", got.at)
	}
	if browser.cookie("coralspace_session") != nil {
		t.Error("the browser still has the cookie")
	}
	browser.setCookie(&http.Cookie{Name: session.Name, Value: session.Value, Path: "/"})
	browser.mustBeSignedOut()

	if len(platform.provider.signOuts) != 1 {
		t.Fatalf("the provider was asked to sign out %d times", len(platform.provider.signOuts))
	}
	if got := platform.provider.signOuts[0]; got.Get("id_token_hint") == "" || got.Get("client_id") != clientID {
		t.Errorf("the provider was asked with %v", got)
	}
}

func TestSignOutLeavesOtherSessionsAlone(t *testing.T) {
	platform := start(t, settings{})
	laptop, phone := platform.browser(t), platform.browser(t)
	laptop.open("/auth/login")
	phone.open("/auth/login")
	laptop.signOut()
	laptop.mustBeSignedOut()
	phone.mustBeSignedIn()
}

func TestSignOutWorksWhenTheProviderCannotSignOut(t *testing.T) {
	platform := start(t, settings{})
	platform.provider.document = claims{"end_session_endpoint": nil}
	browser := platform.browser(t)
	browser.open("/auth/login")
	if got := browser.signOut(); got.at != "/sign-in?state=signed-out" {
		t.Errorf("landed on %q", got.at)
	}
	browser.mustBeSignedOut()
}

func TestChangeWithTheCookieMustComeFromTheConsole(t *testing.T) {
	platform := start(t, settings{})
	browser := platform.browser(t)
	browser.open("/auth/login")
	for name, header := range map[string]http.Header{
		"no origin":      nil,
		"hidden origin":  {"Origin": {"null"}},
		"another site":   {"Origin": {"https://evil.example.test"}},
		"another port":   {"Origin": {"http://127.0.0.1:1"}},
		"another scheme": {"Origin": {strings.Replace(platform.url, "http:", "https:", 1)}},
	} {
		for _, target := range []string{"/auth/logout", "/api/me", "/api/nothing"} {
			for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
				if got := browser.send(method, target, header); got.status != http.StatusForbidden {
					t.Errorf("%s: %s %s = %d, want 403", name, method, target, got.status)
				}
			}
		}
	}
	browser.mustBeSignedIn()

	if got := browser.signOut(); got.status != http.StatusOK {
		t.Errorf("sign-out from the console = %d", got.status)
	}
	browser.mustBeSignedOut()
}

// SameSite holds the cookie back when another site sends the browser here, and that site must not end the session.
func TestSignOutWithoutTheCookieChangesNothing(t *testing.T) {
	got := request(t, http.MethodPost, start(t, settings{}).url+"/auth/logout")
	if cookies := got.header.Values("Set-Cookie"); len(cookies) != 0 {
		t.Errorf("sets %q", cookies)
	}
}

func TestPlatformAPINeedsASession(t *testing.T) {
	browser := start(t, settings{}).browser(t)
	for name, value := range map[string]string{"no cookie": "", "unknown session": "unknown"} {
		if value != "" {
			browser.setCookie(&http.Cookie{Name: "coralspace_session", Value: value, Path: "/"})
		}
		got := browser.open("/api/me")
		if got.status != http.StatusUnauthorized || got.header.Get("Content-Type") != "application/problem+json" {
			t.Errorf("%s: answer = %d %s", name, got.status, got.header.Get("Content-Type"))
		}
		if got.header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s: the browser may keep the answer", name)
		}
	}
}

func TestPlatformAPIServesItsOpenAPIDocument(t *testing.T) {
	served := request(t, http.MethodGet, start(t, settings{}).url+"/api/openapi.json")
	written, err := api.OpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	var a, b struct {
		OpenAPI string
		Paths   map[string]any
	}
	if err := json.Unmarshal([]byte(served.body), &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(written, &b); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(a.OpenAPI, "3.1.") || a.Paths["/me"] == nil || len(a.Paths) != len(b.Paths) {
		t.Errorf("served %s with %d paths, written %d paths", a.OpenAPI, len(a.Paths), len(b.Paths))
	}
}
