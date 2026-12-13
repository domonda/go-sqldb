package sqldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReplaceErrNoRows(t *testing.T) {
	replacement := errors.New("not found")

	t.Run("nil error returns nil", func(t *testing.T) {
		assert.Nil(t, ReplaceErrNoRows(nil, replacement))
	})

	t.Run("ErrNoRows returns replacement", func(t *testing.T) {
		assert.Equal(t, replacement, ReplaceErrNoRows(sql.ErrNoRows, replacement))
	})

	t.Run("wrapped ErrNoRows returns replacement", func(t *testing.T) {
		wrapped := fmt.Errorf("query failed: %w", sql.ErrNoRows)
		assert.Equal(t, replacement, ReplaceErrNoRows(wrapped, replacement))
	})

	t.Run("other error returned unchanged", func(t *testing.T) {
		other := errors.New("connection refused")
		assert.Equal(t, other, ReplaceErrNoRows(other, replacement))
	})

	t.Run("nil replacement for ErrNoRows", func(t *testing.T) {
		assert.Nil(t, ReplaceErrNoRows(sql.ErrNoRows, nil))
	})
}

func TestIsOtherThanErrNoRows(t *testing.T) {
	t.Run("nil returns false", func(t *testing.T) {
		assert.False(t, IsOtherThanErrNoRows(nil))
	})

	t.Run("ErrNoRows returns false", func(t *testing.T) {
		assert.False(t, IsOtherThanErrNoRows(sql.ErrNoRows))
	})

	t.Run("wrapped ErrNoRows returns false", func(t *testing.T) {
		assert.False(t, IsOtherThanErrNoRows(fmt.Errorf("wrap: %w", sql.ErrNoRows)))
	})

	t.Run("other error returns true", func(t *testing.T) {
		assert.True(t, IsOtherThanErrNoRows(errors.New("connection refused")))
	})
}

func TestErrQueryCanceled(t *testing.T) {
	t.Run("error message", func(t *testing.T) {
		assert.Equal(t, "query canceled", ErrQueryCanceled.Error())
	})

	t.Run("is context.Canceled", func(t *testing.T) {
		assert.True(t, errors.Is(ErrQueryCanceled, context.Canceled))
	})

	t.Run("is itself", func(t *testing.T) {
		assert.True(t, errors.Is(ErrQueryCanceled, ErrQueryCanceled))
	})

	t.Run("is not other error", func(t *testing.T) {
		assert.False(t, errors.Is(ErrQueryCanceled, sql.ErrNoRows))
	})
}

func TestSentinelErrors(t *testing.T) {
	assert.Equal(t, "no database connection", ErrNoDatabaseConnection.Error())
	assert.Equal(t, "within a transaction", ErrWithinTransaction.Error())
	assert.Equal(t, "not within a transaction", ErrNotWithinTransaction.Error())
	assert.Equal(t, "null value not allowed", ErrNullValueNotAllowed.Error())
	assert.Equal(t, "deadlock detected", ErrDeadlock.Error())
}

func TestErrRaisedException(t *testing.T) {
	err := ErrRaisedException{Message: "custom exception"}
	assert.Equal(t, "raised exception: custom exception", err.Error())
}

