package api_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"

	"github.com/moez-rd/coralspace/internal/storage"
)

// The built-in storage of a test, as its admin sees it.
type rustFS struct {
	storage.BuiltIn
	// Stands between serve and RustFS.
	proxy *proxy
}

type proxy struct {
	// Asked for every request of serve. The proxy answers one that it refuses.
	refuses func(*http.Request) bool
}

func startRustFS(t *testing.T) rustFS {
	t.Helper()
	address := os.Getenv("CORALSPACE_TEST_S3_ENDPOINT")
	if address == "" {
		t.Skip("needs RustFS: run `just test`, or set CORALSPACE_TEST_S3_ENDPOINT, _ACCESS_KEY and _SECRET_KEY")
	}
	endpoint, err := url.Parse(address)
	if err != nil {
		t.Fatalf("read CORALSPACE_TEST_S3_ENDPOINT: %v", err)
	}
	return rustFS{storage.BuiltIn{
		Endpoint:          endpoint,
		RunsEndpoint:      endpoint,
		PublishedEndpoint: endpoint,
		Region:            "us-east-1",
		AdminAccessKey:    os.Getenv("CORALSPACE_TEST_S3_ACCESS_KEY"),
		AdminSecretKey:    os.Getenv("CORALSPACE_TEST_S3_SECRET_KEY"),
	}, &proxy{}}
}

// The storage as serve gets it, behind the proxy, and as runs do, at an address of their own.
func (r rustFS) forServe(t *testing.T) storage.BuiltIn {
	t.Helper()
	pass := httputil.NewSingleHostReverseProxy(r.Endpoint)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if r.proxy.refuses != nil && r.proxy.refuses(req) {
			http.Error(w, "refused by the test", http.StatusForbidden)
			return
		}
		pass.ServeHTTP(w, req)
	}))
	t.Cleanup(server.Close)
	forRuns := httptest.NewServer(pass)
	t.Cleanup(forRuns.Close)
	builtIn := r.BuiltIn
	var err error
	if builtIn.Endpoint, err = url.Parse(server.URL); err != nil {
		t.Fatal(err)
	}
	if builtIn.RunsEndpoint, err = url.Parse(forRuns.URL); err != nil {
		t.Fatal(err)
	}
	return builtIn
}

func (r rustFS) as(accessKey, secretKey string) *s3.Client {
	return s3Client(r.Endpoint.String(), r.Region, accessKey, secretKey, "")
}

func s3Client(endpoint, region, accessKey, secretKey, sessionToken string) *s3.Client {
	return s3.New(s3.Options{
		BaseEndpoint: aws.String(endpoint),
		Region:       region,
		UsePathStyle: true,
		Credentials:  credentials.NewStaticCredentialsProvider(accessKey, secretKey, sessionToken),
	})
}

func (r rustFS) admin() *s3.Client {
	return r.as(r.AdminAccessKey, r.AdminSecretKey)
}

func (r rustFS) buckets(t *testing.T) []string {
	t.Helper()
	listed, err := r.admin().ListBuckets(t.Context(), &s3.ListBucketsInput{})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, bucket := range listed.Buckets {
		names = append(names, *bucket.Name)
	}
	return names
}

func (r rustFS) files(t *testing.T, bucket string) []string {
	t.Helper()
	listed, err := r.admin().ListObjectsV2(t.Context(), &s3.ListObjectsV2Input{Bucket: &bucket})
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, object := range listed.Contents {
		names = append(names, *object.Key)
	}
	return names
}

func (r rustFS) callAdmin(t *testing.T, accessKey, secretKey, method, call string, body []byte) answer {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, r.Endpoint.String()+"/rustfs/admin/v3/"+call, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	hash := hex.EncodeToString(sum[:])
	req.Header.Set("X-Amz-Content-Sha256", hash)
	key := aws.Credentials{AccessKeyID: accessKey, SecretAccessKey: secretKey}
	if err := v4.NewSigner().SignHTTP(t.Context(), key, req, hash, "s3", r.Region, time.Now()); err != nil {
		t.Fatal(err)
	}
	got, _ := do(t, http.DefaultClient, req)
	return got
}

func (r rustFS) users(t *testing.T) []string {
	t.Helper()
	got := r.callAdmin(t, r.AdminAccessKey, r.AdminSecretKey, "GET", "list-users", nil)
	users := map[string]any{}
	if err := json.Unmarshal([]byte(got.body), &users); got.status != http.StatusOK || err != nil {
		t.Fatalf("list users = %d %s", got.status, got.body)
	}
	return slices.Sorted(maps.Keys(users))
}

const testSecret = "a-secret-only-the-test-knows"

// Nobody but serve knows the secret of a project's user, so the test gives the user another one.
func (r rustFS) takeOver(t *testing.T, user string) *s3.Client {
	t.Helper()
	got := r.callAdmin(t, r.AdminAccessKey, r.AdminSecretKey, "PUT", "add-user?accessKey="+user,
		[]byte(`{"secretKey":"`+testSecret+`","status":"enabled"}`))
	if got.status != http.StatusOK {
		t.Fatalf("take over %s = %d %s", user, got.status, got.body)
	}
	return r.as(user, testSecret)
}

func put(ctx context.Context, client *s3.Client, bucket, name string) error {
	_, err := client.PutObject(ctx, &s3.PutObjectInput{Bucket: &bucket, Key: &name, Body: strings.NewReader("rows")})
	return err
}

func read(ctx context.Context, client *s3.Client, bucket, name string) error {
	object, err := client.GetObject(ctx, &s3.GetObjectInput{Bucket: &bucket, Key: &name})
	if err != nil {
		return err
	}
	defer func() { _ = object.Body.Close() }()
	_, err = io.Copy(io.Discard, object.Body)
	return err
}

func list(ctx context.Context, client *s3.Client, bucket string) error {
	_, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{Bucket: &bucket})
	return err
}

func isDenied(err error) bool {
	refused, ok := errors.AsType[smithy.APIError](err)
	return ok && refused.ErrorCode() == "AccessDenied"
}

// What is in `after` and not in `before`.
func added(before, after []string) []string {
	return slices.DeleteFunc(slices.Clone(after), func(one string) bool { return slices.Contains(before, one) })
}

func (r rustFS) content(t *testing.T, bucket, name string) string {
	t.Helper()
	object, err := r.admin().GetObject(t.Context(), &s3.GetObjectInput{Bucket: &bucket, Key: &name})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = object.Body.Close() }()
	content, err := io.ReadAll(object.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}
