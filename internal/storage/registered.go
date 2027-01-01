package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
	"github.com/moez-rd/coralspace/internal/egress"
)

const (
	registerTimeout = 10 * time.Second
	// The shortest that STS gives.
	testKeyLifetime = 15 * time.Minute
	// More than serve reads of any answer, so that a user's server cannot fill its memory.
	maxAnswer = 128 << 20
	maxReason = 300
	listCheck = time.Second
)

var (
	ErrNotFound  = errors.New("there is no such storage")
	ErrNameTaken = errors.New("another storage of the project has this name")
	ErrInUse     = errors.New("a catalog keeps its files in the storage; delete its catalogs first")
)

// What a storage outside refused, or a user asked of it wrongly.
type RefusedError struct {
	// The value at fault, such as endpoint. Empty if it is none alone.
	Field  string
	Reason string
}

func (e *RefusedError) Error() string { return e.Reason }

type Storage struct {
	BuiltIn bool
	// Empty for the built-in one.
	Name              string
	Endpoint          string
	PublishedEndpoint string
	Region            string
	PathStyle         bool
	AccessKeyID       string
	RoleARN           string
	CreatedAt         time.Time
	KeyReplacedAt     *time.Time
	// Those of the project that lists it.
	Catalogs []string
}

type AccessKey struct{ ID, Secret string }

type NewStorage struct {
	Name      string
	Endpoint  string
	Region    string
	PathStyle bool
	RoleARN   string
	Key       AccessKey
}

func (s *Storages) List(ctx context.Context, queries *sqlc.Queries, project uuid.UUID) ([]Storage, error) {
	rows, err := queries.ListStorages(ctx, project)
	if err != nil {
		return nil, fmt.Errorf("list the storage of project %s: %w", project, err)
	}
	listed := make([]Storage, len(rows))
	for i, row := range rows {
		listed[i] = view(row.Storage, row.Catalogs)
	}
	return listed, nil
}

// The hosts of the storage that projects registered. If the list is the known one, it waits for a change first, for as
// long as the context lasts.
func (s *Storages) Hosts(ctx context.Context, queries *sqlc.Queries, known int64) (egress.List, error) {
	tick := time.NewTicker(listCheck)
	defer tick.Stop()
	for {
		// Not with the context: it ends the waiting, which is no fault.
		list, err := hosts(context.WithoutCancel(ctx), queries)
		if err != nil || list.Version != known {
			return list, err
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			return list, nil
		}
	}
}

func hosts(ctx context.Context, queries *sqlc.Queries) (egress.List, error) {
	saved, err := queries.GetStorageList(ctx)
	if err != nil {
		return egress.List{}, fmt.Errorf("list the hosts of storage: %w", err)
	}
	list := egress.List{Version: saved.Version, Hosts: []string{}}
	for prefix, endpoints := range map[string][]string{"": saved.Endpoints, "*.": saved.WithBucketHosts} {
		for _, one := range endpoints {
			endpoint, err := url.Parse(one)
			if err != nil {
				return egress.List{}, fmt.Errorf("read the endpoint of a storage: %w", err)
			}
			list.Hosts = append(list.Hosts, prefix+egress.HostPort(endpoint))
		}
	}
	slices.Sort(list.Hosts)
	return list, nil
}

func view(row sqlc.Storage, catalogs []string) Storage {
	return Storage{
		BuiltIn:           row.ProjectID == nil,
		Name:              aws.ToString(row.Name),
		Endpoint:          row.Endpoint,
		PublishedEndpoint: aws.ToString(row.PublishedEndpoint),
		Region:            row.Region,
		PathStyle:         row.PathStyle,
		AccessKeyID:       aws.ToString(row.AccessKeyID),
		RoleARN:           aws.ToString(row.RoleArn),
		CreatedAt:         row.CreatedAt,
		KeyReplacedAt:     row.KeyReplacedAt,
		Catalogs:          catalogs,
	}
}

