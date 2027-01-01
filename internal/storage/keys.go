package storage

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"

	"github.com/moez-rd/coralspace/internal/access"
)

// Opens one folder for a while.
type Key struct {
	aws.Credentials
	// Where its holder reaches the storage.
	Endpoint  string
	Region    string
	PathStyle bool
}

func (f Files) Key(ctx context.Context, folder Folder, level access.Level, holder access.PrincipalKind) (Key, error) {
	var endpoint *url.URL
	var lifetime time.Duration
	switch holder {
	case access.ServiceAccountPrincipal:
		endpoint, lifetime = f.storage.published, time.Hour
	default:
		return Key{}, fmt.Errorf("a %s gets no storage key", holder)
	}
	limits := keyPolicy(folder, level)
	opened, err := f.storage.assume(ctx, f.user, &limits, lifetime)
	if err != nil {
		return Key{}, fmt.Errorf("make a %s key for %q in bucket %q: %w", level, folder.Path, folder.Bucket, err)
	}
	return Key{opened, endpoint.String(), f.storage.region, f.storage.pathStyle}, nil
}

func keyPolicy(folder Folder, level access.Level) policy {
	onFiles := []string{"s3:GetObject"}
	if level == access.Write {
		onFiles = append(onFiles, "s3:PutObject", "s3:DeleteObject", "s3:AbortMultipartUpload", "s3:ListMultipartUploadParts")
	}
	bucket := "arn:aws:s3:::" + folder.Bucket
	return newPolicy(
		statement{Effect: "Allow", Action: onFiles, Resource: []string{bucket + "/" + folder.Path + "/*"}},
		statement{Effect: "Allow", Action: []string{"s3:ListBucket"}, Resource: []string{bucket},
			Condition: map[string]map[string]string{"StringLike": {"s3:prefix": folder.Path + "/*"}}},
	)
}
