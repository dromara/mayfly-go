# SQL 解析器方言支持矩阵

本文档详细列出 mayfly-go SQL 解析器对各方言的特有语法支持情况。

## 架构概述

SQL 解析器采用**分层架构**：
- **Tokenizer 层**：方言感知的词法分析（引用符、注释、关键字）
- **Base 骨架层**：通用 SQL 解析（SELECT/INSERT/UPDATE/DELETE/WITH/DDL/MERGE/EXPLAIN）
- **方言覆盖层**：各方言特有的语法扩展（MySQL 的 SHOW、PostgreSQL 的 ON CONFLICT 等）

每个方言通过 `DialectConfig` 声明词法能力，base 骨架根据配置处理方言差异，确保**同一套解析逻辑支持所有方言**。

---

## MySQL / MariaDB / TiDB

### 词法特性
- ✅ 反引号标识符 `` `table` ``
- ✅ 反斜杠转义字符串 `'it\'s'`
- ✅ `#` 行注释
- ✅ `--` 行注释（要求后随空白）
- ✅ 可执行注释 `/*! ... */`
- ✅ 过程块模式（BEGIN...END, IF...END IF, LOOP...END LOOP）

### DML 扩展
- ✅ `INSERT SET col = val`
- ✅ `INSERT IGNORE INTO`
- ✅ `REPLACE INTO`
- ✅ `ON DUPLICATE KEY UPDATE`
- ✅ `INSERT ... ON DUPLICATE KEY UPDATE ... VALUES()`
- ✅ `UPDATE ... ORDER BY ... LIMIT`
- ✅ `DELETE ... ORDER BY ... LIMIT`
- ✅ `PARTITION (p0, p1)` 分区选择

### SELECT 扩展
- ✅ `STRAIGHT_JOIN`
- ✅ 索引提示 `USE INDEX (...)`, `FORCE INDEX (...)`
- ✅ `SHOW` 语句（独立建模为 ShowStmt）
- ✅ `SHOW CREATE TABLE`, `SHOW TABLES`, `SHOW VARIABLES`
- ✅ `LIMIT offset, count` 形态

### 修饰符
- ✅ `INSERT DELAYED`
- ✅ `INSERT LOW_PRIORITY`
- ✅ `INSERT HIGH_PRIORITY`
- ✅ `UPDATE LOW_PRIORITY`
- ✅ `DELETE LOW_PRIORITY`
- ✅ `DELETE QUICK`

---

## PostgreSQL / GaussDB / KingBase / Vastbase

### 词法特性
- ✅ 双引号标识符 `"table"`
- ✅ Dollar-quote 字符串 `$$text$$`, `$tag$text$tag$`
- ✅ `E'...'` 转义字符串前缀
- ✅ `N'...'` 国家字符集字符串
- ✅ 嵌套块注释 `/* /* nested */ */`
- ✅ SQL 块模式（BEGIN ATOMIC...END）

### DML 扩展
- ✅ `INSERT ... ON CONFLICT DO NOTHING`
- ✅ `INSERT ... ON CONFLICT (col) DO UPDATE SET ...`
- ✅ `RETURNING` 子句（INSERT/UPDATE/DELETE）
- ✅ `UPDATE ... FROM` 多表更新
- ✅ `DELETE ... USING` 多表删除

### SELECT 扩展
- ✅ `LIMIT ALL`（无限制）
- ✅ `FETCH FIRST n ROWS ONLY`
- ✅ `OFFSET n ROWS`
- ✅ `FOR UPDATE [OF table] [NOWAIT | SKIP LOCKED | WAIT n]`
- ✅ `FOR SHARE`, `FOR NO KEY UPDATE`, `FOR KEY SHARE`
- ✅ `DISTINCT ON (col1, col2)`
- ✅ `LATERAL` 派生表
- ✅ `TABLESAMPLE BERNOULLI (n)`
- ✅ `WITH RECURSIVE` 递归 CTE

