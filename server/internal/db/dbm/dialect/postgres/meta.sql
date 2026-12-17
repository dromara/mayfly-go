--PGSQL_DB_SCHEMAS 库schemas
select
	n.nspname as "schemaName"
from
	pg_namespace n
where
	has_schema_privilege(n.nspname, 'USAGE')
	and n.nspname not like 'pg_%'
    and n.nspname not like 'dbms_%'
    and n.nspname not like 'utl_%'
	and n.nspname != 'information_schema'
order by
    n.nspname
---------------------------------------
--PGSQL_TABLE_INFO 表详细信息
SELECT DISTINCT
  c.relname AS "tableName",
  COALESCE(b.description, '') AS "tableComment",
  pg_total_relation_size(c.oid) AS "dataLength",
  pg_indexes_size(c.oid) AS "indexLength",
  psut.n_live_tup AS "tableRows"
FROM
  pg_class c
  LEFT JOIN pg_description b ON c.oid = b.objoid AND b.objsubid = 0
  JOIN pg_stat_user_tables psut ON psut.relid = c.oid
WHERE
  c.relkind = 'r'
  AND c.relnamespace = (
    SELECT
      oid
    FROM
      pg_namespace
    WHERE
      nspname = current_schema()
        {{if .tableNames}}
            and c.relname in ({{.tableNames}})
        {{end}}
  )
ORDER BY
  c.relname;
---------------------------------------
--PGSQL_TABLE_SEARCH 表名服务端搜索（ILIKE 下推，$1 为绑定模式；可选 LIMIT/OFFSET 由代码追加；schema 取 current_schema()，与 PGSQL_TABLE_INFO 同源）
-- ILIKE 而非 LIKE：pg 的 LIKE 区分大小写，会与 mysql 下推/无下推回退路径的「大小写不敏感」口径分叉（同输入两种结果）
SELECT DISTINCT
  c.relname AS "tableName",
  COALESCE(b.description, '') AS "tableComment",
  pg_total_relation_size(c.oid) AS "dataLength",
  pg_indexes_size(c.oid) AS "indexLength",
  psut.n_live_tup AS "tableRows"
FROM
  pg_class c
  LEFT JOIN pg_description b ON c.oid = b.objoid AND b.objsubid = 0
  JOIN pg_stat_user_tables psut ON psut.relid = c.oid
WHERE
  c.relkind = 'r'
  AND c.relnamespace = (SELECT oid FROM pg_namespace WHERE nspname = current_schema())
  AND c.relname ILIKE $1
ORDER BY
  c.relname
---------------------------------------
--PGSQL_INDEX_INFO 表索引信息（原始indkey向量由Go按序重建，兼容不支持LATERAL的PG9.2内核）
SELECT ic.relname AS "indexName",
       n.nspname AS "sourceSchema",
       tc.relname AS "sourceTable",
       am.amname AS "IndexType",
       CASE WHEN i.indisunique THEN 1 ELSE 0 END AS "isUnique",
       obj_description(i.indexrelid, 'pg_class') AS "indexComment",
       pg_get_indexdef(i.indexrelid) AS "indexDef",
       pg_get_expr(i.indpred, i.indrelid) AS "predicate",
       i.indkey::text AS "indexKey",
       i.indexrelid AS "indexRelid",
       a.attnum AS "columnAttnum",
       a.attname AS "columnName",
       CASE WHEN i.indisprimary THEN 1 ELSE 0 END AS "isPrimaryKey"
FROM pg_catalog.pg_index i
JOIN pg_catalog.pg_class ic ON ic.oid = i.indexrelid
JOIN pg_catalog.pg_class tc ON tc.oid = i.indrelid
JOIN pg_catalog.pg_namespace n ON n.oid = tc.relnamespace
JOIN pg_catalog.pg_am am ON am.oid = ic.relam
LEFT JOIN pg_catalog.pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY(i.indkey)
WHERE n.nspname = (SELECT current_schema())
  AND tc.relname = '%s'
  AND NOT i.indisprimary
