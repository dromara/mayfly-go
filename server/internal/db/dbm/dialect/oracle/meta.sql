--ORACLE_DB_SCHEMAS 库schemas
select USERNAME
from sys.all_users
order by USERNAME
---------------------------------------
--ORACLE_DB_SCHEMAS_MAINTAINED 库schemas（12c+，隐藏 Oracle 脚本自维护的内置账号）
select USERNAME
from sys.all_users
where ORACLE_MAINTAINED = 'N'
order by USERNAME
---------------------------------------
--ORACLE_TABLE_INFO 表详细信息（OWNER 谓词由 Go 侧 ownerExpr 下推，见 metadata.go；表名清单与模糊过滤二选一，同一模板供 GetTables/SearchTables 复用）
select a.TABLE_NAME,
       b.COMMENTS as TABLE_COMMENT,
       c.CREATED  as CREATE_TIME,
       COALESCE(d.BYTES, 0) as DATA_LENGTH,
       0          as INDEX_LENGTH,
       a.NUM_ROWS as TABLE_ROWS
from SYS.ALL_TABLES a
         left join SYS.ALL_TAB_COMMENTS b on b.TABLE_NAME = a.TABLE_NAME AND b.OWNER = a.OWNER
         left join SYS.ALL_OBJECTS c on c.OBJECT_TYPE = 'TABLE' AND c.OWNER = a.OWNER AND c.OBJECT_NAME = a.TABLE_NAME
         left join SYS.USER_SEGMENTS d on d.SEGMENT_TYPE = 'TABLE' AND d.SEGMENT_NAME = a.TABLE_NAME
where a.OWNER = {{.owner}}
{{if .tableNames}}
    and a.TABLE_NAME in ({{.tableNames}})
{{end}}
{{if .tableLike}}
    and upper(a.TABLE_NAME) like upper('{{.tableLike}}') escape '\'
{{end}}
ORDER BY a.TABLE_NAME
---------------------------------------
--ORACLE_INDEX_INFO 表索引信息（OWNER 由 Go 侧 ownerExpr 下推，不依赖会话状态；table_name 值经 QuoteEscape）
SELECT ai.INDEX_NAME                          AS INDEX_NAME,
       ai.INDEX_TYPE                          AS INDEX_TYPE,
       CASE
           WHEN ai.uniqueness = 'UNIQUE' THEN 1
           ELSE 0
           END AS IS_UNIQUE,
       (SELECT LISTAGG(column_name, ', ') WITHIN GROUP (ORDER BY column_position)
        FROM SYS.ALL_IND_COLUMNS aic
        WHERE aic.INDEX_NAME = ai.INDEX_NAME
          AND aic.TABLE_NAME = ai.TABLE_NAME) AS COLUMN_NAME,
            1                                 AS SEQ_IN_INDEX,
       (SELECT comments
        FROM SYS.ALL_IND_COLUMNS aic
            LEFT JOIN SYS.ALL_COL_COMMENTS acc ON aic.column_name = acc.column_name
        WHERE aic.INDEX_OWNER = ai.OWNER
          AND aic.INDEX_NAME = ai.INDEX_NAME
          AND aic.TABLE_NAME = ai.TABLE_NAME
          AND ROWNUM = 1)                     AS INDEX_COMMENT,
       0 AS IS_PRIMARY
FROM SYS.ALL_INDEXES ai
WHERE ai.OWNER = %s
  AND ai.table_name = '%s'
  AND ai.INDEX_NAME not like 'PK_%%'
  AND ai.INDEX_NAME not like 'SYS_%%'
---------------------------------------
--ORACLE_COLUMN_MA 表列信息（OWNER 由 Go 侧 ownerExpr 下推，不依赖会话状态）
SELECT a.TABLE_NAME                                              as TABLE_NAME,
       a.COLUMN_NAME                                             as COLUMN_NAME,
       case
           when a.NULLABLE = 'Y' then 'YES'
           when a.NULLABLE = 'N' then 'NO'
           else 'NO' end                                         as NULLABLE,
       a.DATA_TYPE                                               as DATA_TYPE,
       a.DATA_LENGTH                                             as CHAR_MAX_LENGTH,
       a.DATA_PRECISION                                          as NUM_PRECISION,
       a.DATA_SCALE                                              as NUM_SCALE,
       b.COMMENTS                                                as COLUMN_COMMENT,
       a.DATA_DEFAULT                                            as COLUMN_DEFAULT,
       CASE WHEN d.pri IS NOT NULL THEN 1 ELSE 0 END             as IS_PRIMARY_KEY,
       CASE WHEN a.IDENTITY_COLUMN = 'YES' THEN 1 ELSE 0 END     as IS_IDENTITY
