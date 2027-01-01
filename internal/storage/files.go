package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"uuid"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"

	"github.com/moez-rd/coralspace/internal/db/sqlc"
)

var (
	ErrNoFile      = errors.New("there is no such file")
	ErrFileTooLong = errors.New("the file is too long")
)

// The files in a catalog's bucket, reached as the storage's user for its project.
type Files struct {
	storage remote
	user    aws.Credentials
	access  aws.CredentialsProvider
}

// The files whose names start with the path and a slash.
type Folder struct {
	Bucket, Path string
}

// The project has a catalog in the storage, and with it a user there.
func (s *Storages) FilesOf(ctx context.Context, queries *sqlc.Queries, project, storage uuid.UUID) (Files, error) {
	if storage == s.builtInID {
		user, _, err := s.projectUser(ctx, queries, project)
		return Files{s.builtIn.remote, user, fixed(user)}, err
	}
	outside, err := s.registered(ctx, queries, storage)
	if err != nil {
		return Files{}, err
	}
	return Files{outside.remote, outside.user, outside.access(outside.user)}, nil
}

func (f Files) Read(ctx context.Context, bucket, name string, longest int64) ([]byte, error) {
	object, err := f.storage.s3(f.access).GetObject(ctx, &s3.GetObjectInput{Bucket: &bucket, Key: &name})
	if _, missing := errors.AsType[*types.NoSuchKey](err); missing {
		return nil, ErrNoFile
	}
	if err != nil {
		return nil, fmt.Errorf("read %q in bucket %q: %w", name, bucket, err)
	}
	defer func() { _ = object.Body.Close() }()
	content, err := io.ReadAll(io.LimitReader(object.Body, longest+1))
	if err != nil {
		return nil, fmt.Errorf("read %q in bucket %q: %w", name, bucket, err)
	}
	if int64(len(content)) > longest {
		return nil, ErrFileTooLong
	}
	return content, nil
}

func (f Files) Write(ctx context.Context, bucket, name string, content []byte) error {
	_, err := f.storage.s3(f.access).PutObject(ctx, &s3.PutObjectInput{Bucket: &bucket, Key: &name, Body: bytes.NewReader(content)})
	if err != nil {
		return fmt.Errorf("write %q into bucket %q: %w", name, bucket, err)
	}
	return nil
}

// After an error some files are left, and the caller can try again.
func (f Files) DeleteFolder(ctx context.Context, folder Folder) error {
	client := f.storage.s3(f.access)
	pages := s3.NewListObjectsV2Paginator(client, &s3.ListObjectsV2Input{Bucket: &folder.Bucket, Prefix: aws.String(folder.Path + "/")})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return fmt.Errorf("list %q in bucket %q: %w", folder.Path, folder.Bucket, err)
		}
		if len(page.Contents) == 0 {
			continue
		}
		names := make([]types.ObjectIdentifier, len(page.Contents))
		for i, object := range page.Contents {
			names[i].Key = object.Key
		}
		deleted, err := client.DeleteObjects(ctx, &s3.DeleteObjectsInput{
			Bucket: &folder.Bucket, Delete: &types.Delete{Objects: names, Quiet: aws.Bool(true)},
		})
		if err == nil && len(deleted.Errors) > 0 {
			first := deleted.Errors[0]
			err = fmt.Errorf("%d files are left, such as %q: %s", len(deleted.Errors), aws.ToString(first.Key), aws.ToString(first.Message))
		}
		if err != nil {
			return fmt.Errorf("delete the files of %q in bucket %q: %w", folder.Path, folder.Bucket, err)
		}
	}
	return nil
}
