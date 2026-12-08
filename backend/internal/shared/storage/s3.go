package storage

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

const (
	publicMediaCacheControl = "public, max-age=31536000, immutable"
	privateDocsCacheControl = "private, no-store"
)

var (
	_ StorageProvider        = (*S3Storage)(nil)
	_ PresignedStorage       = (*S3Storage)(nil)
	_ InlinePresignedStorage = (*S3Storage)(nil)
)

// S3Config holds connection settings for Neon Object Storage or any S3-compatible endpoint.
type S3Config struct {
	Endpoint            string
	PublicURL           string
	Region              string
	AccessKeyID         string
	SecretAccessKey     string
	PublicBucket        string
	PrivateBucket       string
	UsePathStyle        bool
	DefaultPresignedTTL time.Duration
}

// S3Storage implements PresignedStorage using AWS SDK v2 S3 against Neon or S3-compatible endpoints.
type S3Storage struct {
	client                   *s3.Client
	presigner                *s3.PresignClient
	publicURL                string
	publicBucket             string
	privateBucket            string
	includeBucketInPublicURL bool
	defaultPresignedTTL      time.Duration
}

// NewS3Storage validates cfg and initializes an S3-compatible storage client.
func NewS3Storage(ctx context.Context, cfg S3Config) (*S3Storage, error) {
	endpoint := strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	accessKey := strings.TrimSpace(cfg.AccessKeyID)
	secretKey := strings.TrimSpace(cfg.SecretAccessKey)
	publicBucket := strings.TrimSpace(cfg.PublicBucket)
	privateBucket := strings.TrimSpace(cfg.PrivateBucket)

	if endpoint == "" || accessKey == "" || secretKey == "" || publicBucket == "" || privateBucket == "" {
		return nil, fmt.Errorf("%w: endpoint, credentials, public bucket, and private bucket are required", ErrInvalidConfig)
	}
	if !strings.HasPrefix(endpoint, "http://") && !strings.HasPrefix(endpoint, "https://") {
		endpoint = "https://" + endpoint
	}

	region := strings.TrimSpace(cfg.Region)
	if region == "" {
		region = "us-east-1"
	}

	rawPublicURL := strings.TrimRight(strings.TrimSpace(cfg.PublicURL), "/")
	publicURL := rawPublicURL
	if publicURL == "" {
		publicURL = endpoint
	} else if !strings.HasPrefix(publicURL, "http://") && !strings.HasPrefix(publicURL, "https://") {
		publicURL = "https://" + publicURL
	}
	sameAsEndpoint := strings.EqualFold(publicURL, endpoint)
	includeBucketInPublicURL := sameAsEndpoint && (rawPublicURL != "" || cfg.UsePathStyle)

	ttl := cfg.DefaultPresignedTTL
	if ttl <= 0 {
		ttl = DefaultDownloadTTL
	}

	awsCfg, err := awsconfig.LoadDefaultConfig(ctx,
		awsconfig.WithRegion(region),
		awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(accessKey, secretKey, "")),
		awsconfig.WithRequestChecksumCalculation(aws.RequestChecksumCalculationWhenRequired),
		awsconfig.WithResponseChecksumValidation(aws.ResponseChecksumValidationWhenRequired),
	)
	if err != nil {
		return nil, fmt.Errorf("%w: load aws config: %v", ErrInvalidConfig, err)
	}

	client := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(endpoint)
		o.UsePathStyle = cfg.UsePathStyle
	})

	return &S3Storage{
		client:                   client,
		presigner:                s3.NewPresignClient(client),
		publicURL:                publicURL,
		publicBucket:             publicBucket,
		privateBucket:            privateBucket,
		includeBucketInPublicURL: includeBucketInPublicURL,
		defaultPresignedTTL:      ttl,
	}, nil
}

// PublicBucket returns the configured public media bucket name.
func (s *S3Storage) PublicBucket() string {
	return s.publicBucket
}

// PrivateBucket returns the configured private documents bucket name.
func (s *S3Storage) PrivateBucket() string {
	return s.privateBucket
}

// BuildPublicURL builds the canonical public URL for an object stored in the public media bucket.
func (s *S3Storage) BuildPublicURL(key string) (string, error) {
	cleanKey, err := sanitizeKey(key)
	if err != nil {
		return "", err
	}
	return buildObjectPublicURL(s.publicURL, s.publicBucket, cleanKey, s.includeBucketInPublicURL), nil
}

// GeneratePresignedUploadURL creates a short-lived presigned PUT URL with MIME/size validation
// and a server-generated UUID object key (never trusting raw client filenames).
func (s *S3Storage) GeneratePresignedUploadURL(ctx context.Context, req PresignedUploadRequest) (*PresignedUploadResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	mimeType, ext, ttl, err := validateUploadRequest(req)
	if err != nil {
		return nil, err
	}

	objectKey, err := generateSafeObjectKey(req.Prefix, ext)
	if err != nil {
		return nil, err
	}

	bucket := s.privateBucket
	var pubURL string
	var cacheControl *string
	headers := map[string]string{
		"Content-Type": mimeType,
	}
	if req.Target == BucketTargetPublic {
		bucket = s.publicBucket
		pubURL = buildObjectPublicURL(s.publicURL, s.publicBucket, objectKey, s.includeBucketInPublicURL)
		cacheControl = aws.String(publicMediaCacheControl)
		headers["Cache-Control"] = publicMediaCacheControl
	}

	presigned, err := s.presigner.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(bucket),
		Key:           aws.String(objectKey),
		ContentType:   aws.String(mimeType),
		ContentLength: aws.Int64(req.ContentLength),
		CacheControl:  cacheControl,
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return nil, fmt.Errorf("storage: presign put %s/%s: %w", bucket, objectKey, err)
	}

	return &PresignedUploadResult{
		URL:       presigned.URL,
		Method:    http.MethodPut,
		Bucket:    bucket,
		ObjectKey: objectKey,
		PublicURL: pubURL,
		ExpiresAt: time.Now().UTC().Add(ttl),
		Headers:   headers,
	}, nil
}

