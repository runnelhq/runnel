package transfer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

const (
	// s3Page is the number of keys per page when a folder is listed.
	s3Page = 1000
	// s3MaxPages limits the pages of one folder (100,000 entries).
	s3MaxPages = 100
)

// s3FS is a bucket at AWS or an S3-compatible storage (connection s3, S87). Paths are keys
// relative to the bucket; folders are prefixes of the keys ending in /, and an empty object
// <folder>/ keeps an empty folder visible. Each call is a request of its own; Close cancels
// those still running.
type s3FS struct {
	c      *s3.Client
	bucket string
	ctx    context.Context
	cancel context.CancelFunc
}

// s3Key turns a POSIX path of the actions into a key: "" is the top of the bucket.
func s3Key(p string) string {
	return strings.TrimLeft(path.Clean("/"+p), "/")
}

// s3Prefix is the prefix of the keys in a folder: "" for the top, else "dir/".
func s3Prefix(dir string) string {
	if k := s3Key(dir); k != "" {
		return k + "/"
	}
	return ""
}

// s3Info is an object or a folder.
type s3Info struct {
	name string
	size int64
	mod  time.Time
	dir  bool
}

func (i s3Info) Name() string { return i.name }
func (i s3Info) Size() int64  { return i.size }
func (i s3Info) Mode() fs.FileMode {
	if i.dir {
		return fs.ModeDir | 0o755
	}
	return 0o644
}
func (i s3Info) ModTime() time.Time { return i.mod }
func (i s3Info) IsDir() bool        { return i.dir }
func (i s3Info) Sys() any           { return nil }

// Stat reads an object; without one, a folder is there when a key starts with its prefix.
func (f *s3FS) Stat(p string) (fs.FileInfo, error) {
	key := s3Key(p)
	if key == "" {
		return s3Info{name: "/", dir: true}, nil
	}
	head, err := f.c.HeadObject(f.ctx, &s3.HeadObjectInput{Bucket: &f.bucket, Key: &key})
	if err == nil {
		return s3Info{name: path.Base(key), size: aws.ToInt64(head.ContentLength), mod: aws.ToTime(head.LastModified)}, nil
	}
	if err = s3Err(err); !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	list, err := f.c.ListObjectsV2(f.ctx, &s3.ListObjectsV2Input{Bucket: &f.bucket, Prefix: aws.String(key + "/"), MaxKeys: aws.Int32(1)})
	if err != nil {
		return nil, s3Err(err)
	}
	if len(list.Contents) == 0 && len(list.CommonPrefixes) == 0 {
		return nil, fs.ErrNotExist
	}
	return s3Info{name: path.Base(key), dir: true}, nil
}

// Lstat is Stat: a bucket has no links.
func (f *s3FS) Lstat(p string) (fs.FileInfo, error) { return f.Stat(p) }

// ReadDir lists the objects and folders directly in a folder. Keys that are no safe name
// below it (empty parts as in a//b) are left out; the actions could not reach them.
func (f *s3FS) ReadDir(dir string) ([]fs.FileInfo, error) {
	prefix := s3Prefix(dir)
	in := &s3.ListObjectsV2Input{Bucket: &f.bucket, Prefix: &prefix, Delimiter: aws.String("/"), MaxKeys: aws.Int32(s3Page)}
	var out []fs.FileInfo
	for range s3MaxPages {
		page, err := f.c.ListObjectsV2(f.ctx, in)
		if err != nil {
			return nil, s3Err(err)
		}
		for _, cp := range page.CommonPrefixes {
			if name := strings.TrimSuffix(strings.TrimPrefix(aws.ToString(cp.Prefix), prefix), "/"); name != "" && !strings.Contains(name, "/") {
				out = append(out, s3Info{name: name, dir: true})
			}
		}
		for _, o := range page.Contents {
			if name := strings.TrimPrefix(aws.ToString(o.Key), prefix); name != "" && !strings.Contains(name, "/") {
				out = append(out, s3Info{name: name, size: aws.ToInt64(o.Size), mod: aws.ToTime(o.LastModified)})
			}
		}
		if !aws.ToBool(page.IsTruncated) {
			return out, nil
		}
		in.ContinuationToken = page.NextContinuationToken
	}
	return nil, fmt.Errorf("the folder has more than %d entries", s3Page*s3MaxPages)
}

// MkdirAll does nothing: a folder is there with what is in it, so writing needs none.
// transfer.mkdir creates an empty folder with MakeDir.
func (f *s3FS) MkdirAll(string) error { return nil }

// MakeDir creates the empty object <folder>/, which keeps an empty folder visible.
func (f *s3FS) MakeDir(dir string) error {
	prefix := s3Prefix(dir)
	if prefix == "" {
		return nil
	}
	_, err := f.c.PutObject(f.ctx, &s3.PutObjectInput{Bucket: &f.bucket, Key: &prefix, Body: strings.NewReader(""), ContentLength: aws.Int64(0)})
	return s3Err(err)
}

// Remove deletes an object.
func (f *s3FS) Remove(p string) error {
	key := s3Key(p)
	if key == "" {
		return errors.New("cannot delete the top of the bucket")
	}
	_, err := f.c.DeleteObject(f.ctx, &s3.DeleteObjectInput{Bucket: &f.bucket, Key: &key})
	return s3Err(err)
}

// RemoveDir deletes the empty object of a folder, if any; the folder goes with its last
// object.
func (f *s3FS) RemoveDir(p string) error {
	prefix := s3Prefix(p)
	if prefix == "" {
		return errors.New("cannot delete the top of the bucket")
	}
	_, err := f.c.DeleteObject(f.ctx, &s3.DeleteObjectInput{Bucket: &f.bucket, Key: &prefix})
	return s3Err(err)
}

// Create uploads a new object; an existing one is an error.
func (f *s3FS) Create(p string, r io.Reader) error {
	return f.Put(p, r, -1, time.Time{}, false)
}

// Retrieve downloads an object into w.
func (f *s3FS) Retrieve(p string, w io.Writer) error {
	key := s3Key(p)
	out, err := f.c.GetObject(f.ctx, &s3.GetObjectInput{Bucket: &f.bucket, Key: &key})
	if err != nil {
		return s3Err(err)
	}
	defer func() { _ = out.Body.Close() }()
	if _, err := io.Copy(w, out.Body); err != nil {
		if errors.Is(err, errTooLarge) || f.ctx.Err() != nil {
			return err
		}
		return &s3Error{msg: plainNet(innermost(err)).Error(), lost: true}
	}
	return nil
}

// Chtimes does nothing: the modification time of an object is when it was written.
func (f *s3FS) Chtimes(string, time.Time) {}

func (f *s3FS) Getwd() (string, error) { return "/", nil }

// Lost reports errors after which a new session may help: no answer, or the storage failed.
func (f *s3FS) Lost(err error) bool {
	e, ok := errors.AsType[*s3Error](err)
	return ok && e.lost
}

func (f *s3FS) Close() { f.cancel() }
