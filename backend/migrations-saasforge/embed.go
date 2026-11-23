package saasforgemigrations

import "embed"

// Files contains the clean SaaSForge database baseline.
//
//go:embed *.sql
var Files embed.FS
