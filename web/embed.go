package webui

import "embed"

// DistFS embeds the compiled Vite SPA bundle so MeshMind ships as a single cross-platform binary.
//
//go:embed all:dist
var DistFS embed.FS