ORDER BY ic.relname, a.attnum
---------------------------------------
--PGSQL_INDEX_EXPR 按索引oid与键内序号读取表达式/系统列；普通列走attname，避免再次引用带引号的标识符
SELECT pg_get_indexdef($1::oid, $2::int, true) AS "columnName"
---------------------------------------
--PGSQL_INDEX_FEATURES_PROBE 探测INCLUDE键数能力；PG9.2无indnkeyatts时由Go按全部indkey视为键列
SELECT indnkeyatts FROM pg_catalog.pg_index LIMIT 0
---------------------------------------
--PGSQL_INDEX_FEATURES 读取真实键列数，区分INCLUDE列
SELECT i.indexrelid AS "indexRelid", i.indnkeyatts AS "keyCount"
FROM pg_catalog.pg_index i
JOIN pg_catalog.pg_class c ON c.oid = i.indrelid
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = (SELECT current_schema()) AND c.relname = '%s'
---------------------------------------
--PGSQL_COLUMN_MA 表列信息
SELECT
  a.table_name AS "tableName",
  a.column_name AS "columnName",
  a.is_nullable AS "nullable",
  a.udt_name AS "dataType",
  a.character_maximum_length AS "charMaxLength",
  -- 时间类列的小数秒精度存于datetime_precision（numeric_precision为NULL），必须一并取出：
  -- 否则timestamp(3)转异构库时丢失小数秒，目标库按自身默认精度建表会静默截断时间值
  COALESCE(a.numeric_precision, a.datetime_precision) AS "numPrecision",
  CASE
    WHEN a.column_default LIKE 'nextval%%' THEN NULL
    ELSE a.column_default
  END AS "columnDefault",
  a.numeric_scale AS "numScale",
  -- 注：pg 10+的GENERATED ALWAYS AS IDENTITY列的column_default为空，仅凭nextval无法识别；
  -- 但is_identity/attidentity在国产pg兼容库（GaussDB/Vastbase/Kingbase等基于pg 9.x）中不存在，
  -- 在此引用会使整个列元数据查询报错，影响远大于收益，故不在此区分identity列
  CASE
    WHEN a.column_default LIKE 'nextval%%' THEN 1
    ELSE 0
  END AS "autoIncrement",
  (
    SELECT
      description
    FROM
      pg_description
    WHERE
      objoid = c.oid
      AND objsubid = a.ordinal_position
  ) AS "columnComment"
FROM
  information_schema.columns a
  JOIN pg_catalog.pg_class c ON c.relname = a.table_name
  AND c.relnamespace = (
    SELECT
      oid
    FROM
      pg_catalog.pg_namespace
    WHERE
      nspname = a.table_schema
  )
WHERE
  a.table_schema = (
    SELECT
      current_schema()
  )
  AND a.table_name IN (%s)
ORDER BY
  a.table_name,
  a.ordinal_position;
---------------------------------------
--PGSQL_COLUMN_PRIMARY_KEYS 主键成员与原始conkey向量；键内顺序由Go解析，避免LATERAL/WITH ORDINALITY
SELECT c.relname AS "tableName",
       con.conname AS "keyName",
       a.attname AS "columnName",
       a.attnum AS "columnAttnum",
       con.conkey::text AS "keyAttnums"
FROM pg_catalog.pg_constraint con
JOIN pg_catalog.pg_class c ON c.oid = con.conrelid
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
JOIN pg_catalog.pg_attribute a ON a.attrelid = con.conrelid AND a.attnum = ANY(con.conkey)
JOIN information_schema.columns visible
  ON visible.table_schema = n.nspname AND visible.table_name = c.relname AND visible.column_name = a.attname
WHERE n.nspname = (SELECT current_schema())
  AND c.relname IN (%s)
  AND con.contype = 'p'
ORDER BY c.relname, con.conname, a.attnum
---------------------------------------
--PGSQL_COLUMN_PRIMARY_KEYS_STANDARD 标准信息架构主键成员；无conkey能力时只标记成员，顺序保持未知
SELECT tc.table_name AS "tableName",
       tc.constraint_name AS "keyName",
       kcu.column_name AS "columnName",
       kcu.ordinal_position AS "columnPosition"
