package desktop

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"

	"github.com/huagelong/devingPanel/internal/localstate"
)

var errS3Configuration = errors.New("invalid S3 configuration")
var s3BucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
var s3Region = regexp.MustCompile(`^[a-zA-Z0-9-]{1,64}$`)
var s3BackupName = regexp.MustCompile(`^devingpanel-[0-9]{8}T[0-9]{6}Z-[0-9a-f]{16}\.json$`)

type s3Backup struct {
	client         *s3.Client
	bucket, prefix string
}

func newS3Backup(config localstate.S3Settings, access, secret string, client *http.Client) (s3Backup, error) {
	endpoint, err := url.Parse(config.Endpoint)
	if err != nil || endpoint.Scheme != "https" || endpoint.Hostname() == "" || endpoint.User != nil ||
		endpoint.RawQuery != "" || endpoint.ForceQuery || endpoint.Fragment != "" || endpoint.Path != "" && endpoint.Path != "/" ||
		!s3BucketName.MatchString(config.Bucket) || strings.Contains(config.Bucket, "..") || !s3Region.MatchString(config.Region) ||
		len(config.Prefix) > 900 || strings.ContainsAny(config.Prefix, "\r\n\x00\\") || access == "" || secret == "" {
		return s3Backup{}, errS3Configuration
	}
	for _, segment := range strings.Split(config.Prefix, "/") {
		if segment == "." || segment == ".." {
			return s3Backup{}, errS3Configuration
		}
	}
	if client == nil {
		client = &http.Client{Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}}
	}
	prefix := strings.Trim(config.Prefix, "/")
	if prefix != "" {
		prefix += "/"
	}
	prefix += "devingpanel-"
	return s3Backup{
		client: s3.New(s3.Options{Region: config.Region, BaseEndpoint: aws.String(endpoint.String()), UsePathStyle: config.PathStyle,
			Credentials: credentials.NewStaticCredentialsProvider(access, secret, ""), HTTPClient: client,
			RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired, ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired}),
		bucket: config.Bucket, prefix: prefix,
	}, nil
}

func (b s3Backup) owns(key string) bool {
	return strings.HasPrefix(key, b.prefix) && s3BackupName.MatchString("devingpanel-"+strings.TrimPrefix(key, b.prefix))
}

func (b s3Backup) list(ctx context.Context) ([]types.Object, error) {
	pages := s3.NewListObjectsV2Paginator(b.client, &s3.ListObjectsV2Input{Bucket: &b.bucket, Prefix: &b.prefix}, func(o *s3.ListObjectsV2PaginatorOptions) { o.StopOnDuplicateToken = true })
	var objects []types.Object
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		for _, object := range page.Contents {
			if b.owns(aws.ToString(object.Key)) {
				objects = append(objects, object)
			}
		}
	}
	return objects, nil
}

func (b s3Backup) upload(ctx context.Context, data []byte) error {
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return err
	}
	key := b.prefix + time.Now().UTC().Format("20060102T150405Z") + "-" + hex.EncodeToString(suffix[:]) + ".json"
	_, err := b.client.PutObject(ctx, &s3.PutObjectInput{Bucket: &b.bucket, Key: &key, Body: bytes.NewReader(data),
		ContentType: aws.String("application/json"), IfNoneMatch: aws.String("*")})
	return err
}

func (b s3Backup) download(ctx context.Context, key string) ([]byte, error) {
	if !b.owns(key) {
		return nil, errS3Configuration
	}
	object, err := b.client.GetObject(ctx, &s3.GetObjectInput{Bucket: &b.bucket, Key: &key})
	if err != nil {
		return nil, err
	}
	defer object.Body.Close()
	data, err := io.ReadAll(io.LimitReader(object.Body, localstate.MaxBackupSize+1))
	if len(data) > localstate.MaxBackupSize {
		return nil, localstate.ErrBackupInvalid
	}
	return data, err
}

func (b s3Backup) delete(ctx context.Context, key string) error {
	if !b.owns(key) {
		return errS3Configuration
	}
	_, err := b.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &b.bucket, Key: &key})
	return err
}
