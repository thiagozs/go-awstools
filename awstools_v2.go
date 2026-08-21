package awstools

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sync"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager"
	transfertypes "github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// Callback processes one line read from an S3 object. When more than one worker
// is configured, Callback can be called concurrently and line order is not
// guaranteed.
type Callback func(line string) error

// CallBack is kept as an alias for backward compatibility.
// Deprecated: use Callback.
type CallBack = Callback

type s3API interface {
	PutObject(context.Context, *s3.PutObjectInput, ...func(*s3.Options)) (*s3.PutObjectOutput, error)
	GetObject(context.Context, *s3.GetObjectInput, ...func(*s3.Options)) (*s3.GetObjectOutput, error)
	ListObjectsV2(context.Context, *s3.ListObjectsV2Input, ...func(*s3.Options)) (*s3.ListObjectsV2Output, error)
	ListBuckets(context.Context, *s3.ListBucketsInput, ...func(*s3.Options)) (*s3.ListBucketsOutput, error)
	DeleteObject(context.Context, *s3.DeleteObjectInput, ...func(*s3.Options)) (*s3.DeleteObjectOutput, error)
	CopyObject(context.Context, *s3.CopyObjectInput, ...func(*s3.Options)) (*s3.CopyObjectOutput, error)
}

type transferAPI interface {
	UploadObject(context.Context, *transfermanager.UploadObjectInput, ...func(*transfermanager.Options)) (*transfermanager.UploadObjectOutput, error)
	DownloadObject(context.Context, *transfermanager.DownloadObjectInput, ...func(*transfermanager.Options)) (*transfermanager.DownloadObjectOutput, error)
}

type AWSTools struct {
	s3Client       s3API
	transferClient transferAPI
	queueWorkers   int
	bufferLimit    int

	mu    sync.RWMutex
	lines map[string]int64
}

// NewAWSTools creates an S3 helper using a background context while loading the
// AWS configuration.
func NewAWSTools(opts ...Options) (*AWSTools, error) {
	return NewAWSToolsWithContext(context.Background(), opts...)
}

// NewAWSToolsWithContext creates an S3 helper. When explicit credentials are
// omitted, the standard AWS SDK credential chain is preserved (environment,
// shared config, IAM roles, SSO, and other configured providers).
func NewAWSToolsWithContext(ctx context.Context, opts ...Options) (*AWSTools, error) {
	if ctx == nil {
		return nil, fmt.Errorf("context must not be nil")
	}

	params, err := newAWSToolsParams(opts...)
	if err != nil {
		return nil, err
	}

	configOptions := make([]func(*config.LoadOptions) error, 0, 2)
	if params.Region() != "" {
		configOptions = append(configOptions, config.WithRegion(params.Region()))
	}
	if params.AccessKeyID() != "" {
		configOptions = append(configOptions, config.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider(
				params.AccessKeyID(),
				params.SecretKey(),
				params.SessionToken(),
			),
		))
	}

	cfg, err := config.LoadDefaultConfig(ctx, configOptions...)
	if err != nil {
		return nil, fmt.Errorf("load AWS configuration: %w", err)
	}

	s3Options := make([]func(*s3.Options), 0, 1)
	if params.Endpoint() != "" {
		s3Options = append(s3Options, func(o *s3.Options) {
			o.BaseEndpoint = aws.String(params.Endpoint())
			o.UsePathStyle = true
		})
	}

	client := s3.NewFromConfig(cfg, s3Options...)
	return newAWSToolsWithClients(params, client, transfermanager.New(client)), nil
}

func newAWSToolsWithClients(params *AWSToolsParams, client s3API, transferClient transferAPI) *AWSTools {
	return &AWSTools{
		s3Client:       client,
		transferClient: transferClient,
		queueWorkers:   params.AmountWorkersRLS(),
		bufferLimit:    params.BufferLimit(),
		lines:          make(map[string]int64),
	}
}

func (a *AWSTools) IncLine(ref string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.lines[ref]++
}

func (a *AWSTools) GetLines(ref string) int64 {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.lines[ref]
}

func (a *AWSTools) ResetLines(ref string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.lines[ref] = 0
}

func (a *AWSTools) UploadFileToS3(bucket, fileName, filePath string) error {
	return a.UploadFileToS3WithOptions(bucket, fileName, filePath)
}

