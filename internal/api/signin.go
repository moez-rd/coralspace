package api

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/moez-rd/coralspace/internal/access"
)

const (
	loginPath    = "/auth/login"
	callbackPath = "/auth/callback"
	// The console's page. It shows the text for the outcome, which it reads from `state`: a provider sends only that
	// parameter back after a sign-out.
	signInPage = "/sign-in"

	// The attempt's state follows, so that sign-ins begun in two tabs do not overwrite each other.
	attemptCookie   = "coralspace_sign_in_"
	attemptLifetime = 10 * time.Minute
)

type outcome string

const (
	signedOut       outcome = "signed-out"
	cancelled       outcome = "cancelled"
	expired         outcome = "expired"
	emailUnverified outcome = "email-unverified"
	emailTaken      outcome = "email-taken"
	failed          outcome = "failed"
)

type signIn struct {
	users     *access.Access
	publicURL *url.URL
}

type attempt struct {
	access.Attempt
	Next string
}

func signInRoutes(mux *http.ServeMux, users *access.Access, publicURL *url.URL) {
	s := signIn{users, publicURL}
	mux.HandleFunc("GET "+loginPath, s.begin)
	mux.HandleFunc("GET "+callbackPath, s.finish)
	mux.HandleFunc("POST /auth/logout", s.signOut)
}

func (s signIn) begin(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	// The provider sends the browser back to the public address, where a cookie set at another one, such as localhost
	// for 127.0.0.1, is missing. Only once: behind a proxy that changes the host, every request seems to be at another.
	if r.Host != s.publicURL.Host && !query.Has("moved") {
		query.Set("moved", "true")
		http.Redirect(w, r, s.absolute(loginPath)+"?"+query.Encode(), http.StatusFound)
		return
	}
	providerURL, started, err := s.users.BeginSignIn(r.Context(), s.absolute(callbackPath))
	if err != nil {
		slog.ErrorContext(r.Context(), "sign-in failed", "error", err)
		showOutcome(w, r, failed)
		return
	}
	value, err := json.Marshal(attempt{started, query.Get("next")})
	if err != nil {
		panic(err)
	}
	http.SetCookie(w, s.cookie(attemptCookie+started.State, base64.RawURLEncoding.EncodeToString(value), callbackPath, attemptLifetime))
	http.Redirect(w, r, providerURL, http.StatusFound)
}

func (s signIn) finish(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	cookie := attemptCookie + query.Get("state")
	started, ok := readAttempt(r, cookie)
	http.SetCookie(w, s.cookie(cookie, "", callbackPath, -1))
	if !ok || query.Get("state") != started.State {
		slog.InfoContext(r.Context(), "sign-in refused: this browser did not start it, or took too long")
		showOutcome(w, r, expired)
		return
	}
	if reason := query.Get("error"); reason != "" {
		slog.InfoContext(r.Context(), "the identity provider refused a sign-in",
			"error", reason, "description", query.Get("error_description"))
		if reason == "access_denied" {
			showOutcome(w, r, cancelled)
		} else {
			showOutcome(w, r, failed)
		}
		return
	}

	session, err := s.users.FinishSignIn(r.Context(), s.absolute(callbackPath), query.Get("code"), started.Attempt)
	var refused *access.RefusedError
	switch {
	case errors.As(err, &refused):
		slog.InfoContext(r.Context(), "sign-in refused", "reason", err)
		why := emailUnverified
		if errors.Is(err, access.ErrEmailTaken) {
			why = emailTaken
		}
		s.leave(w, r, refused.IDToken, why)
		return
	case err != nil:
		slog.ErrorContext(r.Context(), "sign-in failed", "error", err)
		showOutcome(w, r, failed)
		return
	}
	http.SetCookie(w, s.cookie(sessionCookie, session, "/", s.users.SessionLifetime()))
	http.Redirect(w, r, localPath(started.Next), http.StatusSeeOther)
}

func (s signIn) signOut(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		showOutcome(w, r, signedOut)
		return
	}
	idToken, err := s.users.SignOut(r.Context(), cookie.Value)
	if err != nil && !errors.Is(err, access.ErrNoSession) {
		// The session still works, so nothing may look signed out.
		slog.ErrorContext(r.Context(), "sign-out failed", "error", err)
		http.Error(w, "signing out failed; try again", http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, s.cookie(sessionCookie, "", "/", -1))
	if idToken == "" {
		showOutcome(w, r, signedOut)
		return
	}
	s.leave(w, r, idToken, signedOut)
}

// Ends the session at the provider too. Otherwise the next person at this computer would get in by one press of the
// sign-in button.
func (s signIn) leave(w http.ResponseWriter, r *http.Request, idToken string, why outcome) {
	providerURL, err := s.users.ProviderSignOutURL(r.Context(), idToken, s.absolute(signInPage), string(why))
	if err != nil {
		slog.WarnContext(r.Context(), "the session at the identity provider stays", "error", err)
	}
	if providerURL == "" {
		showOutcome(w, r, why)
		return
	}
	http.Redirect(w, r, providerURL, http.StatusSeeOther)
}

func showOutcome(w http.ResponseWriter, r *http.Request, why outcome) {
	http.Redirect(w, r, signInPage+"?state="+string(why), http.StatusSeeOther)
}

func (s signIn) absolute(path string) string {
	return s.publicURL.JoinPath(path).String()
}

func (s signIn) cookie(name, value, path string, lifetime time.Duration) *http.Cookie {
	maxAge := int(lifetime.Seconds())
	if lifetime < 0 {
		maxAge = -1
	}
	return &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     path,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   s.publicURL.Scheme == "https",
		// Not Strict, which would hold the cookie back when the provider sends the browser here.
		SameSite: http.SameSiteLaxMode,
	}
}

func readAttempt(r *http.Request, name string) (attempt, bool) {
	cookie, err := r.Cookie(name)
	if err != nil {
		return attempt{}, false
	}
	value, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil {
		return attempt{}, false
	}
	var started attempt
	if err := json.Unmarshal(value, &started); err != nil || started.State == "" {
		return attempt{}, false
	}
	return started, true
}

// A sign-in link must not lead to another site. Browsers read `\` as `/`, so `/\host` is one too.
func localPath(next string) string {
	target, err := url.Parse(next)
	if err != nil || target.IsAbs() || target.Host != "" || !strings.HasPrefix(next, "/") ||
		strings.HasPrefix(next, "//") || strings.Contains(next, `\`) {
		return "/"
	}
	return next
}
