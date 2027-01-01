package egress_test

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moez-rd/coralspace/internal/egress"
)

const (
	storageAddress = "203.0.113.40"
	platformSubnet = "10.213.1.0/24"
)

// serve's list, whose hosts a test changes.
type serveList struct {
	mu      sync.Mutex
	list    egress.List
	changed chan struct{}
	broken  atomic.Bool
	asks    atomic.Int64
}

func (s *serveList) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.asks.Add(1)
	for {
		s.mu.Lock()
		list, changed := s.list, s.changed
		s.mu.Unlock()
		if s.broken.Load() {
			http.Error(w, "the database is away", http.StatusInternalServerError)
			return
		}
		if r.URL.Query().Get("known") != strconv.FormatInt(list.Version, 10) {
			_ = json.NewEncoder(w).Encode(list)
			return
		}
		select {
		case <-changed:
		case <-r.Context().Done():
			return
		}
	}
}

func (s *serveList) set(hosts ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list = egress.List{Version: s.list.Version + 1, Hosts: hosts}
	close(s.changed)
	s.changed = make(chan struct{})
}

type proxied struct {
	t     *testing.T
	proxy *egress.Proxy
	url   *url.URL
	serve *serveList
	// Trusts the certificate of the storage.
	client *http.Client
	mu     sync.Mutex
	// The address of each host, and the server behind each address with its port.
	addresses, servers map[string]string
	asked, dialed      []string
}

// Outside is one storage, by http at port 9000 and by https at 443, for each host that the test names.
func startProxy(t *testing.T, storage http.Handler, hosts ...string) *proxied {
	t.Helper()
	plain, secure := httptest.NewServer(storage), httptest.NewUnstartedServer(storage)
	// It would log every tunnel that a test opens and leaves.
	secure.Config.ErrorLog = log.New(io.Discard, "", 0)
	secure.StartTLS()
	serve := &serveList{changed: make(chan struct{})}
	serve.set(hosts...)
	lists := http.NewServeMux()
	lists.Handle("GET /storages", serve)
	data := httptest.NewServer(lists)
	p := &proxied{
		t: t, serve: serve,
		addresses: map[string]string{"s3.example.test": storageAddress, "sales.s3.example.test": storageAddress},
		servers: map[string]string{
			storageAddress + ":9000": plain.Listener.Addr().String(), storageAddress + ":80": plain.Listener.Addr().String(),
			storageAddress + ":443": secure.Listener.Addr().String(),
		},
	}
	dataURL, err := url.Parse(data.URL)
	if err != nil {
		t.Fatal(err)
	}
	p.proxy = egress.NewProxy(dataURL, egress.NewGuard([]netip.Prefix{netip.MustParsePrefix(platformSubnet)}, p.resolve, p.dial))
	server := httptest.NewServer(p.proxy)
	if p.url, err = url.Parse(server.URL); err != nil {
		t.Fatal(err)
	}
	trusted := x509.NewCertPool()
	trusted.AddCert(secure.Certificate())
	transport := &http.Transport{
		Proxy: http.ProxyURL(p.url), DisableCompression: true,
		TLSClientConfig: &tls.Config{RootCAs: trusted, ServerName: "example.com"},
	}
	p.client = &http.Client{Transport: transport}
	ctx, stop := context.WithCancel(context.Background())
	var following sync.WaitGroup
	following.Go(func() { p.proxy.Follow(ctx) })
	t.Cleanup(func() {
		stop()
		following.Wait()
		transport.CloseIdleConnections()
		for _, one := range []*httptest.Server{server, data, plain, secure} {
			one.CloseClientConnections()
			one.Close()
		}
	})
	p.eventually("egress has the list", func() bool { return p.proxy.Health(t.Context()) == nil })
	return p
}

func (p *proxied) resolve(_ context.Context, _, host string) ([]netip.Addr, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked = append(p.asked, host)
	if address, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{address}, nil
	}
	if address, ok := p.addresses[strings.ToLower(host)]; ok {
		return []netip.Addr{netip.MustParseAddr(address)}, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
}

