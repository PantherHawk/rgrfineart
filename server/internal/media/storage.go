package media

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Storage keeps variant files. Gated files must never be publicly readable.
type Storage interface {
	Put(ctx context.Context, key string, data []byte, gated bool) error
}

// Local stores files on disk: {dir}/public and {dir}/private. Only the public
// tree is ever served.
type Local struct{ dir string }

// NewLocal returns disk storage rooted at dir.
func NewLocal(dir string) *Local { return &Local{dir: dir} }

var errBadKey = errors.New("invalid storage key")

// Put writes atomically, so a half-written image is never served.
func (l *Local) Put(_ context.Context, key string, data []byte, gated bool) error {
	if !fs.ValidPath(key) || strings.Contains(key, `\`) {
		return errBadKey
	}
	tree := "public"
	if gated {
		tree = "private"
	}
	full := filepath.Join(l.dir, tree, filepath.FromSlash(key))
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		return fmt.Errorf("media dir: %w", err)
	}
	tmp := full + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("media write: %w", err)
	}
	return os.Rename(tmp, full)
}

// Handler serves public files; directories are not listed.
func (l *Local) Handler() http.Handler {
	public := filepath.Join(l.dir, "public")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		full := filepath.Join(public, filepath.FromSlash(name))
		st, err := os.Stat(full) //nolint:gosec // G703: name is cleaned and validated, inside the public tree
		if !fs.ValidPath(name) || err != nil || st.IsDir() || !strings.HasSuffix(name, ".jpg") {
			http.NotFound(w, r)
			return
		}
		f, err := os.Open(full) //nolint:gosec // G304: cleaned, validated path inside the public tree
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer func() { _ = f.Close() }()
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable") // keys are content hashes
		http.ServeContent(w, r, name, st.ModTime(), f)
	})
}

// R2 stores files in two Cloudflare R2 buckets through the S3 API: Public sits
// behind the image domain, Private has no public access.
type R2 struct {
	Endpoint             string // https://{account}.r2.cloudflarestorage.com
	AccessKey, SecretKey string
	Public, Private      string
	Client               *http.Client
}

// Put uploads one object.
func (s *R2) Put(ctx context.Context, key string, data []byte, gated bool) error {
	if !fs.ValidPath(key) {
		return errBadKey
	}
	bucket := s.Public
	if gated {
		bucket = s.Private
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, s.Endpoint+"/"+bucket+"/"+key, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "image/jpeg")
	req.Header.Set("Cache-Control", "public, max-age=31536000, immutable")
	sign(req, data, s.AccessKey, s.SecretKey, "auto", time.Now())
	client := s.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	res, err := client.Do(req) //nolint:gosec // G704: the host comes from server configuration
	if err != nil {
		return fmt.Errorf("r2 put: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("r2 put %s: status %d", key, res.StatusCode)
	}
	return nil
}

func hashHex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func mac(key []byte, msg string) []byte {
	h := hmac.New(sha256.New, key)
	_, _ = h.Write([]byte(msg))
	return h.Sum(nil)
}

// sign adds AWS Signature Version 4 headers for an S3 request without a query
// string.
func sign(req *http.Request, body []byte, accessKey, secret, region string, now time.Time) {
	stamp := now.UTC().Format("20060102T150405Z")
	day := stamp[:8]
	req.Header.Set("x-amz-date", stamp)
	req.Header.Set("x-amz-content-sha256", hashHex(body))

	names := []string{"host"}
	values := map[string]string{"host": req.URL.Host}
	for k, v := range req.Header {
		l := strings.ToLower(k)
		names = append(names, l)
		values[l] = strings.TrimSpace(strings.Join(v, ","))
	}
	sort.Strings(names)
	var headers strings.Builder
	for _, n := range names {
		headers.WriteString(n + ":" + values[n] + "\n")
	}
	signed := strings.Join(names, ";")
	canonical := strings.Join([]string{req.Method, req.URL.EscapedPath(), "", headers.String(), signed, hashHex(body)}, "\n")
	scope := day + "/" + region + "/s3/aws4_request"
	toSign := "AWS4-HMAC-SHA256\n" + stamp + "\n" + scope + "\n" + hashHex([]byte(canonical))
	key := mac(mac(mac(mac([]byte("AWS4"+secret), day), region), "s3"), "aws4_request")
	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+accessKey+"/"+scope+
		",SignedHeaders="+signed+",Signature="+hex.EncodeToString(mac(key, toSign)))
}