func (a *AWSTools) UploadFileToS3WithContext(ctx context.Context, bucket, fileName, filePath string) error {
	return a.UploadFileToS3WithContextAndOptions(ctx, bucket, fileName, filePath)
}

func (a *AWSTools) UploadFileToS3WithOptions(bucket, fileName, filePath string, opts ...UploadOption) error {
	return a.UploadFileToS3WithContextAndOptions(context.Background(), bucket, fileName, filePath, opts...)
}

func (a *AWSTools) UploadFileToS3WithContextAndOptions(ctx context.Context, bucket, fileName, filePath string, opts ...UploadOption) (err error) {
	if err := validateOperationInput(ctx, bucket, fileName); err != nil {
		return err
	}

	file, err := os.Open(filePath)
	if err != nil {
		return fmt.Errorf("open upload file %q: %w", filePath, err)
	}
	defer func() {
		if closeErr := file.Close(); err == nil && closeErr != nil {
			err = fmt.Errorf("close upload file %q: %w", filePath, closeErr)
		}
	}()

	input := &s3.PutObjectInput{Bucket: aws.String(bucket), Key: aws.String(fileName), Body: file}
	for _, opt := range opts {
		if opt != nil {
			opt(input)
		}
	}

	transferInput, supported := toTransferUploadInput(input)
	if !supported {
		if _, err := a.s3Client.PutObject(ctx, input); err != nil {
			return fmt.Errorf("upload %q to bucket %q: %w", fileName, bucket, err)
		}
		return nil
	}
	if _, err := a.transferClient.UploadObject(ctx, transferInput); err != nil {
		return fmt.Errorf("upload %q to bucket %q: %w", fileName, bucket, err)
	}
	return nil
}

func (a *AWSTools) DownloadFileFromS3(bucket, fileName, filePath string) error {
	return a.DownloadFileFromS3WithContext(context.Background(), bucket, fileName, filePath)
}

func (a *AWSTools) DownloadFileFromS3WithContext(ctx context.Context, bucket, fileName, filePath string) (err error) {
	if err := validateOperationInput(ctx, bucket, fileName); err != nil {
		return err
	}

	tempFile, err := os.CreateTemp(filepath.Dir(filePath), "."+filepath.Base(filePath)+"-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary download file for %q: %w", filePath, err)
	}
	tempName := tempFile.Name()
	closed := false
	defer func() {
		if !closed {
			if closeErr := tempFile.Close(); err == nil && closeErr != nil {
				err = fmt.Errorf("close temporary download file: %w", closeErr)
			}
		}
		if err != nil {
			_ = os.Remove(tempName)
		}
	}()

	_, err = a.transferClient.DownloadObject(ctx, &transfermanager.DownloadObjectInput{
		Bucket: aws.String(bucket), Key: aws.String(fileName), WriterAt: tempFile,
	})
	if err != nil {
		return fmt.Errorf("download %q from bucket %q: %w", fileName, bucket, err)
	}
	if err = tempFile.Sync(); err != nil {
		return fmt.Errorf("sync downloaded file: %w", err)
	}
	if err = tempFile.Close(); err != nil {
		return fmt.Errorf("close downloaded file: %w", err)
	}
	closed = true
	if err = os.Chmod(tempName, 0o644); err != nil {
		return fmt.Errorf("set downloaded file permissions: %w", err)
	}
	if err = os.Rename(tempName, filePath); err != nil {
		return fmt.Errorf("replace download destination %q: %w", filePath, err)
	}
	return nil
}

func (a *AWSTools) ListFilesInBucket(bucket string) ([]types.Object, error) {
	return a.ListFilesInBucketWithContext(context.Background(), bucket)
}

func (a *AWSTools) ListFilesInBucketWithContext(ctx context.Context, bucket string) ([]types.Object, error) {
	if err := validateBucketInput(ctx, bucket); err != nil {
		return nil, err
	}
	paginator := s3.NewListObjectsV2Paginator(a.s3Client, &s3.ListObjectsV2Input{Bucket: aws.String(bucket)})
	var objects []types.Object
	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("list objects in bucket %q: %w", bucket, err)
		}
		objects = append(objects, page.Contents...)
	}
	return objects, nil
}