func (p *proxied) dial(ctx context.Context, network, address string) (net.Conn, error) {
	p.mu.Lock()
	p.dialed = append(p.dialed, address)
	server, ok := p.servers[address]
	p.mu.Unlock()
	if !ok {
		return nil, &net.OpError{Op: "dial", Net: network, Err: errors.New("connection refused")}
	}
	return (&net.Dialer{}).DialContext(ctx, network, server)
}

func (p *proxied) name(host, address string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.addresses[host] = address
}

func (p *proxied) reached() (asked, dialed []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.asked, p.dialed
}

func (p *proxied) eventually(what string, holds func() bool) {
	p.t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !holds(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			p.t.Fatalf("not within 5 s: %s", what)
		}
	}
}

// What the proxy answers, whether it is asked for a page or for a tunnel.
func (p *proxied) ask(method, target string) (status int, body string) {
	p.t.Helper()
	conn, err := (&net.Dialer{}).DialContext(p.t.Context(), "tcp", p.url.Host)
	if err != nil {
		p.t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	host := target
	if at, err := url.Parse(target); method != http.MethodConnect && err == nil && at.Host != "" {
		host = at.Host
	}
	if _, err := fmt.Fprintf(conn, "%s %s HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", method, target, host); err != nil {
		p.t.Fatal(err)
	}
	res, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: method})
	if err != nil {
		p.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if method == http.MethodConnect && res.StatusCode == http.StatusOK {
		return res.StatusCode, ""
	}
	text, err := io.ReadAll(res.Body)
	if err != nil {
		p.t.Fatal(err)
	}
	return res.StatusCode, strings.TrimSpace(string(text))
}

var anyStorage = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("rows")) })

func TestOnlyHostsOfRegisteredStorageAreLetThrough(t *testing.T) {
	p := startProxy(t, anyStorage, "s3.example.test:9000", "s3.example.test:443", "*.s3.example.test:443", "plain.example.test:80")
	for host, address := range map[string]string{"plain.example.test": storageAddress, "forbidden.example.test": storageAddress, "s3.example.test.evil.test": storageAddress, "evils3.example.test": storageAddress} {
		p.name(host, address)
	}
	for _, test := range []struct {
		method, target string
		want           int
	}{
		{"CONNECT", "s3.example.test:443", 200},
		{"CONNECT", "S3.Example.Test:443", 200},
		{"CONNECT", "s3.example.test:9000", 200},
		{"CONNECT", "sales.s3.example.test:443", 200},
		{"GET", "http://s3.example.test:9000/sales/rows", 200},
		{"HEAD", "http://s3.example.test:9000/sales/rows", 200},
		{"GET", "http://plain.example.test/rows", 200},
		{"GET", "http://plain.example.test:80/rows", 200},

		{"CONNECT", "forbidden.example.test:443", 403},
		{"CONNECT", "s3.example.test:22", 403},
		{"CONNECT", "s3.example.test:80", 403},
		{"CONNECT", "s3.example.test", 403},
		{"CONNECT", "sales.s3.example.test:9000", 403},
		{"CONNECT", "evils3.example.test:443", 403},
		{"CONNECT", "s3.example.test.evil.test:443", 403},
		{"CONNECT", storageAddress + ":443", 403},
		{"CONNECT", "169.254.169.254:80", 403},
		{"CONNECT", "postgres:5432", 403},
		{"GET", "http://forbidden.example.test/rows", 403},
		{"GET", "http://s3.example.test/rows", 403},
		{"GET", "http://s3.example.test@forbidden.example.test:9000/rows", 403},
		{"GET", "http://169.254.169.254/latest/meta-data/", 403},
		{"GET", "http://127.0.0.1:8080/", 403},
		{"POST", "http://serve:8082/storages", 403},

		{"GET", "/storages", 400},
		{"GET", "https://s3.example.test/rows", 400},
		{"GET", "ftp://s3.example.test:9000/rows", 400},
	} {
		askedBefore, _ := p.reached()
		got, body := p.ask(test.method, test.target)
		if got != test.want {
			t.Errorf("%s %s = %d %s, want %d", test.method, test.target, got, body, test.want)
		}
		if asked, _ := p.reached(); test.want != 200 && len(asked) != len(askedBefore) {
			t.Errorf("%s %s: egress looked up %s", test.method, test.target, asked[len(asked)-1])
		}
	}
}

