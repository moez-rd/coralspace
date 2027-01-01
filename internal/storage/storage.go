package storage

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"slices"
	"time"
	"uuid"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
	"github.com/moez-rd/coralspace/internal/egress"
)

const undoTimeout = 10 * time.Second

type BuiltIn struct {
	// Where serve and query reach it.
	Endpoint *url.URL
	// Where the containers of runs do.
	RunsEndpoint *url.URL
	// Where everyone else does.
	PublishedEndpoint *url.URL
	Region            string
	AdminAccessKey    string
	AdminSecretKey    string
}

type Storages struct {
	sealer    *db.Sealer
	builtIn   rustFS
	builtInID uuid.UUID
	// Reaches the storage that users register.
	outward aws.HTTPClient
}

// Where a catalog keeps its files.
type Place struct {
	Storage uuid.UUID
	Bucket  string
}

const (
	testFolder = "coralspace-test"
	testFile   = testFolder + "/file"
)

// The names that S3 takes, and so none with a *, which stands for any text in a key's policy.
var validBucket = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)

func Open(ctx context.Context, database *db.DB, sealer *db.Sealer, guard *egress.Guard, builtIn BuiltIn) (*Storages, error) {
	published := builtIn.PublishedEndpoint.String()
	id, err := database.SaveBuiltInStorage(ctx, sqlc.SaveBuiltInStorageParams{
		Endpoint:          builtIn.Endpoint.String(),
		PublishedEndpoint: &published,
		Region:            builtIn.Region,
	})
	if err != nil {
		return nil, fmt.Errorf("save the built-in storage: %w", err)
	}
	return &Storages{sealer, newRustFS(builtIn), id, outwardClient(guard)}, nil
}

// Without a storage's name it is in the built-in one. Without a bucket's name the catalog gets one of its own.
func (s *Storages) PlaceFor(ctx context.Context, queries *sqlc.Queries, project, catalog uuid.UUID, storage, bucket string) (Place, error) {
	place := Place{s.builtInID, bucket}
	if storage != "" {
		row, err := find(ctx, queries, project, storage)
		if err != nil {
			return Place{}, err
		}
		place.Storage = row.ID
	}
	switch {
	case bucket == "":
		place.Bucket = "cs-" + catalog.String()
	case storage == "":
		return Place{}, &RefusedError{"bucket", "only a registered storage takes the name of a bucket"}
	case !validBucket.MatchString(bucket):
		return Place{}, &RefusedError{"bucket", "a bucket's name has 3 to 63 lowercase letters, digits, dots and hyphens"}
	}
	return place, nil
}

// Takes a bucket that a user named for a catalog, if it is empty and can store files.
func (s *Storages) TakeBucket(ctx context.Context, queries *sqlc.Queries, place Place) error {
	outside, err := s.registered(ctx, queries, place.Storage)
	if err != nil {
		return err
	}
	return outside.takeBucket(ctx, place.Bucket)
}

// Makes the bucket of a catalog that the transaction has saved. On an error nothing of it is left, and the caller must
// roll back. The caller holds the project's lock.
func (s *Storages) MakeBucket(ctx context.Context, queries *sqlc.Queries, project uuid.UUID, place Place) error {
	if place.Storage == s.builtInID {
		return s.makeBuiltInBucket(ctx, queries, project, place.Bucket)
	}
	outside, err := s.registered(ctx, queries, place.Storage)
	if err != nil {
		return err
	}
	return outside.makeBucket(ctx, place.Bucket)
}

// Also opens it to the project's user: two changes of the user's policy at once would lose one.
func (s *Storages) makeBuiltInBucket(ctx context.Context, queries *sqlc.Queries, project uuid.UUID, bucket string) error {
	buckets, err := queries.ListBuckets(ctx, sqlc.ListBucketsParams{ProjectID: project, StorageID: s.builtInID})
	if err != nil {
		return fmt.Errorf("list the project's buckets: %w", err)
	}
	user, isNew, err := s.projectUser(ctx, queries, project)
	if err != nil {
		return err
	}
	if err = s.makeBucket(ctx, user, buckets, bucket); err == nil {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), undoTimeout)
	defer cancel()
	undone := s.builtIn.deleteBucket(ctx, bucket)
	if isNew {
		undone = errors.Join(undone, s.builtIn.removeUser(ctx, user.AccessKeyID))
	} else {
		others := slices.DeleteFunc(buckets, func(one string) bool { return one == bucket })
		undone = errors.Join(undone, s.builtIn.setBuckets(ctx, user.AccessKeyID, others))
	}
	if undone != nil {
		return fmt.Errorf("%w; clean up: %w", err, undone)
	}
	return err
}