func (a *AWSTools) ListBuckets() ([]types.Bucket, error) {
	return a.ListBucketsWithContext(context.Background())
}

func (a *AWSTools) ListBucketsWithContext(ctx context.Context) ([]types.Bucket, error) {
	if ctx == nil {
		return nil, fmt.Errorf("context must not be nil")
	}
	result, err := a.s3Client.ListBuckets(ctx, &s3.ListBucketsInput{})
	if err != nil {
		return nil, fmt.Errorf("list buckets: %w", err)
	}
	return result.Buckets, nil
}

func (a *AWSTools) DeleteFileInS3(bucket, fileName string) error {
	return a.DeleteFileInS3WithContext(context.Background(), bucket, fileName)
}

func (a *AWSTools) DeleteFileInS3WithContext(ctx context.Context, bucket, fileName string) error {
	if err := validateOperationInput(ctx, bucket, fileName); err != nil {
		return err
	}
	if _, err := a.s3Client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(fileName)}); err != nil {
		return fmt.Errorf("delete object %q from bucket %q: %w", fileName, bucket, err)
	}
	return nil
}

func (a *AWSTools) ReadFileStreamFromS3(bucket, fileName string, cb CallBack) chan error {
	return a.ReadFileStreamFromS3WithContext(context.Background(), bucket, fileName, cb)
}

func (a *AWSTools) ReadFileStreamFromS3WithContext(ctx context.Context, bucket, fileName string, cb CallBack) chan error {
	result := make(chan error, 1)
	go func() {
		defer close(result)
		if err := a.readFileStream(ctx, bucket, fileName, cb); err != nil {
			result <- err
		}
	}()
	return result
}

func (a *AWSTools) readFileStream(ctx context.Context, bucket, fileName string, cb Callback) (err error) {
	if err := validateOperationInput(ctx, bucket, fileName); err != nil {
		return err
	}
	if cb == nil {
		return fmt.Errorf("callback must not be nil")
	}

	workerCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	resp, err := a.s3Client.GetObject(workerCtx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(fileName)})
	if err != nil {
		return fmt.Errorf("get object %q from bucket %q: %w", fileName, bucket, err)
	}
	defer func() {
		if closeErr := resp.Body.Close(); err == nil && closeErr != nil {
			err = fmt.Errorf("close object %q response body: %w", fileName, closeErr)
		}
	}()

	lines := make(chan string, a.bufferLimit)
	firstError := make(chan error, 1)
	reportError := func(err error) {
		select {
		case firstError <- err:
			cancel()
		default:
		}
	}

	var workers sync.WaitGroup
	workers.Add(a.queueWorkers)
	for range a.queueWorkers {
		go func() {
			defer workers.Done()
			for {
				select {
				case <-workerCtx.Done():
					return
				case line, ok := <-lines:
					if !ok {
						return
					}
					if err := cb(line); err != nil {
						reportError(fmt.Errorf("process line from %q: %w", fileName, err))
						return
					}
					a.IncLine(fileName)
				}
			}
		}()
	}

	reader := bufio.NewReader(resp.Body)
readLoop:
	for {
		line, readErr := reader.ReadString('\n')
		if len(line) > 0 {
			select {
			case lines <- line:
			case <-workerCtx.Done():
				break readLoop
			}
		}
		switch {
		case errors.Is(readErr, io.EOF):
			break readLoop
		case readErr != nil:
			if workerCtx.Err() == nil {
				reportError(fmt.Errorf("read object %q: %w", fileName, readErr))
			}
			break readLoop
		}
	}

	close(lines)
	workers.Wait()
	select {
	case err := <-firstError:
		return err
	default:
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return nil
}

func (a *AWSTools) MoveFileInS3(bucket, source, dest string) error {
	return a.MoveFileInS3WithContext(context.Background(), bucket, source, dest)
}

func (a *AWSTools) MoveFileInS3WithContext(ctx context.Context, bucket, source, dest string) error {
	if err := a.CopyFileInS3WithContext(ctx, bucket, source, dest); err != nil {
		return err
	}
	if err := a.DeleteFileInS3WithContext(ctx, bucket, source); err != nil {
		return fmt.Errorf("move copied %q to %q but could not delete source: %w", source, dest, err)
	}
	return nil
}

