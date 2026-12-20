package admin

import "embed"

// DistFS embeds the compiled Vite admin SPA from web/admin/dist.
// A .gitkeep file is tracked in dist/ so Go builds succeed even before
// running `npm run build`, allowing the server to fall back gracefully in dev.
//
//go:embed all:dist
var DistFS embed.FS
