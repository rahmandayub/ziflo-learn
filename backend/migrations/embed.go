package migrations

import "embed"

// FS holds the embedded SQL migrations, applied in lexical order by
// internal/db.Migrate. Files are named NNNN_name.sql (e.g. 0001_auth.sql).
//
//go:embed *.sql
var FS embed.FS
