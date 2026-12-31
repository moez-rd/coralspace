package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/sts"

	"github.com/moez-rd/coralspace/internal/access"
)

// Opens one folder for a while.
type Key struct {
	aws.Credentials
	// Where its holder reaches the storage.
	Endpoint string
	Region   string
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
	opened, err := f.storage.assume(ctx, f.user, keyPolicy(folder, level), lifetime)
	if err != nil {
		return Key{}, fmt.Errorf("make a %s key for %q in bucket %q: %w", level, folder.Path, folder.Bucket, err)
	}
	return Key{opened, endpoint.String(), f.storage.region}, nil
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

// A key that can do what both the user and the policy allow.
func (r rustFS) assume(ctx context.Context, user aws.Credentials, limits policy, lifetime time.Duration) (aws.Credentials, error) {
	text, err := json.Marshal(limits)
	if err != nil {
		return aws.Credentials{}, err
	}
	client := sts.New(sts.Options{
		BaseEndpoint: aws.String(r.endpoint.String()),
		Region:       r.region,
		Credentials:  credentials.StaticCredentialsProvider{Value: user},
		HTTPClient:   s3Client,
	})
	answer, err := client.AssumeRole(ctx, &sts.AssumeRoleInput{
		// RustFS reads neither of the two, but the client demands them.
		RoleArn:         aws.String("arn:aws:iam::000000000000:role/coralspace"),
		RoleSessionName: aws.String("coralspace"),
		Policy:          aws.String(string(text)),
		DurationSeconds: aws.Int32(int32(lifetime.Seconds())),
	})
	if err != nil {
		return aws.Credentials{}, err
	}
	return aws.Credentials{
		AccessKeyID:     *answer.Credentials.AccessKeyId,
		SecretAccessKey: *answer.Credentials.SecretAccessKey,
		SessionToken:    *answer.Credentials.SessionToken,
		Expires:         *answer.Credentials.Expiration,
	}, nil
}
