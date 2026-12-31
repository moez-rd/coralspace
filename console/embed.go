// Package console holds the built console, served by serve.
package console

import "embed"

// Dist is the output of `just console build`. Until then it holds only .gitkeep.
//
//go:embed all:dist
var Dist embed.FS