func TestHostHeaderDoesNotChooseTheServer(t *testing.T) {
	p := startProxy(t, anyStorage, "s3.example.test:9000")
	p.name("forbidden.example.test", storageAddress)
	conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", p.url.Host)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := io.WriteString(conn, "GET http://forbidden.example.test:9000/rows HTTP/1.1\r\nHost: s3.example.test:9000\r\nConnection: close\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	res, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if _, dialed := p.reached(); res.StatusCode != http.StatusForbidden || len(dialed) != 0 {
		t.Errorf("answer = %d, dialed %q", res.StatusCode, dialed)
	}
}

func TestHostOfAStorageIsRefusedAtAnAddressOfThePlatform(t *testing.T) {
	p := startProxy(t, anyStorage, "s3.example.test:443", "s3.example.test:9000", "169.254.169.254:80")
	for address, want := range map[string]int{
		"10.213.1.7":             403,
		"127.0.0.1":              403,
		"::1":                    403,
		"0.0.0.0":                403,
		"169.254.169.254":        403,
		"::ffff:169.254.169.254": 403,
		"fe80::1":                403,
		// In the owner's own network, where nothing answers here.
		"192.168.1.20": 502,
		"10.213.3.1":   502,
	} {
		p.name("s3.example.test", address)
		_, before := p.reached()
		for method, target := range map[string]string{"CONNECT": "s3.example.test:443", "GET": "http://s3.example.test:9000/rows"} {
			if got, body := p.ask(method, target); got != want {
				t.Errorf("%s with the storage at %s = %d %s, want %d", method, address, got, body, want)
			}
		}
		if _, dialed := p.reached(); want == 403 && len(dialed) != len(before) {
			t.Errorf("egress dialed %s", dialed[len(dialed)-1])
		}
	}
	if got, _ := p.ask("GET", "http://169.254.169.254/latest/meta-data/"); got != 403 {
		t.Errorf("a link-local address on the list = %d", got)
	}
}

func TestUnknownHostIsToldWithItsReason(t *testing.T) {
	p := startProxy(t, anyStorage, "gone.example.test:443", "gone.example.test:80")
	for method, target := range map[string]string{"CONNECT": "gone.example.test:443", "GET": "http://gone.example.test/rows"} {
		if got, body := p.ask(method, target); got != http.StatusBadGateway || !strings.Contains(body, "no host has the name gone.example.test") {
			t.Errorf("%s = %d %s", method, got, body)
		}
	}
}

func TestStorageGetsTheRequestAsItWasSigned(t *testing.T) {
	var got atomic.Pointer[http.Request]
	p := startProxy(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.Store(r)
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Range", "bytes 0-3/9")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte("rows"))
	}), "s3.example.test:9000", "s3.example.test:443")
	const path = "/sales/day=2027-01-01/a%2Fb%20c+d?list-type=2&prefix=raw%2Forders&x=a%3Bb"
	for _, test := range []struct{ server, part string }{
		{"http://s3.example.test:9000", ""},
		{"http://s3.example.test:9000", "bytes=0-3"},
		{"https://s3.example.test", "bytes=0-3"},
	} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, test.server+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "AWS4-HMAC-SHA256 signed")
		if test.part != "" {
			req.Header.Set("Range", test.part)
		}
		res, err := p.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if err != nil || string(body) != "rows" || res.StatusCode != http.StatusPartialContent || res.Header.Get("Content-Range") != "bytes 0-3/9" || res.Header.Get("Content-Encoding") != "gzip" {
			t.Errorf("answer = %d %q %v %v", res.StatusCode, body, res.Header, err)
		}
		seen := got.Load()
		if seen.RequestURI != path || seen.Host != req.URL.Host {
			t.Errorf("the storage was asked for %s at %s", seen.RequestURI, seen.Host)
		}
		want := req.Header.Clone()
		want.Set("User-Agent", "Go-http-client/1.1")
		if fmt.Sprint(seen.Header) != fmt.Sprint(want) {
			t.Errorf("headers = %v, want %v", seen.Header, want)
		}
	}
}

