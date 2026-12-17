//go:build ignore

package main

import (
	"os"
	"path/filepath"

	"wob/internal/app"
)

func main() {
	if err := os.MkdirAll("resources", 0o755); err != nil {
		panic(err)
	}
	if err := os.WriteFile(filepath.Join("resources", "icon.png"), app.RenderAppIconPNG(512), 0o644); err != nil {
		panic(err)
	}
}
