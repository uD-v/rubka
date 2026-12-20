// Package web embeds the panel's static UI into the binary.
package web

import "embed"

//go:embed all:static
var Static embed.FS
