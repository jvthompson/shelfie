// Package dbmigrations embeds SQL migrations into the binary.
package dbmigrations

import "embed"

//go:embed migrations/*.sql
var FS embed.FS