func (s *Storages) projectUser(ctx context.Context, queries *sqlc.Queries, project uuid.UUID) (user aws.Credentials, isNew bool, err error) {
	saved, err := queries.GetBuiltInKey(ctx, project)
	if err != nil {
		return aws.Credentials{}, false, fmt.Errorf("read the project's storage key: %w", err)
	}
	if saved.BuiltInAccessKey != nil {
		secret, err := s.sealer.Open(saved.BuiltInSecretKeySealed)
		if err != nil {
			return aws.Credentials{}, false, fmt.Errorf("read the project's storage key: %w", err)
		}
		return aws.Credentials{AccessKeyID: *saved.BuiltInAccessKey, SecretAccessKey: secret}, false, nil
	}

	user = aws.Credentials{AccessKeyID: "cs-" + project.String(), SecretAccessKey: rand.Text()}
	err = queries.SetBuiltInKey(ctx, sqlc.SetBuiltInKeyParams{
		ID:                     project,
		BuiltInAccessKey:       &user.AccessKeyID,
		BuiltInSecretKeySealed: s.sealer.Seal(user.SecretAccessKey),
	})
	if err != nil {
		return aws.Credentials{}, false, fmt.Errorf("save the project's storage key: %w", err)
	}
	return user, true, nil
}

func (s *Storages) makeBucket(ctx context.Context, user aws.Credentials, buckets []string, bucket string) error {
	// Also when the user is not new: a transaction that failed to commit may have left another one, or none.
	if err := s.builtIn.saveUser(ctx, user); err != nil {
		return err
	}
	if err := s.builtIn.setBuckets(ctx, user.AccessKeyID, buckets); err != nil {
		return err
	}
	if err := s.builtIn.makeBucket(ctx, bucket); err != nil {
		return err
	}
	return testBucket(ctx, s.builtIn.s3(fixed(user)), bucket)
}

func testBucket(ctx context.Context, client *s3.Client, bucket string) error {
	name, content := aws.String(testFile), []byte("Coralspace tests this bucket.")
	_, err := client.PutObject(ctx, &s3.PutObjectInput{Bucket: &bucket, Key: name, Body: bytes.NewReader(content)})
	if err != nil {
		return &testError{"write a test file into bucket " + bucket, err}
	}
	object, err := client.GetObject(ctx, &s3.GetObjectInput{Bucket: &bucket, Key: name})
	if err != nil {
		return &testError{"read the test file in bucket " + bucket, err}
	}
	defer func() { _ = object.Body.Close() }()
	got, err := io.ReadAll(io.LimitReader(object.Body, int64(len(content))+1))
	if err != nil {
		return &testError{"read the test file in bucket " + bucket, err}
	}
	if !bytes.Equal(got, content) {
		return &testError{"read the test file in bucket " + bucket, errors.New("it came back changed")}
	}
	if _, err := client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &bucket, Key: name}); err != nil {
		return &testError{"delete the test file in bucket " + bucket, err}
	}
	return nil
}

type testError struct {
	step string
	err  error
}

func (e *testError) Error() string { return e.step + ": " + e.err.Error() }

func (e *testError) Unwrap() error { return e.err }

// Deletes the bucket of a catalog that the transaction has deleted, with the files left in it. One in a registered
// storage stays: the account is the user's. After an error the caller can try again. The caller holds the project's
// lock, as in MakeBucket.
func (s *Storages) DeleteBucket(ctx context.Context, queries *sqlc.Queries, project uuid.UUID, place Place) error {
	if place.Storage != s.builtInID {
		return nil
	}
	others, err := queries.ListBuckets(ctx, sqlc.ListBucketsParams{ProjectID: project, StorageID: s.builtInID})
	if err != nil {
		return fmt.Errorf("list the project's buckets: %w", err)
	}
	user, err := queries.GetBuiltInKey(ctx, project)
	if err != nil {
		return fmt.Errorf("read the project's storage key: %w", err)
	}
	if err := s.builtIn.deleteBucket(ctx, place.Bucket); err != nil {
		return err
	}
	return s.builtIn.setBuckets(ctx, *user.BuiltInAccessKey, others)
}

func (s *Storages) RemoveUser(ctx context.Context, accessKey string) error {
	return s.builtIn.removeUser(ctx, accessKey)
}
