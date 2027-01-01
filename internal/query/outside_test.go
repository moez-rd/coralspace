//go:build cgo && duckdb_arrow

package query_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moez-rd/coralspace/internal/catalog"
	"github.com/moez-rd/coralspace/internal/egress"
	"github.com/moez-rd/coralspace/internal/storage"
)

const (
	outsideHost    = "s3.example.test"
	outsideAddress = "203.0.113.40"
)

// Serve and DuckDB trust the first one: the tests put its certificate in caFile.
var trustedCA, otherCA = newAuthority(), newAuthority()

var caFile string

type authority struct {
	key  *ecdsa.PrivateKey
	cert *x509.Certificate
}

func newAuthority() authority {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}
	return authority{key, sign(&x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "tests"},
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}, nil, key, key)}
}

func sign(template, parent *x509.Certificate, of, by *ecdsa.PrivateKey) *x509.Certificate {
	template.NotBefore, template.NotAfter = time.Now().Add(-time.Hour), time.Now().Add(24*time.Hour)
	if parent == nil {
		parent = template
	}
	der, err := x509.CreateCertificate(rand.Reader, template, parent, of.Public(), by)
	if err != nil {
		panic(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		panic(err)
	}
	return cert
}

func (a authority) certificate() *tls.Certificate {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}
	cert := sign(&x509.Certificate{SerialNumber: big.NewInt(2), DNSNames: []string{outsideHost, "*." + outsideHost}}, a.cert, key, a.key)
	return &tls.Certificate{Certificate: [][]byte{cert.Raw}, PrivateKey: key}
}

func (a authority) save() (path string, err error) {
	file, err := os.CreateTemp("", "ca-*.crt")
	if err != nil {
		return "", err
	}
	if err := pem.Encode(file, &pem.Block{Type: "CERTIFICATE", Bytes: a.cert.Raw}); err != nil {
		return "", err
	}
	return file.Name(), file.Close()
}

// The RustFS of the tests again, at a name that only the guard knows, by http at port 9000 and by https.
type outside struct {
	servers     map[string]string
	certificate atomic.Pointer[tls.Certificate]
	mu          sync.Mutex
	// The hosts that requests named.
	hosts map[string]bool
}

func startOutside(t *testing.T, rustFS *url.URL) *outside {
	t.Helper()
	o := &outside{hosts: map[string]bool{}}
	o.certificate.Store(trustedCA.certificate())
	pass := httputil.NewSingleHostReverseProxy(rustFS)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o.mu.Lock()
		o.hosts[r.Host] = true
		o.mu.Unlock()
		pass.ServeHTTP(w, r)
	})
	plain, secure := httptest.NewServer(handler), httptest.NewUnstartedServer(handler)
	secure.TLS = &tls.Config{GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return o.certificate.Load(), nil }}
	secure.Config.ErrorLog = log.New(io.Discard, "", 0)
	secure.StartTLS()
	t.Cleanup(plain.Close)
	t.Cleanup(secure.Close)
	o.servers = map[string]string{
		outsideAddress + ":9000": plain.Listener.Addr().String(),
		outsideAddress + ":443":  secure.Listener.Addr().String(),
	}
	return o
}

func (o *outside) resolve(ctx context.Context, network, host string) ([]netip.Addr, error) {
	if host == outsideHost || strings.HasSuffix(host, "."+outsideHost) {
		return []netip.Addr{netip.MustParseAddr(outsideAddress)}, nil
	}
	return net.DefaultResolver.LookupNetIP(ctx, network, host)
}

func (o *outside) dial(ctx context.Context, network, address string) (net.Conn, error) {
	if server, ok := o.servers[address]; ok {
		address = server
	}
	return (&net.Dialer{}).DialContext(ctx, network, address)
}

func (o *outside) sawHost(host string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.hosts[host]
}

func (p *platform) startEgress(guard *egress.Guard) {
	p.t.Helper()
	proxy := egress.NewProxy(p.url, guard)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.throughEgress.Add(1)
		proxy.ServeHTTP(w, r)
	}))
	p.t.Cleanup(server.Close)
	var err error
	if p.egressURL, err = url.Parse(server.URL); err != nil {
		p.t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	var following sync.WaitGroup
	following.Go(func() { proxy.Follow(ctx) })
	p.t.Cleanup(func() {
		stop()
		following.Wait()
	})
}

// Registers the storage outside, and puts a catalog on it.
func (l *lake) moveOutside(endpoint string, pathStyle bool) {
	t := l.platform.t
	t.Helper()
	if _, err := l.platform.projects.RegisterStorage(t.Context(), l.platform.owner, l.name, storage.NewStorage{
		Name: "ours", Endpoint: endpoint, PathStyle: pathStyle,
		Key: storage.AccessKey{ID: os.Getenv("CORALSPACE_TEST_S3_ACCESS_KEY"), Secret: os.Getenv("CORALSPACE_TEST_S3_SECRET_KEY")},
	}); err != nil {
		t.Fatal(err)
	}
	l.catalog = l.createOn(catalog.NewCatalog{Name: "outside", Storage: "ours"})
	for deadline := time.Now().Add(10 * time.Second); !l.platform.letsThrough(endpoint); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("egress does not learn of the storage")
		}
	}
}

