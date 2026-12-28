package sqldb

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"
)

// Keys converts the values that rows are found by into the kind of their column where the
// database compares text and numbers loosely: for MySQL the number 5 equals the text
// '05', and the text '12-A' equals the number 12. Other databases need no conversion.
type Keys struct {
	columns []string
	numeric []bool // by column; nil: values stay as they are
}

// Keys reads the types of the key columns of a table, if the database needs them.
func (d Dialect) Keys(ctx context.Context, db *sql.DB, table string, columns []string) (*Keys, error) {
	k := &Keys{columns: columns}
	if !d.looseKeys {
		return k, nil
	}
	rows, err := db.QueryContext(ctx, fmt.Sprintf("SELECT %s FROM %s WHERE 1 = 0",
		d.list(columns, func(_ int, c string) string { return d.Quote(c) }), d.Quote(table)))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", table, err)
	}
	defer func() { _ = rows.Close() }()
	types, err := rows.ColumnTypes()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", table, err)
	}
	for _, t := range types {
		k.numeric = append(k.numeric, isNumeric(t.DatabaseTypeName()))
	}
	return k, rows.Err()
}

// Arg returns the value (of Arg) to compare the i-th key column with.
func (k *Keys) Arg(i int, v any) (any, error) {
	if k == nil || k.numeric == nil {
		return v, nil
	}
	if k.numeric[i] {
		if s, ok := v.(string); ok {
			if _, err := decimal.NewFromString(strings.TrimSpace(s)); err != nil {
				return nil, fmt.Errorf("%q is not a number, but the column %s is one", s, k.columns[i])
			}
		}
		return v, nil
	}
	switch v := v.(type) {
	case int64:
		return strconv.FormatInt(v, 10), nil
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64), nil
	case bool:
		if v {
			return "1", nil
		}
		return "0", nil
	}
	return v, nil
}

// isNumeric reports whether a declared column type of MySQL is a number.
func isNumeric(declared string) bool {
	return slices.Contains([]string{"TINYINT", "SMALLINT", "MEDIUMINT", "INT", "BIGINT", "DECIMAL", "FLOAT", "DOUBLE", "YEAR", "BIT"},
		strings.TrimPrefix(strings.ToUpper(declared), "UNSIGNED "))
}