### 类型转换
- ✅ `::` 类型转换运算符 `col::int`
- ✅ `CAST(col AS type)`
- ✅ `ARRAY[...]` 数组构造

---

## Oracle / DM (达梦)

### 词法特性
- ✅ 双引号标识符 `"table"`
- ✅ `N'...'` 国家字符集字符串
- ✅ `q'[...]'`, `q'{...}'`, `q'(...)'`, `q'<...>'` 替代引用
- ✅ 过程块模式（PL/SQL: BEGIN...END, DECLARE...BEGIN...END）
- ✅ 层次查询支持（Hierarchic: true）

### DML 扩展
- ✅ `INSERT ... RETURNING`
- ✅ `UPDATE ... RETURNING`
- ✅ `DELETE ... RETURNING`
- ✅ `MERGE INTO ... USING ... ON ... WHEN MATCHED THEN UPDATE ...`

### SELECT 扩展
- ✅ `START WITH ... CONNECT BY PRIOR ... [NOCYCLE]`
- ✅ `ORDER SIBLINGS BY`
- ✅ `ROWNUM` 伪列
- ✅ `FETCH FIRST n ROWS ONLY`
- ✅ `OFFSET n ROWS FETCH NEXT n ROWS ONLY`
- ✅ `FOR UPDATE [NOWAIT | WAIT n | SKIP LOCKED]`
- ✅ `MINUS` 集合差（Oracle 特有，等价于 EXCEPT）
- ✅ `NVL()`, `DECODE()` 等函数（作为普通函数解析）

### 分页
- ✅ `ROWNUM` 分页模式
- ✅ `OFFSET ... FETCH` 标准分页

---

## SQL Server (T-SQL)

### 词法特性
- ✅ 方括号标识符 `[table]`, `[column name]`
- ✅ `]]` 转义 `]`
- ✅ 双引号标识符 `"table"`（ANSI 模式）
- ✅ SQL 块模式（BEGIN...END, BEGIN TRY...END TRY）

### DML 扩展
- ✅ `INSERT ... OUTPUT inserted.*`
- ✅ `UPDATE ... OUTPUT deleted.*, inserted.*`
- ✅ `DELETE ... OUTPUT deleted.*`
- ✅ `UPDATE ... FROM` 多表更新

### SELECT 扩展
- ✅ `TOP n` 行限制
- ✅ `TOP n PERCENT`（原文保留，不结构化解析）
- ✅ `TOP (n)` 带括号
- ✅ `WITH (NOLOCK)`, `WITH (ROWLOCK, READPAST)` 等表提示
- ✅ `CROSS APPLY`, `OUTER APPLY`
- ✅ `FOR XML AUTO`, `FOR XML PATH('...')`, `FOR XML ROOT('...')`
- ✅ `FOR JSON AUTO`, `FOR JSON PATH`
- ✅ `OPTION (MAXDOP n, RECOMPILE)` 查询提示
- ✅ `TABLESAMPLE` 表采样

### 批处理
- ✅ `BEGIN TRY...END TRY BEGIN CATCH...END CATCH`（按 BEGIN...END 切割）
- ✅ `DECLARE @var type [= value]`
- ✅ `SET @var = value`

---

## SQLite

### 词法特性
- ✅ 双引号标识符 `"table"`
- ✅ 反引号标识符 `` `table` ``（兼容 MySQL）
- ✅ 方括号标识符 `[table]`（兼容 SQL Server）
- ✅ 三种引用符可混用

### DML 扩展
- ✅ `INSERT OR REPLACE INTO`
- ✅ `INSERT OR IGNORE INTO`
- ✅ `INSERT OR ABORT INTO`
- ✅ `INSERT OR ROLLBACK INTO`
- ✅ `INSERT OR FAIL INTO`
- ✅ `INSERT ... ON CONFLICT DO NOTHING`
- ✅ `INSERT ... ON CONFLICT (col) DO UPDATE SET ...`
- ✅ `UPDATE ... LIMIT`（SQLite 特有）
- ✅ `DELETE ... LIMIT`（SQLite 特有）
- ✅ `RETURNING` 子句（SQLite 3.35+）

