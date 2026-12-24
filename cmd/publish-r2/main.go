package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"

	"github.com/huagelong/devingPanel/internal/updater"
)

const (
	defaultKeepCount = 5
	maxManifestBytes = 1 << 20
)

var (
	semverPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?$`)
	bucketPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)

	requiredManifests = []string{
		"update-windows-amd64.json",
		"update-windows-arm64.json",
		"update-darwin-amd64.json",
		"update-darwin-arm64.json",
		"update-linux-amd64.json",
		"update-linux-arm64.json",
	}
)

type config struct {
	Dir            string
	Endpoint       string
	Bucket         string
	AccessKeyID    string
	SecretKey      string
	Version        string
	KeepCount      int
	DownloadOrigin string
}

func main() {
	dir := flag.String("dir", "dist", "directory containing built release files")
	flag.Parse()

	keepCount := defaultKeepCount
	if raw := strings.TrimSpace(os.Getenv("RELEASE_KEEP_COUNT")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			fmt.Fprintf(os.Stderr, "invalid RELEASE_KEEP_COUNT %q: must be an integer >= 1\n", raw)
			os.Exit(1)
		}
		keepCount = n
	}

	cfg := config{
		Dir:            *dir,
		Endpoint:       strings.TrimSpace(os.Getenv("RELEASE_R2_ENDPOINT")),
		Bucket:         strings.TrimSpace(os.Getenv("RELEASE_R2_BUCKET")),
		AccessKeyID:    strings.TrimSpace(os.Getenv("RELEASE_R2_ACCESS_KEY_ID")),
		SecretKey:      strings.TrimSpace(os.Getenv("RELEASE_R2_SECRET_ACCESS_KEY")),
		Version:        strings.TrimPrefix(strings.TrimSpace(os.Getenv("RELEASE_VERSION")), "v"),
		KeepCount:      keepCount,
		DownloadOrigin: strings.TrimRight(strings.TrimSpace(os.Getenv("RELEASE_DOWNLOAD_ORIGIN")), "/"),
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	if err := publish(ctx, cfg, nil); err != nil {
		fmt.Fprintf(os.Stderr, "publish-r2 failed: %v\n", err)
		os.Exit(1)
	}
}

func validateConfig(cfg config) error {
	if cfg.Dir == "" {
		return errors.New("dir is required")
	}
	if err := validateOrigin(cfg.Endpoint, "RELEASE_R2_ENDPOINT"); err != nil {
		return err
	}
	if cfg.DownloadOrigin != "" {
		if err := validateOrigin(cfg.DownloadOrigin, "RELEASE_DOWNLOAD_ORIGIN"); err != nil {
			return err
		}
	}
	if !bucketPattern.MatchString(cfg.Bucket) || strings.Contains(cfg.Bucket, "..") {
		return fmt.Errorf("invalid RELEASE_R2_BUCKET: %q", cfg.Bucket)
	}
	if cfg.AccessKeyID == "" || cfg.SecretKey == "" {
		return errors.New("RELEASE_R2_ACCESS_KEY_ID and RELEASE_R2_SECRET_ACCESS_KEY are required")
	}
	if !semverPattern.MatchString(cfg.Version) {
		return fmt.Errorf("invalid RELEASE_VERSION: %q", cfg.Version)
	}
	if cfg.KeepCount < 1 {
		return fmt.Errorf("invalid keep count: %d", cfg.KeepCount)
	}
	return nil
}

func validateOrigin(raw, name string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("invalid %s: %q", name, raw)
	}
	if u.Scheme == "https" {
		return nil
	}
	if u.Scheme == "http" {
		host := u.Hostname()
		if strings.EqualFold(host, "localhost") {
			return nil
		}
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			return nil
		}
	}
	return fmt.Errorf("%s must use HTTPS: %q", name, raw)
}

func newS3Client(cfg config, httpClient *http.Client) *s3.Client {
	if httpClient == nil {
		httpClient = &http.Client{
			Timeout: 5 * time.Minute,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	return s3.New(s3.Options{
		Region:                     "auto",
		BaseEndpoint:               aws.String(cfg.Endpoint),
		UsePathStyle:               true,
		Credentials:                credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.SecretKey, ""),
		HTTPClient:                 httpClient,
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	})
}

func publish(ctx context.Context, cfg config, httpClient *http.Client) error {
	if err := validateConfig(cfg); err != nil {
		return err
	}
	versionedFiles, manifests, err := collectFiles(cfg.Dir, cfg.Version)
	if err != nil {
		return err
	}
	client := newS3Client(cfg, httpClient)
	currentTag := "v" + cfg.Version

	// Upload immutable versioned assets first so latest manifests never reference missing files.
	for _, path := range versionedFiles {
		key := "releases/" + currentTag + "/" + filepath.Base(path)
		if err := uploadImmutable(ctx, client, cfg.Bucket, key, path); err != nil {
			return fmt.Errorf("upload %s: %w", key, err)
		}
		fmt.Printf("Verified immutable asset %s\n", key)
	}

	for _, path := range manifests {
		key := "latest/" + filepath.Base(path)
		if err := uploadManifest(ctx, client, cfg.Bucket, key, path, cfg.Version); err != nil {
			return fmt.Errorf("upload %s: %w", key, err)
		}
		fmt.Printf("Updated manifest %s\n", key)
	}

	removed, err := pruneReleases(ctx, client, cfg.Bucket, currentTag, cfg.KeepCount)
	if err != nil {
		return fmt.Errorf("prune old releases: %w", err)
	}
	for _, tag := range removed {
		fmt.Printf("Pruned retired release %s\n", tag)
	}
	if cfg.DownloadOrigin != "" {
		fmt.Printf("Published %s to %s/releases/%s/\n", currentTag, cfg.DownloadOrigin, currentTag)
	}
	return nil
}

func collectFiles(dir, version string) (versioned []string, manifests []string, err error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	manifestSet := map[string]string{}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		full := filepath.Join(dir, name)
		info, err := entry.Info()
		if err != nil {
			return nil, nil, err
		}
		if info.Size() <= 0 {
			return nil, nil, fmt.Errorf("empty release file: %s", name)
		}
		if strings.HasPrefix(name, "update-") && strings.HasSuffix(name, ".json") {
			if err := verifyManifestVersion(full, version); err != nil {
				return nil, nil, err
			}
			manifestSet[name] = full
			manifests = append(manifests, full)
			continue
		}
		versioned = append(versioned, full)
	}
	for _, req := range requiredManifests {
		if _, ok := manifestSet[req]; !ok {
			return nil, nil, fmt.Errorf("missing required manifest: %s", req)
		}
	}
	sort.Strings(versioned)
	sort.Strings(manifests)
	return versioned, manifests, nil
}

func verifyManifestVersion(path, expected string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var m struct {
		Version string `json:"version"`
		URL     string `json:"url"`
		Sig     string `json:"signature"`
	}
	if err := json.NewDecoder(io.LimitReader(f, maxManifestBytes)).Decode(&m); err != nil {
		return fmt.Errorf("parse manifest %s: %w", filepath.Base(path), err)
	}
	if m.Version != expected {
		return fmt.Errorf("manifest %s version %q does not match %q", filepath.Base(path), m.Version, expected)
	}
	if m.URL == "" || m.Sig == "" {
		return fmt.Errorf("manifest %s is incomplete", filepath.Base(path))
	}
	return nil
}

func sha256File(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func isNotFound(err error) bool {
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.ErrorCode() {
		case "NotFound", "NoSuchKey", "404":
			return true
		}
	}
	var notFound *types.NotFound
	return errors.As(err, &notFound)
}

func uploadImmutable(ctx context.Context, client *s3.Client, bucket, key, path string) error {
	digest, size, err := sha256File(path)
	if err != nil {
		return err
	}
	head, err := client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: &bucket, Key: &key})
	if err == nil {
		if aws.ToInt64(head.ContentLength) != size || head.Metadata["sha256"] != digest {
			return fmt.Errorf("refusing to overwrite existing immutable object %s with different content", key)
		}
		return verifyHeadStorageClass(head, key)
	}
	if !isNotFound(err) {
		return err
	}

	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	name := filepath.Base(path)
	contentType := detectContentType(name)
	input := &s3.PutObjectInput{
		Bucket:       &bucket,
		Key:          &key,
		Body:         f,
		StorageClass: types.StorageClassStandard,
		CacheControl: aws.String("public, max-age=31536000, immutable"),
		ContentType:  aws.String(contentType),
		Metadata:     map[string]string{"sha256": digest},
	}
	if !strings.HasPrefix(contentType, "text/") && !strings.HasPrefix(contentType, "application/json") {
		input.ContentDisposition = aws.String(fmt.Sprintf(`attachment; filename="%s"`, name))
	}
	if _, err := client.PutObject(ctx, input); err != nil {
		return err
	}
	head, err = client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: &bucket, Key: &key})
	if err != nil {
		return err
	}
	if aws.ToInt64(head.ContentLength) != size || head.Metadata["sha256"] != digest {
		return fmt.Errorf("verification failed after uploading %s", key)
	}
	return verifyHeadStorageClass(head, key)
}

func uploadManifest(ctx context.Context, client *s3.Client, bucket, key, path, version string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	size := int64(len(data))

	_, err = client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:       &bucket,
		Key:          &key,
		Body:         bytes.NewReader(data),
		StorageClass: types.StorageClassStandard,
		CacheControl: aws.String("no-cache"),
		ContentType:  aws.String("application/json; charset=utf-8"),
		Metadata:     map[string]string{"sha256": digest, "version": version},
	})
	if err != nil {
		return err
	}
	head, err := client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: &bucket, Key: &key})
	if err != nil {
		return err
	}
	if aws.ToInt64(head.ContentLength) != size || head.Metadata["sha256"] != digest {
		return fmt.Errorf("verification failed after uploading %s", key)
	}
	return verifyHeadStorageClass(head, key)
}

func verifyHeadStorageClass(head *s3.HeadObjectOutput, key string) error {
	if head.StorageClass != "" && head.StorageClass != types.StorageClassStandard {
		return fmt.Errorf("object %s uses unexpected storage class %s", key, head.StorageClass)
	}
	return nil
}

func detectContentType(name string) string {
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, ".json"):
		return "application/json; charset=utf-8"
	case strings.HasSuffix(lower, ".txt"):
		return "text/plain; charset=utf-8"
	case strings.HasSuffix(lower, ".zip"):
		return "application/zip"
	case strings.HasSuffix(lower, ".tar.gz"):
		return "application/gzip"
	case strings.HasSuffix(lower, ".dmg"):
		return "application/x-apple-diskimage"
	case strings.HasSuffix(lower, ".deb"):
		return "application/vnd.debian.binary-package"
	case strings.HasSuffix(lower, ".rpm"):
		return "application/x-rpm"
	case strings.HasSuffix(lower, ".exe"):
		return "application/vnd.microsoft.portable-executable"
	default:
		return "application/octet-stream"
	}
}

func pruneReleases(ctx context.Context, client *s3.Client, bucket, currentTag string, keepCount int) ([]string, error) {
	var tags []string
	seen := map[string]bool{}
	paginator := s3.NewListObjectsV2Paginator(client, &s3.ListObjectsV2Input{
		Bucket:    &bucket,
		Prefix:    aws.String("releases/"),
		Delimiter: aws.String("/"),
	})
	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		for _, p := range page.CommonPrefixes {
			tag := strings.TrimSuffix(strings.TrimPrefix(aws.ToString(p.Prefix), "releases/"), "/")
			if tag == "" || seen[tag] || !semverPattern.MatchString(strings.TrimPrefix(tag, "v")) {
				continue
			}
			seen[tag] = true
			tags = append(tags, tag)
		}
	}

	sort.Slice(tags, func(i, j int) bool {
		return updater.CompareVersions(tags[i], tags[j]) > 0
	})

	keep := map[string]bool{currentTag: true}
	for _, tag := range tags {
		if len(keep) >= keepCount {
			break
		}
		keep[tag] = true
	}

	var removed []string
	for _, tag := range tags {
		if keep[tag] {
			continue
		}
		prefix := "releases/" + tag + "/"
		objPager := s3.NewListObjectsV2Paginator(client, &s3.ListObjectsV2Input{
			Bucket: &bucket,
			Prefix: &prefix,
		})
		for objPager.HasMorePages() {
			page, err := objPager.NextPage(ctx)
			if err != nil {
				return removed, err
			}
			if len(page.Contents) == 0 {
				continue
			}
			objects := make([]types.ObjectIdentifier, 0, len(page.Contents))
			for _, obj := range page.Contents {
				objects = append(objects, types.ObjectIdentifier{Key: obj.Key})
			}
			out, err := client.DeleteObjects(ctx, &s3.DeleteObjectsInput{
				Bucket: &bucket,
				Delete: &types.Delete{Objects: objects, Quiet: aws.Bool(true)},
			})
			if err != nil {
				return removed, err
			}
			if len(out.Errors) > 0 {
				return removed, fmt.Errorf("failed deleting %d objects under %s", len(out.Errors), prefix)
			}
		}
		removed = append(removed, tag)
	}
	return removed, nil
}
