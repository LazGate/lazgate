package admin

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

// DatabaseTarget stays internal: credentials and filesystem paths never enter the response.
type DatabaseTarget struct {
	Role    string
	Address string
}

type DatabaseSummary struct {
	Role      string  `json:"role"`
	SizeBytes *int64  `json:"size_bytes"`
	WALBytes  *int64  `json:"wal_bytes,omitempty"`
	FreeBytes *uint64 `json:"free_bytes,omitempty"`
}

type SystemSummary struct {
	Name          string            `json:"name"`
	Version       string            `json:"version"`
	StartedAt     time.Time         `json:"started_at"`
	UptimeSeconds int64             `json:"uptime_seconds"`
	Timezone      string            `json:"timezone"`
	Backend       string            `json:"backend"`
	Databases     []DatabaseSummary `json:"databases"`
	PublicURL     string            `json:"public_url"`
}

type SystemInfo struct {
	Version   string
	StartedAt time.Time
	Backend   string
	Databases []DatabaseTarget
}

func (s SystemInfo) Snapshot(ctx context.Context, name, timezone, publicURL string) SystemSummary {
	result := SystemSummary{Name: name, Version: s.Version, StartedAt: s.StartedAt, Timezone: timezone, Backend: s.Backend, Databases: []DatabaseSummary{}}
	if !s.StartedAt.IsZero() {
		result.UptimeSeconds = max(0, int64(time.Since(s.StartedAt).Seconds()))
	}
	if u, err := url.Parse(publicURL); err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" {
		u.User, u.RawQuery, u.Fragment = nil, "", ""
		result.PublicURL = u.String()
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	for _, target := range s.Databases {
		db := DatabaseSummary{Role: target.Role}
		if s.Backend == "sqlite" {
			db = sqliteSummary(target)
		} else if s.Backend == "postgres" || s.Backend == "postgresql" {
			if conn, err := sql.Open("pgx", target.Address); err == nil {
				var size int64
				if err := conn.QueryRowContext(ctx, `select pg_database_size(current_database())`).Scan(&size); err == nil {
					db.SizeBytes = &size
				}
				_ = conn.Close()
			}
		}
		result.Databases = append(result.Databases, db)
	}
	return result
}

func sqliteSummary(target DatabaseTarget) DatabaseSummary {
	result := DatabaseSummary{Role: target.Role}
	path := target.Address
	if path == "" || path == ":memory:" {
		return result
	}
	if u, err := url.Parse(path); err == nil && u.Scheme == "file" {
		if u.Query().Get("mode") == "memory" {
			return result
		}
		path = u.Path
		if path == "" {
			path = u.Opaque
		}
	}
	if stat, err := os.Stat(path); err == nil && stat.Mode().IsRegular() {
		size := stat.Size()
		result.SizeBytes = &size
	} else {
		return result
	}
	if stat, err := os.Stat(path + "-wal"); err == nil {
		size := stat.Size()
		result.WALBytes = &size
	} else if os.IsNotExist(err) {
		zero := int64(0)
		result.WALBytes = &zero
	}
	var disk unix.Statfs_t
	if err := unix.Statfs(filepath.Dir(path), &disk); err == nil {
		free := uint64(disk.Bavail) * uint64(disk.Bsize)
		result.FreeBytes = &free
	}
	return result
}