func TestListFollowsServe(t *testing.T) {
	p := startProxy(t, anyStorage)
	mustAnswer := func(want int) {
		t.Helper()
		p.eventually(fmt.Sprintf("the storage answers %d", want), func() bool {
			tunnel, _ := p.ask("CONNECT", "s3.example.test:443")
			page, _ := p.ask("GET", "http://s3.example.test:9000/rows")
			return tunnel == want && page == want
		})
	}
	mustAnswer(403)
	p.serve.set("s3.example.test:443", "s3.example.test:9000")
	mustAnswer(200)
	p.serve.set()
	mustAnswer(403)
	time.Sleep(50 * time.Millisecond)
	if asks := p.serve.asks.Load(); asks > 4 {
		t.Errorf("egress asked %d times for 3 lists, and did not wait for a change", asks)
	}
}

func TestLastListHoldsWhileServeIsAway(t *testing.T) {
	p := startProxy(t, anyStorage, "s3.example.test:443")
	p.serve.broken.Store(true)
	p.serve.set("other.example.test:443")
	p.eventually("egress says that the list may be old", func() bool { return p.proxy.Health(t.Context()) != nil })
	if got, _ := p.ask("CONNECT", "s3.example.test:443"); got != 200 {
		t.Errorf("the storage = %d while serve is away", got)
	}
	p.serve.broken.Store(false)
	p.eventually("egress has the new list", func() bool {
		got, _ := p.ask("CONNECT", "s3.example.test:443")
		return got == 403 && p.proxy.Health(t.Context()) == nil
	})
}

func TestNothingIsLetThroughBeforeTheFirstList(t *testing.T) {
	nowhere := &url.URL{Scheme: "http", Host: "127.0.0.1:1"}
	proxy := egress.NewProxy(nowhere, egress.NewGuard(nil, nil, nil))
	if proxy.Health(t.Context()) == nil {
		t.Error("egress is healthy without a list")
	}
	answer := httptest.NewRecorder()
	proxy.ServeHTTP(answer, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://s3.example.test/rows", nil))
	if answer.Code != http.StatusForbidden {
		t.Errorf("answer = %d", answer.Code)
	}
}

func TestTunnelEndsWithEitherSide(t *testing.T) {
	outside, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = outside.Close() })
	p := startProxy(t, anyStorage, "s3.example.test:7000")
	p.mu.Lock()
	p.servers[storageAddress+":7000"] = outside.Addr().String()
	p.mu.Unlock()
	for name, endFirst := range map[string]func(client, storage net.Conn) (other net.Conn){
		"the client":  func(client, storage net.Conn) net.Conn { _ = client.Close(); return storage },
		"the storage": func(client, storage net.Conn) net.Conn { _ = storage.Close(); return client },
	} {
		t.Run(name, func(t *testing.T) {
			client, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", p.url.Host)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = client.Close() }()
			// Its first bytes come with the request, as some clients send them.
			if _, err := io.WriteString(client, "CONNECT s3.example.test:7000 HTTP/1.1\r\nHost: s3.example.test:7000\r\n\r\nhello"); err != nil {
				t.Fatal(err)
			}
			storage, err := outside.Accept()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = storage.Close() }()
			for _, one := range []net.Conn{client, storage} {
				if err := one.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
					t.Fatal(err)
				}
			}
			heard := make([]byte, 5)
			if _, err := io.ReadFull(storage, heard); err != nil || string(heard) != "hello" {
				t.Fatalf("the storage heard %q, %v", heard, err)
			}
			res, err := http.ReadResponse(bufio.NewReader(client), &http.Request{Method: http.MethodConnect})
			if err != nil {
				t.Fatal(err)
			}
			_ = res.Body.Close()
			if _, err := io.ReadAll(endFirst(client, storage)); errors.Is(err, context.DeadlineExceeded) || isTimeout(err) {
				t.Error("the other side stays open")
			}
		})
	}
}

func isTimeout(err error) bool {
	timeout, ok := errors.AsType[net.Error](err)
	return ok && timeout.Timeout()
}
