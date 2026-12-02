// Package assetkit embeds documentation and builtin template assets so that the
// single binary is self-contained.
package assetkit

import (
	"embed"
	"io/fs"
	"path"
	"sort"
	"strings"
)

//go:embed docs/openapi.yaml
var OpenAPISpec []byte

//go:embed templates/*.json
var templateFS embed.FS

// BuiltinTemplate is a template shipped inside the binary.
type BuiltinTemplate struct {
	Name string
	Data []byte
}

// BuiltinTemplates returns all embedded templates sorted by file name.
func BuiltinTemplates() ([]BuiltinTemplate, error) {
	entries, err := fs.ReadDir(templateFS, "templates")
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	out := make([]BuiltinTemplate, 0, len(names))
	for _, name := range names {
		data, err := fs.ReadFile(templateFS, path.Join("templates", name))
		if err != nil {
			return nil, err
		}
		out = append(out, BuiltinTemplate{Name: strings.TrimSuffix(name, ".json"), Data: data})
	}
	return out, nil
}
