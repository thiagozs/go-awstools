package exampleconfig

import "testing"

func TestLoadPrefersAWSVariables(t *testing.T) {
	clearEnvironment(t)
	t.Setenv("AWS_REGION", "sa-east-1")
	t.Setenv("AWS_ACCESS_KEY_ID", "aws-key")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "aws-secret")
	t.Setenv("AWS_S3_ENDPOINT", "https://s3.example.com")
	t.Setenv("AWS_S3_BUCKET", "aws-bucket")
	t.Setenv("MINIO_ACCESS_KEY", "minio-key")
	t.Setenv("MINIO_SECRET_KEY", "minio-secret")
	t.Setenv("MINIO_ENDPOINT", "http://minio:9000")
	t.Setenv("MINIO_BUCKET", "minio-bucket")

	cfg := Load("fallback")
	if cfg.Region != "sa-east-1" || cfg.AccessKeyID != "aws-key" || cfg.SecretKey != "aws-secret" ||
		cfg.Endpoint != "https://s3.example.com" || cfg.Bucket != "aws-bucket" {
		t.Fatalf("unexpected config: %#v", cfg)
	}
}

func TestLoadSupportsMinIOFallbacks(t *testing.T) {
	clearEnvironment(t)
	t.Setenv("MINIO_ACCESS_KEY", "minio-key")
	t.Setenv("MINIO_SECRET_KEY", "minio-secret")
	t.Setenv("MINIO_ENDPOINT", "http://minio:9000")
	t.Setenv("MINIO_BUCKET", "minio-bucket")

	cfg := Load("fallback")
	if cfg.Region != "us-east-1" || cfg.AccessKeyID != "minio-key" || cfg.SecretKey != "minio-secret" ||
		cfg.Endpoint != "http://minio:9000" || cfg.Bucket != "minio-bucket" {
		t.Fatalf("unexpected config: %#v", cfg)
	}
}

func clearEnvironment(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"AWS_REGION", "AWS_DEFAULT_REGION", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY",
		"AWS_SESSION_TOKEN", "AWS_S3_ENDPOINT", "AWS_S3_BUCKET", "AWS_BUCKET_NAME",
		"MINIO_ACCESS_KEY", "MINIO_SECRET_KEY", "MINIO_ENDPOINT", "MINIO_BUCKET",
	} {
		t.Setenv(key, "")
	}
}
