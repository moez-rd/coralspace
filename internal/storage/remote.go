package storage

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sts"
)

// A storage that speaks S3 and STS.
type remote struct {
	// Where serve and query reach it, where the containers of runs do, and where engines outside do.
	endpoint, forRuns, published *url.URL
	region                       string
	pathStyle                    bool
	// Empty for a storage without roles.
	roleARN string
	client  aws.HTTPClient
}

func isAWS(endpoint *url.URL) bool {
	return strings.HasSuffix(endpoint.Hostname(), ".amazonaws.com")
}

func (r remote) s3(key aws.CredentialsProvider) *s3.Client {
	return s3.New(s3.Options{
		BaseEndpoint: aws.String(r.endpoint.String()),
		Region:       r.region,
		UsePathStyle: r.pathStyle,
		Credentials:  key,
		HTTPClient:   r.client,
	})
}

func fixed(key aws.Credentials) aws.CredentialsProvider {
	return credentials.StaticCredentialsProvider{Value: key}
}

// What serve itself reaches files with. Where there is a role, the user may do no more than assume it.
func (r remote) access(user aws.Credentials) aws.CredentialsProvider {
	if r.roleARN == "" {
		return fixed(user)
	}
	return aws.NewCredentialsCache(aws.CredentialsProviderFunc(func(ctx context.Context) (aws.Credentials, error) {
		return r.assume(ctx, user, nil, time.Hour)
	}))
}

// A key that can do what both the user, or its role, and the limits allow.
func (r remote) assume(ctx context.Context, user aws.Credentials, limits *policy, lifetime time.Duration, options ...func(*sts.Options)) (aws.Credentials, error) {
	input := &sts.AssumeRoleInput{
		RoleArn:         aws.String(r.roleARN),
		RoleSessionName: aws.String("coralspace"),
		DurationSeconds: aws.Int32(int32(lifetime.Seconds())),
	}
	if r.roleARN == "" {
		// Such a storage does not read it, but the client demands it.
		input.RoleArn = aws.String("arn:aws:iam::000000000000:role/coralspace")
	}
	if limits != nil {
		text, err := json.Marshal(limits)
		if err != nil {
			return aws.Credentials{}, err
		}
		input.Policy = aws.String(string(text))
	}
	reached := sts.Options{Region: r.region, Credentials: fixed(user), HTTPClient: r.client}
	// AWS has STS at a host of its own, which the client finds by the region.
	if !isAWS(r.endpoint) {
		reached.BaseEndpoint = aws.String(r.endpoint.String())
	}
	answer, err := sts.New(reached, options...).AssumeRole(ctx, input)
	if err != nil {
		return aws.Credentials{}, err
	}
	// The server may be a user's, and answer anything.
	made := answer.Credentials
	if made == nil || made.AccessKeyId == nil || made.SecretAccessKey == nil || made.SessionToken == nil || made.Expiration == nil {
		return aws.Credentials{}, errNoKey
	}
	return aws.Credentials{
		AccessKeyID:     *made.AccessKeyId,
		SecretAccessKey: *made.SecretAccessKey,
		SessionToken:    *made.SessionToken,
		CanExpire:       true,
		Expires:         *made.Expiration,
	}, nil
}

var errNoKey = errors.New("the storage answered without a key")