func TestConstraintViolationErrors(t *testing.T) {
	t.Run("ErrIntegrityConstraintViolation", func(t *testing.T) {
		assert.Equal(t, "integrity constraint violation", ErrIntegrityConstraintViolation{}.Error())
		assert.Equal(t, "integrity constraint violation of constraint: fk_user", ErrIntegrityConstraintViolation{Constraint: "fk_user"}.Error())
	})

	t.Run("ErrRestrictViolation", func(t *testing.T) {
		err := ErrRestrictViolation{Constraint: "restrict_x"}
		assert.Equal(t, "restrict violation of constraint: restrict_x", err.Error())
		assert.Equal(t, "restrict violation", ErrRestrictViolation{}.Error())

		var target ErrIntegrityConstraintViolation
		require.True(t, errors.As(err, &target))
		assert.Equal(t, "restrict_x", target.Constraint)
	})

	t.Run("ErrNotNullViolation", func(t *testing.T) {
		err := ErrNotNullViolation{Constraint: "nn_name"}
		assert.Equal(t, "not null violation of constraint: nn_name", err.Error())
		assert.Equal(t, "not null violation", ErrNotNullViolation{}.Error())

		var target ErrIntegrityConstraintViolation
		require.True(t, errors.As(err, &target))
		assert.Equal(t, "nn_name", target.Constraint)
	})

	t.Run("ErrForeignKeyViolation", func(t *testing.T) {
		err := ErrForeignKeyViolation{Constraint: "fk_order"}
		assert.Equal(t, "foreign key violation of constraint: fk_order", err.Error())
		assert.Equal(t, "foreign key violation", ErrForeignKeyViolation{}.Error())

		var target ErrIntegrityConstraintViolation
		require.True(t, errors.As(err, &target))
		assert.Equal(t, "fk_order", target.Constraint)
	})

	t.Run("ErrUniqueViolation", func(t *testing.T) {
		err := ErrUniqueViolation{Constraint: "uq_email"}
		assert.Equal(t, "unique violation of constraint: uq_email", err.Error())
		assert.Equal(t, "unique violation", ErrUniqueViolation{}.Error())

		var target ErrIntegrityConstraintViolation
		require.True(t, errors.As(err, &target))
		assert.Equal(t, "uq_email", target.Constraint)
	})

	t.Run("ErrCheckViolation", func(t *testing.T) {
		err := ErrCheckViolation{Constraint: "ck_positive"}
		assert.Equal(t, "check violation of constraint: ck_positive", err.Error())
		assert.Equal(t, "check violation", ErrCheckViolation{}.Error())

		var target ErrIntegrityConstraintViolation
		require.True(t, errors.As(err, &target))
		assert.Equal(t, "ck_positive", target.Constraint)
	})

	t.Run("ErrExclusionViolation", func(t *testing.T) {
		err := ErrExclusionViolation{Constraint: "excl_range"}
		assert.Equal(t, "exclusion violation of constraint: excl_range", err.Error())
		assert.Equal(t, "exclusion violation", ErrExclusionViolation{}.Error())

		var target ErrIntegrityConstraintViolation
		require.True(t, errors.As(err, &target))
		assert.Equal(t, "excl_range", target.Constraint)
	})
}

func TestWrapErrorWithQuery_AlreadyWrapped(t *testing.T) {
	// given
	original := errors.New("original error")
	formatter := StdQueryFormatter{PlaceholderPosPrefix: "$"}
	wrapped := WrapErrorWithQuery(original, "SELECT 1", nil, formatter)

	// when - wrapping an already wrapped error should return it unchanged
	doubleWrapped := WrapErrorWithQuery(wrapped, "SELECT 2", nil, formatter)

	// then
	assert.Equal(t, wrapped, doubleWrapped)
}

func TestWrapErrorWithQuery(t *testing.T) {
	type args struct {
		err      error
		query    string
		args     []any
		queryFmt QueryFormatter
	}
	tests := []struct {
		name      string
		args      args
		wantError string
	}{
		{name: "nil", args: args{err: nil}, wantError: ""},
		{
			name: "select no rows",
			args: args{
				err:      sql.ErrNoRows,
				query:    `SELECT * FROM table WHERE b = $2 AND a = $1`,
				queryFmt: StdQueryFormatter{PlaceholderPosPrefix: "$"},
				args:     []any{1, "2"},
			},
			wantError: fmt.Sprintf("%s from query: %s", sql.ErrNoRows, `SELECT * FROM table WHERE b = '2' AND a = 1`),
		},
		{
			name: "multi line",
			args: args{
				err: sql.ErrNoRows,
				query: `
					SELECT *
					FROM table
					WHERE b = $2
						AND a = $1`,
				queryFmt: StdQueryFormatter{PlaceholderPosPrefix: "$"},
				args:     []any{1, "2"},
			},
			wantError: fmt.Sprintf(
				"%s from query: %s",
				sql.ErrNoRows,
				`SELECT *
FROM table
WHERE b = '2'
	AND a = 1`,
			),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := WrapErrorWithQuery(tt.args.err, tt.args.query, tt.args.args, tt.args.queryFmt)
			if tt.wantError == "" && err != nil || tt.wantError != "" && (err == nil || err.Error() != tt.wantError) {
				t.Errorf("WrapErrorWithQuery() error = \n%s\nwantErr\n%s", err, tt.wantError)
			}
			if !errors.Is(err, tt.args.err) {
				t.Errorf("WrapErrorWithQuery() error = %v does not wrap %v", err, tt.args.err)
			}
		})
	}
}

