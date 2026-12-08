// Package db embeds the migrations so the binary and the migrate command need no
// files beside them at run time.
package db

import "embed"

// Migrations holds every numbered up and down pair.
//
//go:embed migrations/*.sql
var Migrations embed.FS
