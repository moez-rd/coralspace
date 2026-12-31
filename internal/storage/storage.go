package storage

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"time"
	"uuid"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
)

const undoTimeout = 10 * time.Second

type Bundled struct {
	// Where serve and the platform's own containers reach it.
	Endpoint *url.URL
	// Where everyone else does.
	PublishedEndpoint *url.URL
	Region            string
	AdminAccessKey    string
	AdminSecretKey    string
}

type Storages struct {
	sealer    *db.Sealer
	bundled   rustFS
	bundledID uuid.UUID
}

func Open(ctx context.Context, database *db.DB, sealer *db.Sealer, bundled Bundled) (*Storages, error) {
	id, err := database.SaveBundledStorage(ctx, sqlc.SaveBundledStorageParams{
		Endpoint:          bundled.Endpoint.String(),
		PublishedEndpoint: bundled.PublishedEndpoint.String(),
		Region:            bundled.Region,
	})
	if err != nil {
		return nil, fmt.Errorf("save the bundled storage: %w", err)
	}
	return &Storages{sealer, newRustFS(bundled), id}, nil
}

func (s *Storages) BundledID() uuid.UUID {
	return s.bundledID
}

// Makes the bucket of a catalog that the transaction has saved, and opens it to the project's user. On an error nothing
// of it is left, and the caller must roll back. The caller holds the project's lock: two changes of the user's policy at
// once would lose one.
func (s *Storages) MakeBucket(ctx context.Context, queries *sqlc.Queries, project uuid.UUID, bucket string) error {
	buckets, err := queries.ListBuckets(ctx, sqlc.ListBucketsParams{ProjectID: project, StorageID: s.bundledID})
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
	undone := s.bundled.deleteBucket(ctx, bucket)
	if isNew {
		undone = errors.Join(undone, s.bundled.removeUser(ctx, user.AccessKeyID))
	} else {
		others := slices.DeleteFunc(buckets, func(one string) bool { return one == bucket })
		undone = errors.Join(undone, s.bundled.setBuckets(ctx, user.AccessKeyID, others))
	}
	if undone != nil {
		return fmt.Errorf("%w; clean up: %w", err, undone)
	}
	return err
}

func (s *Storages) projectUser(ctx context.Context, queries *sqlc.Queries, project uuid.UUID) (user aws.Credentials, isNew bool, err error) {
	saved, err := queries.GetBundledKey(ctx, project)
	if err != nil {
		return aws.Credentials{}, false, fmt.Errorf("read the project's storage key: %w", err)
	}
	if saved.BundledAccessKey != nil {
		secret, err := s.sealer.Open(saved.BundledSecretKeySealed)
		if err != nil {
			return aws.Credentials{}, false, fmt.Errorf("read the project's storage key: %w", err)
		}
		return aws.Credentials{AccessKeyID: *saved.BundledAccessKey, SecretAccessKey: secret}, false, nil
	}

	user = aws.Credentials{AccessKeyID: "cs-" + project.String(), SecretAccessKey: rand.Text()}
	err = queries.SetBundledKey(ctx, sqlc.SetBundledKeyParams{
		ID:                     project,
		BundledAccessKey:       &user.AccessKeyID,
		BundledSecretKeySealed: s.sealer.Seal(user.SecretAccessKey),
	})
	if err != nil {
		return aws.Credentials{}, false, fmt.Errorf("save the project's storage key: %w", err)
	}
	return user, true, nil
}

func (s *Storages) makeBucket(ctx context.Context, user aws.Credentials, buckets []string, bucket string) error {
	// Also when the user is not new: a transaction that failed to commit may have left another one, or none.
	if err := s.bundled.saveUser(ctx, user); err != nil {
		return err
	}
	if err := s.bundled.setBuckets(ctx, user.AccessKeyID, buckets); err != nil {
		return err
	}
	if err := s.bundled.makeBucket(ctx, bucket); err != nil {
		return err
	}
	return testBucket(ctx, s.bundled.s3(user), bucket)
}

func testBucket(ctx context.Context, client *s3.Client, bucket string) error {
	name, content := aws.String("coralspace-test"), []byte("Coralspace tests this bucket.")
	_, err := client.PutObject(ctx, &s3.PutObjectInput{Bucket: &bucket, Key: name, Body: bytes.NewReader(content)})
	if err != nil {
		return fmt.Errorf("write a test object into bucket %q: %w", bucket, err)
	}
	object, err := client.GetObject(ctx, &s3.GetObjectInput{Bucket: &bucket, Key: name})
	if err != nil {
		return fmt.Errorf("read the test object in bucket %q: %w", bucket, err)
	}
	defer func() { _ = object.Body.Close() }()
	got, err := io.ReadAll(object.Body)
	if err != nil {
		return fmt.Errorf("read the test object in bucket %q: %w", bucket, err)
	}
	if !bytes.Equal(got, content) {
		return fmt.Errorf("the test object in bucket %q came back changed", bucket)
	}
	if _, err := client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &bucket, Key: name}); err != nil {
		return fmt.Errorf("delete the test object in bucket %q: %w", bucket, err)
	}
	return nil
}

// Deletes the bucket of a catalog that the transaction has deleted, with the files left in it. After an error the caller
// can try again. The caller holds the project's lock, as in MakeBucket.
func (s *Storages) DeleteBucket(ctx context.Context, queries *sqlc.Queries, project uuid.UUID, bucket string) error {
	others, err := queries.ListBuckets(ctx, sqlc.ListBucketsParams{ProjectID: project, StorageID: s.bundledID})
	if err != nil {
		return fmt.Errorf("list the project's buckets: %w", err)
	}
	user, err := queries.GetBundledKey(ctx, project)
	if err != nil {
		return fmt.Errorf("read the project's storage key: %w", err)
	}
	if err := s.bundled.deleteBucket(ctx, bucket); err != nil {
		return err
	}
	return s.bundled.setBuckets(ctx, *user.BundledAccessKey, others)
}

func (s *Storages) RemoveUser(ctx context.Context, accessKey string) error {
	return s.bundled.removeUser(ctx, accessKey)
}
