package postgres

import (
	"fmt"
	"strings"

	"mayfly-go/internal/db/dbm/dbi"

	"github.com/spf13/cast"
)

type pgIndexCapabilities struct {
	Include          bool
	NullsNotDistinct bool
	AccessMethods    map[string]bool
}

func (msg *SQLGenerator) resolveIndexCapabilities() (pgIndexCapabilities, error) {
	if msg.indexCapabilities != nil {
		return *msg.indexCapabilities, nil
	}
	result := pgIndexCapabilities{AccessMethods: make(map[string]bool)}
	_, rows, err := msg.di.Query("SELECT amname FROM pg_catalog.pg_am")
	if err != nil {
		return pgIndexCapabilities{}, err
	}
	for _, row := range rows {
		result.AccessMethods[strings.ToLower(cast.ToString(row["amname"]))] = true
	}

	_, _, err = msg.di.Query("SELECT indnkeyatts FROM pg_catalog.pg_index LIMIT 0")
	if err == nil {
		result.Include = true
	} else if !isPgCapabilityError(err) {
		return pgIndexCapabilities{}, err
	}
	_, _, err = msg.di.Query("SELECT indnullsnotdistinct FROM pg_catalog.pg_index LIMIT 0")
	if err == nil {
		result.NullsNotDistinct = true
	} else if !isPgCapabilityError(err) {
		return pgIndexCapabilities{}, err
	}
	return result, nil
}

func validatePgIndexCapabilities(index dbi.Index, capabilities pgIndexCapabilities) error {
	method := strings.ToLower(index.IndexType)
	if method == "" {
		method = "btree"
	}
	if !capabilities.AccessMethods[method] {
		return fmt.Errorf("%w: target PostgreSQL instance has no access method [%s]", dbi.ErrUnsupportedSQL, index.IndexType)
	}
	hasInclude := strings.Contains(strings.ToUpper(index.Definition), " INCLUDE (")
	for _, column := range index.Columns {
		hasInclude = hasInclude || column.Include
	}
	if hasInclude && !capabilities.Include {
		return fmt.Errorf("%w: target PostgreSQL instance does not support INCLUDE indexes", dbi.ErrUnsupportedSQL)
	}
	if strings.Contains(strings.ToUpper(index.Definition), "NULLS NOT DISTINCT") && !capabilities.NullsNotDistinct {
		return fmt.Errorf("%w: target PostgreSQL instance does not support NULLS NOT DISTINCT indexes", dbi.ErrUnsupportedSQL)
	}
	return nil
}

// rebindPgIndexDefinition 只替换 pg_get_indexdef 输出中的 ON <schema>.<table> 绑定，保留其余高级定义原文。
func rebindPgIndexDefinition(definition, targetSchema, targetTable string, quote func(string) string) (string, error) {
	if strings.TrimSpace(definition) == "" {
		return "", fmt.Errorf("%w: empty PostgreSQL index definition", dbi.ErrUnsupportedSQL)
	}
	on := findUnquotedSQLKeyword(definition, "ON")
	if on < 0 {
		return "", fmt.Errorf("%w: PostgreSQL index definition has no ON clause", dbi.ErrUnsupportedSQL)
	}
	identifierStart := on + 2
	identifierEnd, err := scanQualifiedIdentifier(definition, identifierStart)
	if err != nil {
		return "", err
	}
	target := quote(targetTable)
	if strings.TrimSpace(targetSchema) != "" {
		target = quote(targetSchema) + "." + target
	}
	return definition[:identifierStart] + " " + target + definition[identifierEnd:], nil
}

// rebindPgForeignKeyDefinition 将 pg_get_constraintdef 输出中 REFERENCES 后的引用表替换为 targetTable，
// 保留列清单与 ON UPDATE/DELETE 等其余定义原文；用于复制表时把自引用外键改绑到新表。
func rebindPgForeignKeyDefinition(definition, targetTable string, quote func(string) string) (string, error) {
	if strings.TrimSpace(definition) == "" {
		return "", fmt.Errorf("%w: empty PostgreSQL foreign key definition", dbi.ErrUnsupportedSQL)
	}
	references := findUnquotedSQLKeyword(definition, "REFERENCES")
	if references < 0 {
		return "", fmt.Errorf("%w: PostgreSQL foreign key definition has no REFERENCES clause", dbi.ErrUnsupportedSQL)
	}
	identifierStart := references + len("REFERENCES")
	identifierEnd, err := scanQualifiedIdentifier(definition, identifierStart)
	if err != nil {
		return "", err
	}
	return definition[:identifierStart] + " " + quote(targetTable) + definition[identifierEnd:], nil
}

func findUnquotedSQLKeyword(sql, keyword string) int {
	quote := byte(0)
	for i := 0; i < len(sql); i++ {
		ch := sql[i]
		if quote != 0 {
			if ch == quote {
				if quote == '"' && i+1 < len(sql) && sql[i+1] == '"' {
					i++
					continue
				}
				quote = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = ch
			continue
		}
		if !isSQLIdentifierStart(ch) || i+len(keyword) > len(sql) || !strings.EqualFold(sql[i:i+len(keyword)], keyword) {
			continue
		}
		beforeOK := i == 0 || !isSQLIdentifierPart(sql[i-1])
		after := i + len(keyword)
		afterOK := after == len(sql) || !isSQLIdentifierPart(sql[after])
		if beforeOK && afterOK {
			return i
		}
	}
	return -1
}

func scanQualifiedIdentifier(sql string, start int) (int, error) {
	position := skipSQLSpace(sql, start)
	end, err := scanSQLIdentifier(sql, position)
	if err != nil {
		return 0, err
	}
	position = skipSQLSpace(sql, end)
	if position < len(sql) && sql[position] == '.' {
		end, err = scanSQLIdentifier(sql, skipSQLSpace(sql, position+1))
		if err != nil {
			return 0, err
		}
	}
	return end, nil
}

func scanSQLIdentifier(sql string, start int) (int, error) {
	if start >= len(sql) {
		return 0, fmt.Errorf("%w: incomplete index table identifier", dbi.ErrUnsupportedSQL)
	}
	if sql[start] == '"' {
		for i := start + 1; i < len(sql); i++ {
			if sql[i] == '"' {
				if i+1 < len(sql) && sql[i+1] == '"' {
					i++
					continue
				}
				return i + 1, nil
			}
		}
		return 0, fmt.Errorf("%w: unterminated quoted index table identifier", dbi.ErrUnsupportedSQL)
	}
	end := start
	for end < len(sql) && isSQLIdentifierPart(sql[end]) {
		end++
	}
	if end == start {
		return 0, fmt.Errorf("%w: invalid index table identifier", dbi.ErrUnsupportedSQL)
	}
	return end, nil
}

func skipSQLSpace(sql string, start int) int {
	for start < len(sql) && (sql[start] == ' ' || sql[start] == '\t' || sql[start] == '\r' || sql[start] == '\n') {
		start++
	}
	return start
}

func isSQLIdentifierStart(ch byte) bool {
	return ch == '_' || ch >= 0x80 || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z'
}

func isSQLIdentifierPart(ch byte) bool {
	return isSQLIdentifierStart(ch) || ch >= '0' && ch <= '9' || ch == '$'
}