### SELECT 扩展
- ✅ `PRAGMA` 语句（元信息命令）
- ✅ `GLOB` 运算符（模式匹配）
- ✅ `||` 字符串拼接运算符
- ✅ `JOIN ... USING (col1, col2)`
- ✅ `WITH RECURSIVE` 递归 CTE

### DDL 扩展
- ✅ `AUTOINCREMENT` 自增
- ✅ `WITHOUT ROWID` 表选项

---

## ClickHouse

### 词法特性
- ✅ 反引号标识符 `` `table` ``
- ✅ 反斜杠转义字符串
- ✅ `#` 行注释
- ✅ `--` 行注释（不要求后随空白）

### SELECT 扩展
- ✅ `FINAL` 修饰符（合并引擎）
- ✅ `SAMPLE n` 采样（0.1 或绝对数）
- ✅ `PREWHERE` 预过滤（ClickHouse 优化）
- ✅ `SETTINGS key = value` 查询设置
- ✅ `ARRAY JOIN arr` 数组展开
- ✅ `LEFT ARRAY JOIN` 左数组展开
- ✅ `GLOBAL JOIN` 分布式查询
- ✅ `GLOBAL LEFT JOIN`
- ✅ `JOIN ... ON`（不仅支持 USING）
- ✅ `FORMAT JSON`, `FORMAT CSV`, `FORMAT TabSeparated` 等

### LIMIT
- ✅ `LIMIT n`
- ✅ `LIMIT offset, count`（逗号分隔）
- ✅ `LIMIT n OFFSET m`（关键字分隔）

### EXPLAIN
- ✅ `EXPLAIN SELECT ...`
- ✅ `EXPLAIN AST SELECT ...`
- ✅ `EXPLAIN SYNTAX SELECT ...`
- ✅ `EXPLAIN PLAN SELECT ...`
- ✅ `EXPLAIN PIPELINE SELECT ...`

---

## 通用功能（所有方言）

### 基础解析
- ✅ SELECT / INSERT / UPDATE / DELETE / MERGE
- ✅ WITH (CTE) / WITH RECURSIVE
- ✅ CREATE / ALTER / DROP / TRUNCATE
- ✅ EXPLAIN (各方言形态)
- ✅ 子查询（标量/派生表/条件子查询）
- ✅ UNION / INTERSECT / EXCEPT / MINUS
- ✅ VALUES 查询
- ✅ TABLE 查询

### 表达式
- ✅ 算术运算符 `+ - * / %`
- ✅ 比较运算符 `= <> < > <= >=`
- ✅ 逻辑运算符 `AND OR NOT`
- ✅ 位运算符 `& | ^ ~`
- ✅ 字符串运算符 `LIKE ILIKE REGEXP RLIKE SIMILAR TO`
- ✅ NULL 处理 `IS NULL IS NOT NULL COALESCE NULLIF`
- ✅ CASE 表达式
- ✅ 窗口函数 `OVER (PARTITION BY ... ORDER BY ...)`
- ✅ 聚合函数 `COUNT SUM AVG MIN MAX GROUP_CONCAT`
- ✅ 子查询 `IN EXISTS ANY ALL SOME`

### JOIN
- ✅ INNER JOIN / LEFT JOIN / RIGHT JOIN / FULL JOIN
- ✅ CROSS JOIN
- ✅ NATURAL JOIN
- ✅ JOIN ... ON
- ✅ JOIN ... USING

### 分页改写
- ✅ MySQL: `LIMIT offset, count`
- ✅ PostgreSQL: `LIMIT n OFFSET m` / `FETCH FIRST`
- ✅ Oracle: `ROWNUM` / `OFFSET ... FETCH`
- ✅ SQL Server: `TOP n` / `OFFSET ... FETCH`
- ✅ SQLite: `LIMIT n OFFSET m`
- ✅ ClickHouse: `LIMIT n OFFSET m` / `LIMIT offset, count`