FROM information_schema.table_constraints tc
JOIN information_schema.key_column_usage kcu
  ON kcu.constraint_schema = tc.constraint_schema
 AND kcu.constraint_name = tc.constraint_name
 AND kcu.table_schema = tc.table_schema
 AND kcu.table_name = tc.table_name
WHERE tc.table_schema = (SELECT current_schema())
  AND tc.table_name IN (%s)
  AND tc.constraint_type = 'PRIMARY KEY'
ORDER BY tc.table_name, kcu.ordinal_position
---------------------------------------
--PGSQL_GENERATED_COLUMNS 高版本生成列/标识列增强；失败时由调用方按能力缺失忽略
SELECT c.relname AS "tableName", a.attname AS "columnName", a.attgenerated::text AS "kind",
       a.attidentity::text AS "identity", pg_get_expr(d.adbin, d.adrelid) AS "expr"
FROM pg_catalog.pg_attribute a
JOIN pg_catalog.pg_class c ON c.oid = a.attrelid
LEFT JOIN pg_catalog.pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
WHERE c.relname IN (%s) AND a.attnum > 0 AND (a.attgenerated <> '' OR a.attidentity <> '')
---------------------------------------
--PGSQL_VIEWS 视图信息
SELECT
  n.nspname AS "schemaName",
  c.relname AS "viewName",
  pg_get_viewdef(c.oid) AS "viewDefinition",
  COALESCE(obj_description(c.oid), '') AS "viewComment"
FROM pg_class c
  JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind = 'v'
  AND n.nspname = COALESCE(NULLIF('%s', ''), current_schema())
ORDER BY c.relname
---------------------------------------
--PGSQL_SEQUENCE_VIEW_PROBE 验证pg_sequences的列、权限与视图依赖均可执行
SELECT schemaname, sequencename, cache_size, last_value
FROM pg_catalog.pg_sequences
LIMIT 0
---------------------------------------
--PGSQL_SEQUENCE_STATE_FN_PROBE 验证状态函数返回记录结构；原生PostgreSQL的标量函数会在列解析阶段失败
SELECT v.cache_value, v.last_value
FROM pg_catalog.pg_sequence_last_value(NULL::oid) AS v
LIMIT 0
---------------------------------------
--PGSQL_SEQUENCE_STANDARD_PROBE 验证SQL标准序列视图的基础契约
SELECT sequence_schema, sequence_name, data_type, start_value, minimum_value, maximum_value, increment, cycle_option
FROM information_schema.sequences
LIMIT 0
---------------------------------------
--PGSQL_SEQUENCE_EXISTS 判断对象是否真实存在，用于区分不存在与当前用户不可见
SELECT EXISTS (
  SELECT 1
  FROM pg_catalog.pg_class c
  JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
  WHERE n.nspname = COALESCE(NULLIF('%s', ''), current_schema())
    AND c.relname = '%s'
    AND c.relkind IN ('S', 'L', 'z', 'Z')
) AS "exists"
---------------------------------------
--PGSQL_SEQUENCES 通用序列信息（标准视图可枚举；无法取得cache/current时留空）
SELECT
  i.sequence_schema AS "schemaName",
  i.sequence_name AS "seqName",
  COALESCE(pg_catalog.obj_description(c.oid), '') AS "seqComment",
  i.data_type AS "dataType",
  i.start_value AS "startValue",
  i.increment AS "incrementBy",
  i.minimum_value AS "minValue",
  i.maximum_value AS "maxValue",
  '' AS "cacheSize",
  CASE WHEN UPPER(i.cycle_option) = 'YES' THEN 'true' ELSE 'false' END AS "isCycle",
  '' AS "lastValue"
FROM information_schema.sequences i
JOIN pg_catalog.pg_namespace n ON n.nspname = i.sequence_schema
JOIN pg_catalog.pg_class c
  ON c.relnamespace = n.oid AND c.relname = i.sequence_name AND c.relkind IN ('S', 'L', 'z', 'Z')
