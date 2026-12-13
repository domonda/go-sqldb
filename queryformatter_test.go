package sqldb

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConnectionWithoutPlaceholderSubstitution(t *testing.T) {
	base := NewMockConn(NewQueryFormatter("$"))

	t.Run("base substitutes placeholders", func(t *testing.T) {
		q, err := base.SubstitutePlaceholders("SELECT $1", []any{42})
		require.NoError(t, err)
		assert.Equal(t, "SELECT 42", q)
	})

	t.Run("wrapped connection keeps placeholders intact", func(t *testing.T) {
		wrapped := ConnectionWithoutPlaceholderSubstitution(base)
		q, err := wrapped.SubstitutePlaceholders("SELECT $1", []any{42})
		require.NoError(t, err)
		assert.Equal(t, "SELECT $1", q)
	})

	t.Run("non-formatter Connection methods pass through", func(t *testing.T) {
		wrapped := ConnectionWithoutPlaceholderSubstitution(base)
		// FormatPlaceholder is promoted from the embedded Connection.
		assert.Equal(t, "$1", wrapped.FormatPlaceholder(0))
	})

	t.Run("wrapping an already wrapped connection returns it unchanged", func(t *testing.T) {
		// Wrapping must be idempotent so that repeated calls on the way
		// through several layers don't stack wrappers that each add
		// another Begin indirection.
		wrapped := ConnectionWithoutPlaceholderSubstitution(base)
		assert.Equal(t, wrapped, ConnectionWithoutPlaceholderSubstitution(wrapped))
	})

	t.Run("Begin returns a wrapped transaction", func(t *testing.T) {
		wrapped := ConnectionWithoutPlaceholderSubstitution(base)
		tx, err := wrapped.Begin(t.Context(), 1, nil)
		require.NoError(t, err)
		// The returned transaction must keep placeholders intact, otherwise
		// queries inside db.Transaction(...) would leak argument values
		// into error messages and logs.
		q, err := tx.SubstitutePlaceholders("SELECT $1", []any{42})
		require.NoError(t, err)
		assert.Equal(t, "SELECT $1", q)
	})

	t.Run("Begin error propagates", func(t *testing.T) {
		wrapped := ConnectionWithoutPlaceholderSubstitution(base)
		// id == 0 is rejected by MockConn.Begin.
		_, err := wrapped.Begin(t.Context(), 0, nil)
		require.Error(t, err)
	})
}

func TestConnectionWithoutQueryInErrors(t *testing.T) {
	base := NewMockConn(NewQueryFormatter("$"))
	base.MockExec = func(ctx context.Context, query string, args ...any) error {
		return errors.New("mock exec error")
	}
	const query = /*sql*/ `INSERT INTO invoice (data) VALUES ($1)`

	t.Run("base connection puts query and args into errors", func(t *testing.T) {
		err := Exec(t.Context(), base, base, query, "secret invoice")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "secret invoice")
	})

	t.Run("wrapped connection keeps query and args out of errors", func(t *testing.T) {
		wrapped := ConnectionWithoutQueryInErrors(base)
		err := Exec(t.Context(), wrapped, wrapped, query, "secret invoice")
		require.Error(t, err)
		assert.Equal(t, "mock exec error", err.Error())
	})

	t.Run("wrapping an already wrapped connection returns it unchanged", func(t *testing.T) {
		wrapped := ConnectionWithoutQueryInErrors(base)
		assert.Equal(t, wrapped, ConnectionWithoutQueryInErrors(wrapped))
	})

	t.Run("non-formatter Connection methods pass through", func(t *testing.T) {
		wrapped := ConnectionWithoutQueryInErrors(base)
		// FormatPlaceholder is promoted from the embedded Connection.
		assert.Equal(t, "$1", wrapped.FormatPlaceholder(0))
		// Placeholders are still substituted for logging and debugging,
		// only the error wrapping is affected.
		q, err := wrapped.SubstitutePlaceholders("SELECT $1", []any{42})
		require.NoError(t, err)
		assert.Equal(t, "SELECT 42", q)
	})

	t.Run("Begin returns a wrapped transaction", func(t *testing.T) {
		wrapped := ConnectionWithoutQueryInErrors(base)
		tx, err := wrapped.Begin(t.Context(), 1, nil)
		require.NoError(t, err)
		// The transaction must omit the query too, otherwise queries
		// inside db.Transaction(...) would leak argument values
		// into error messages and logs.
		execErr := Exec(t.Context(), tx, tx, query, "secret invoice")
		require.Error(t, execErr)
		assert.Equal(t, "mock exec error", execErr.Error())
	})

	t.Run("Begin error propagates", func(t *testing.T) {
		wrapped := ConnectionWithoutQueryInErrors(base)
		// id == 0 is rejected by MockConn.Begin.
		_, err := wrapped.Begin(t.Context(), 0, nil)
		require.Error(t, err)
	})
}