func (a *AWSTools) CopyFileInS3(bucket, source, dest string) error {
	return a.CopyFileInS3WithContext(context.Background(), bucket, source, dest)
}

func (a *AWSTools) CopyFileInS3WithContext(ctx context.Context, bucket, source, dest string) error {
	if err := validateOperationInput(ctx, bucket, source); err != nil {
		return err
	}
	if dest == "" {
		return fmt.Errorf("destination key must not be empty")
	}
	copySource := url.PathEscape(bucket + "/" + source)
	if _, err := a.s3Client.CopyObject(ctx, &s3.CopyObjectInput{
		Bucket: aws.String(bucket), CopySource: aws.String(copySource), Key: aws.String(dest),
	}); err != nil {
		return fmt.Errorf("copy object %q from bucket %q to %q: %w", source, bucket, dest, err)
	}
	return nil
}

func validateBucketInput(ctx context.Context, bucket string) error {
	if ctx == nil {
		return fmt.Errorf("context must not be nil")
	}
	if bucket == "" {
		return fmt.Errorf("bucket must not be empty")
	}
	return nil
}

func validateOperationInput(ctx context.Context, bucket, key string) error {
	if err := validateBucketInput(ctx, bucket); err != nil {
		return err
	}
	if key == "" {
		return fmt.Errorf("object key must not be empty")
	}
	return nil
}

func toTransferUploadInput(input *s3.PutObjectInput) (*transfermanager.UploadObjectInput, bool) {
	if input.ChecksumMD5 != nil || input.ChecksumXXHASH128 != nil || input.ChecksumXXHASH3 != nil ||
		input.ChecksumXXHASH64 != nil || input.ContentMD5 != nil || input.WriteOffsetBytes != nil {
		return nil, false
	}
	return &transfermanager.UploadObjectInput{
		Bucket: input.Bucket, Key: input.Key, Body: input.Body, ACL: transfertypes.ObjectCannedACL(input.ACL),
		BucketKeyEnabled: input.BucketKeyEnabled, CacheControl: input.CacheControl,
		ChecksumAlgorithm: transfertypes.ChecksumAlgorithm(input.ChecksumAlgorithm), ChecksumCRC32: input.ChecksumCRC32,
		ChecksumCRC32C: input.ChecksumCRC32C, ChecksumCRC64NVME: input.ChecksumCRC64NVME,
		ChecksumSHA1: input.ChecksumSHA1, ChecksumSHA256: input.ChecksumSHA256,
		ChecksumSHA512: input.ChecksumSHA512, ContentLength: input.ContentLength,
		ContentDisposition: input.ContentDisposition, ContentEncoding: input.ContentEncoding,
		ContentLanguage: input.ContentLanguage, ContentType: input.ContentType,
		ExpectedBucketOwner: input.ExpectedBucketOwner, Expires: input.Expires,
		GrantFullControl: input.GrantFullControl, GrantRead: input.GrantRead,
		GrantReadACP: input.GrantReadACP, GrantWriteACP: input.GrantWriteACP,
		IfMatch: input.IfMatch, IfNoneMatch: input.IfNoneMatch, Metadata: input.Metadata,
		ObjectLockLegalHoldStatus: transfertypes.ObjectLockLegalHoldStatus(input.ObjectLockLegalHoldStatus),
		ObjectLockMode:            transfertypes.ObjectLockMode(input.ObjectLockMode),
		ObjectLockRetainUntilDate: input.ObjectLockRetainUntilDate,
		RequestPayer:              transfertypes.RequestPayer(input.RequestPayer),
		SSECustomerAlgorithm:      input.SSECustomerAlgorithm, SSECustomerKey: input.SSECustomerKey,
		SSECustomerKeyMD5: input.SSECustomerKeyMD5, SSEKMSEncryptionContext: input.SSEKMSEncryptionContext,
		SSEKMSKeyID: input.SSEKMSKeyId, ServerSideEncryption: transfertypes.ServerSideEncryption(input.ServerSideEncryption),
		StorageClass: transfertypes.StorageClass(input.StorageClass), Tagging: input.Tagging,
		WebsiteRedirectLocation: input.WebsiteRedirectLocation,
	}, true
}
