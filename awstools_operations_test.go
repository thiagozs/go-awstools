package awstools

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

type fakeS3Client struct {
	putObject    func(context.Context, *s3.PutObjectInput) (*s3.PutObjectOutput, error)
	getObject    func(context.Context, *s3.GetObjectInput) (*s3.GetObjectOutput, error)
	listObjects  func(context.Context, *s3.ListObjectsV2Input) (*s3.ListObjectsV2Output, error)
	listBuckets  func(context.Context, *s3.ListBucketsInput) (*s3.ListBucketsOutput, error)
	deleteObject func(context.Context, *s3.DeleteObjectInput) (*s3.DeleteObjectOutput, error)
	copyObject   func(context.Context, *s3.CopyObjectInput) (*s3.CopyObjectOutput, error)
}

func (f *fakeS3Client) PutObject(ctx context.Context, in *s3.PutObjectInput, _ ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	if f.putObject != nil {
		return f.putObject(ctx, in)
	}
	return &s3.PutObjectOutput{}, nil
}

func (f *fakeS3Client) GetObject(ctx context.Context, in *s3.GetObjectInput, _ ...func(*s3.Options)) (*s3.GetObjectOutput, error) {
	if f.getObject != nil {
		return f.getObject(ctx, in)
	}
	return &s3.GetObjectOutput{Body: io.NopCloser(strings.NewReader(""))}, nil
}

func (f *fakeS3Client) ListObjectsV2(ctx context.Context, in *s3.ListObjectsV2Input, _ ...func(*s3.Options)) (*s3.ListObjectsV2Output, error) {
	if f.listObjects != nil {
		return f.listObjects(ctx, in)
	}
	return &s3.ListObjectsV2Output{}, nil
}

func (f *fakeS3Client) ListBuckets(ctx context.Context, in *s3.ListBucketsInput, _ ...func(*s3.Options)) (*s3.ListBucketsOutput, error) {
	if f.listBuckets != nil {
		return f.listBuckets(ctx, in)
	}
	return &s3.ListBucketsOutput{}, nil
}

func (f *fakeS3Client) DeleteObject(ctx context.Context, in *s3.DeleteObjectInput, _ ...func(*s3.Options)) (*s3.DeleteObjectOutput, error) {
	if f.deleteObject != nil {
		return f.deleteObject(ctx, in)
	}
	return &s3.DeleteObjectOutput{}, nil
}

func (f *fakeS3Client) CopyObject(ctx context.Context, in *s3.CopyObjectInput, _ ...func(*s3.Options)) (*s3.CopyObjectOutput, error) {
	if f.copyObject != nil {
		return f.copyObject(ctx, in)
	}
	return &s3.CopyObjectOutput{}, nil
}

type fakeTransferClient struct {
	upload   func(context.Context, *transfermanager.UploadObjectInput) (*transfermanager.UploadObjectOutput, error)
	download func(context.Context, *transfermanager.DownloadObjectInput) (*transfermanager.DownloadObjectOutput, error)
}

func (f *fakeTransferClient) UploadObject(ctx context.Context, in *transfermanager.UploadObjectInput, _ ...func(*transfermanager.Options)) (*transfermanager.UploadObjectOutput, error) {
	if f.upload != nil {
		return f.upload(ctx, in)
	}
	return &transfermanager.UploadObjectOutput{}, nil
}

func (f *fakeTransferClient) DownloadObject(ctx context.Context, in *transfermanager.DownloadObjectInput, _ ...func(*transfermanager.Options)) (*transfermanager.DownloadObjectOutput, error) {
	if f.download != nil {
		return f.download(ctx, in)
	}
	return &transfermanager.DownloadObjectOutput{}, nil
}

func newTestAWSTools(client s3API, transfer transferAPI, workers, buffer int) *AWSTools {
	params, err := newAWSToolsParams(WithAmountWorkersRLS(workers), WithBufferLimit(buffer))
	if err != nil {
		panic(err)
	}
	return newAWSToolsWithClients(params, client, transfer)
}

func TestReadFileStreamProcessesAllLines(t *testing.T) {
	t.Parallel()
	client := &fakeS3Client{getObject: func(context.Context, *s3.GetObjectInput) (*s3.GetObjectOutput, error) {
		return &s3.GetObjectOutput{Body: io.NopCloser(strings.NewReader("one\ntwo\nthree"))}, nil
	}}
	tools := newTestAWSTools(client, &fakeTransferClient{}, 3, 1)

	var mu sync.Mutex
	var lines []string
	for err := range tools.ReadFileStreamFromS3("bucket", "key", func(line string) error {
		mu.Lock()
		defer mu.Unlock()
		lines = append(lines, line)
		return nil
	}) {
		t.Fatalf("unexpected stream error: %v", err)
	}

	if tools.GetLines("key") != 3 {
		t.Fatalf("expected 3 processed lines, got %d", tools.GetLines("key"))
	}
	if len(lines) != 3 {
		t.Fatalf("expected callback to receive 3 lines, got %d", len(lines))
	}
}

func TestReadFileStreamReturnsCallbackErrorWithoutDeadlock(t *testing.T) {
	t.Parallel()
	client := &fakeS3Client{getObject: func(context.Context, *s3.GetObjectInput) (*s3.GetObjectOutput, error) {
		return &s3.GetObjectOutput{Body: io.NopCloser(strings.NewReader(strings.Repeat("line\n", 1000)))}, nil
	}}
	tools := newTestAWSTools(client, &fakeTransferClient{}, 1, 1)
	wantErr := errors.New("callback failed")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	select {
	case err := <-tools.ReadFileStreamFromS3WithContext(ctx, "bucket", "key", func(string) error { return wantErr }):
		if !errors.Is(err, wantErr) {
			t.Fatalf("expected callback error, got %v", err)
		}
	case <-ctx.Done():
		t.Fatal("stream deadlocked after callback error")
	}
}

