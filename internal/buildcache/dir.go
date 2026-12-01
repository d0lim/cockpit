package buildcache

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

const nextSuffix = ".next"

var serviceName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type Dir struct {
	path string
}

func Parse(raw string) (Dir, error) {
	if raw == "" {
		return Dir{}, fmt.Errorf("the build cache directory is empty")
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return Dir{}, err
	}
	if strings.ContainsAny(abs, `,="$`) || strings.ContainsFunc(abs, unicode.IsControl) {
		return Dir{}, fmt.Errorf("the build cache directory %q holds a comma, an equals sign, a double quote, a dollar sign or a control character, which a cache reference cannot carry", raw)
	}
	return Dir{path: abs}, nil
}

func (d Dir) Set() bool { return d.path != "" }

func (d Dir) Path() string { return d.path }

func (d Dir) Refs(service string) (from, to string, ok bool) {
	if !d.Set() || !serviceName.MatchString(service) {
		return "", "", false
	}
	return "type=local,src=" + filepath.Join(d.path, service), "type=local,dest=" + filepath.Join(d.path, service+nextSuffix) + ",mode=max", true
}