WHERE i.sequence_schema = COALESCE(NULLIF('%s', ''), current_schema())
ORDER BY i.sequence_name
---------------------------------------
--PGSQL_SEQUENCES_VIEW PostgreSQL 10+视图补全cache/current
SELECT
  i.sequence_schema AS "schemaName",
  i.sequence_name AS "seqName",
  COALESCE(pg_catalog.obj_description(c.oid), '') AS "seqComment",
  i.data_type AS "dataType",
  i.start_value AS "startValue",
  i.increment AS "incrementBy",
  i.minimum_value AS "minValue",
  i.maximum_value AS "maxValue",
  COALESCE(ps.cache_size::text, '') AS "cacheSize",
  CASE WHEN UPPER(i.cycle_option) = 'YES' THEN 'true' ELSE 'false' END AS "isCycle",
  COALESCE(ps.last_value::text, '') AS "lastValue"
FROM information_schema.sequences i
JOIN pg_catalog.pg_namespace n ON n.nspname = i.sequence_schema
JOIN pg_catalog.pg_class c
  ON c.relnamespace = n.oid AND c.relname = i.sequence_name AND c.relkind IN ('S', 'L', 'z', 'Z')
LEFT JOIN pg_catalog.pg_sequences ps
  ON ps.schemaname = i.sequence_schema AND ps.sequencename = i.sequence_name
WHERE i.sequence_schema = COALESCE(NULLIF('%s', ''), current_schema())
ORDER BY i.sequence_name
---------------------------------------
--PGSQL_SEQUENCES_STATE_FN 兼容内核先枚举标准定义，cache/current由Go逐对象查询状态函数
SELECT
  i.sequence_schema AS "schemaName",
  i.sequence_name AS "seqName",
  COALESCE(pg_catalog.obj_description(c.oid), '') AS "seqComment",
  i.data_type AS "dataType",
  i.start_value AS "startValue",
  i.increment AS "incrementBy",
  i.minimum_value AS "minValue",
  i.maximum_value AS "maxValue",
  '' AS "cacheSize",
  CASE WHEN UPPER(i.cycle_option) = 'YES' THEN 'true' ELSE 'false' END AS "isCycle",
  '' AS "lastValue",
  c.oid AS "sequenceOid"
FROM information_schema.sequences i
JOIN pg_catalog.pg_namespace n ON n.nspname = i.sequence_schema
JOIN pg_catalog.pg_class c
  ON c.relnamespace = n.oid AND c.relname = i.sequence_name AND c.relkind IN ('S', 'L', 'z', 'Z')
WHERE i.sequence_schema = COALESCE(NULLIF('%s', ''), current_schema())
ORDER BY i.sequence_name
---------------------------------------
--PGSQL_VIEW_DDL 视图定义
SELECT pg_get_viewdef(c.oid) AS "viewDefinition"
FROM pg_class c
  JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind = 'v'
  AND n.nspname = COALESCE(NULLIF('%s', ''), current_schema())
  AND c.relname = '%s'
---------------------------------------
--PGSQL_SEQUENCE_DDL_VIEW 读取pg_sequences来源的结构化定义属性，DDL由Go统一拼接
SELECT
  i.sequence_schema AS "schemaName",
  i.sequence_name AS "seqName",
  i.data_type AS "dataType",
  i.start_value AS "startValue",
  i.increment AS "incrementBy",
  i.minimum_value AS "minValue",
  i.maximum_value AS "maxValue",
  i.cycle_option AS "cycleOption",
  c.relkind AS "relkind",
  ps.cache_size AS "cacheSize"
FROM information_schema.sequences i
JOIN pg_catalog.pg_namespace n ON n.nspname = i.sequence_schema
JOIN pg_catalog.pg_class c
  ON c.relnamespace = n.oid AND c.relname = i.sequence_name AND c.relkind IN ('S', 'L', 'z', 'Z')
JOIN pg_catalog.pg_sequences ps
  ON ps.schemaname = i.sequence_schema AND ps.sequencename = i.sequence_name
WHERE i.sequence_schema = COALESCE(NULLIF('%s', ''), current_schema())
  AND i.sequence_name = '%s'