func TestStdQueryFormatter_FormatTableName(t *testing.T) {
	f := StdQueryFormatter{}
	tests := []struct {
		name    string
		want    string
		wantErr bool
	}{
		{name: "users", want: "users"},
		{name: "my_table", want: "my_table"},
		{name: "public.users", want: "public.users"},
		{name: "_private", want: "_private"},
		{name: "table123", want: "table123"},
		// Invalid table names
		{name: "", wantErr: true},
		{name: "123start", wantErr: true},
		{name: "has space", wantErr: true},
		{name: "has-dash", wantErr: true},
		{name: "two..dots", wantErr: true},
		{name: "a.b.c", wantErr: true},
		{name: ".table", wantErr: true},
		{name: "table.", wantErr: true},
		{name: "has$sign", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := f.FormatTableName(tt.name)
			if tt.wantErr {
				if err == nil {
					t.Errorf("expected error for %q", tt.name)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestStdQueryFormatter_FormatColumnName(t *testing.T) {
	f := StdQueryFormatter{}
	tests := []struct {
		name    string
		want    string
		wantErr bool
	}{
		{name: "id", want: "id"},
		{name: "user_name", want: "user_name"},
		{name: "_col", want: "_col"},
		{name: "Col123", want: "Col123"},
		// Invalid column names
		{name: "", wantErr: true},
		{name: "123start", wantErr: true},
		{name: "has space", wantErr: true},
		{name: "has.dot", wantErr: true},
		{name: "has-dash", wantErr: true},
		{name: "has$sign", wantErr: true},
		{name: "public.col", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := f.FormatColumnName(tt.name)
			if tt.wantErr {
				if err == nil {
					t.Errorf("expected error for %q", tt.name)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestStdQueryFormatter_FormatPlaceholder(t *testing.T) {
	t.Run("PostgreSQL style", func(t *testing.T) {
		f := NewQueryFormatter("$")
		tests := []struct {
			index int
			want  string
		}{
			{index: 0, want: "$1"},
			{index: 1, want: "$2"},
			{index: 9, want: "$10"},
		}
		for _, tt := range tests {
			if got := f.FormatPlaceholder(tt.index); got != tt.want {
				t.Errorf("FormatPlaceholder(%d) = %q, want %q", tt.index, got, tt.want)
			}
		}
	})

	t.Run("SQL Server style", func(t *testing.T) {
		f := NewQueryFormatter("@p")
		if got := f.FormatPlaceholder(0); got != "@p1" {
			t.Errorf("got %q, want @p1", got)
		}
		if got := f.FormatPlaceholder(2); got != "@p3" {
			t.Errorf("got %q, want @p3", got)
		}
	})

	t.Run("MySQL style (uniform ?)", func(t *testing.T) {
		f := StdQueryFormatter{} // empty prefix
		if got := f.FormatPlaceholder(0); got != "?" {
			t.Errorf("got %q, want ?", got)
		}
		if got := f.FormatPlaceholder(5); got != "?" {
			t.Errorf("got %q, want ?", got)
		}
	})

	t.Run("Oracle style", func(t *testing.T) {
		f := NewQueryFormatter(":")
		if got := f.FormatPlaceholder(0); got != ":1" {
			t.Errorf("got %q, want :1", got)
		}
		if got := f.FormatPlaceholder(2); got != ":3" {
			t.Errorf("got %q, want :3", got)
		}
	})

}

func TestStdQueryFormatter_FormatStringLiteral(t *testing.T) {
	f := StdQueryFormatter{}
	tests := []struct {
		name string
		str  string
		want string
	}{
		{name: "simple", str: "hello", want: "'hello'"},
		{name: "empty", str: "", want: "''"},
		{name: "with single quote", str: "it's", want: "'it''s'"},
		{name: "with backslash", str: `path\to`, want: `'path\to'`},
		{name: "with backslash quote", str: `Erik\'s`, want: `'Erik\''s'`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := f.FormatStringLiteral(tt.str); got != tt.want {
				t.Errorf("FormatStringLiteral(%q) = %q, want %q", tt.str, got, tt.want)
			}
		})
	}
}

func TestStdQueryFormatter_MaxArgs(t *testing.T) {
	f := StdQueryFormatter{}
	if got := f.MaxArgs(); got != 65535 {
		t.Errorf("MaxArgs() = %d, want 65535", got)
	}
}

func TestQuoteStringLiteral(t *testing.T) {
	tests := []struct {
		str  string
		want string
	}{
		// basic cases
		{str: ``, want: `''`},
		{str: `hello`, want: `'hello'`},
		// single-quote chars are doubled — each literal ' in the input becomes '' in SQL
		{str: `''`, want: `''''''`},
		{str: `'''`, want: `''''''''`},
		{str: `'a'b'c'`, want: `'''a''b''c'''`},
		{str: `'Hello`, want: `'''Hello'`},
		{str: `World'`, want: `'World'''`},
		{str: `Erik's String`, want: `'Erik''s String'`},
		// strings that happen to look like pre-quoted SQL must still escape all quotes
		{str: `'Erik's String'`, want: `'''Erik''s String'''`},
		{str: `'Erik''s String'`, want: `'''Erik''''s String'''`},
		// backslashes are literal (ANSI SQL standard)
		{str: `path\to`, want: `'path\to'`},
		{str: `Erik\'s String`, want: `'Erik\''s String'`},
		{str: `'Erik\'s String'`, want: `'''Erik\''s String'''`},
	}
	for _, tt := range tests {
		t.Run(tt.str, func(t *testing.T) {
			got := QuoteStringLiteral(tt.str)
			require.Equal(t, tt.want, got, "QuoteStringLiteral(%#v)", tt.str)
		})
	}
}

// errTestPinned is returned by pinnerConn.Conn to prove that the
// ConnPinner implementation was reached.
var errTestPinned = errors.New("pinned")

// pinnerConn is a Connection that also implements the optional
// ConnPinner interface, used to verify what the Connection wrappers
// expose of the connection they wrap.
type pinnerConn struct {
	*MockConn
}

func (pinnerConn) Conn(ctx context.Context) (PinnedConnection, error) {
	return nil, errTestPinned
}

func TestConnectionWrappers_HideOptionalInterfaces(t *testing.T) {
	base := pinnerConn{NewMockConn(NewQueryFormatter("$"))}

	t.Run("optional interfaces are available on the unwrapped connection", func(t *testing.T) {
		_, err := PinConn(t.Context(), base)
		assert.ErrorIs(t, err, errTestPinned)
		assert.Implements(t, (*ListenerConnection)(nil), base)
	})

	for _, tt := range []struct {
		name    string
		wrapped Connection
	}{
		{name: "ConnectionWithoutQueryInErrors", wrapped: ConnectionWithoutQueryInErrors(base)},
		{name: "ConnectionWithoutPlaceholderSubstitution", wrapped: ConnectionWithoutPlaceholderSubstitution(base)},
	} {
		t.Run(tt.name+" hides them", func(t *testing.T) {
			// Documented caveat of both wrappers: they embed the Connection
			// interface and therefore expose only its method set. Callers
			// that need ConnPinner or ListenerConnection must keep a
			// reference to the unwrapped connection, so this failure mode
			// must stay visible as an ErrUnsupported instead of silently
			// running on a different session.
			_, err := PinConn(t.Context(), tt.wrapped)
			assert.ErrorIs(t, err, errors.ErrUnsupported)
			assert.NotImplements(t, (*ListenerConnection)(nil), tt.wrapped)
		})
	}
}

func TestConnectionWithoutQueryInErrors_Row(t *testing.T) {
	base := NewMockConn(NewQueryFormatter("$"))
	base.MockQuery = func(ctx context.Context, query string, args ...any) Rows {
		return NewErrRows(errors.New("mock query error"))
	}
	const query = /*sql*/ `SELECT data FROM invoice WHERE data = $1`

	t.Run("base connection puts query and args into the Row error", func(t *testing.T) {
		row := QueryRow(t.Context(), base, nil, base, query, "secret invoice")
		var data string
		err := row.Scan(&data)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "secret invoice")
	})

	t.Run("wrapped connection keeps query and args out of the Row error", func(t *testing.T) {
		// Row keeps its own reference to the QueryFormatter it was
		// created with, so the opt-out has to survive into Row.Scan,
		// which is where most query errors surface.
		wrapped := ConnectionWithoutQueryInErrors(base)
		row := QueryRow(t.Context(), wrapped, nil, wrapped, query, "secret invoice")
		var data string
		err := row.Scan(&data)
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "secret invoice")
		assert.NotContains(t, err.Error(), "SELECT data FROM invoice")
	})

	t.Run("wrapped connection keeps query and args out of Row.Columns errors", func(t *testing.T) {
		wrapped := ConnectionWithoutQueryInErrors(base)
		row := QueryRow(t.Context(), wrapped, nil, wrapped, query, "secret invoice")
		_, err := row.Columns()
		require.Error(t, err)
		assert.Equal(t, "mock query error", err.Error())
	})
}

func TestConnectionWrappersCombined(t *testing.T) {
	base := NewMockConn(NewQueryFormatter("$"))
	base.MockExec = func(ctx context.Context, query string, args ...any) error {
		return errors.New("mock exec error")
	}
	const query = /*sql*/ `INSERT INTO invoice (data) VALUES ($1)`

	t.Run("query omission outermost keeps both behaviors", func(t *testing.T) {
		// ConnectionWithoutQueryInErrors is the outer wrapper, so its
		// OmitQueryInErrors is part of the method set while
		// SubstitutePlaceholders is promoted from the inner wrapper.
		conn := ConnectionWithoutQueryInErrors(ConnectionWithoutPlaceholderSubstitution(base))

		q, err := conn.SubstitutePlaceholders("SELECT $1", []any{42})
		require.NoError(t, err)
		assert.Equal(t, "SELECT $1", q)

		execErr := Exec(t.Context(), conn, conn, query, "secret invoice")
		require.Error(t, execErr)
		assert.Equal(t, "mock exec error", execErr.Error())
	})

	t.Run("placeholder wrapper outermost keeps both behaviors", func(t *testing.T) {
		// OmitQueryInErrors is not part of the Connection method set, so it
		// is not promoted from the inner wrapper. The placeholder wrapper
		// forwards it explicitly, which makes the composition order
		// irrelevant.
		conn := ConnectionWithoutPlaceholderSubstitution(ConnectionWithoutQueryInErrors(base))

		omitter, isOmitter := conn.(QueryInErrorsOmitter)
		require.True(t, isOmitter)
		assert.True(t, omitter.OmitQueryInErrors())

		q, err := conn.SubstitutePlaceholders("SELECT $1", []any{42})
		require.NoError(t, err)
		assert.Equal(t, "SELECT $1", q)

		execErr := Exec(t.Context(), conn, conn, query, "secret invoice")
		require.Error(t, execErr)
		assert.Equal(t, "mock exec error", execErr.Error())
	})

	t.Run("placeholder wrapper outermost keeps both behaviors in transactions", func(t *testing.T) {
		// The placeholder wrapper's Begin wraps the transaction returned by
		// the inner wrapper's Begin, which is itself wrapped, so the
		// forwarded opt-out must survive into the transaction.
		conn := ConnectionWithoutPlaceholderSubstitution(ConnectionWithoutQueryInErrors(base))

		tx, err := conn.Begin(t.Context(), 1, nil)
		require.NoError(t, err)

		omitter, isOmitter := tx.(QueryInErrorsOmitter)
		require.True(t, isOmitter)
		assert.True(t, omitter.OmitQueryInErrors())

		execErr := Exec(t.Context(), tx, tx, query, "secret invoice")
		require.Error(t, execErr)
		assert.Equal(t, "mock exec error", execErr.Error())
	})

	t.Run("placeholder wrapper alone does not omit the query", func(t *testing.T) {
		// The forwarded OmitQueryInErrors must report false when the
		// wrapped connection does not opt out, so the placeholder wrapper
		// on its own keeps the query in errors and withholds only the args.
		conn := ConnectionWithoutPlaceholderSubstitution(base)

		omitter, isOmitter := conn.(QueryInErrorsOmitter)
		require.True(t, isOmitter)
		assert.False(t, omitter.OmitQueryInErrors())

		execErr := Exec(t.Context(), conn, conn, query, "secret invoice")
		require.Error(t, execErr)
		assert.Contains(t, execErr.Error(), "INSERT INTO invoice")
		assert.NotContains(t, execErr.Error(), "secret invoice")
	})

	// Value: protects=the placeholder wrapper forwards the value returned by
	// the wrapped connection's OmitQueryInErrors, not just whether it implements
	// QueryInErrorsOmitter; fails_when=the forwarding is simplified to
	// `_, ok := c.Connection.(QueryInErrorsOmitter); return ok`; why_new=the
	// other subtests only wrap connections that either don't implement the
	// interface or always return true, so that simplification passes them;
	// seam=none; no_claim=how a connection decides its OmitQueryInErrors value.
	t.Run("placeholder wrapper forwards an opt-in of the wrapped connection", func(t *testing.T) {
		// A connection may implement QueryInErrorsOmitter and still decide
		// to keep queries in errors, like WrapErrorWithQueryIfConfigured
		// honors for a QueryFormatter. Wrapping it must not flip that.
		conn := ConnectionWithoutPlaceholderSubstitution(keepQueryConn{base})

		omitter, isOmitter := conn.(QueryInErrorsOmitter)
		require.True(t, isOmitter)
		assert.False(t, omitter.OmitQueryInErrors())

		execErr := Exec(t.Context(), conn, conn, query, "secret invoice")
		require.Error(t, execErr)
		assert.Contains(t, execErr.Error(), "INSERT INTO invoice")
	})
}

// keepQueryConn is a Connection that implements QueryInErrorsOmitter
// but opts in to queries in errors.
type keepQueryConn struct {
	*MockConn
}

func (keepQueryConn) OmitQueryInErrors() bool { return false }
