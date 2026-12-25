package web

import "embed"

// FS embeds the SPA static assets (index.html, css/, js/) into the single binary.
// Using all:css and all:js allows placeholder dotfiles during M1 while embedding
// all frontend assets added in M4/M5; the HTTP static handler blocks dot-prefixed paths.
//
//go:embed index.html all:css all:js
var FS embed.FS
