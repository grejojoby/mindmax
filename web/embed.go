// Package web exposes the built browser application for the server binary.
package web

import (
	"embed"
	"fmt"
	"io/fs"
)

// .gitkeep lets a clean checkout compile before the browser build exists.
//
//go:embed all:dist
var assets embed.FS

// Assets returns the browser build, or an actionable error if it is absent.
// Build the browser application before compiling a runnable server binary.
func Assets() (fs.FS, error) {
	built, err := fs.Sub(assets, "dist")
	if err != nil {
		return nil, fmt.Errorf("open web assets: %w", err)
	}
	if _, err := fs.Stat(built, "index.html"); err != nil {
		return nil, fmt.Errorf("web assets are missing; run npm ci and npm run build in web before building the server: %w", err)
	}
	return built, nil
}