---------------------------------------
--PGSQL_SEQUENCE_DDL_STATE_FN 只读标准定义属性；cache由独立的状态函数查询补齐
SELECT
  i.sequence_schema AS "schemaName",
  i.sequence_name AS "seqName",
  i.data_type AS "dataType",
  i.start_value AS "startValue",
  i.increment AS "incrementBy",
  i.minimum_value AS "minValue",
  i.maximum_value AS "maxValue",
  i.cycle_option AS "cycleOption",
  c.relkind AS "relkind",
  c.oid AS "sequenceOid"
FROM information_schema.sequences i
JOIN pg_catalog.pg_namespace n ON n.nspname = i.sequence_schema
JOIN pg_catalog.pg_class c
  ON c.relnamespace = n.oid AND c.relname = i.sequence_name AND c.relkind IN ('S', 'L', 'z', 'Z')
WHERE i.sequence_schema = COALESCE(NULLIF('%s', ''), current_schema())
  AND i.sequence_name = '%s'
---------------------------------------
--PGSQL_SEQUENCE_STATE_FN_CACHE 单对象读取cache/current，避免LATERAL与SQL字符串拼接
SELECT * FROM pg_catalog.pg_sequence_last_value($1::oid)

---------------------------------------
--PGSQL_TABLE_KEYS 主键与唯一键约束（原始conkey向量由Go按键内序重建）
-- 注意：information_schema.key_column_usage.ordinal_position 是「列在表中的位置」而非「键内序」（PG 知名坑）。
-- conkey::text 在 PG9.2 与高版本均可用；避免 LATERAL/WITH ORDINALITY 打破老兼容库。
SELECT
  con.conname AS "keyName",
  CASE con.contype WHEN 'p' THEN 'PRIMARY KEY' WHEN 'u' THEN 'UNIQUE' END AS "keyType",
  a.attname AS "columnName",
  a.attnum AS "columnAttnum",
  con.conkey::text AS "keyAttnums"
FROM pg_constraint con
JOIN pg_attribute a ON a.attrelid = con.conrelid AND a.attnum = ANY(con.conkey)
JOIN pg_class c ON c.oid = con.conrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN information_schema.columns visible
  ON visible.table_schema = n.nspname AND visible.table_name = c.relname AND visible.column_name = a.attname
WHERE n.nspname = COALESCE(NULLIF('%s', ''), current_schema())
  AND c.relname = '%s'
  AND con.contype IN ('p', 'u')
ORDER BY con.conname, a.attnum
---------------------------------------
--PGSQL_TABLE_KEYS_STANDARD 标准信息架构主键/唯一键；无conkey能力时只返回成员并标记顺序未知
SELECT tc.constraint_name AS "keyName",
       CASE tc.constraint_type WHEN 'PRIMARY KEY' THEN 'PRIMARY KEY' WHEN 'UNIQUE' THEN 'UNIQUE' END AS "keyType",
       kcu.column_name AS "columnName",
       kcu.ordinal_position AS "columnPosition"
FROM information_schema.table_constraints tc
JOIN information_schema.key_column_usage kcu
  ON kcu.constraint_schema = tc.constraint_schema
 AND kcu.constraint_name = tc.constraint_name
 AND kcu.table_schema = tc.table_schema
 AND kcu.table_name = tc.table_name
WHERE tc.table_schema = COALESCE(NULLIF('%s', ''), current_schema())
  AND tc.table_name = '%s'
  AND tc.constraint_type IN ('PRIMARY KEY', 'UNIQUE')
ORDER BY tc.constraint_name, kcu.ordinal_position
---------------------------------------
--PGSQL_MATVIEWS 物化视图清单
SELECT
  n.nspname AS "schemaName",
  c.relname AS "viewName"
FROM pg_class c
  JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind = 'm'
  AND n.nspname = COALESCE(NULLIF('%s', ''), current_schema())
ORDER BY c.relname
---------------------------------------
--PGSQL_MATVIEW_DDL 物化视图定义
SELECT pg_get_viewdef(c.oid) AS "viewDefinition"
FROM pg_class c
  JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind = 'm'
  AND n.nspname = COALESCE(NULLIF('%s', ''), current_schema())
  AND c.relname = '%s'
