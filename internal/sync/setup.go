package sync

import _ "embed"

// SetupSQL is the Supabase schema/policies SQL shown in Settings and docs.
//
//go:embed setup.sql
var SetupSQL string
