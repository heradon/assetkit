// Package web exposes the embedded frontend build.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// FS returns the embedded frontend filesystem.
func FS() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}

// SwaggerFS returns the embedded Swagger UI assets.
func SwaggerFS() fs.FS {
	sub, err := fs.Sub(dist, "dist/swagger-ui")
	if err != nil {
		panic(err)
	}
	return sub
}
