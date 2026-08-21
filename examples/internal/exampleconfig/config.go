// Package exampleconfig centralizes environment configuration used by the
// runnable examples.
package exampleconfig

import (
	"os"

	"github.com/thiagozs/go-awstools"
)

type Config struct {
	Region       string
	AccessKeyID  string
	SecretKey    string
	SessionToken string
	Endpoint     string
	Bucket       string
}

// Load reads the AWS variable names first and keeps the MINIO names as
// compatibility fallbacks.
func Load(defaultBucket string) Config {
	return Config{
		Region:       firstNonEmpty("us-east-1", "AWS_REGION", "AWS_DEFAULT_REGION"),
		AccessKeyID:  firstNonEmpty("", "AWS_ACCESS_KEY_ID", "MINIO_ACCESS_KEY"),
		SecretKey:    firstNonEmpty("", "AWS_SECRET_ACCESS_KEY", "MINIO_SECRET_KEY"),
		SessionToken: os.Getenv("AWS_SESSION_TOKEN"),
		Endpoint:     firstNonEmpty("", "AWS_S3_ENDPOINT", "MINIO_ENDPOINT"),
		Bucket:       firstNonEmpty(defaultBucket, "AWS_S3_BUCKET", "AWS_BUCKET_NAME", "MINIO_BUCKET"),
	}
}

func (c Config) Options() []awstools.Option {
	opts := []awstools.Option{awstools.WithRegion(c.Region)}
	if c.AccessKeyID != "" || c.SecretKey != "" {
		opts = append(opts,
			awstools.WithAccessKeyID(c.AccessKeyID),
			awstools.WithSecretKey(c.SecretKey),
		)
		if c.SessionToken != "" {
			opts = append(opts, awstools.WithSessionToken(c.SessionToken))
		}
	}
	if c.Endpoint != "" {
		opts = append(opts, awstools.WithEndpoint(c.Endpoint))
	}
	return opts
}

func firstNonEmpty(fallback string, keys ...string) string {
	for _, key := range keys {
		if value := os.Getenv(key); value != "" {
			return value
		}
	}
	return fallback
}
