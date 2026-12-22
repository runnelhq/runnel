package transfer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// Variables for the tests, which use smaller sizes.
var (
	// s3Part is the size of a part when uploading in parts, and the largest object
	// uploaded with one request.
	s3Part int64 = 16 << 20
	// s3CopyPart is the largest object copied with one request (S3 allows 5 GiB) and the
	// size of a part when copying in parts.
	s3CopyPart int64 = 5 << 30
)

const (
	// s3MaxParts is the most parts of an upload S3 accepts.
	s3MaxParts = 10000
	// s3MaxMove is the most objects of a folder that a move copies.
	s3MaxMove = 10000
)

// Put uploads an object in one step: it is complete or not there at all (directFS). Up to
// s3Part with one request, larger ones in parts of s3Part, of which one at a time is in
// memory. size is that of the local file (-1: unknown); the modification time is when the
// object was written, so mod is not used.
func (f *s3FS) Put(p string, r io.Reader, size int64, _ time.Time, replace bool) error {
	key := s3Key(p)
	if key == "" {
		return errors.New("no name for the object")
	}
	if !replace {
		if err := f.absent(key); err != nil {
			return err
		}
	}
	if size > s3Part*s3MaxParts {
		return fmt.Errorf("the file is larger than %d GiB, the most Runnel uploads to S3", s3Part*s3MaxParts>>30)
	}
	first, err := io.ReadAll(io.LimitReader(r, s3Part+1))
	if err != nil {
		return err
	}
	if int64(len(first)) <= s3Part {
		_, err := f.c.PutObject(f.ctx, &s3.PutObjectInput{Bucket: &f.bucket, Key: &key, Body: bytes.NewReader(first), ContentLength: aws.Int64(int64(len(first)))})
		return s3Err(err)
	}
	return f.putParts(key, io.MultiReader(bytes.NewReader(first), r))
}

// absent reports an existing object as fs.ErrExist.
func (f *s3FS) absent(key string) error {
	_, err := f.c.HeadObject(f.ctx, &s3.HeadObjectInput{Bucket: &f.bucket, Key: &key})
	switch err = s3Err(err); {
	case err == nil:
		return fs.ErrExist
	case errors.Is(err, fs.ErrNotExist):
		return nil
	}
	return err
}

// putParts uploads in parts; the object appears when the upload is completed. A failed
// upload is aborted, so that no part stays (and costs) at the storage.
func (f *s3FS) putParts(key string, r io.Reader) error {
	up, err := f.c.CreateMultipartUpload(f.ctx, &s3.CreateMultipartUploadInput{Bucket: &f.bucket, Key: &key})
	if err != nil {
		return s3Err(err)
	}
	parts, err := f.sendParts(key, up.UploadId, r)
	if err == nil {
		_, err = f.c.CompleteMultipartUpload(f.ctx, &s3.CompleteMultipartUploadInput{
			Bucket: &f.bucket, Key: &key, UploadId: up.UploadId, MultipartUpload: &types.CompletedMultipartUpload{Parts: parts},
		})
		err = s3Err(err)
	}
	if err != nil {
		f.abort(key, up.UploadId)
	}
	return err
}

// sendParts sends r in parts of s3Part.
func (f *s3FS) sendParts(key string, id *string, r io.Reader) ([]types.CompletedPart, error) {
	buf := make([]byte, s3Part)
	var parts []types.CompletedPart
	for n := int32(1); ; n++ {
		size, err := io.ReadFull(r, buf)
		if size == 0 && (err == io.EOF || err == io.ErrUnexpectedEOF) {
			return parts, nil
		}
		if err != nil && err != io.ErrUnexpectedEOF {
			return nil, err
		}
		if n > s3MaxParts {
			return nil, fmt.Errorf("the file grew beyond %d GiB while it was uploaded", s3Part*s3MaxParts>>30)
		}
		out, perr := f.c.UploadPart(f.ctx, &s3.UploadPartInput{
			Bucket: &f.bucket, Key: &key, UploadId: id, PartNumber: aws.Int32(n),
			Body: bytes.NewReader(buf[:size]), ContentLength: aws.Int64(int64(size)),
		})
		if perr != nil {
			return nil, s3Err(perr)
		}
		parts = append(parts, types.CompletedPart{ETag: out.ETag, PartNumber: aws.Int32(n)})
		if err == io.ErrUnexpectedEOF {
			return parts, nil
		}
	}
}

