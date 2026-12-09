// Package objs 封装 SeaweedFS S3 对象存取(minio-go,path-style)。
package objs

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

type Store struct {
	cli    *minio.Client
	bucket string
}

func New(endpoint, ak, sk, bucket string) (*Store, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, err
	}
	cli, err := minio.New(u.Host, &minio.Options{
		Creds:        credentials.NewStaticV4(ak, sk, ""),
		Secure:       u.Scheme == "https",
		BucketLookup: minio.BucketLookupPath,
	})
	if err != nil {
		return nil, err
	}
	return &Store{cli: cli, bucket: bucket}, nil
}

func (s *Store) Ping(ctx context.Context) error {
	_, err := s.cli.BucketExists(ctx, s.bucket)
	return err
}

func (s *Store) EnsureBucket(ctx context.Context) error {
	ok, err := s.cli.BucketExists(ctx, s.bucket)
	if err != nil {
		return err
	}
	if !ok {
		return s.cli.MakeBucket(ctx, s.bucket, minio.MakeBucketOptions{})
	}
	return nil
}

func (s *Store) Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error {
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	_, err := s.cli.PutObject(ctx, s.bucket, key, r, size, minio.PutObjectOptions{ContentType: contentType})
	if err != nil {
		return fmt.Errorf("写入对象 %s 失败: %w", key, err)
	}
	return nil
}

func (s *Store) Get(ctx context.Context, key string) ([]byte, error) {
	obj, err := s.cli.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, err
	}
	defer obj.Close()
	data, err := io.ReadAll(obj)
	if err != nil {
		return nil, fmt.Errorf("读取对象 %s 失败: %w", key, err)
	}
	return data, nil
}

// KeyFor 生成对象键:{asset_id}/{version_id}/{文件名}。
// 文件名统一清洗为合法 UTF-8(Windows 客户端可能送来 GBK 文件名),并去掉路径分隔符。
func KeyFor(assetID, versionID, fileName string) string {
	return fmt.Sprintf("%s/%s/%s", assetID, versionID, SanitizeName(fileName))
}

// SanitizeName 清洗文件名:非法 UTF-8 字节替换为 '_',去掉路径分隔符与控制字符。
func SanitizeName(name string) string {
	name = strings.ToValidUTF8(name, "_")
	name = strings.ReplaceAll(name, "/", "_")
	name = strings.ReplaceAll(name, "\\", "_")
	var sb strings.Builder
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			sb.WriteRune('_')
			continue
		}
		sb.WriteRune(r)
	}
	return sb.String()
}
