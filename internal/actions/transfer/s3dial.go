package transfer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"

	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/httpx"
)

// s3DefaultRegion is the region of a storage other than AWS when the connection names none.
const s3DefaultRegion = "us-east-1"

func dialS3Conn(ctx context.Context, c connection.Resolved) (*session, error) {
	var cfg connections.S3
	if err := connections.Builtin().Decode(c, &cfg); err != nil {
		return nil, err
	}
	return dialS3(ctx, cfg)
}

// s3Target is the checked address of an s3 connection.
type s3Target struct {
	endpoint *url.URL // nil: AWS
	region   string
	bucket   string
	host     string // of the storage, for messages
	addr     string // the host and the bucket, for messages
}

// s3Config checks the fields of an s3 connection without connecting.
func s3Config(cfg connections.S3) (s3Target, error) {
	t := s3Target{region: strings.TrimSpace(cfg.Region), bucket: strings.TrimSpace(cfg.Bucket)}
	if t.bucket == "" || strings.ContainsAny(t.bucket, `/\ `) {
		return t, fmt.Errorf("bucket: %q is not the name of a bucket like example-archive", cfg.Bucket)
	}
	if strings.TrimSpace(cfg.AccessKey) == "" || cfg.SecretKey == "" {
		return t, errors.New("no sign-in: set accessKey and secretKey")
	}
	if e := strings.TrimSpace(cfg.Endpoint); e != "" {
		u, err := url.Parse(e)
		if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" {
			return t, fmt.Errorf("endpoint: %q is not an address like https://s3.example.com", e)
		}
		switch {
		case u.Scheme == "https":
		case u.Scheme != "http":
			return t, fmt.Errorf("endpoint: %q must start with https://", e)
		case !cfg.Insecure && !httpx.IsLoopback(u.Host):
			return t, fmt.Errorf("endpoint: %q sends the data unencrypted; use https:// or set insecure: true", e)
		}
		u.Path = ""
		t.endpoint = u
		t.host = u.Host
		if t.region == "" {
			t.region = s3DefaultRegion
		}
	} else {
		if t.region == "" {
			return t, errors.New("region: set the region of the bucket at AWS, e.g. eu-central-1")
		}
		t.host = "s3." + t.region + ".amazonaws.com"
	}
	t.addr = t.host + " (bucket " + t.bucket + ")"
	return t, nil
}

// s3Client returns a client of the storage: only the keys of the connection (no profiles,
// no AWS_* variables), checksums only where the storage requires them, redirects only to
// the same host.
func s3Client(cfg connections.S3, t s3Target, timeout time.Duration) *s3.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{Timeout: timeout}).DialContext
	transport.TLSHandshakeTimeout = timeout
	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 || req.URL.Host != via[0].URL.Host {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
	keys := aws.Credentials{AccessKeyID: strings.TrimSpace(cfg.AccessKey), SecretAccessKey: cfg.SecretKey, Source: "connection"}
	o := s3.Options{
		Region:                     t.region,
		Credentials:                aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) { return keys, nil }),
		UsePathStyle:               cfg.PathStyle,
		HTTPClient:                 client,
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	}
	if t.endpoint != nil {
		o.BaseEndpoint = aws.String(t.endpoint.String())
	}
	return s3.New(o)
}

// dialS3 checks the fields and lists at most one object of the bucket within timeout, so
// that wrong keys fail at once.
func dialS3(ctx context.Context, cfg connections.S3) (*session, error) {
	timeout, err := connectTimeout(cfg.Timeout)
	if err != nil {
		return nil, err
	}
	t, err := s3Config(cfg)
	if err != nil {
		return nil, err
	}
	f := &s3FS{c: s3Client(cfg, t, timeout), bucket: t.bucket}
	f.ctx, f.cancel = context.WithCancel(context.WithoutCancel(ctx))
	dctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	stop := context.AfterFunc(dctx, f.cancel)
	_, err = f.c.ListObjectsV2(f.ctx, &s3.ListObjectsV2Input{Bucket: aws.String(f.bucket), MaxKeys: aws.Int32(1)})
	if !stop() {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%s did not answer within %s", t.addr, timeout)
	}
	if err != nil {
		f.cancel()
		return nil, s3DialError(s3Err(err), t, cfg)
	}
	return &session{addr: t.addr, user: strings.TrimSpace(cfg.AccessKey), fs: f}, nil
}

// s3DialError names what went wrong when the bucket was first listed.
func s3DialError(err error, t s3Target, cfg connections.S3) error {
	e, ok := errors.AsType[*s3Error](err)
	switch {
	case ok && e.refused():
		return &signInError{fmt.Sprintf("%s refused the access key %s or its secret key: %s", t.host, strings.TrimSpace(cfg.AccessKey), e.msg)}
	case ok && e.code == "NoSuchBucket":
		return fmt.Errorf("there is no bucket %q at %s", t.bucket, t.host)
	case ok && e.status == http.StatusForbidden:
		return fmt.Errorf("the access key %s may not list the bucket %q: %s", strings.TrimSpace(cfg.AccessKey), t.bucket, e.msg)
	case ok && (e.code == "PermanentRedirect" || e.code == "AuthorizationHeaderMalformed"):
		return fmt.Errorf("the bucket %q is not in the region %s: %s", t.bucket, t.region, e.msg)
	}
	return fmt.Errorf("cannot list the bucket %q at %s: %w", t.bucket, t.host, err)
}

// s3Error is an error of the storage without the request and its headers.
type s3Error struct {
	msg    string
	code   string // e.g. NoSuchKey, AccessDenied
	status int    // HTTP status; 0 without an answer
	lost   bool   // no answer: the network or the storage failed
}

func (e *s3Error) Error() string { return e.msg }

// Is makes a missing object fs.ErrNotExist and a refused one fs.ErrPermission.
func (e *s3Error) Is(target error) bool {
	switch target {
	case fs.ErrNotExist:
		return e.status == http.StatusNotFound || e.code == "NoSuchKey" || e.code == "NotFound"
	case fs.ErrPermission:
		return e.status == http.StatusForbidden && !e.refused()
	}
	return false
}

// refused reports keys the storage does not accept.
func (e *s3Error) refused() bool {
	switch e.code {
	case "InvalidAccessKeyId", "SignatureDoesNotMatch", "InvalidToken", "InvalidSecurity":
		return true
	}
	return false
}

// s3Err turns an error of the SDK into an s3Error; other errors stay.
func s3Err(err error) error {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	e := &s3Error{}
	if re, ok := errors.AsType[*awshttp.ResponseError](err); ok {
		e.status = re.HTTPStatusCode()
	}
	if ae, ok := errors.AsType[smithy.APIError](err); ok {
		e.code, e.msg = ae.ErrorCode(), ae.ErrorMessage()
		if e.msg == "" {
			e.msg = e.code
		}
		if e.code != "" && e.msg != e.code {
			e.msg += " (" + e.code + ")"
		}
	}
	switch {
	case e.msg != "":
	case e.status != 0:
		e.msg = fmt.Sprintf("the storage answered with status %d", e.status)
	default:
		e.lost = true
		e.msg = plainNet(innermost(err)).Error()
	}
	if e.status >= 500 {
		e.lost = true
	}
	return e
}

// innermost returns the error below the wrappers of the SDK ("operation error S3: …").
func innermost(err error) error {
	if ne, ok := errors.AsType[net.Error](err); ok {
		return ne
	}
	if errors.Is(err, io.ErrUnexpectedEOF) {
		return io.ErrUnexpectedEOF
	}
	for {
		u := errors.Unwrap(err)
		if u == nil {
			return err
		}
		err = u
	}
}