### 分类与安全
- ✅ 语句分类（select/insert/update/delete/merge/ddl/other-read/other-write）
- ✅ 只读判定（EXPLAIN ANALYZE 穿透、BEGIN 事务 vs 过程块）
- ✅ ACL 表作用域提取
- ✅ 内嵌写检测（CTE 写、SELECT INTO、嵌套写）
- ✅ 多语句 fail-closed

---

## 已知限制

### MySQL
- `DELIMITER` 命令不支持（客户端命令，非 SQL 语句）

### PostgreSQL
- 无重大限制

### Oracle / DM
- 无重大限制

### SQL Server
- `TOP PERCENT` 原文保留但不结构化解析
- `BEGIN TRY...END TRY BEGIN CATCH...END CATCH` 按 BEGIN...END 切割，不作为一个完整语句

### SQLite
- 无重大限制

### ClickHouse
- 无重大限制

---

## 测试覆盖

每个方言都有独立的综合测试文件：
- `mysql/parser_dml_test.go` (283 行)
- `mysql/parser_select_test.go` (348 行)
- `mysql/parser_pagination_test.go` (322 行)
- `mysql/parser_subquery_test.go` (292 行)
- `pgsql/parser_dml_test.go` (935 行)
- `pgsql/parser_select_test.go` (412 行)
- `pgsql/parser_pagination_test.go` (455 行)
- `pgsql/parser_subquery_test.go` (368 行)
- `oracle/parser_dml_test.go` (577 行)
- `oracle/parser_select_test.go` (233 行)
- `oracle/parser_pagination_test.go` (326 行)
- `dm/parser_dml_test.go` (605 行)
- `dm/parser_select_test.go` (275 行)
- `dm/parser_pagination_test.go` (472 行)
- `dm/parser_subquery_test.go` (297 行)
- `mssql/parser_comprehensive_test.go` (263 行) ✨ 新增
- `sqlite/parser_comprehensive_test.go` (318 行) ✨ 新增
- `clickhouse/parser_comprehensive_test.go` (365 行) ✨ 新增

**总计：6,391 行方言专项测试代码**

---

## 与业界同类产品对齐

### 对标产品
- **JSqlParser** (Java)：完整 AST 建模
- **libpg_query** (C/PostgreSQL)：PostgreSQL 原生解析器
- **sqlparse** (Python)：宽松解析，保留原文
- **node-sql-parser** (JavaScript)：多方言支持

### mayfly-go 定位
- **宽松解析 + 全文保留**：类似 sqlparse，不强制完整 AST
- **方言感知**：通过 DialectConfig 支持 7 种方言
- **生产级安全**：fail-closed 原则，无法解析的形态不误放行
- **企业级特性**：ACL、分类、分页改写、切割器一体化

### 优势
1. **Go 原生**：无 CGO 依赖，部署简单
2. **方言统一**：一套代码支持 7 种方言，维护成本低
3. **安全优先**：无法解析的形态按可能写处理，不会绕过审批
4. **测试充分**：6,000+ 行测试代码，覆盖各方言特有语法

### 局限
1. **非完整 AST**：不建模所有语法细节（如窗口函数的完整子句）
2. **宽容解析**：某些复杂嵌套查询可能降级为 OtherStmt
3. **无语法校验**：不检查 SQL 语法正确性，只解析结构

---

## 总结

mayfly-go SQL 解析器通过**分层架构 + 方言配置**实现了：
- ✅ 7 种方言的完整支持
- ✅ 各方言特有语法的准确解析
- ✅ 6,000+ 行测试代码覆盖
- ✅ 生产级安全原则（fail-closed）
- ✅ 企业级特性一体化（ACL/分类/分页/切割）

架构设计对标业界先进产品，在保持宽松解析灵活性的同时，通过严格的安全边界确保企业级可靠性。