// omitQueryFormatter is a QueryFormatter that opts out of errors
// being wrapped with the query via the QueryInErrorsOmitter interface.
type omitQueryFormatter struct {
	StdQueryFormatter
}

func (omitQueryFormatter) OmitQueryInErrors() bool { return true }

func TestWrapErrorWithQuery_AlwaysWraps(t *testing.T) {
	// WrapErrorWithQuery does what its name says under all circumstances.
	// Whether to add a query at all is decided by the caller, which is
	// what WrapErrorWithQueryIfConfigured is for.
	original := errors.New("original error")
	omitting := omitQueryFormatter{StdQueryFormatter{PlaceholderPosPrefix: "$"}}

	err := WrapErrorWithQuery(original, "SELECT 1", nil, omitting)
	assert.Equal(t, "original error from query: SELECT 1", err.Error())
}

func TestWrapErrorWithQueryIfConfigured(t *testing.T) {
	original := errors.New("original error")
	omitting := omitQueryFormatter{StdQueryFormatter{PlaceholderPosPrefix: "$"}}
	wrapping := StdQueryFormatter{PlaceholderPosPrefix: "$"}
	const query = "INSERT INTO invoice VALUES ($1)"

	t.Run("omitting formatter keeps query and args out of the error", func(t *testing.T) {
		// The point of the opt-out: an argument holding sensitive data
		// like an extracted invoice must never reach the error message
		// and from there the logs.
		err := WrapErrorWithQueryIfConfigured(original, query, []any{"secret invoice"}, omitting)
		require.Same(t, original, err)
		assert.NotContains(t, err.Error(), "secret invoice")
		assert.NotContains(t, err.Error(), "INSERT INTO invoice")
	})

	t.Run("formatter without the interface wraps", func(t *testing.T) {
		err := WrapErrorWithQueryIfConfigured(original, "SELECT 1", nil, wrapping)
		assert.Equal(t, "original error from query: SELECT 1", err.Error())
	})

	t.Run("nil error stays nil", func(t *testing.T) {
		assert.NoError(t, WrapErrorWithQueryIfConfigured(nil, "SELECT 1", nil, omitting))
		assert.NoError(t, WrapErrorWithQueryIfConfigured(nil, "SELECT 1", nil, wrapping))
	})

	t.Run("query of another formatter is kept", func(t *testing.T) {
		// Documented behavior: only the wrapping decision is made here,
		// a query already added by a different QueryFormatter stays
		// and has to be removed with UnwrapErrorWithQuery.
		wrapped := WrapErrorWithQuery(original, query, []any{"secret invoice"}, wrapping)

		err := WrapErrorWithQueryIfConfigured(wrapped, "SELECT 1", nil, omitting)
		require.Equal(t, wrapped, err) // errWithQuery is a value, not a pointer
		assert.Contains(t, err.Error(), "secret invoice")
		assert.NotContains(t, UnwrapErrorWithQuery(err).Error(), "secret invoice")
	})
}