// abort cancels an upload in parts, also when the run was cancelled.
func (f *s3FS) abort(key string, id *string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(f.ctx), cleanupTimeout)
	defer cancel()
	_, _ = f.c.AbortMultipartUpload(ctx, &s3.AbortMultipartUploadInput{Bucket: &f.bucket, Key: &key, UploadId: id})
}

// Rename copies an object or the objects of a folder on the storage and deletes the
// originals afterwards. It is not atomic: when it stops in between, an object is at both
// places, never at none. Without replace an existing object at to is an error.
func (f *s3FS) Rename(from, to string, replace bool) error {
	src, dst := s3Key(from), s3Key(to)
	if src == "" || dst == "" {
		return errors.New("cannot move the top of the bucket")
	}
	if src == dst { // e.g. a.csv and /a.csv: the original is deleted after copying
		return fmt.Errorf("%q and %q are the same", from, to)
	}
	head, err := f.c.HeadObject(f.ctx, &s3.HeadObjectInput{Bucket: &f.bucket, Key: &src})
	if err = s3Err(err); errors.Is(err, fs.ErrNotExist) {
		return f.moveFolder(src+"/", dst+"/")
	} else if err != nil {
		return err
	}
	if !replace {
		if err := f.absent(dst); err != nil {
			return err
		}
	}
	if err := f.copy(src, dst, aws.ToInt64(head.ContentLength)); err != nil {
		return err
	}
	return f.Remove(src)
}

// moveFolder moves all objects below a prefix, at most s3MaxMove; more is refused before
// the first copy.
func (f *s3FS) moveFolder(from, to string) error {
	var objects []types.Object
	in := &s3.ListObjectsV2Input{Bucket: &f.bucket, Prefix: &from}
	for {
		page, err := f.c.ListObjectsV2(f.ctx, in)
		if err != nil {
			return s3Err(err)
		}
		objects = append(objects, page.Contents...)
		if len(objects) > s3MaxMove {
			return fmt.Errorf("the folder has more than %d objects, the most Runnel moves at once on S3", s3MaxMove)
		}
		if !aws.ToBool(page.IsTruncated) {
			break
		}
		in.ContinuationToken = page.NextContinuationToken
	}
	if len(objects) == 0 {
		return fs.ErrNotExist
	}
	for _, o := range objects {
		key := aws.ToString(o.Key)
		if err := f.copy(key, to+strings.TrimPrefix(key, from), aws.ToInt64(o.Size)); err != nil {
			return err
		}
	}
	for _, o := range objects {
		if err := f.Remove(aws.ToString(o.Key)); err != nil {
			return err
		}
	}
	return nil
}

// copy copies an object on the storage: up to s3CopyPart with one request, larger ones in
// parts. The data do not pass through Runnel.
func (f *s3FS) copy(src, dst string, size int64) error {
	source := url.PathEscape(f.bucket) + "/" + s3Escape(src)
	if size <= s3CopyPart {
		_, err := f.c.CopyObject(f.ctx, &s3.CopyObjectInput{Bucket: &f.bucket, Key: &dst, CopySource: &source})
		return s3Err(err)
	}
	up, err := f.c.CreateMultipartUpload(f.ctx, &s3.CreateMultipartUploadInput{Bucket: &f.bucket, Key: &dst})
	if err != nil {
		return s3Err(err)
	}
	var parts []types.CompletedPart
	for n, start := int32(1), int64(0); start < size; n, start = n+1, start+s3CopyPart {
		end := min(start+s3CopyPart, size) - 1
		out, err := f.c.UploadPartCopy(f.ctx, &s3.UploadPartCopyInput{
			Bucket: &f.bucket, Key: &dst, UploadId: up.UploadId, PartNumber: aws.Int32(n),
			CopySource: &source, CopySourceRange: aws.String(fmt.Sprintf("bytes=%d-%d", start, end)),
		})
		if err != nil {
			f.abort(dst, up.UploadId)
			return s3Err(err)
		}
		parts = append(parts, types.CompletedPart{ETag: out.CopyPartResult.ETag, PartNumber: aws.Int32(n)})
	}
	_, err = f.c.CompleteMultipartUpload(f.ctx, &s3.CompleteMultipartUploadInput{
		Bucket: &f.bucket, Key: &dst, UploadId: up.UploadId, MultipartUpload: &types.CompletedMultipartUpload{Parts: parts},
	})
	if err != nil {
		f.abort(dst, up.UploadId)
	}
	return s3Err(err)
}

// s3Escape escapes a key for CopySource, each part between / on its own.
func s3Escape(key string) string {
	parts := strings.Split(key, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}
