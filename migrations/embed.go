// Package migrations embeds the golang-migrate SQL files so the server
// binary can apply them on startup without shipping the directory.
package migrations

import "embed"

// FS holds every *.sql migration in this directory.
//
//go:embed *.sql
var FS embed.FS