func TestUnwrapErrorWithQuery(t *testing.T) {
	original := errors.New("original error")
	formatter := StdQueryFormatter{PlaceholderPosPrefix: "$"}

	t.Run("nil", func(t *testing.T) {
		assert.NoError(t, UnwrapErrorWithQuery(nil))
	})

	t.Run("error without query is returned unchanged", func(t *testing.T) {
		// Callers must be able to use the function unconditionally
		// without having to know whether an error carries a query.
		assert.Same(t, original, UnwrapErrorWithQuery(original))
	})

	t.Run("error with query loses the query", func(t *testing.T) {
		wrapped := WrapErrorWithQuery(original, "INSERT INTO invoice VALUES ($1)", []any{"secret invoice"}, formatter)
		require.Contains(t, wrapped.Error(), "secret invoice")

		unwrapped := UnwrapErrorWithQuery(wrapped)
		assert.Same(t, original, unwrapped)
		assert.Equal(t, "original error", unwrapped.Error())
	})

	t.Run("query is removed from within further error wrapping", func(t *testing.T) {
		// The message of an error wrapping the query wrapper already
		// contains the query, so returning it unchanged would leave the
		// query in place. The outer wrapping is discarded together with
		// the query wrapping to guarantee the query is gone.
		wrapped := WrapErrorWithQuery(original, "INSERT INTO invoice VALUES ($1)", []any{"secret invoice"}, formatter)
		outer := fmt.Errorf("storing invoice: %w", wrapped)
		require.Contains(t, outer.Error(), "secret invoice")

		unwrapped := UnwrapErrorWithQuery(outer)
		assert.Same(t, original, unwrapped)
		assert.NotContains(t, unwrapped.Error(), "secret invoice")
	})

	t.Run("errors joined with the query wrapping survive", func(t *testing.T) {
		// Shape of transaction.go's double error situation: the ROLLBACK
		// error carries no query but must reach the caller, so the join
		// is rebuilt instead of being discarded with the query.
		rollbackErr := errors.New("ROLLBACK error")
		wrapped := WrapErrorWithQuery(original, "INSERT INTO invoice VALUES ($1)", []any{"secret invoice"}, formatter)
		joined := fmt.Errorf("transaction 1 ROLLBACK error (%w) after error: %w", rollbackErr, wrapped)
		require.Contains(t, joined.Error(), "secret invoice")

		unwrapped := UnwrapErrorWithQuery(joined)
		assert.ErrorIs(t, unwrapped, rollbackErr)
		assert.ErrorIs(t, unwrapped, original)
		assert.NotContains(t, unwrapped.Error(), "secret invoice")
		assert.NotContains(t, unwrapped.Error(), "INSERT INTO invoice")
	})

	t.Run("join without a query is returned unchanged", func(t *testing.T) {
		joined := errors.Join(original, errors.New("other error"))
		assert.Same(t, joined, UnwrapErrorWithQuery(joined))
	})

	t.Run("join nested in further wrapping is rebuilt", func(t *testing.T) {
		rollbackErr := errors.New("ROLLBACK error")
		wrapped := WrapErrorWithQuery(original, "INSERT INTO invoice VALUES ($1)", []any{"secret invoice"}, formatter)
		outer := fmt.Errorf("storing invoice: %w", errors.Join(rollbackErr, wrapped))
		require.Contains(t, outer.Error(), "secret invoice")

		unwrapped := UnwrapErrorWithQuery(outer)
		assert.ErrorIs(t, unwrapped, rollbackErr)
		assert.ErrorIs(t, unwrapped, original)
		assert.NotContains(t, unwrapped.Error(), "secret invoice")
	})

	t.Run("custom As wrapper without Unwrap still strips query", func(t *testing.T) {
		// An error type that delegates errors.As via As(any) bool without
		// implementing Unwrap() matches errors.AsType[errWithQuery]; it must
		// still have the query stripped instead of being returned unchanged.
		wrapped := WrapErrorWithQuery(original, "INSERT INTO invoice VALUES ($1)", []any{"secret invoice"}, formatter)
		outer := asOnlyError{cause: wrapped}
		require.Contains(t, outer.Error(), "secret invoice")

		unwrapped := UnwrapErrorWithQuery(outer)
		assert.Same(t, original, unwrapped)
		assert.NotContains(t, unwrapped.Error(), "secret invoice")
	})
}

type asOnlyError struct {
	cause error
}

func (e asOnlyError) Error() string      { return "outer: " + e.cause.Error() }
func (e asOnlyError) As(target any) bool { return errors.As(e.cause, target) }

// keepQueryFormatter implements QueryInErrorsOmitter but opts in to
// queries in errors, covering the false case of the interface.
type keepQueryFormatter struct {
	StdQueryFormatter
}

func (keepQueryFormatter) OmitQueryInErrors() bool { return false }

func TestWrapErrorWithQueryIfConfigured_OmitterReturningFalse(t *testing.T) {
	// Implementing QueryInErrorsOmitter must not be enough to opt out,
	// only the returned value decides. Otherwise a QueryFormatter could
	// not make the decision per connection or at runtime.
	original := errors.New("original error")
	keeping := keepQueryFormatter{StdQueryFormatter{PlaceholderPosPrefix: "$"}}

	err := WrapErrorWithQueryIfConfigured(original, "INSERT INTO invoice VALUES ($1)", []any{"visible arg"}, keeping)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "INSERT INTO invoice")
	assert.Contains(t, err.Error(), "visible arg")
}

