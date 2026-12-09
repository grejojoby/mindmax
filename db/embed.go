// Package db contains the versioned database migrations.
package db

import "embed"

// Migrations is the immutable set of SQL migrations shipped with the binary.
//
//go:embed migrations/*.sql
var Migrations embed.FS

// SQLite is the SQLite migration line (F2). It starts from the final PostgreSQL schema translated in 0001.
//
//go:embed sqlite/*.sql
var SQLite embed.FS
