// Package web embeds the browser app so the server ships as one binary.
package web

import "embed"

// Files holds everything under static/.
//
//go:embed static
var Files embed.FS