func TestReadFileStreamRejectsNilCallback(t *testing.T) {
	t.Parallel()
	tools := newTestAWSTools(&fakeS3Client{}, &fakeTransferClient{}, 1, 1)
	err := <-tools.ReadFileStreamFromS3("bucket", "key", nil)
	if err == nil || !strings.Contains(err.Error(), "callback") {
		t.Fatalf("expected callback validation error, got %v", err)
	}
}

func TestListFilesInBucketUsesAllPages(t *testing.T) {
	t.Parallel()
	client := &fakeS3Client{listObjects: func(_ context.Context, in *s3.ListObjectsV2Input) (*s3.ListObjectsV2Output, error) {
		if in.ContinuationToken == nil {
			return &s3.ListObjectsV2Output{
				Contents:              []types.Object{{Key: aws.String("first")}},
				IsTruncated:           aws.Bool(true),
				NextContinuationToken: aws.String("next"),
			}, nil
		}
		return &s3.ListObjectsV2Output{Contents: []types.Object{{Key: aws.String("second")}}}, nil
	}}
	tools := newTestAWSTools(client, &fakeTransferClient{}, 1, 1)

	objects, err := tools.ListFilesInBucket("bucket")
	if err != nil {
		t.Fatalf("list files: %v", err)
	}
	if len(objects) != 2 || aws.ToString(objects[0].Key) != "first" || aws.ToString(objects[1].Key) != "second" {
		t.Fatalf("unexpected objects: %#v", objects)
	}
}

func TestCopyFileEscapesSourceAndWrapsError(t *testing.T) {
	t.Parallel()
	wantErr := errors.New("copy failed")
	var source string
	client := &fakeS3Client{copyObject: func(_ context.Context, in *s3.CopyObjectInput) (*s3.CopyObjectOutput, error) {
		source = aws.ToString(in.CopySource)
		return nil, wantErr
	}}
	tools := newTestAWSTools(client, &fakeTransferClient{}, 1, 1)

	err := tools.CopyFileInS3("my bucket", "folder/a b.txt", "destination")
	if !errors.Is(err, wantErr) {
		t.Fatalf("expected wrapped copy error, got %v", err)
	}
	if source != "my%20bucket%2Ffolder%2Fa%20b.txt" {
		t.Fatalf("unexpected escaped CopySource: %q", source)
	}
}

func TestDownloadIsAtomic(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	destination := filepath.Join(dir, "download.txt")
	if err := os.WriteFile(destination, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	wantErr := errors.New("network failed")
	transfer := &fakeTransferClient{download: func(_ context.Context, in *transfermanager.DownloadObjectInput) (*transfermanager.DownloadObjectOutput, error) {
		_, _ = in.WriterAt.WriteAt([]byte("partial"), 0)
		return nil, wantErr
	}}
	tools := newTestAWSTools(&fakeS3Client{}, transfer, 1, 1)

	err := tools.DownloadFileFromS3("bucket", "key", destination)
	if !errors.Is(err, wantErr) {
		t.Fatalf("expected wrapped download error, got %v", err)
	}
	content, err := os.ReadFile(destination)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "original" {
		t.Fatalf("destination was replaced after failed download: %q", content)
	}
}

func TestUploadUsesTransferManagerAndOptions(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "upload.txt")
	if err := os.WriteFile(path, []byte("content"), 0o600); err != nil {
		t.Fatal(err)
	}
	transfer := &fakeTransferClient{upload: func(_ context.Context, in *transfermanager.UploadObjectInput) (*transfermanager.UploadObjectOutput, error) {
		data, err := io.ReadAll(in.Body)
		if err != nil {
			return nil, err
		}
		if string(data) != "content" || aws.ToString(in.ContentType) != "text/plain" || in.Metadata["source"] != "test" {
			t.Fatalf("unexpected upload input: %#v, content=%q", in, data)
		}
		return &transfermanager.UploadObjectOutput{}, nil
	}}
	tools := newTestAWSTools(&fakeS3Client{}, transfer, 1, 1)

	if err := tools.UploadFileToS3WithOptions("bucket", "key", path,
		WithUploadContentType("text/plain"),
		WithUploadMetadata(map[string]string{"source": "test"}),
	); err != nil {
		t.Fatalf("upload: %v", err)
	}
}

func TestUploadFallsBackForUnsupportedTransferManagerFields(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "upload.txt")
	if err := os.WriteFile(path, []byte("content"), 0o600); err != nil {
		t.Fatal(err)
	}
	called := false
	client := &fakeS3Client{putObject: func(_ context.Context, in *s3.PutObjectInput) (*s3.PutObjectOutput, error) {
		called = true
		if aws.ToString(in.ContentMD5) != "checksum" {
			t.Fatalf("custom PutObject option was not preserved: %#v", in)
		}
		return &s3.PutObjectOutput{}, nil
	}}
	tools := newTestAWSTools(client, &fakeTransferClient{}, 1, 1)

	err := tools.UploadFileToS3WithOptions("bucket", "key", path, func(in *s3.PutObjectInput) {
		in.ContentMD5 = aws.String("checksum")
	})
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	if !called {
		t.Fatal("expected direct PutObject fallback")
	}
}
