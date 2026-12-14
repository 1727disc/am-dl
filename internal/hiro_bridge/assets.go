// Package hirobridge embeds the bridge needed by standalone releases.
package hirobridge

import "embed"

//go:embed bridge.py requirements.lock all:vendor
var Assets embed.FS
