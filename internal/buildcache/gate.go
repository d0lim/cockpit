package buildcache

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"
	"syscall"

	"github.com/d0lim/cockpit/internal/mask"
)

var (
	gzipMagic = []byte{0x1f, 0x8b}
	zstdMagic = []byte{0x28, 0xb5, 0x2f, 0xfd}
	blobPath  = regexp.MustCompile(`^blobs/sha256/([0-9a-f]{64})$`)
)

type gatekeeper struct {
	ctx  context.Context
	root *os.Root
	find mask.Finder
	res  Result
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

func gate(ctx context.Context, root *os.Root, find mask.Finder) Result {
	g := &gatekeeper{ctx: ctx, root: root, find: find}
	services, err := nextServices(root)
	if err != nil {
		g.drop("", ".", err.Error())
		return g.res
	}
	for _, s := range services {
		g.res.Services++
		g.check(s)
		if g.res.Dropped != nil {
			return g.res
		}
	}
	for _, s := range services {
		if err := swap(root, s); err != nil {
			g.drop(s, s+nextSuffix, "cannot replace the old cache: "+err.Error())
			return g.res
		}
	}
	return g.res
}

func nextServices(root *os.Root) ([]string, error) {
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	var services []string
	for _, e := range entries {
		if name, ok := strings.CutSuffix(e.Name(), nextSuffix); ok && e.IsDir() && serviceName.MatchString(name) {
			services = append(services, name)
		}
	}
	return services, nil
}

func (g *gatekeeper) drop(service, file, reason string) error {
	g.res.Dropped = &Drop{Service: service, File: file, Reason: reason}
	return fs.SkipAll
}

func (g *gatekeeper) check(service string) {
	next := service + nextSuffix
	err := fs.WalkDir(g.root.FS(), next, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return g.drop(service, p, "cannot be listed: "+err.Error())
		case d.IsDir():
			return nil
		case !d.Type().IsRegular():
			return g.drop(service, p, "is not a regular file")
		}
		if g.reused(service, strings.TrimPrefix(p, next+"/"), p) {
			return nil
		}
		g.res.Scanned++
		if reason := g.scan(p); reason != "" {
			return g.drop(service, p, reason)
		}
		return nil
	})
	if err != nil && g.res.Dropped == nil {
		g.drop(service, next, "cannot be listed: "+err.Error())
	}
}

func (g *gatekeeper) reused(service, rel, p string) bool {
	m := blobPath.FindStringSubmatch(rel)
	if m == nil {
		return false
	}
	if info, err := g.root.Lstat(path.Join(service, rel)); err != nil || !info.Mode().IsRegular() {
		return false
	}
	f, err := g.root.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, ctxReader{g.ctx, f}); err != nil {
		return false
	}
	return hex.EncodeToString(h.Sum(nil)) == m[1]
}

func (g *gatekeeper) scan(p string) string {
	f, err := g.root.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return "cannot be opened: " + err.Error()
	}
	defer f.Close()
	br := bufio.NewReader(ctxReader{g.ctx, f})
	head, _ := br.Peek(len(zstdMagic))
	var r io.Reader = br
	switch {
	case bytes.HasPrefix(head, zstdMagic):
		return "is zstd-compressed, which the gate cannot read"
	case bytes.HasPrefix(head, gzipMagic):
		gz, err := gzip.NewReader(br)
		if err != nil {
			return "is not a readable gzip stream: " + err.Error()
		}
		defer gz.Close()
		r = gz
	}
	hit, err := g.find.In(r)
	switch {
	case err != nil:
		return "cannot be read to its end: " + err.Error()
	case hit:
		return "holds a value of the run's credentials"
	}
	return ""
}

func swap(root *os.Root, service string) error {
	if err := root.RemoveAll(service); err != nil {
		return err
	}
	return root.Rename(service+nextSuffix, service)
}
