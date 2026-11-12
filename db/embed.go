// Package db contains the versioned database migrations.
package db

import "embed"

// Migrations is the immutable set of SQL migrations shipped with the binary.
//
//go:embed migrations/*.sql
var Migrations embed.FS
