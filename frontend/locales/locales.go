// Package locales holds the texts for visitors, shared by the dashboard and the hub.
package locales

import "embed"

//go:embed *.json
var Files embed.FS
