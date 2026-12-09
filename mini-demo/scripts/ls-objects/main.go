// ls-objects 列出 mini-demo 桶里的全部对象(验证原件确实落在 SeaweedFS)。
// 用法:go run ./scripts/ls-objects
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

func main() {
	endpoint := os.Getenv("MINI_S3_ENDPOINT")
	if endpoint == "" {
		endpoint = "127.0.0.1:18333"
	}
	endpoint = trimScheme(endpoint)
	cli, err := minio.New(endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(envOr("MINI_S3_AK", "weknora-step0-s3"), envOr("MINI_S3_SK", "c9c12fc42be248bc926e1a746bc4bd11"), ""),
		Secure: false,
	})
	if err != nil {
		panic(err)
	}
	bucket := envOr("MINI_S3_BUCKET", "mini-demo")
	n := 0
	for obj := range cli.ListObjects(context.Background(), bucket, minio.ListObjectsOptions{Recursive: true}) {
		if obj.Err != nil {
			panic(obj.Err)
		}
		fmt.Printf("%8d  %s\n", obj.Size, obj.Key)
		n++
	}
	fmt.Printf("共 %d 个对象,桶=%s,端点=%s\n", n, bucket, endpoint)
}

func trimScheme(s string) string {
	for _, p := range []string{"http://", "https://"} {
		if len(s) > len(p) && s[:len(p)] == p {
			return s[len(p):]
		}
	}
	return s
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
