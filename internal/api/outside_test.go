//go:debug x509usefallbackroots=1
package api_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"io/fs"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const platformSubnet = "10.213.0.0/22"

// What lies outside the platform. The servers of a test listen on loopback, which serve refuses to dial, so here they
// have public addresses.
type outside struct {
	mu        sync.Mutex
	addresses map[string]string
	servers   map[string]string
	dialed    []string
}

func (o *outside) resolve(_ context.Context, _, host string) ([]netip.Addr, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if address, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{address}, nil
	}
	_, parent, _ := strings.Cut(host, ".")
	for _, name := range []string{host, "*." + parent} {
		if address, ok := o.addresses[name]; ok {
			return []netip.Addr{netip.MustParseAddr(address)}, nil
		}
	}
	return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
}

const silent = "silent"

func (o *outside) dial(ctx context.Context, network, address string) (net.Conn, error) {
	o.mu.Lock()
	o.dialed = append(o.dialed, address)
	server, ok := o.servers[address]
	o.mu.Unlock()
	if server == silent {
		<-ctx.Done()
		return nil, &net.OpError{Op: "dial", Net: network, Err: ctx.Err()}
	}
	if !ok {
		return nil, &net.OpError{Op: "dial", Net: network, Err: errors.New("connection refused")}
	}
	return (&net.Dialer{}).DialContext(ctx, network, server)
}

func (o *outside) name(host, address string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.addresses == nil {
		o.addresses = map[string]string{}
	}
	o.addresses[host] = address
}

func (o *outside) serve(address, server string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.servers == nil {
		o.servers = map[string]string{}
	}
	o.servers[address] = server
}

func (o *outside) dials() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.dialed)
}

type authority struct {
	key  *ecdsa.PrivateKey
	cert *x509.Certificate
}

func newAuthority(name string) authority {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		panic(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		panic(err)
	}
	return authority{key, cert}
}

func (a authority) pem() string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: a.cert.Raw}))
}

func (a authority) privateKey(t *testing.T) string {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(a.key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

func (a authority) serverOf(t *testing.T, hosts ...string) *tls.Config {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: big.NewInt(2), DNSNames: hosts,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
	}, a.cert, key.Public(), a.key)
	if err != nil {
		t.Fatal(err)
	}
	return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
}

// Every program of the machine trusts the first one.
var publicCA, companyCA = newAuthority("public"), newAuthority("company")

func init() {
	roots := x509.NewCertPool()
	roots.AddCert(publicCA.cert)
	x509.SetFallbackRoots(roots)
}

type postgresAccount struct{ server, database, user, password string }

func testPostgres(t *testing.T) postgresAccount {
	t.Helper()
	address := os.Getenv("CORALSPACE_TEST_DATABASE_URL")
	if address == "" {
		t.Skip("needs PostgreSQL: run `just test`, or set CORALSPACE_TEST_DATABASE_URL")
	}
	at, err := url.Parse(address)
	if err != nil {
		t.Fatalf("read CORALSPACE_TEST_DATABASE_URL: %v", err)
	}
	password, _ := at.User.Password()
	return postgresAccount{at.Host, strings.TrimPrefix(at.Path, "/"), at.User.Username(), password}
}

// Adds TLS to the PostgreSQL of the tests, which has none.
func withTLS(t *testing.T, postgres string, config *tls.Config) string {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			go passTLS(client, postgres, config)
		}
	}()
	return listener.Addr().String()
}

func passTLS(client net.Conn, postgres string, config *tls.Config) {
	defer func() { _ = client.Close() }()
	request := make([]byte, 8)
	if _, err := io.ReadFull(client, request); err != nil || request[7] != 0x2f {
		return
	}
	if _, err := client.Write([]byte("S")); err != nil {
		return
	}
	server, err := (&net.Dialer{}).DialContext(context.Background(), "tcp", postgres)
	if err != nil {
		return
	}
	defer func() { _ = server.Close() }()
	encrypted := tls.Server(client, config)
	go func() {
		_, _ = io.Copy(server, encrypted)
		_ = server.Close()
	}()
	_, _ = io.Copy(encrypted, server)
}

// Serves the repositories in a folder as a Git host does: public.git to everyone, any other for the token.
type gitHost struct {
	server *httptest.Server
	folder string
}

const gitToken = "a-git-token-only-the-test-knows"

