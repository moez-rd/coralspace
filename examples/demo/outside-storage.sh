#!/bin/sh
# Starts the demo's storage outside the platform, and makes the user whose key an owner registers in Coralspace. The user
# may make buckets and use them, if their names start with cs-, as those of catalogs do.
set -eu
storage="http://127.0.0.1$RUSTFS_ADDRESS"

admin() {
  curl --fail --silent --show-error --output /dev/null --request PUT \
    --aws-sigv4 aws:amz:us-east-1:s3 --user "$RUSTFS_ACCESS_KEY:$RUSTFS_SECRET_KEY" \
    --data "$2" "$storage/rustfs/admin/v3/$1"
}

make_user() {
  until curl --fail --silent --output /dev/null "$storage/health/ready"; do sleep 1; done
  admin "add-user?accessKey=$DEMO_ACCESS_KEY" "{\"secretKey\":\"$DEMO_SECRET_KEY\",\"status\":\"enabled\"}"
  admin "add-canned-policy?name=catalogs" '{
    "Version": "2012-10-17",
    "Statement": [{
      "Effect": "Allow",
      "Action": [
        "s3:CreateBucket", "s3:DeleteBucket", "s3:ListBucket", "s3:GetObject", "s3:PutObject", "s3:DeleteObject",
        "s3:AbortMultipartUpload", "s3:ListMultipartUploadParts"
      ],
      "Resource": ["arn:aws:s3:::cs-*", "arn:aws:s3:::cs-*/*"]
    }]
  }'
  admin "set-user-or-group-policy?isGroup=false&policyName=catalogs&userOrGroup=$DEMO_ACCESS_KEY" ""
}

make_user &
exec /etc/rustfs/entrypoint.sh "$@"
