package mysqlimport

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/go-sql-driver/mysql"
)

const (
	mysqlTimeLayout    = "2006-01-02 15:04:05.999999999"
	sqliteTimeLayout   = "2006-01-02 15:04:05.999999999-07:00"
	createdAtTolerance = time.Minute
)

var jst = time.FixedZone("Asia/Tokyo", 9*60*60)

// 旧 backend は SQL の NOW(6)（MySQL サーバの UTC）で書く列と、DSN の loc=Asia/Tokyo を通して Go から書く列が混在していた。
var columnsWrittenByNow = []string{"created_at", "updated_at", "settled_at"}

var tablesParentFirst = []string{
	"users",
	"user_identities",
	"sessions",
	"oauth_authorization_codes",
	"oauth_tokens",
	"events",
	"tickets",
	"ticket_participants",
	"recruitments",
	"recruitment_participants",
}

type TableReport struct {
	Table                     string
	Rows                      int
	CreatedAtMismatchesUUIDv7 int
}

func OpenSource(host, port, user, password, name string) (*sql.DB, error) {
	cfg := mysql.NewConfig()
	cfg.Net = "tcp"
	cfg.Addr = host + ":" + port
	cfg.User = user
	cfg.Passwd = password
	cfg.DBName = name
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, err
	}
	return sql.OpenDB(connector), nil
}

func Import(ctx context.Context, source, target *sql.DB) ([]TableReport, error) {
	src, err := source.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("MySQL に接続できない: %w", err)
	}
	defer func() { _ = src.Rollback() }()
	if err := checkSourceTables(ctx, src); err != nil {
		return nil, err
	}

	dst, err := target.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dst.Rollback() }()
	if err := checkTargetIsEmpty(ctx, dst); err != nil {
		return nil, err
	}

	reports := make([]TableReport, 0, len(tablesParentFirst))
	for _, table := range tablesParentFirst {
		report, err := importTable(ctx, src, dst, table)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", table, err)
		}
		reports = append(reports, report)
	}
	if err := dst.Commit(); err != nil {
		return nil, err
	}
	return reports, nil
}

func checkSourceTables(ctx context.Context, src *sql.Tx) error {
	tables, err := queryStrings(ctx, src, "SELECT table_name FROM information_schema.tables WHERE table_schema = DATABASE()")
	if err != nil {
		return err
	}
	slices.Sort(tables)
	if want := slices.Sorted(slices.Values(tablesParentFirst)); !slices.Equal(tables, want) {
		return fmt.Errorf("MySQL のテーブル構成が想定と異なる: %v, want %v", tables, want)
	}
	return nil
}

func checkTargetIsEmpty(ctx context.Context, dst *sql.Tx) error {
	for _, table := range tablesParentFirst {
		var n int
		if err := dst.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return fmt.Errorf("取り込み先の %s に %d 行ある。空の DB にだけ取り込める", table, n)
		}
	}
	return nil
}

func importTable(ctx context.Context, src, dst *sql.Tx, table string) (TableReport, error) {
	report := TableReport{Table: table}
	columns, err := queryStrings(ctx, dst, "SELECT name FROM pragma_table_info(?) ORDER BY cid", table)
	if err != nil {
		return report, err
	}
	source, err := readSource(ctx, src, table, columns)
	if err != nil {
		return report, err
	}

	placeholders := strings.TrimSuffix(strings.Repeat("?, ", len(columns)), ", ")
	insert := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", table, strings.Join(columns, ", "), placeholders)
	for _, row := range source {
		if _, err := dst.ExecContext(ctx, insert, row...); err != nil {
			return report, fmt.Errorf("書き込みに失敗: %w", err)
		}
		if createdAtMismatchesUUIDv7(columns, row) {
			report.CreatedAtMismatchesUUIDv7++
		}
	}
	report.Rows = len(source)

	if err := verifyTable(ctx, dst, table, columns, source); err != nil {
		return report, err
	}
	return report, nil
}

func readSource(ctx context.Context, src *sql.Tx, table string, columns []string) ([][]any, error) {
	rows, err := src.QueryContext(ctx, "SELECT * FROM "+table)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	types, err := rows.ColumnTypes()
	if err != nil {
		return nil, err
	}
	sourceColumns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	if !slices.Equal(slices.Sorted(slices.Values(sourceColumns)), slices.Sorted(slices.Values(columns))) {
		return nil, fmt.Errorf("列の構成が異なる: MySQL %v, SQLite %v", sourceColumns, columns)
	}

	var result [][]any
	for rows.Next() {
		raw := make([]sql.NullString, len(sourceColumns))
		dest := make([]any, len(raw))
		for i := range raw {
			dest[i] = &raw[i]
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		row := make([]any, len(columns))
		for i, name := range sourceColumns {
			value, err := convert(name, types[i].DatabaseTypeName(), raw[i])
			if err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
			row[slices.Index(columns, name)] = value
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func convert(column, mysqlType string, raw sql.NullString) (any, error) {
	if !raw.Valid {
		return nil, nil
	}
	if mysqlType != "DATETIME" {
		return raw.String, nil
	}
	location := jst
	if slices.Contains(columnsWrittenByNow, column) {
		location = time.UTC
	}
	return time.ParseInLocation(mysqlTimeLayout, raw.String, location)
}

func createdAtMismatchesUUIDv7(columns []string, row []any) bool {
	idIndex, createdAtIndex := slices.Index(columns, "id"), slices.Index(columns, "created_at")
	if idIndex < 0 {
		return false
	}
	parsed, err := uuid.Parse(row[idIndex].(string))
	if err != nil {
		return true
	}
	var millis int64
	for _, b := range parsed[:6] {
		millis = millis<<8 | int64(b)
	}
	return row[createdAtIndex].(time.Time).Sub(time.UnixMilli(millis)).Abs() > createdAtTolerance
}

func verifyTable(ctx context.Context, dst *sql.Tx, table string, columns []string, source [][]any) error {
	want := make(map[string]int, len(source))
	for _, row := range source {
		want[fingerprint(row)]++
	}

	texts := make([]string, len(columns))
	for i, name := range columns {
		texts[i] = "CAST(" + name + " AS TEXT)"
	}
	rows, err := dst.QueryContext(ctx, "SELECT "+strings.Join(texts, ", ")+" FROM "+table)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	got := make(map[string]int, len(source))
	for rows.Next() {
		row := make([]any, len(columns))
		dest := make([]any, len(columns))
		for i := range row {
			dest[i] = &row[i]
		}
		if err := rows.Scan(dest...); err != nil {
			return err
		}
		got[fingerprint(row)]++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !maps.Equal(got, want) {
		return errors.New("書き込んだ内容が MySQL の内容と一致しない")
	}
	return nil
}

func fingerprint(row []any) string {
	var b strings.Builder
	for _, value := range row {
		switch v := value.(type) {
		case nil:
			b.WriteString("NULL,")
		case time.Time:
			fmt.Fprintf(&b, "%q,", v.UTC().Format(sqliteTimeLayout))
		default:
			fmt.Fprintf(&b, "%q,", v)
		}
	}
	return b.String()
}

func queryStrings(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]string, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var result []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		result = append(result, s)
	}
	return result, rows.Err()
}
