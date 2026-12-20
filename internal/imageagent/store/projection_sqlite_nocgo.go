//go:build !cgo

package store

// The PostgreSQL runtime builds without CGO. go-sqlite3 has no driver errors there.
func isSQLiteContention(error) bool { return false }