FROM SYS.ALL_TAB_COLUMNS a
         LEFT JOIN SYS.ALL_COL_COMMENTS b
                   on a.OWNER = b.OWNER AND a.TABLE_NAME = b.TABLE_NAME AND a.COLUMN_NAME = b.COLUMN_NAME
         LEFT JOIN (select ac.TABLE_NAME, ac.OWNER, cc.COLUMN_NAME, 1 as pri
                    from SYS.ALL_CONSTRAINTS ac
                             join SYS.ALL_CONS_COLUMNS cc on cc.CONSTRAINT_NAME = ac.CONSTRAINT_NAME AND cc.OWNER = ac.OWNER
                    where cc.CONSTRAINT_NAME IS NOT NULL
                      AND ac.CONSTRAINT_TYPE = 'P') d
                   on d.OWNER = a.OWNER AND d.TABLE_NAME = a.TABLE_NAME AND d.COLUMN_NAME = a.COLUMN_NAME
WHERE a.OWNER = %s
  AND a.TABLE_NAME in (%s)
order by a.COLUMN_ID
---------------------------------------
--ORACLE_VIEWS 视图信息（OWNER 由 Go 侧 ownerExpr 按 schema 形参下推）
SELECT
  v.OWNER AS "schemaName",
  v.VIEW_NAME AS "viewName",
  COALESCE(tc.COMMENTS, '') AS "viewComment"
FROM SYS.ALL_VIEWS v
  LEFT JOIN SYS.ALL_TAB_COMMENTS tc ON tc.OWNER = v.OWNER AND tc.TABLE_NAME = v.VIEW_NAME
WHERE v.OWNER = %s
ORDER BY v.VIEW_NAME
---------------------------------------
--ORACLE_SEQUENCES 序列信息（含定义属性，供前端属性面板；仅取 11g~23ai 通用列，不含 12c 才有的 DATA_TYPE/START_WITH，避免 OracleMetadata11 共享实现报错；OWNER 由 Go 侧 ownerExpr 按 schema 形参下推）
SELECT
  s.SEQUENCE_OWNER AS "schemaName",
  s.SEQUENCE_NAME AS "seqName",
  s.MIN_VALUE AS "minValue",
  s.MAX_VALUE AS "maxValue",
  s.INCREMENT_BY AS "incrementBy",
  s.CACHE_SIZE AS "cacheSize",
  s.LAST_NUMBER AS "lastValue",
  s.CYCLE_FLAG AS "cycleFlag"
FROM SYS.ALL_SEQUENCES s
WHERE s.SEQUENCE_OWNER = %s
ORDER BY s.SEQUENCE_NAME
---------------------------------------
--ORACLE11_COLUMN_MA 11版本的列信息（11g 无 IDENTITY_COLUMN 列故与 ORACLE_COLUMN_MA 分两段，但 OWNER 拼法必须一致：同样由 ownerExpr 下推）
SELECT a.TABLE_NAME                                              as TABLE_NAME,
       a.COLUMN_NAME                                             as COLUMN_NAME,
       case
           when a.NULLABLE = 'Y' then 'YES'
           when a.NULLABLE = 'N' then 'NO'
           else 'NO' end                                         as NULLABLE,
       a.DATA_TYPE                                               as DATA_TYPE,
       a.DATA_LENGTH                                             as CHAR_MAX_LENGTH,
       a.DATA_PRECISION                                          as NUM_PRECISION,
       a.DATA_SCALE                                              as NUM_SCALE,
       b.COMMENTS                                                as COLUMN_COMMENT,
       a.DATA_DEFAULT                                            as COLUMN_DEFAULT,
       CASE WHEN d.pri IS NOT NULL THEN 1 ELSE 0 END             as IS_PRIMARY_KEY
FROM SYS.ALL_TAB_COLUMNS a
         LEFT JOIN SYS.ALL_COL_COMMENTS b
                   on a.OWNER = b.OWNER AND a.TABLE_NAME = b.TABLE_NAME AND a.COLUMN_NAME = b.COLUMN_NAME
         LEFT JOIN (select ac.TABLE_NAME, ac.OWNER, cc.COLUMN_NAME, 1 as pri
                    from SYS.ALL_CONSTRAINTS ac
                             join SYS.ALL_CONS_COLUMNS cc on cc.CONSTRAINT_NAME = ac.CONSTRAINT_NAME AND cc.OWNER = ac.OWNER
                    where cc.CONSTRAINT_NAME IS NOT NULL
                      AND ac.CONSTRAINT_TYPE = 'P') d
                   on d.OWNER = a.OWNER AND d.TABLE_NAME = a.TABLE_NAME AND d.COLUMN_NAME = a.COLUMN_NAME
WHERE a.OWNER = %s
  AND a.TABLE_NAME in (%s)
order by a.COLUMN_ID