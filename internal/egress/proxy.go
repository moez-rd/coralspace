package egress

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"sync"
	"time"
)

const (
	// serve answers a request for the list after 30 s at the latest.
	listTimeout = 45 * time.Second
	retryEvery  = time.Second
)

var errNoList = errors.New("serve has not told the hosts of storage yet")

// The way of query to storage outside. It passes requests on to the hosts on serve's list, and to no others.
type Proxy struct {
	guard *Guard
	// Where serve answers with the list.
	url     *url.URL
	client  http.Client
	forward *httputil.ReverseProxy
	mu      sync.Mutex
	list    List
	// Why the list may be old. Nil if it is not.
	trouble error
}

// No proxy of the environment: the guard would see only its address, and serve is not behind one.
func NewProxy(serve *url.URL, guard *Guard) *Proxy {
	p := &Proxy{
		guard: guard, url: serve.JoinPath("storages"), client: http.Client{Transport: &http.Transport{}},
		trouble: errNoList,
	}
	p.forward = &httputil.ReverseProxy{
		Rewrite: func(*httputil.ProxyRequest) {},
		// Files come as they are stored, or their sizes would be wrong.
		Transport:    &http.Transport{DialContext: guard.DialContext, DisableCompression: true, IdleConnTimeout: time.Minute},
		ErrorHandler: p.fail,
	}
	return p
}

// Keeps the list as serve has it, until the context ends. While serve does not answer, the last one holds.
func (p *Proxy) Follow(ctx context.Context) {
	known := ""
	for {
		list, err := p.ask(ctx, known)
		if ctx.Err() != nil {
			return
		}
		if p.learn(list, err) {
			slog.WarnContext(ctx, "serve does not tell the hosts of storage; egress keeps asking", "error", err)
		}
		if err == nil {
			if version := strconv.FormatInt(list.Version, 10); version != known {
				known = version
				slog.InfoContext(ctx, "the hosts of storage", "version", list.Version, "hosts", list.Hosts)
			}
			continue
		}
		select {
		case <-time.After(retryEvery):
		case <-ctx.Done():
			return
		}
	}
}

// Answers once the list has another version than the known one, or after a while with the same.
func (p *Proxy) ask(ctx context.Context, known string) (List, error) {
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	from := *p.url
	from.RawQuery = url.Values{"known": {known}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, from.String(), nil)
	if err != nil {
		return List{}, err
	}
	res, err := p.client.Do(req)
	if err != nil {
		return List{}, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		reason, _ := io.ReadAll(io.LimitReader(res.Body, 1000))
		return List{}, fmt.Errorf("serve answered %s: %s", res.Status, reason)
	}
	var list List
	if err := json.NewDecoder(res.Body).Decode(&list); err != nil {
		return List{}, fmt.Errorf("read the answer of serve: %w", err)
	}
	return list, nil
}

// Says whether the trouble is new.
func (p *Proxy) learn(list List, err error) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	isNew := err != nil && (p.trouble == nil || errors.Is(p.trouble, errNoList))
	p.trouble = err
	if err == nil {
		p.list = list
	}
	return isNew
}

// Nil while it has serve's list.
func (p *Proxy) Health(context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.trouble
}

func (p *Proxy) allows(host string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.list.allows(host)
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	host := r.Host
	if r.Method != http.MethodConnect {
		// For https, a client asks for a tunnel, so that it sees the certificate itself.
		if r.URL.Scheme != "http" {
			http.Error(w, "egress is a proxy: ask it for an http URL, or for a tunnel with CONNECT", http.StatusBadRequest)
			return
		}
		host = HostPort(r.URL)
	}
	if !p.allows(host) {
		slog.WarnContext(r.Context(), "refused: not a host of registered storage", "method", r.Method, "host", host)
		http.Error(w, host+" is not a host of registered storage", http.StatusForbidden)
		return
	}
	if r.Method == http.MethodConnect {
		p.tunnel(w, r)
		return
	}
	p.forward.ServeHTTP(w, r)
}

func (p *Proxy) tunnel(w http.ResponseWriter, r *http.Request) {
	storage, err := p.guard.DialContext(r.Context(), "tcp", r.Host)
	if err != nil {
		p.fail(w, r, err)
		return
	}
	defer func() { _ = storage.Close() }()
	client, sent, err := http.NewResponseController(w).Hijack()
	if err != nil {
		p.fail(w, r, err)
		return
	}
	defer func() { _ = client.Close() }()
	if _, err := io.WriteString(client, "HTTP/1.1 200 Connection established\r\n\r\n"); err != nil {
		return
	}
	ended := make(chan struct{}, 2)
	go func() {
		// Not from the connection: the client may have sent its first bytes with the request.
		_, _ = io.Copy(storage, sent)
		ended <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(client, storage)
		ended <- struct{}{}
	}()
	<-ended
}

func (p *Proxy) fail(w http.ResponseWriter, r *http.Request, err error) {
	if r.Context().Err() != nil {
		// The client is gone.
		return
	}
	reason, _ := Reason(r.Context(), err, r.Host)
	slog.WarnContext(r.Context(), "no way to a storage", "method", r.Method, "host", r.Host, "reason", reason)
	status := http.StatusBadGateway
	if _, ok := errors.AsType[*RefusedError](err); ok {
		status = http.StatusForbidden
	}
	http.Error(w, reason, status)
}