func (p *platform) letsThrough(endpoint string) bool {
	p.t.Helper()
	client := http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(p.egressURL), DisableKeepAlives: true}}
	req, err := http.NewRequestWithContext(p.t.Context(), http.MethodGet, endpoint, nil)
	if err != nil {
		p.t.Fatal(err)
	}
	res, err := client.Do(req)
	if err != nil {
		return false
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	return err == nil && !strings.Contains(string(body), "is not a host of registered storage")
}

func TestQueryReadsStorageOutsideThroughEgress(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		endpoint  string
		pathStyle bool
		host      string
	}{
		"http":                       {"http://" + outsideHost + ":9000", true, outsideHost + ":9000"},
		"https":                      {"https://" + outsideHost, true, outsideHost},
		"https, a host for a bucket": {"https://" + outsideHost, false, "{bucket}." + outsideHost},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := startPlatform(t)
			sales := p.project("sales")
			sales.write("CREATE SCHEMA lake.raw", "CREATE TABLE lake.raw.orders (id BIGINT)", "INSERT INTO lake.raw.orders VALUES (5)")
			q := startQueries(t, p.settings())
			q.mustGive(sales, "SELECT id FROM lake.raw.orders", "5")
			if passed := p.throughEgress.Load(); passed != 0 {
				t.Errorf("%d requests to serve and the built-in storage went through egress", passed)
			}

			builtIn := sales.catalog
			sales.moveOutside(test.endpoint, test.pathStyle)
			sales.write("CREATE SCHEMA lake.raw", "CREATE TABLE lake.raw.orders (id BIGINT, status VARCHAR)", "INSERT INTO lake.raw.orders VALUES (5, 'paid'), (6, 'open')")
			before := p.throughEgress.Load()
			wanted := sales.request("SELECT o.id, o.status FROM outside.raw.orders o JOIN lake.raw.orders USING (id)")
			wanted.Catalogs = append(wanted.Catalogs, builtIn)
			if got := q.askAs(sales.token(time.Minute), wanted); strings.Join(got.rows, " ") != "5|paid" {
				t.Errorf("a join of both storages = %s", got)
			}
			if p.throughEgress.Load() == before {
				t.Error("no request went through egress")
			}
			if host := strings.Replace(test.host, "{bucket}", sales.catalog.Bucket, 1); !p.outside.sawHost(host) {
				t.Errorf("no request named %s: %v", host, p.outside.hosts)
			}
		})
	}
}

func TestQueryReachesNoStorageThatEgressDoesNotLetThrough(t *testing.T) {
	t.Parallel()
	p := startPlatform(t)
	sales := p.project("sales")
	sales.moveOutside("https://"+outsideHost, true)
	sales.write("CREATE SCHEMA lake.raw", "CREATE TABLE lake.raw.orders (id BIGINT)", "INSERT INTO lake.raw.orders VALUES (5)")
	settings := p.settings()
	// It knows of no storage.
	closed := httptest.NewServer(egress.NewProxy(p.url, egress.NewGuard(nil, p.outside.resolve, p.outside.dial)))
	t.Cleanup(closed.Close)
	var err error
	if settings.Egress, err = url.Parse(closed.URL); err != nil {
		t.Fatal(err)
	}
	got := startQueries(t, settings).ask(sales, "FROM outside.raw.orders")
	if got.status == http.StatusOK || !strings.Contains(got.reason, "Could not connect to server") {
		t.Errorf("answer = %s", got)
	}
}

func TestQueryTrustsOnlyACertificateOfAKnownCA(t *testing.T) {
	t.Parallel()
	p := startPlatform(t)
	sales := p.project("sales")
	sales.moveOutside("https://"+outsideHost, true)
	sales.write("CREATE SCHEMA lake.raw", "CREATE TABLE lake.raw.orders (id BIGINT)", "INSERT INTO lake.raw.orders VALUES (5)")
	q := startQueries(t, p.settings())
	q.mustGive(sales, "FROM outside.raw.orders", "5")
	p.outside.certificate.Store(otherCA.certificate())
	if got := q.ask(sales, "FROM outside.raw.orders"); got.status == http.StatusOK || !strings.Contains(strings.ToLower(got.reason), "certificate") {
		t.Errorf("answer = %s", got)
	}
}

func TestSQLReadsNothingOfTheStorageOfOthersThroughEgress(t *testing.T) {
	t.Parallel()
	p := startPlatform(t)
	sales, finance := p.project("sales"), p.project("finance")
	finance.moveOutside("https://"+outsideHost, true)
	q := startQueries(t, p.settings())
	before := p.throughEgress.Load()
	for _, path := range []string{"https://" + outsideHost + "/", "https://" + outsideHost + "/" + finance.catalog.Bucket + "/rows", "s3://" + finance.catalog.Bucket + "/rows"} {
		if got := q.ask(sales, "SELECT * FROM read_text('"+path+"')"); got.status != http.StatusBadRequest || !strings.Contains(got.reason, "disabled by configuration") {
			t.Errorf("%s = %s", path, got)
		}
	}
	if p.throughEgress.Load() != before {
		t.Error("egress was asked")
	}
	if got := q.ask(sales, "SELECT * FROM duckdb_settings() AS s WHERE s::VARCHAR LIKE '%"+outsideHost+"%'"); got.status != http.StatusOK || got.count != 0 {
		t.Errorf("the settings show the storage of another project: %s", got)
	}
}
