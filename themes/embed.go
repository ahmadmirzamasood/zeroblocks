// Package defaultthemes embeds the three built-in zero-build themes
// (journal, foundry, frame) into the single static ZeroBlocks binary.
package defaultthemes

import "embed"

// FS holds the embedded default themes directory tree.
//
//go:embed all:journal all:foundry all:frame
var FS embed.FS
