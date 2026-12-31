package connection

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"github.com/moez-rd/coralspace/internal/egress"
)

const (
	maxRedirects = 10
	// About 400,000 refs.
	maxRefsAnswer = 32 << 20
)

type Git struct {
	URL      string `json:"url"`
	Username string `json:"username"`
}

type Ref struct {
	Name string
	Kind RefKind
}

type RefKind string

const (
	Branch RefKind = "branch"
	Tag    RefKind = "tag"
)

func (g Git) Kind() Kind { return GitKind }

func (g Git) complete() (Fields, error) {
	if g.Username == "" {
		g.Username = "x-access-token"
	}
	if strings.ContainsFunc(g.Username, unicode.IsControl) {
		return nil, &RefusedError{"git.username", "a name holds no control characters"}
	}
	address, err := url.Parse(g.URL)
	switch {
	case err != nil || address.Scheme != "https" || address.Hostname() == "":
		return nil, &RefusedError{"git.url", "the URL of a repository starts with https:// and a host"}
	case address.User != nil:
		// Everyone who sees the connection sees its URL.
		return nil, &RefusedError{"git.url", "the URL holds no username or token; they have fields of their own"}
	case address.RawQuery != "" || address.ForceQuery || address.Fragment != "":
		return nil, &RefusedError{"git.url", "the URL of a repository has no ? or #"}
	}
	return g, nil
}

func (g Git) sameAddress(others Fields) bool {
	saved, ok := others.(Git)
	return ok && g.URL == saved.URL
}

func (g Git) check(ctx context.Context, guard *egress.Guard, token string) error {
	_, err := g.refs(ctx, guard, token)
	return err
}

// The first request of `git ls-remote`: https://git-scm.com/docs/http-protocol
func (g Git) refs(ctx context.Context, guard *egress.Guard, token string) ([]Ref, error) {
	address := strings.TrimSuffix(g.URL, "/") + "/info/refs?service=git-upload-pack"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, fmt.Errorf("ask for the refs of %s: %w", g.URL, err)
	}
	// Some servers answer a repository's address with a page for people, unless Git asks.
	req.Header.Set("User-Agent", "git/2 (coralspace)")
	if token != "" {
		req.SetBasicAuth(g.Username, token)
	}
	client := http.Client{
		Transport:     &http.Transport{DialContext: guard.DialContext, DisableKeepAlives: true},
		CheckRedirect: checkRedirect,
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, g.refusal(ctx, err)
	}
	defer func() { _ = res.Body.Close() }()
	if err := answered(res, token); err != nil {
		return nil, err
	}
	refs, err := readRefs(bufio.NewReader(io.LimitReader(res.Body, maxRefsAnswer)))
	if _, ok := errors.AsType[*RefusedError](err); err != nil && !ok && ctx.Err() == nil {
		return nil, &RefusedError{"git.url", "the server's list of branches and tags is cut short, or none"}
	}
	if err != nil {
		return nil, g.refusal(ctx, err)
	}
	return refs, nil
}

func checkRedirect(to *http.Request, before []*http.Request) error {
	if to.URL.Scheme != "https" {
		return &RefusedError{"git.url", fmt.Sprintf("the server sends on to %s, which is not https", to.URL.Redacted())}
	}
	if len(before) >= maxRedirects {
		return &RefusedError{"git.url", "the server sends on too often"}
	}
	return nil
}

func answered(res *http.Response, token string) error {
	switch {
	case res.StatusCode == http.StatusUnauthorized && token == "":
		return &RefusedError{"secret", "the server asks for a token: the repository is not public, or not there"}
	case res.StatusCode == http.StatusUnauthorized:
		return &RefusedError{"secret", "the server refused the username or the token"}
	case res.StatusCode == http.StatusForbidden:
		return &RefusedError{"", "the server lets nobody read the repository with this token"}
	case res.StatusCode == http.StatusNotFound:
		return &RefusedError{"git.url", "the server has no such repository, or hides it from this token"}
	case res.StatusCode != http.StatusOK:
		return &RefusedError{"git.url", "the server answered " + res.Status}
	case res.Header.Get("Content-Type") != "application/x-git-upload-pack-advertisement":
		return &RefusedError{"git.url", "there is a page at this URL, but no Git repository"}
	}
	return nil
}

func (g Git) refusal(ctx context.Context, err error) error {
	if refused, ok := errors.AsType[*RefusedError](err); ok {
		return refused
	}
	host := g.URL
	if failed, ok := errors.AsType[*url.Error](err); ok {
		err = failed.Err
		// Not the one of the connection if the server sent on to another.
		if at, parseErr := url.Parse(failed.URL); parseErr == nil {
			host = at.Host
		}
	}
	return notReached(ctx, err, "git.url", host)
}

func readRefs(answer *bufio.Reader) ([]Ref, error) {
	refs := []Ref{}
	inRefs := false
	for {
		line, err := readPacket(answer)
		if err != nil {
			return nil, fmt.Errorf("read the refs: %w", err)
		}
		if line == "" {
			// The first empty packet ends the name of the service, the second one the refs.
			if inRefs {
				return refs, nil
			}
			inRefs = true
			continue
		}
		if reason, ok := strings.CutPrefix(line, "ERR "); ok {
			return nil, &RefusedError{"", "the server refused: " + strings.TrimSpace(reason)}
		}
		// After the first ref come the capabilities of the server.
		line, _, _ = strings.Cut(line, "\x00")
		_, name, _ := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		// v1.0^{} is the commit that the tag v1.0 points at.
		if strings.HasSuffix(name, "^{}") {
			continue
		}
		if branch, ok := strings.CutPrefix(name, "refs/heads/"); ok {
			refs = append(refs, Ref{branch, Branch})
		} else if tag, ok := strings.CutPrefix(name, "refs/tags/"); ok {
			refs = append(refs, Ref{tag, Tag})
		}
	}
}

// A packet starts with its length in four hexadecimal digits, themselves included. 0000 is the empty packet.
func readPacket(answer *bufio.Reader) (string, error) {
	digits := make([]byte, 4)
	if _, err := io.ReadFull(answer, digits); err != nil {
		return "", err
	}
	length, err := strconv.ParseUint(string(digits), 16, 16)
	if err != nil {
		return "", err
	}
	if length == 0 {
		return "", nil
	}
	if length <= 4 {
		return "", fmt.Errorf("a packet has the length %d", length)
	}
	line := make([]byte, length-4)
	if _, err := io.ReadFull(answer, line); err != nil {
		return "", err
	}
	return string(line), nil
}