// GeneratePresignedDownloadURL creates a time-limited GET URL strictly for the private documents bucket,
// enforcing a 1-5 minute TTL and Content-Disposition: attachment.
func (s *S3Storage) GeneratePresignedDownloadURL(ctx context.Context, key, downloadFilename string, ttl time.Duration) (string, error) {
	return s.presignPrivateGetURL(ctx, key, formatAttachmentDisposition(downloadFilename), ttl)
}

// GeneratePresignedInlineURL creates a time-limited GET URL strictly for the private documents bucket,
// enforcing a 1-5 minute TTL and Content-Disposition: inline.
func (s *S3Storage) GeneratePresignedInlineURL(ctx context.Context, key, filename string, ttl time.Duration) (string, error) {
	return s.presignPrivateGetURL(ctx, key, formatInlineDisposition(filename), ttl)
}

func (s *S3Storage) presignPrivateGetURL(ctx context.Context, key, disposition string, ttl time.Duration) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}

	cleanKey, err := sanitizeKey(key)
	if err != nil {
		return "", err
	}

	effectiveTTL, err := validateDownloadTTL(ttl)
	if err != nil {
		return "", err
	}

	presigned, err := s.presigner.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket:                     aws.String(s.privateBucket),
		Key:                        aws.String(cleanKey),
		ResponseContentDisposition: aws.String(disposition),
	}, s3.WithPresignExpires(effectiveTTL))
	if err != nil {
		return "", fmt.Errorf("storage: presign get %s/%s: %w", s.privateBucket, cleanKey, err)
	}

	return presigned.URL, nil
}

// UploadPublic uploads an object directly to the public media bucket and returns its public URL.
func (s *S3Storage) UploadPublic(ctx context.Context, key string, r io.Reader, size int64, contentType string) (string, error) {
	cleanKey, err := s.putObject(ctx, s.publicBucket, key, r, size, contentType)
	if err != nil {
		return "", err
	}
	return buildObjectPublicURL(s.publicURL, s.publicBucket, cleanKey, s.includeBucketInPublicURL), nil
}

// UploadPrivate uploads an object directly to the private documents bucket and returns its sanitized key.
func (s *S3Storage) UploadPrivate(ctx context.Context, key string, r io.Reader, size int64, contentType string) (string, error) {
	return s.putObject(ctx, s.privateBucket, key, r, size, contentType)
}

func (s *S3Storage) putObject(ctx context.Context, bucket, key string, r io.Reader, size int64, contentType string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if r == nil {
		return "", ErrNilReader
	}
	cleanKey, err := sanitizeKey(key)
	if err != nil {
		return "", err
	}
	ct := strings.TrimSpace(contentType)
	if ct == "" {
		ct = "application/octet-stream"
	}

	var cacheControl *string
	switch bucket {
	case s.publicBucket:
		cacheControl = aws.String(publicMediaCacheControl)
	case s.privateBucket:
		cacheControl = aws.String(privateDocsCacheControl)
	}

	input := &s3.PutObjectInput{
		Bucket:       aws.String(bucket),
		Key:          aws.String(cleanKey),
		Body:         r,
		ContentType:  aws.String(ct),
		CacheControl: cacheControl,
	}
	if size >= 0 {
		input.ContentLength = aws.Int64(size)
	}

	if _, err := s.client.PutObject(ctx, input); err != nil {
		return "", fmt.Errorf("storage: put object %s/%s: %w", bucket, cleanKey, err)
	}
	return cleanKey, nil
}

// PresignedGetURL satisfies StorageProvider using the private bucket and attachment disposition.
func (s *S3Storage) PresignedGetURL(ctx context.Context, key string, ttl time.Duration) (string, error) {
	effectiveTTL := ttl
	if effectiveTTL <= 0 {
		effectiveTTL = s.defaultPresignedTTL
	}
	if effectiveTTL < MinDownloadTTL {
		effectiveTTL = MinDownloadTTL
	}
	if effectiveTTL > MaxDownloadTTL {
		effectiveTTL = MaxDownloadTTL
	}
	return s.GeneratePresignedDownloadURL(ctx, key, "", effectiveTTL)
}

// Delete removes an object from the specified bucket.
func (s *S3Storage) Delete(ctx context.Context, bucket, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	cleanBucket := strings.TrimSpace(bucket)
	if cleanBucket == "" {
		return ErrInvalidBucket
	}
	cleanKey, err := sanitizeKey(key)
	if err != nil {
		return err
	}

	if _, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(cleanBucket),
		Key:    aws.String(cleanKey),
	}); err != nil {
		return fmt.Errorf("storage: delete object %s/%s: %w", cleanBucket, cleanKey, err)
	}
	return nil
}

// HealthCheck verifies both public and private buckets are reachable via HeadBucket.
func (s *S3Storage) HealthCheck(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	for _, bucket := range []string{s.publicBucket, s.privateBucket} {
		if _, err := s.client.HeadBucket(ctx, &s3.HeadBucketInput{
			Bucket: aws.String(bucket),
		}); err != nil {
			return fmt.Errorf("%w: head bucket %q: %v", ErrUnhealthy, bucket, err)
		}
	}
	return nil
}
