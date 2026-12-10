// Package repository 是 MySQL 数据访问层：只包含 SQL 与行扫描，不含业务规则。
// 所有函数的第一个查询参数均为 DBTX，因此同一套 SQL 既能在事务内也能在事务外执行。
package repository

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/go-sql-driver/mysql"

	"familyhandover/internal/store"
)

// DBTX 是 store.DBTX 的别名；本包所有函数同时接受 *sql.DB 与 *sql.Tx。
type DBTX = store.DBTX

// ErrNotFound 查询结果为空。
var ErrNotFound = errors.New("record not found")

// rowScanner 由 *sql.Row 与 *sql.Rows 共同满足。
type rowScanner interface {
	Scan(dest ...any) error
}

// IsDuplicate 是否为唯一索引冲突（MySQL 1062）。
func IsDuplicate(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == 1062
}

// JSONArg 把值序列化为可写入 JSON 列的字符串参数；nil 写入 NULL。
// 注意必须转成 string：[]byte 会被驱动当作二进制串，MySQL 会拒绝写入 JSON 列。
func JSONArg(v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

// StrPtr 空串视为 NULL。
func StrPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// I64Ptr 0 视为 NULL。
func I64Ptr(n int64) *int64 {
	if n == 0 {
		return nil
	}
	return &n
}

// I64Int 指针转整数（nil → 0）。
func I64Int(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func isNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }
