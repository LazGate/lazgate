package migrations

import (
	"bytes"
	"fmt"
	"io/fs"
	"regexp"
	"strings"
	"text/template"

	"laz/internal/common/persistence"

	"github.com/google/uuid"
)

var columnName = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// templateFS keeps one SQL migration source for both database dialects.
type templateFS struct {
	fs.FS
	dialect persistence.Dialect
}

func (s templateFS) Open(name string) (fs.File, error) {
	if !strings.HasSuffix(name, ".sql") {
		return s.FS.Open(name)
	}
	info, err := fs.Stat(s.FS, name)
	if err != nil {
		return nil, err
	}
	raw, err := fs.ReadFile(s.FS, name)
	if err != nil {
		return nil, err
	}
	t, err := template.New(name).Option("missingkey=error").Funcs(template.FuncMap{
		"binary": func() string {
			if s.dialect == persistence.DialectPostgres {
				return "bytea"
			}
			return "BLOB"
		},
		"uuid":     func(column string) (string, error) { return s.columnType(column, 16) },
		"binary32": func(column string) (string, error) { return s.columnType(column, 32) },
		"uuidLiteral": func(value string) (string, error) {
			id, err := uuid.Parse(value)
			if err != nil {
				return "", err
			}
			if s.dialect == persistence.DialectPostgres {
				return "'" + id.String() + "'::uuid", nil
			}
			return fmt.Sprintf("X'%x'", id[:]), nil
		},
	}).Parse(string(raw))
	if err != nil {
		return nil, fmt.Errorf("parse migration %s: %w", name, err)
	}
	var out bytes.Buffer
	if err := t.Execute(&out, nil); err != nil {
		return nil, fmt.Errorf("render migration %s: %w", name, err)
	}
	return &renderedFile{Reader: bytes.NewReader(out.Bytes()), info: info}, nil
}

func (s templateFS) columnType(column string, size int) (string, error) {
	if !columnName.MatchString(column) {
		return "", fmt.Errorf("invalid migration column %q", column)
	}
	c := `"` + column + `"`
	if s.dialect == persistence.DialectPostgres {
		if size == 16 {
			return "uuid", nil
		}
		return fmt.Sprintf("bytea CHECK (%s IS NULL OR octet_length(%s) = %d)", c, c, size), nil
	}
	return fmt.Sprintf("BLOB CHECK (%s IS NULL OR (typeof(%s) = 'blob' AND length(%s) = %d))", c, c, c, size), nil
}

type renderedFile struct {
	*bytes.Reader
	info fs.FileInfo
}

func (f *renderedFile) Close() error { return nil }
func (f *renderedFile) Stat() (fs.FileInfo, error) {
	return renderedInfo{FileInfo: f.info, size: f.Size()}, nil
}

type renderedInfo struct {
	fs.FileInfo
	size int64
}

func (i renderedInfo) Size() int64 { return i.size }
