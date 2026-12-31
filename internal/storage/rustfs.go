package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

var (
	adminClient = http.Client{Timeout: 10 * time.Second}
	// Frozen, or every S3 client would make its own copy, with its own connections.
	s3Client = awshttp.NewBuildableClient().Freeze()
)

// The built-in RustFS, as its admin.
type rustFS struct {
	endpoint, published *url.URL
	region              string
	admin               aws.Credentials
}

func newRustFS(builtIn BuiltIn) rustFS {
	return rustFS{
		endpoint:  builtIn.Endpoint,
		published: builtIn.PublishedEndpoint,
		region:    builtIn.Region,
		admin:     aws.Credentials{AccessKeyID: builtIn.AdminAccessKey, SecretAccessKey: builtIn.AdminSecretKey},
	}
}

func (r rustFS) s3(key aws.Credentials) *s3.Client {
	return s3.New(s3.Options{
		BaseEndpoint: aws.String(r.endpoint.String()),
		Region:       r.region,
		UsePathStyle: true,
		Credentials:  credentials.StaticCredentialsProvider{Value: key},
		HTTPClient:   s3Client,
	})
}

func (r rustFS) makeBucket(ctx context.Context, bucket string) error {
	if _, err := r.s3(r.admin).CreateBucket(ctx, &s3.CreateBucketInput{Bucket: &bucket}); err != nil {
		return fmt.Errorf("make bucket %q: %w", bucket, err)
	}
	return nil
}

// With everything in it. A bucket that is not there is no error.
func (r rustFS) deleteBucket(ctx context.Context, bucket string) error {
	withFiles := s3.WithAPIOptions(smithyhttp.SetHeaderValue("x-rustfs-force-delete", "true"))
	_, err := r.s3(r.admin).DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: &bucket}, withFiles)
	if err != nil && !isGone(err) {
		return fmt.Errorf("delete bucket %q: %w", bucket, err)
	}
	return nil
}

func isGone(err error) bool {
	refused, ok := errors.AsType[smithy.APIError](err)
	return ok && refused.ErrorCode() == "NoSuchBucket"
}

// Makes the user, or gives the one there is this secret.
func (r rustFS) saveUser(ctx context.Context, user aws.Credentials) error {
	err := r.call(ctx, http.MethodPut, "add-user", url.Values{"accessKey": {user.AccessKeyID}},
		map[string]string{"secretKey": user.SecretAccessKey, "status": "enabled"})
	if err != nil {
		return fmt.Errorf("save user %q: %w", user.AccessKeyID, err)
	}
	return nil
}

// The user reaches these buckets and nothing else. Its policy has its name.
func (r rustFS) setBuckets(ctx context.Context, user string, buckets []string) error {
	err := r.call(ctx, http.MethodPut, "add-canned-policy", url.Values{"name": {user}}, policyFor(buckets))
	if err != nil {
		return fmt.Errorf("save the policy of user %q: %w", user, err)
	}
	err = r.call(ctx, http.MethodPut, "set-user-or-group-policy",
		url.Values{"policyName": {user}, "userOrGroup": {user}, "isGroup": {"false"}}, nil)
	if err != nil {
		return fmt.Errorf("give user %q its policy: %w", user, err)
	}
	return nil
}

func (r rustFS) removeUser(ctx context.Context, user string) error {
	err := r.call(ctx, http.MethodDelete, "remove-user", url.Values{"accessKey": {user}}, nil)
	if refused, ok := errors.AsType[adminError](err); err != nil && (!ok || refused.status != http.StatusNotFound) {
		return fmt.Errorf("remove user %q: %w", user, err)
	}
	// After the user: RustFS keeps a policy that a user has.
	if err := r.call(ctx, http.MethodDelete, "remove-canned-policy", url.Values{"name": {user}}, nil); err != nil {
		return fmt.Errorf("remove the policy of user %q: %w", user, err)
	}
	return nil
}

type policy struct {
	Version   string
	Statement []statement
}

type statement struct {
	Effect    string
	Action    []string
	Resource  []string
	Condition map[string]map[string]string `json:",omitempty"`
}

func newPolicy(statements ...statement) policy {
	return policy{Version: "2012-10-17", Statement: statements}
}

func policyFor(buckets []string) policy {
	one := statement{Effect: "Allow", Action: []string{"s3:*"}}
	for _, bucket := range buckets {
		one.Resource = append(one.Resource, "arn:aws:s3:::"+bucket, "arn:aws:s3:::"+bucket+"/*")
	}
	if len(buckets) == 0 {
		// RustFS refuses a policy without a resource.
		one.Effect, one.Resource = "Deny", []string{"arn:aws:s3:::*"}
	}
	return newPolicy(one)
}

type adminError struct {
	status int
	answer string
}

func (e adminError) Error() string {
	return fmt.Sprintf("RustFS answered %d: %s", e.status, e.answer)
}

// Calls RustFS's admin API, which no S3 client has. Its requests are signed like S3's.
func (r rustFS) call(ctx context.Context, method, name string, query url.Values, input any) error {
	var body []byte
	if input != nil {
		var err error
		if body, err = json.Marshal(input); err != nil {
			return err
		}
	}
	target := r.endpoint.JoinPath("rustfs/admin/v3", name)
	target.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, method, target.String(), bytes.NewReader(body))
	if err != nil {
		return err
	}
	sum := sha256.Sum256(body)
	hash := hex.EncodeToString(sum[:])
	req.Header.Set("X-Amz-Content-Sha256", hash)
	if err := v4.NewSigner().SignHTTP(ctx, r.admin, req, hash, "s3", r.region, time.Now()); err != nil {
		return fmt.Errorf("sign the request: %w", err)
	}
	res, err := adminClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode >= 300 {
		answer, _ := io.ReadAll(io.LimitReader(res.Body, 1000))
		return adminError{res.StatusCode, string(answer)}
	}
	return nil
}
