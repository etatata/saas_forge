package migrations

import "embed"

// Files is the immutable, ordered migration input used by the explicit migrate command.
//
//go:embed *.sql
var Files embed.FS
