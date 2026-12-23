package migration

import (
	"fmt"

	"gorm.io/gorm"
)

// alignPostgresSequences 将 PostgreSQL 每个 serial/identity 序列推进到不落后于表内最大 id。
//
// PostgreSQL 的序列只在 nextval 时递增，显式指定 id 的 INSERT 不会前移序列；种子数据与
// 迁移脚本大量使用固定 id，不校准会导致后续不指定 id 的 INSERT 从 1 开始撞主键。
// 校准只向前推进：空表跳过、序列已领先于最大 id 时不回退，避免删除行后复用已发出的 id。
func alignPostgresSequences(db *gorm.DB) error {
	// 单个 DO 块在服务端遍历当前 schema 的 serial/identity 序列；表名与列名都经 format 的 %I
	// 按标识符引用，不把目录值拼进客户端 SQL。
	err := db.Exec(`
DO $mayfly_align_sequences$
DECLARE
    r record;
    seq_reg regclass;
    max_id bigint;
    last_val bigint;
BEGIN
    FOR r IN
        SELECT c.table_schema, c.table_name, c.column_name,
               x.seq_reg AS seq_reg
        FROM information_schema.columns c
        CROSS JOIN LATERAL (
            SELECT pg_get_serial_sequence(quote_ident(c.table_schema) || '.' || quote_ident(c.table_name), c.column_name) AS seq_reg
        ) x
        WHERE c.table_schema = current_schema()
          AND x.seq_reg IS NOT NULL
    LOOP
        seq_reg := r.seq_reg::regclass;
        EXECUTE format('SELECT COALESCE(MAX(%I), 0)::bigint FROM %I.%I', r.column_name, r.table_schema, r.table_name) INTO max_id;
        IF max_id <= 0 THEN
            CONTINUE;
        END IF;
        last_val := COALESCE(pg_sequence_last_value(seq_reg), 0);
        IF last_val > max_id THEN
            CONTINUE;
        END IF;
        PERFORM setval(seq_reg, max_id, true);
    END LOOP;
END
$mayfly_align_sequences$;`).Error
	if err != nil {
		return fmt.Errorf("align postgres sequences failed: %w", err)
	}
	return nil
}
