package db

import "github.com/domonda/go-sqldb"

// ReplaceErrNoRows returns the passed replacement error
// if errors.Is(err, sql.ErrNoRows),
// else the passed err is returned unchanged.
func ReplaceErrNoRows(err, replacement error) error {
	return sqldb.ReplaceErrNoRows(err, replacement)
}

// IsOtherThanErrNoRows returns true if the passed error is not nil
// and does not unwrap to, or is sql.ErrNoRows.
func IsOtherThanErrNoRows(err error) bool {
	return sqldb.IsOtherThanErrNoRows(err)
}

// UnwrapErrorWithQuery strips the query added by [sqldb.WrapErrorWithQuery]
// from err, or returns err unchanged if no query-wrapped error is present in
// its error tree. Passing nil returns nil.
//
// Outer single-error wrappers around the query-wrapped error are discarded
// along with the query; multi-errors are rebuilt from their stripped branches
// so independent errors joined with it stay observable.
// See [sqldb.UnwrapErrorWithQuery].
func UnwrapErrorWithQuery(err error) error {
	return sqldb.UnwrapErrorWithQuery(err)
}