var (
	validRegion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,62}$`)
	// The keys for tables name what they open in this partition of AWS.
	validRole = regexp.MustCompile(`^arn:aws:iam:[^:\s]*:[^:\s]*:role/\S+$`)
)

// Fills in what was left out, and asks the storage for a key.
func (s *Storages) Test(ctx context.Context, wanted NewStorage) (NewStorage, error) {
	endpoint, err := url.Parse(wanted.Endpoint)
	if err != nil || (endpoint.Scheme != "https" && endpoint.Scheme != "http") || endpoint.Hostname() == "" {
		return NewStorage{}, &RefusedError{"endpoint", "an endpoint is a URL such as https://s3.eu-west-1.amazonaws.com"}
	}
	if strings.Trim(endpoint.Path, "/") != "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
		return NewStorage{}, &RefusedError{"endpoint", "an endpoint holds no more than a scheme, a host and a port"}
	}
	wanted.Endpoint = endpoint.Scheme + "://" + strings.ToLower(endpoint.Host)
	if endpoint, err = url.Parse(wanted.Endpoint); err != nil {
		return NewStorage{}, err
	}
	if isAWS(endpoint) && wanted.Region == "" {
		return NewStorage{}, &RefusedError{"region", "AWS needs the region of the endpoint"}
	}
	if wanted.Region == "" {
		wanted.Region = "us-east-1"
	}
	if !validRegion.MatchString(wanted.Region) {
		return NewStorage{}, &RefusedError{"region", "a region has letters, digits, - and _"}
	}
	if isAWS(endpoint) && wanted.RoleARN == "" {
		return NewStorage{}, &RefusedError{"roleArn", "AWS needs a role that the key may assume"}
	}
	if wanted.RoleARN != "" && !validRole.MatchString(wanted.RoleARN) {
		return NewStorage{}, &RefusedError{"roleArn", "a role ARN looks like arn:aws:iam::123456789012:role/coralspace"}
	}
	outside := registered{
		remote: remote{endpoint, endpoint, endpoint, wanted.Region, wanted.PathStyle, wanted.RoleARN, s.outward},
		user:   aws.Credentials{AccessKeyID: wanted.Key.ID, SecretAccessKey: wanted.Key.Secret},
	}
	return wanted, outside.test(ctx)
}

func (s *Storages) Register(ctx context.Context, queries *sqlc.Queries, project uuid.UUID, tested NewStorage) (Storage, error) {
	params := sqlc.RegisterStorageParams{
		ProjectID: project, Name: tested.Name, Endpoint: tested.Endpoint, Region: tested.Region, PathStyle: tested.PathStyle,
		AccessKeyID: tested.Key.ID, SecretKeySealed: s.sealer.Seal(tested.Key.Secret),
	}
	if tested.RoleARN != "" {
		params.RoleArn = &tested.RoleARN
	}
	saved, err := queries.RegisterStorage(ctx, params)
	if db.IsTaken(err, "storages_name") {
		return Storage{}, ErrNameTaken
	}
	if err != nil {
		return Storage{}, fmt.Errorf("register storage %q: %w", tested.Name, err)
	}
	return view(saved, []string{}), nil
}

// Asks the storage for a key with the new access key. The caller then saves it.
func (s *Storages) TestKey(ctx context.Context, queries *sqlc.Queries, project uuid.UUID, name string, key AccessKey) (storage uuid.UUID, err error) {
	row, err := find(ctx, queries, project, name)
	if err != nil {
		return uuid.UUID{}, err
	}
	outside, err := s.open(row)
	if err != nil {
		return uuid.UUID{}, err
	}
	outside.user = aws.Credentials{AccessKeyID: key.ID, SecretAccessKey: key.Secret}
	err = outside.test(ctx)
	if refused, ok := errors.AsType[*RefusedError](err); ok {
		// The endpoint is not what the user gives here.
		err = &RefusedError{"", refused.Reason}
	}
	return row.ID, err
}

func (s *Storages) ReplaceKey(ctx context.Context, queries *sqlc.Queries, storage uuid.UUID, key AccessKey) error {
	replaced, err := queries.ReplaceStorageKey(ctx, sqlc.ReplaceStorageKeyParams{
		ID: storage, AccessKeyID: key.ID, SecretKeySealed: s.sealer.Seal(key.Secret),
	})
	if err != nil {
		return fmt.Errorf("replace the key of storage %s: %w", storage, err)
	}
	if replaced == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Storages) Delete(ctx context.Context, queries *sqlc.Queries, project uuid.UUID, name string) error {
	deleted, err := queries.DeleteStorage(ctx, sqlc.DeleteStorageParams{ProjectID: project, Name: name})
	if db.IsInUse(err, "catalogs_storage") {
		return ErrInUse
	}
	if err != nil {
		return fmt.Errorf("delete storage %q: %w", name, err)
	}
	if deleted == 0 {
		return ErrNotFound
	}
	return nil
}

func find(ctx context.Context, queries *sqlc.Queries, project uuid.UUID, name string) (sqlc.Storage, error) {
	row, err := queries.GetRegisteredStorage(ctx, sqlc.GetRegisteredStorageParams{ProjectID: project, Name: name})
	if errors.Is(err, db.ErrNotFound) {
		return sqlc.Storage{}, ErrNotFound
	}
	if err != nil {
		return sqlc.Storage{}, fmt.Errorf("read storage %q: %w", name, err)
	}
	return row, nil
}

// A storage outside, as the user whose key was registered.
type registered struct {
	remote
	name string
	user aws.Credentials
}

func (s *Storages) registered(ctx context.Context, queries *sqlc.Queries, id uuid.UUID) (registered, error) {
	row, err := queries.GetStorage(ctx, id)
	if err != nil {
		return registered{}, fmt.Errorf("read storage %s: %w", id, err)
	}
	return s.open(row)
}

func (s *Storages) open(row sqlc.Storage) (registered, error) {
	endpoint, err := url.Parse(row.Endpoint)
	if err != nil {
		return registered{}, fmt.Errorf("read the endpoint of storage %q: %w", *row.Name, err)
	}
	secret, err := s.sealer.Open(row.SecretKeySealed)
	if err != nil {
		return registered{}, fmt.Errorf("read the key of storage %q: %w", *row.Name, err)
	}
	return registered{
		remote: remote{endpoint, endpoint, endpoint, row.Region, row.PathStyle, aws.ToString(row.RoleArn), s.outward},
		name:   *row.Name,
		user:   aws.Credentials{AccessKeyID: *row.AccessKeyID, SecretAccessKey: secret},
	}, nil
}

// Dials through the guard, and takes no proxy from the environment: the guard would see only the proxy's address.
func outwardClient(guard *egress.Guard) aws.HTTPClient {
	client := awshttp.NewBuildableClient().WithTransportOptions(func(transport *http.Transport) {
		transport.Proxy = nil
		transport.DialContext = guard.DialContext
	}).Freeze()
	return limitedClient{client}
}

type limitedClient struct{ aws.HTTPClient }

func (c limitedClient) Do(req *http.Request) (*http.Response, error) {
	res, err := c.HTTPClient.Do(req)
	if err == nil {
		res.Body = struct {
			io.Reader
			io.Closer
		}{io.LimitReader(res.Body, maxAnswer), res.Body}
	}
	return res, err
}

func (r registered) test(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, registerTimeout)
	defer cancel()
	// Once: a user waits, and can try again.
	_, err := r.assume(ctx, r.user, nil, testKeyLifetime, func(o *sts.Options) { o.RetryMaxAttempts = 1 })
	if err == nil {
		return nil
	}
	reason, atAddress := r.reason(ctx, err)
	if atAddress {
		return &RefusedError{"endpoint", reason}
	}
	return &RefusedError{"", "AssumeRole failed: " + reason}
}

func (r remote) reason(ctx context.Context, err error) (reason string, atAddress bool) {
	if refused, ok := errors.AsType[smithy.APIError](err); ok && refused.ErrorCode() != "UnknownError" {
		reason = refused.ErrorCode()
		if message := strings.TrimRight(refused.ErrorMessage(), ". \n"); message != "" {
			reason += ": " + message
		}
		if len(reason) > maxReason {
			reason = strings.ToValidUTF8(reason[:maxReason], "") + "…"
		}
		return reason, false
	}
	if _, ok := errors.AsType[*smithyhttp.RequestSendError](err); ok || ctx.Err() != nil {
		return egress.Reason(ctx, err, r.endpoint.Host)
	}
	if answered, ok := errors.AsType[*smithyhttp.ResponseError](err); ok {
		return fmt.Sprintf("%s answered with status %d, and not as S3 does", r.endpoint.Host, answered.HTTPStatusCode()), false
	}
	return err.Error(), false
}

// Makes the bucket of a catalog, or asks for one that exists if the storage lets the user make none.
func (r registered) makeBucket(ctx context.Context, bucket string) error {
	input := &s3.CreateBucketInput{Bucket: &bucket}
	// S3 takes every region here but this one, which it means when none is given.
	if r.region != "us-east-1" {
		input.CreateBucketConfiguration = &types.CreateBucketConfiguration{LocationConstraint: types.BucketLocationConstraint(r.region)}
	}
	if _, err := r.s3(r.access(r.user)).CreateBucket(ctx, input); err != nil {
		refused := r.refusal(ctx, "", "make a bucket", err)
		if _, answered := errors.AsType[smithy.APIError](err); answered {
			refused.Field = "bucket"
			refused.Reason += "; name a bucket that exists and is empty"
		}
		return refused
	}
	err := r.testBucket(ctx, bucket)
	if err == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), undoTimeout)
	defer cancel()
	client := r.s3(r.access(r.user))
	_, _ = client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &bucket, Key: aws.String(testFile)})
	if _, undone := client.DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: &bucket}); undone != nil {
		reason, _ := r.reason(ctx, undone)
		return &RefusedError{"", fmt.Sprintf("%s; the bucket %s is left there: %s", err, bucket, reason)}
	}
	return err
}

func (r registered) takeBucket(ctx context.Context, bucket string) error {
	client := r.s3(r.access(r.user))
	listed, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{Bucket: &bucket, MaxKeys: aws.Int32(1)})
	if err != nil {
		return r.refusal(ctx, "bucket", fmt.Sprintf("list bucket %s", bucket), err)
	}
	if len(listed.Contents) > 0 {
		return &RefusedError{"bucket", fmt.Sprintf("storage %s: bucket %s holds files; a catalog takes an empty one", r.name, bucket)}
	}
	err = r.testBucket(ctx, bucket)
	if err != nil {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), undoTimeout)
		defer cancel()
		_, _ = client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &bucket, Key: aws.String(testFile)})
	}
	return err
}

// With a key like those for tables, which can fail where serve's own access does not.
func (r registered) testBucket(ctx context.Context, bucket string) error {
	limits := keyPolicy(Folder{bucket, testFolder}, access.Write)
	key, err := r.assume(ctx, r.user, &limits, testKeyLifetime)
	if err != nil {
		return r.refusal(ctx, "", "AssumeRole", err)
	}
	err = testBucket(ctx, r.s3(fixed(key)), bucket)
	if failed, ok := errors.AsType[*testError](err); ok {
		return r.refusal(ctx, "", failed.step, failed.err)
	}
	return err
}

func (r registered) refusal(ctx context.Context, field, step string, err error) *RefusedError {
	reason, _ := r.reason(ctx, err)
	return &RefusedError{field, fmt.Sprintf("storage %s: %s: %s", r.name, step, reason)}
}