func TestWrapErrorWithQuery_AlreadyWrappedInErrorChain(t *testing.T) {
	// The already-wrapped check uses errors.AsType and therefore also finds
	// a query wrapping deeper in the chain. Without this an error that
	// passed through an outer fmt.Errorf on its way up would collect a
	// second query and print both.
	original := errors.New("original error")
	formatter := StdQueryFormatter{PlaceholderPosPrefix: "$"}
	wrapped := WrapErrorWithQuery(original, "SELECT 1", nil, formatter)
	outer := fmt.Errorf("storing invoice: %w", wrapped)

	result := WrapErrorWithQuery(outer, "SELECT 2", nil, formatter)

	assert.Equal(t, outer, result)
	assert.NotContains(t, result.Error(), "SELECT 2")
}

// omitQueryTestRow is the struct written and read by
// TestWrapErrorWithQueryIfConfigured_PackageFunctions.
// Its Data field carries the value that must not leak into errors.
type omitQueryTestRow struct {
	TableName `db:"invoice"`

	ID   int64  `db:"id,primarykey"`
	Data string `db:"data"`
}

// Value: protects=every exec/query/insert/update/upsert/delete function of the
// package keeps query and args out of its errors on a ConnectionWithoutQueryInErrors;
// fails_when=any of their WrapErrorWithQueryIfConfigured call sites (first call,
// cached call, prepared statement, batch transaction, prepare error or zero rows
// affected) is switched back to WrapErrorWithQuery or a new one is added without
// the opt-out; why_new=existing tests only cover Exec, QueryRow, db.Prepare and
// db.Exec, leaving about 30 call sites unprotected; seam=none; no_claim=errors that
// do not originate from a query, like reflection or query building errors.
//
// The opt-out is only as strong as its weakest call site: a single function
// still using WrapErrorWithQuery puts the secret argument back into the logs.
// Every case runs twice per connection because the struct functions take a
// different branch once their query is cached, and first against the
// unwrapped connection to prove that the case reaches a query error at all.
func TestWrapErrorWithQueryIfConfigured_PackageFunctions(t *testing.T) {
	const secret = "secret invoice"
	mockErr := errors.New("mock error")
	refl := NewTaggedStructReflector()
	builder := testUpsertBuilder{}
	row := omitQueryTestRow{ID: 1, Data: secret}
	threeRows := []omitQueryTestRow{{ID: 1, Data: secret}, {ID: 2, Data: secret}, {ID: 3, Data: secret}}
	const selectQuery = /*sql*/ `SELECT id, data FROM invoice WHERE data = $1`

	type testCase struct {
		name string
		// configure adjusts the base MockConn for the call site under test
		configure func(base *MockConn)
		wantErr   error
		run       func(ctx context.Context, conn Connection) error
	}
	failPrepare := func(base *MockConn) {
		base.MockPrepare = func(ctx context.Context, query string) (Stmt, error) { return nil, mockErr }
	}
	tests := []testCase{
		{name: "ExecRowsAffected", run: func(ctx context.Context, conn Connection) error {
			_, err := ExecRowsAffected(ctx, conn, conn, /*sql*/ `DELETE FROM invoice WHERE data = $1`, secret)
			return err
		}},
		{name: "ExecStmt", run: func(ctx context.Context, conn Connection) error {
			exec, closeStmt, err := ExecStmt(ctx, conn, conn, /*sql*/ `DELETE FROM invoice WHERE data = $1`)
			if err != nil {
				return err
			}
			defer closeStmt() //nolint:errcheck
			return exec(ctx, secret)
		}},
		{name: "ExecStmt prepare error", configure: failPrepare, run: func(ctx context.Context, conn Connection) error {
			_, _, err := ExecStmt(ctx, conn, conn, /*sql*/ `DELETE FROM invoice WHERE data = 'secret invoice'`)
			return err
		}},
		{name: "ExecRowsAffectedStmt", run: func(ctx context.Context, conn Connection) error {
			exec, closeStmt, err := ExecRowsAffectedStmt(ctx, conn, conn, /*sql*/ `DELETE FROM invoice WHERE data = $1`)
			if err != nil {
				return err
			}
			defer closeStmt() //nolint:errcheck
			_, err = exec(ctx, secret)
			return err
		}},
		{name: "ExecRowsAffectedStmt prepare error", configure: failPrepare, run: func(ctx context.Context, conn Connection) error {
			_, _, err := ExecRowsAffectedStmt(ctx, conn, conn, /*sql*/ `DELETE FROM invoice WHERE data = 'secret invoice'`)
			return err
		}},
		{name: "Insert", run: func(ctx context.Context, conn Connection) error {
			return Insert(ctx, conn, builder, conn, "invoice", Values{"data": secret})
		}},
		{name: "InsertUnique", run: func(ctx context.Context, conn Connection) error {
			_, err := InsertUnique(ctx, conn, builder, conn, "invoice", Values{"data": secret}, "data")
			return err
		}},
		{name: "InsertRowStruct", run: func(ctx context.Context, conn Connection) error {
			return InsertRowStruct(ctx, conn, refl, builder, conn, row)
		}},
		{name: "InsertRowStructStmt", run: func(ctx context.Context, conn Connection) error {
			insert, closeStmt, err := InsertRowStructStmt[omitQueryTestRow](ctx, conn, refl, builder, conn)
			if err != nil {
				return err
			}
			defer closeStmt() //nolint:errcheck
			return insert(ctx, row)
		}},
		{name: "InsertUniqueRowStruct", run: func(ctx context.Context, conn Connection) error {
			_, err := InsertUniqueRowStruct(ctx, conn, refl, builder, conn, row, "id")
			return err
		}},
		{name: "InsertRowStructs single batch", run: func(ctx context.Context, conn Connection) error {
			return InsertRowStructs(ctx, conn, refl, builder, conn, threeRows)
		}},
		{
			name: "InsertRowStructs prepared full batches",
			// 2 columns per row and MaxArgs 2 make 3 full batches of 1 row
			configure: func(base *MockConn) { base.MockMaxArgs = 2 },
			run: func(ctx context.Context, conn Connection) error {
				return InsertRowStructs(ctx, conn, refl, builder, conn, threeRows)
			},
		},
		{
			name: "InsertRowStructs single full batch",
			// MaxArgs 4 makes 1 full batch of 2 rows and a remainder of 1 row
			configure: func(base *MockConn) { base.MockMaxArgs = 4 },
			run: func(ctx context.Context, conn Connection) error {
				return InsertRowStructs(ctx, conn, refl, builder, conn, threeRows)
			},
		},
		{
			name: "InsertRowStructs remainder batch",
			configure: func(base *MockConn) {
				base.MockMaxArgs = 4
				// Let the 2 row full batch with 4 placeholders succeed
				// so the 1 row remainder batch is reached and fails.
				base.MockExec = func(ctx context.Context, query string, args ...any) error {
					if len(args) == 4 {
						return nil
					}
					return mockErr
				}
			},
			run: func(ctx context.Context, conn Connection) error {
				return InsertRowStructs(ctx, conn, refl, builder, conn, threeRows)
			},
		},
		{name: "Update", run: func(ctx context.Context, conn Connection) error {
			return Update(ctx, conn, builder, conn, "invoice", Values{"data": secret}, "id = $1", 1)
		}},
		{name: "UpdateRowStruct", run: func(ctx context.Context, conn Connection) error {
			return UpdateRowStruct(ctx, conn, refl, builder, conn, row)
		}},
		{name: "UpdateRowStructStmt", run: func(ctx context.Context, conn Connection) error {
			update, closeStmt, err := UpdateRowStructStmt[omitQueryTestRow](ctx, conn, refl, builder, conn)
			if err != nil {
				return err
			}
			defer closeStmt() //nolint:errcheck
			return update(ctx, row)
		}},
		{name: "UpsertRowStruct", run: func(ctx context.Context, conn Connection) error {
			return UpsertRowStruct(ctx, conn, refl, builder, conn, row)
		}},
		{name: "UpsertRowStructStmt", run: func(ctx context.Context, conn Connection) error {
			upsert, closeStmt, err := UpsertRowStructStmt[omitQueryTestRow](ctx, conn, refl, builder, conn)
			if err != nil {
				return err
			}
			defer closeStmt() //nolint:errcheck
			return upsert(ctx, row)
		}},
		{name: "DeleteRowStruct", run: func(ctx context.Context, conn Connection) error {
			return DeleteRowStruct(ctx, conn, refl, builder, conn, omitQueryTestRow{ID: 1, Data: secret})
		}},
		{
			name: "DeleteRowStruct no rows affected",
			configure: func(base *MockConn) {
				base.MockExecRowsAffected = func(ctx context.Context, query string, args ...any) (int64, error) { return 0, nil }
			},
			wantErr: sql.ErrNoRows,
			run: func(ctx context.Context, conn Connection) error {
				return DeleteRowStruct(ctx, conn, refl, builder, conn, omitQueryTestRow{ID: 1, Data: secret})
			},
		},
		{name: "DeleteRowStructStmt", run: func(ctx context.Context, conn Connection) error {
			del, closeStmt, err := DeleteRowStructStmt[omitQueryTestRow](ctx, conn, refl, builder, conn)
			if err != nil {
				return err
			}
			defer closeStmt() //nolint:errcheck
			return del(ctx, row)
		}},
		{
			name: "DeleteRowStructStmt no rows affected",
			configure: func(base *MockConn) {
				base.MockExecRowsAffected = func(ctx context.Context, query string, args ...any) (int64, error) { return 0, nil }
			},
			wantErr: sql.ErrNoRows,
			run: func(ctx context.Context, conn Connection) error {
				del, closeStmt, err := DeleteRowStructStmt[omitQueryTestRow](ctx, conn, refl, builder, conn)
				if err != nil {
					return err
				}
				defer closeStmt() //nolint:errcheck
				return del(ctx, row)
			},
		},
		{name: "QueryRowAsStmt", run: func(ctx context.Context, conn Connection) error {
			query, closeStmt, err := QueryRowAsStmt[omitQueryTestRow](ctx, conn, refl, conn, selectQuery)
			if err != nil {
				return err
			}
			defer closeStmt() //nolint:errcheck
			_, err = query(ctx, secret)
			return err
		}},
		{name: "QueryRowAsStmt prepare error", configure: failPrepare, run: func(ctx context.Context, conn Connection) error {
			_, _, err := QueryRowAsStmt[omitQueryTestRow](ctx, conn, refl, conn, /*sql*/ `SELECT id FROM invoice WHERE data = 'secret invoice'`)
			return err
		}},
		{name: "QueryRowAsMap", run: func(ctx context.Context, conn Connection) error {
			_, err := QueryRowAsMap[string, any](ctx, conn, conn, selectQuery, secret)
			return err
		}},
		{name: "QueryRowsAsMapSlice", run: func(ctx context.Context, conn Connection) error {
			_, err := QueryRowsAsMapSlice(ctx, conn, conn, nil, UnlimitedMaxNumRows, selectQuery, secret)
			return err
		}},
		{name: "QueryRowsAsSlice", run: func(ctx context.Context, conn Connection) error {
			_, err := QueryRowsAsSlice[omitQueryTestRow](ctx, conn, refl, conn, UnlimitedMaxNumRows, selectQuery, secret)
			return err
		}},
		{name: "QueryRowsAsStrings", run: func(ctx context.Context, conn Connection) error {
			_, err := QueryRowsAsStrings(ctx, conn, conn, UnlimitedMaxNumRows, selectQuery, secret)
			return err
		}},
		{name: "QueryStructCallback", run: func(ctx context.Context, conn Connection) error {
			return QueryStructCallback(ctx, conn, refl, conn, func(omitQueryTestRow) error { return nil }, selectQuery, secret)
		}},
		{name: "QueryCallback", run: func(ctx context.Context, conn Connection) error {
			return QueryCallback(ctx, conn, refl, conn, func(omitQueryTestRow) {}, selectQuery, secret)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base := NewMockConn(NewQueryFormatter("$"))
			base.MockExec = func(ctx context.Context, query string, args ...any) error { return mockErr }
			base.MockExecRowsAffected = func(ctx context.Context, query string, args ...any) (int64, error) { return 0, mockErr }
			base.MockQuery = func(ctx context.Context, query string, args ...any) Rows { return NewErrRows(mockErr) }
			if tt.configure != nil {
				tt.configure(base)
			}
			wantErr := tt.wantErr
			if wantErr == nil {
				wantErr = mockErr
			}

			for i := range 2 {
				err := tt.run(t.Context(), base)
				require.ErrorIs(t, err, wantErr, "call %d on unwrapped connection", i)
				require.Contains(t, err.Error(), " from query: ", "call %d on unwrapped connection must reach a query error", i)

				wrapped := ConnectionWithoutQueryInErrors(base)
				err = tt.run(t.Context(), wrapped)
				require.ErrorIs(t, err, wantErr, "call %d on wrapped connection", i)
				assert.NotContains(t, err.Error(), " from query: ", "call %d on wrapped connection", i)
				assert.NotContains(t, err.Error(), secret, "call %d on wrapped connection", i)
			}
		})
	}
}
