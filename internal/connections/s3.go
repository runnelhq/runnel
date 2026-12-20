package connections

import (
	"strings"

	"github.com/runnelhq/runnel/internal/connection"
)

// TypeS3 is the connection type of a bucket at AWS or another S3-compatible storage for
// transfer.* (S87, ADR 0022).
const TypeS3 = "s3"

var s3Definition = connection.Definition{
	Type:        TypeS3,
	Label:       "S3 bucket",
	Category:    connection.CategoryNetwork,
	Icon:        "server",
	Group:       connection.GroupFiles,
	Note:        "AWS S3, MinIO, R2, B2, Wasabi",
	Description: "A bucket at AWS S3 or an S3-compatible storage such as MinIO, Cloudflare R2, Backblaze B2 or Wasabi",
	Config:      S3{},
	Example: example("archive-bucket", "Archive bucket at AWS", TypeS3,
		"  region: eu-central-1\n  bucket: example-archive\n  accessKey: AKIAIOSFODNN7EXAMPLE\n"+
			"  secretKey: ${secret:archive-bucket-key}\n"),
	Errors: "Fails when the storage does not answer within timeout, refuses the access key or secret key, the bucket " +
		"does not exist or the key may not list it, or endpoint uses http:// for another host than this computer " +
		"without insecure: true. Folders are prefixes of the names; moving copies and deletes, which is not atomic.",
	Test: "Lists at most one object of the bucket with the keys. Nothing is written.",
	Warn: func(with map[string]any) map[string]string {
		endpoint, _ := with["endpoint"].(string)
		if v, _ := with["insecure"].(bool); v && strings.HasPrefix(strings.ToLower(strings.TrimSpace(endpoint)), "http://") {
			return map[string]string{"insecure": "the data travel unencrypted and can be read on the way; use https:// if the storage offers it"}
		}
		return nil
	},
}

// S3 are the fields of a connection of type s3.
type S3 struct {
	Endpoint  string `json:"endpoint" doc:"Address of an S3-compatible storage with https://, e.g. https://s3.example.com; empty: AWS" schema:"example=https://s3.example.com,group=Storage"`
	Region    string `json:"region" doc:"Region of the bucket, e.g. eu-central-1; required for AWS, otherwise empty: us-east-1 (R2: auto)" schema:"example=eu-central-1,group=Storage"`
	Bucket    string `json:"bucket" doc:"Name of the bucket" schema:"required,example=example-archive,group=Storage"`
	PathStyle bool   `json:"pathStyle" doc:"Address the bucket as https://host/bucket instead of https://bucket.host; needed for MinIO and some other storages" schema:"default=false,group=Storage"`
	AccessKey string `json:"accessKey" doc:"Access key ID" schema:"required,example=AKIAIOSFODNN7EXAMPLE,group=Sign-in"`
	SecretKey string `json:"secretKey" doc:"Secret access key; use ${secret:NAME}" schema:"required,format=runnel-secret,group=Sign-in"`
	Insecure  bool   `json:"insecure" doc:"Allow an endpoint with http:// on another host than this computer; the data travel unencrypted. validate warns" schema:"default=false,group=Security"`
	Timeout   string `json:"timeout" doc:"Longest time to connect and check the keys" schema:"format=runnel-duration,default=15s,group=More"`
}