func startGitHost(t *testing.T, outside *outside, host, address string) gitHost {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git")
	}
	git := gitHost{folder: t.TempDir()}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /shop/{repository}/info/refs", git.refs)
	mux.HandleFunc("POST /shop/{repository}/git-upload-pack", git.pack)
	mux.HandleFunc("GET /page/info/refs", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) })
	mux.HandleFunc("GET /moved/info/refs", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/shop/public.git/info/refs?"+r.URL.RawQuery, http.StatusMovedPermanently)
	})
	mux.HandleFunc("GET /plain/info/refs", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://"+r.Host+"/shop/public.git/info/refs", http.StatusFound)
	})
	mux.HandleFunc("GET /inside/info/refs", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://10.213.1.7/", http.StatusFound)
	})
	mux.HandleFunc("GET /circle/info/refs", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, r.URL.String(), http.StatusFound)
	})
	mux.HandleFunc("GET /cut/info/refs", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/x-git-upload-pack-advertisement")
		_, _ = w.Write([]byte("001e# service=git-upload-pack\n0000003f"))
	})
	git.server = httptest.NewUnstartedServer(mux)
	git.server.TLS = publicCA.serverOf(t, host)
	git.server.StartTLS()
	t.Cleanup(git.server.Close)
	outside.name(host, address)
	outside.serve(address+":443", git.server.Listener.Addr().String())

	for _, name := range []string{"public.git", "private.git", "empty.git"} {
		git.run(t, name, "init", "--quiet", "--bare", "--initial-branch=main", ".")
	}
	for _, name := range []string{"public.git", "private.git"} {
		tree := git.run(t, name, "hash-object", "-t", "tree", "-w", "--stdin")
		commit := git.run(t, name, "commit-tree", "-m", "models", tree)
		git.run(t, name, "update-ref", "refs/heads/main", commit)
		git.run(t, name, "update-ref", "refs/heads/feature/orders", commit)
		git.run(t, name, "update-ref", "refs/pull/1/head", commit)
		git.run(t, name, "tag", "v1.0", commit)
		git.run(t, name, "tag", "--annotate", "--message=second", "v2.0", commit)
	}
	return git
}

func (g gitHost) run(t *testing.T, repository string, args ...string) string {
	t.Helper()
	folder := filepath.Join(g.folder, repository)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(t.Context(), "git", args...)
	command.Dir = folder
	command.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Ana", "GIT_AUTHOR_EMAIL=ana@example.test", "GIT_COMMITTER_NAME=Ana", "GIT_COMMITTER_EMAIL=ana@example.test")
	output, err := command.Output()
	if err != nil {
		t.Fatalf("git %q: %v", args, err)
	}
	return strings.TrimSpace(string(output))
}

// Puts these files, and no others, on the branch main, under this tag too. Returns the commit.
func (g gitHost) commit(t *testing.T, repository, tag string, files fs.FS) string {
	t.Helper()
	folder := t.TempDir()
	if err := os.CopyFS(folder, files); err != nil {
		t.Fatal(err)
	}
	in := []string{"-c", "core.bare=false", "--git-dir=.", "--work-tree=" + folder}
	g.run(t, repository, append(in, "add", "--all")...)
	g.run(t, repository, append(in, "commit", "--quiet", "--allow-empty", "--message=models")...)
	g.run(t, repository, "tag", tag)
	return g.run(t, repository, "rev-parse", "HEAD")
}

// The folder of the repository, or "" if the answer has been given.
func (g gitHost) open(w http.ResponseWriter, r *http.Request) string {
	folder := filepath.Join(g.folder, filepath.Base(r.PathValue("repository")))
	if _, err := os.Stat(folder); err != nil {
		http.NotFound(w, r)
		return ""
	}
	user, token, _ := r.BasicAuth()
	if filepath.Base(folder) != "public.git" && (user != "x-access-token" || token != gitToken) {
		w.Header().Set("WWW-Authenticate", "Basic")
		w.WriteHeader(http.StatusUnauthorized)
		return ""
	}
	return folder
}

func (g gitHost) pack(w http.ResponseWriter, r *http.Request) {
	folder := g.open(w, r)
	if folder == "" {
		return
	}
	w.Header().Set("Content-Type", "application/x-git-upload-pack-result")
	command := exec.CommandContext(r.Context(), "git", "upload-pack", "--stateless-rpc", folder)
	command.Stdin, command.Stdout = r.Body, w
	_ = command.Run()
}

func (g gitHost) refs(w http.ResponseWriter, r *http.Request) {
	folder := g.open(w, r)
	if folder == "" {
		return
	}
	if r.URL.Query().Get("service") != "git-upload-pack" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "application/x-git-upload-pack-advertisement")
	_, _ = w.Write([]byte("001e# service=git-upload-pack\n0000"))
	command := exec.CommandContext(r.Context(), "git", "upload-pack", "--stateless-rpc", "--advertise-refs", folder)
	command.Stdout = w
	_ = command.Run()
}
