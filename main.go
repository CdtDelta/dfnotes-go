// Command dfnotes-go is the desktop application. This file is the only Go
// code in the repo root: it embeds the built frontend, which must sit at or
// below the embedding file, and hands over to internal/app.
package main

import (
	"embed"

	"dfnotes-go/internal/app"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	if err := app.Run(assets); err != nil {
		println("Error:", err.Error())
	}
}
