import { commonCustomKeywords, DataType, DuplicateStrategy } from './types';
import type {
    DbDialect,
    DialectCapabilities,
    DialectInfo,
    EditorCompletion,
    EditorCompletionItem,
    IndexDefinition,
    ColumnDefinition,
    SqlColumnType,
    SqlSnippetTemplate,
} from './types';
import { createDefaultColumns, defaultColumnConfigs } from './shared/defaultColumns';
import { appendLimitSql, buildSchemaTable, extractSchema, getDefaultDataType, QuoteEscape, wrapValueDefault } from './shared/utils';
import { defineCapabilities, plsqlSplitOptions } from './shared/capabilities';
import { diffPrimaryKey } from './shared/primaryKey';
import { rownumPageSnippet } from './shared/snippets';
import { DbType } from './dbType';
import { registerDbDialect } from './registry';
import { DM_TYPE_LIST } from './dm_data_types';
import { SchemaDialectBase } from './shared/schemaDialectBase';
import type { TableEditContext, TableInfoEditContext, ChangeDiff } from './types';

// 参考官方文档：https://eco.dameng.com/document/dm/zh-cn/pm/function.html
const replaceFunctions: EditorCompletionItem[] = [
    //  数值函数
    { label: 'ABS', insertText: 'ABS(n)', description: '求数值 n 的绝对值' },
    { label: 'ACOS', insertText: 'ACOS(n)', description: '求数值 n 的反余弦值' },
    { label: 'ASIN', insertText: 'ASIN(n)', description: '求数值 n 的反正弦值' },
    { label: 'ATAN', insertText: 'ATAN(n)', description: '求数值 n 的反正切值' },
    { label: 'ATAN2', insertText: 'ATAN2(n1,n2)', description: '求数值 n1/n2 的反正切值' },
    { label: 'CEIL', insertText: 'CEIL(n)', description: '求大于或等于数值 n 的最小整数' },
    { label: 'CEILING', insertText: 'CEILING(n)', description: '求大于或等于数值 n 的最小整数，等价于 CEIL(n)' },
    { label: 'COS', insertText: 'COS(n)', description: '求数值 n 的余弦值' },
    { label: 'COSH', insertText: 'COSH(n)', description: '求数值 n 的双曲余弦值' },
    { label: 'COT', insertText: 'COT(n)', description: '求数值 n 的余切值' },
    { label: 'DEGREES', insertText: 'DEGREES(n)', description: '求弧度 n 对应的角度值' },
    { label: 'EXP', insertText: 'EXP(n)', description: '求数值 n 的自然指数' },
    { label: 'FLOOR', insertText: 'FLOOR(n)', description: '求小于或等于数值 n 的最大整数' },
    { label: 'GREATEST', insertText: 'GREATEST(n, n2)', description: '求一个或多个数中最大的一个' },
    { label: 'GREAT', insertText: 'GREAT(n1, n2)', description: '求 n1、n2 两个数中最大的一个' },
    { label: 'LEAST', insertText: 'LEAST(n, n2)', description: '求一个或多个数中最小的一个' },
    { label: 'LN', insertText: 'LN(n)', description: '求数值 n 的自然对数' },
    { label: 'LOG', insertText: 'LOG(n1,n2)', description: '求数值 n2 以 n1 为底数的对数' },
    { label: 'LOG10', insertText: 'LOG10(n)', description: '求数值 n 以 10 为底的对数' },
    { label: 'MOD', insertText: 'MOD(m,n)', description: '求数值 m 被数值 n 除的余数' },
    { label: 'PI', insertText: 'PI()', description: '得到常数 π' },
    { label: 'POWER', insertText: 'POWER(n1,n2)', description: '求数值 n2 以 n1 为基数的指数' },
    { label: 'RADIANS', insertText: 'RADIANS(n)', description: '求角度 n 对应的弧度值' },
    { label: 'RAND', insertText: 'RAND()', description: '求一个 0 到 1 之间的随机浮点数' },
    { label: 'ROUND', insertText: 'ROUND(n [,m])', description: '返回四舍五入到小数点后面 m 位的 n 值' },
    { label: 'SIGN', insertText: 'SIGN(n)', description: '判断数值的数学符号' },
    { label: 'SIN', insertText: 'SIN(n)', description: '求数值 n 的正弦值' },
    { label: 'SINH', insertText: 'SINH(n)', description: '求数值 n 的双曲正弦值' },
    { label: 'SQRT', insertText: 'SQRT(n)', description: '求数值 n 的平方根' },
    { label: 'TAN', insertText: 'TAN(n)', description: '求数值 n 的正切值' },
    { label: 'TANH', insertText: 'TANH(n)', description: '求数值 n 的双曲正切值' },
    { label: 'TO_NUMBER', insertText: 'TO_NUMBER (char [,fmt])', description: '将 CHAR、VARCHAR、VARCHAR2 等类型的字符串转换为 DECIMAL 类型的数值' },
    { label: 'TRUNC', insertText: 'TRUNC(n [,m])', description: "截取数值函数，str 内只能为数字和'-', '+', '.' 的组合" },
    { label: 'TRUNCATE', insertText: 'TRUNCATE(n [,m])', description: '截取数值函数，等价于 TRUNC 函数' },
    { label: 'TO_CHAR', insertText: 'TO_CHAR(n [, fmt])', description: '将数值类型的数据转换为 VARCHAR 类型输出' },
    { label: 'BITAND', insertText: 'BITAND(n1, n2)', description: '求两个数值型数值按位进行 AND 运算的结果' },
    { label: 'NANVL', insertText: 'NANVL(n1, n2)', description: '有一个参数为空则返回空，否则返回 n1 的值' },
    { label: 'REMAINDER', insertText: 'REMAINDER(n1, n2)', description: '计算 n1 除 n2 的余数，余数取绝对值更小的那一个' },
    { label: 'TO_BINARY_FLOAT', insertText: 'TO_BINARY_FLOAT(n)', description: '将 number、real 或 double 类型数值转换成 binary float 类型' },
    { label: 'TO_BINARY_DOUBLE', insertText: 'TO_BINARY_DOUBLE(n)', description: '将 number、real 或 float 类型数值转换成 binary double 类型' },
    // 字符串函数
    { label: 'ASCII', insertText: 'ASCII(char)', description: '返回字符对应的整数' },
    { label: 'ASCIISTR', insertText: 'ASCIISTR(char)', description: '将字符串 char 中，非 ASCII 的字符转成 \\XXXX(UTF-16)格式，ASCII 字符保持不变' },
    { label: 'BIT_LENGTH', insertText: 'BIT_LENGTH(char)', description: '求字符串的位长度' },
    { label: 'CHAR', insertText: 'CHAR(n)', description: '返回整数 n 对应的字符' },
    { label: 'CHAR_LENGTH', insertText: 'CHAR_LENGTH(char)', description: '求字符串的串长度' },
    { label: 'CHARACTER_LENGTH', insertText: 'CHARACTER_LENGTH(char)', description: '求字符串的串长度' },
    { label: 'CHR', insertText: 'CHR(n)', description: '返回整数 n 对应的字符，等价于 CHAR(n)' },
    { label: 'CONCAT', insertText: 'CONCAT(char1,char2,char3,...)', description: '顺序联结多个字符串成为一个字符串' },
    {
        label: 'DIFFERENCE',
        insertText: 'DIFFERENCE(char1,char2)',
        description: '返回两个值串同一位置出现相同字符的个数。',
    },
    { label: 'INITCAP', insertText: 'INITCAP(char)', description: '将字符串中单词的首字符转换成大写的字符' },
    {
        label: 'INS',
        insertText: 'INS(char1,begin,n,char2)',
        description: '删除在字符串 char1 中以 begin 参数所指位置开始的 n 个字符, 再把 char2 插入到 char1 串的 begin 所指位置',
    },
    {
        label: 'INSERT',
        insertText: 'INSERT(char1,n1,n2,char2)',
        description: '将字符串 char1 从 n1 的位置开始删除 n2 个字符，并将 char2 插入到 char1 中 n1 的位置',
    },
    {
        label: 'INSSTR',
        insertText: 'INSSTR(char1,n1,n2,char2)',
        description: '将字符串 char1 从 n1 的位置开始删除 n2 个字符，并将 char2 插入到 char1 中 n1 的位置',
    },
    {
        label: 'INSTR',
        insertText: 'INSTR(char1,char2[,n,[m]])',
        description: '从输入字符串char1的第n个字符开始查找字符串 char2 的第 m 次出现的位置，以字符计算',
    },
    { label: 'INSTRB', insertText: 'INSTRB(char1,char2[,n,[m]])', description: '从 char1 的第 n 个字节开始查找字符串 char2 的第 m 次出现的位置，以字节计算' },
    { label: 'LCASE', insertText: 'LCASE(char)', description: '将大写的字符串转换为小写的字符串' },
    { label: 'LEFT', insertText: 'LEFT(char,n)', description: '返回字符串最左边的 n 个字符组成的字符串' },
    { label: 'LEFTSTR', insertText: 'LEFTSTR(char,n)', description: '返回字符串最左边的 n 个字符组成的字符串' },
    { label: 'LEN', insertText: 'LEN(char)', description: '返回给定字符串表达式的字符(而不是字节)个数（汉字为一个字符），其中不包含尾随空格' },
    { label: 'LENGTH', insertText: 'LENGTH(clob)', description: '返回给定字符串表达式的字符(而不是字节)个数（汉字为一个字符），其中包含尾随空格' },
    { label: 'OCTET_LENGTH', insertText: 'OCTET_LENGTH(char)', description: '返回输入字符串的字节数' },
    { label: 'LOCATE', insertText: 'LOCATE(char1,char2[,n])', description: '返回 char1 在 char2 中首次出现的位置' },
    { label: 'LOWER', insertText: 'LOWER(char)', description: '将大写的字符串转换为小写的字符串' },
    { label: 'LPAD', insertText: 'LPAD(char1,n,char2)', description: '在输入字符串的左边填充上 char2 指定的字符，将其拉伸至 n 个字节长度' },
    { label: 'LTRIM', insertText: 'LTRIM(str[,set])', description: '删除字符串 str 左边起，出现在 set 中的任何字符，当遇到不在 set 中的第一个字符时返回结果' },
    { label: 'POSITION', insertText: 'POSITION(char1, char2)', description: '求串 1 在串 2 中第一次出现的位置' },
    { label: 'REPEAT', insertText: 'REPEAT(char,n)', description: '返回将字符串重复 n 次形成的字符串' },
    { label: 'REPEATSTR', insertText: 'REPEATSTR(char,n)', description: '返回将字符串重复 n 次形成的字符串' },
    {
        label: 'REPLACE',
        insertText: 'REPLACE(str, search [,replace])',
        description: '将输入字符串 STR 中所有出现的字符串 search 都替换成字符串 replace ,其中 str 为 char、clob 或 text 类型',
    },
    { label: 'REPLICATE', insertText: 'REPLICATE(char,times)', description: '把字符串 char 自己复制 times 份' },
    { label: 'REVERSE', insertText: 'REVERSE(char)', description: '将字符串反序' },
    { label: 'RIGHT', insertText: 'RIGHT(char,n)', description: '返回字符串最右边 n 个字符组成的字符串' },
    { label: 'RIGHTSTR', insertText: 'RIGHTSTR(char,n)', description: '返回字符串最右边 n 个字符组成的字符串' },
    { label: 'RPAD', insertText: 'RPAD(char1,n[,char2])', description: '类似 LPAD 函数，只是向右拉伸该字符串使之达到 n 个字节长度' },
    { label: 'RTRIM', insertText: 'RTRIM(str[,set])', description: '删除字符串str右边起出现的set中的任何字符，当遇到不在 set 中的第一个字符时返回结果' },
    { label: 'SOUNDEX', insertText: 'SOUNDEX(char)', description: '返回一个表示字符串发音的字符串' },
    { label: 'SPACE', insertText: 'SPACE(n)', description: '返回一个包含 n 个空格的字符串' },
    { label: 'STRPOSDEC', insertText: 'STRPOSDEC(char[,pos])', description: '把字符串 char 中指定位置 pos 上的字节值减一' },
    { label: 'STRPOSINC', insertText: 'STRPOSINC(char)', description: '把字符串 char 中最后一个字节的值加一' },
    { label: 'STRPOSINC', insertText: 'STRPOSINC(char,pos)', description: '把字符串 char 中指定位置 pos 上的字节值加一' },
    {
        label: 'STUFF',
        insertText: 'STUFF(char1,begin,n,char2)',
        description: '删除在字符串 char1 中以 begin 参数所指位置开始的 n 个字符, 再把 char2 插入到 char1 串的 begin 所指位置',
    },
    { label: 'SUBSTR', insertText: 'SUBSTR(char[,m[,n]])', description: '返回 char 中从字符位置 m 开始的 n 个字符' },
    { label: 'SUBSTRING', insertText: 'SUBSTRING(char [FROM m [FOR n]])', description: '返回 char 中从字符位置 m 开始的 n 个字符' },
    { label: 'SUBSTRB', insertText: 'SUBSTRB(char,m[,n])', description: 'SUBSTR 函数等价的单字节形式' },
    { label: 'TO_CHAR', insertText: 'TO_CHAR(character)', description: '将 VARCHAR、CLOB、TEXT 类型的数据转化为 VARCHAR 类型输出' },
    { label: 'TRANSLATE', insertText: 'TRANSLATE(char,from,to)', description: '将所有出现在搜索字符集中的字符转换成字符集中的相应字符' },
    { label: 'TRIM', insertText: 'TRIM([<<LEADING|TRAILING|BOTH>[char] | char> FROM] str)', description: '删去字符串 str 中由 char 指定的字符' },
    { label: 'UCASE', insertText: 'UCASE(char)', description: '将小写的字符串转换为大写的字符串' },
    { label: 'UPPER', insertText: 'UPPER(char)', description: '将小写的字符串转换为大写的字符串' },
    { label: 'NLS_UPPER', insertText: 'NLS_UPPER(char)', description: '将小写的字符串转换为大写的字符串' },
    { label: 'REGEXP', insertText: 'REGEXP(char, pattern)', description: '根据符合 POSIX 标准的正则表达式进行字符串匹配' },
    {
        label: 'OVERLAY',
        insertText: 'OVERLAY(char1 PLACING char2 FROM int [FOR int])',
        description: '字符串覆盖函数，用 char2 覆盖 char1 中指定的子串，返回修改后的 char1',
    },
    { label: 'TEXT_EQUAL', insertText: 'TEXT_EQUAL(n1,n2)', description: '返回两个 LONGVARCHAR 类型的值的比较结果，相同返回 1，否则返回 0' },
    { label: 'BLOB_EQUAL', insertText: 'BLOB_EQUAL(n1,n2)', description: '返回两个 LONGVARBINARY 类型的值的比较结果，相同返回 1，否则返回 0' },
    { label: 'NLSSORT', insertText: 'NLSSORT(str1 [,nls_sort=str2])', description: '返回对自然语言排序的编码' },
    { label: 'GREATEST', insertText: 'GREATEST(char {,char})', description: '求一个或多个字符串中最大的字符串' },
    { label: 'GREAT', insertText: 'GREAT (char1, char2)', description: '求 char 1、char 2 中最大的字符串' },
    { label: 'TO_SINGLE_BYTE', insertText: 'TO_SINGLE_BYTE (char)', description: '将多字节形式的字符（串）转换为对应的单字节形式' },
    { label: 'TO_MULTI_BYTE', insertText: 'TO_MULTI_BYTE (char)', description: '将单字节形式的字符（串）转换为对应的多字节形式' },
    { label: 'EMPTY_CLOB', insertText: 'EMPTY_CLOB ()', description: '初始化 clob 字段' },
    { label: 'EMPTY_BLOB', insertText: 'EMPTY_BLOB ()', description: '初始化 blob 字段' },
    {
        label: 'UNISTR',
        insertText: 'UNISTR (char)',
        description: "将字符串 char 中，ASCII 编码或 Unicode 编码（'\\XXXX' 4 个 16 进制字符格式）转成本地字符。对于其他字符保持不变",
    },
    { label: 'ISNULL', insertText: 'ISNULL(char)', description: '判断表达式是否为 NULL' },
    { label: 'CONCAT_WS', insertText: 'CONCAT_WS(delim, char1,char2,char3,…)', description: '顺序联结多个字符串成为一个字符串，并用 delim 分割' },
    { label: 'SUBSTRING_INDEX', insertText: 'SUBSTRING_INDEX(char, delim, count)', description: '按关键字截取字符串，截取到指定分隔符出现指定次数位置之前' },
    { label: 'COMPOSE', insertText: 'COMPOSE(varchar str)', description: '在 UTF8 库下，将 str 以本地编码的形式返回' },
    {
        label: 'FIND_IN_SET',
        insertText: 'FIND_IN_SET(str, strlist[,separator])',
        description: '查询 strlist 中是否包含 str，返回 str 在 strlist 中第一次出现的位置或 NULL',
    },
    { label: 'TRUNC', insertText: 'TRUNC(str1, str2)', description: '截取字符串函数' },
    //日期时间函数
    { label: 'ADD_DAYS', insertText: 'ADD_DAYS(date,n)', description: '返回日期加上 n 天后的新日期' },
    { label: 'ADD_MONTHS', insertText: 'ADD_MONTHS(date,n)', description: '在输入日期上加上指定的几个月返回一个新日期' },
    { label: 'ADD_WEEKS', insertText: 'ADD_WEEKS(date,n)', description: '返回日期加上 n 个星期后的新日期' },
    { label: 'CURDATE', insertText: 'CURDATE()', description: '返回系统当前日期' },
    { label: 'CURTIME', insertText: 'CURTIME(n)', description: '返回系统当前时间' },
    { label: 'CURRENT_DATE', insertText: 'CURRENT_DATE()', description: '返回系统当前日期' },
    { label: 'CURRENT_TIME', insertText: 'CURRENT_TIME(n)', description: '返回系统当前时间' },
    { label: 'CURRENT_TIMESTAMP', insertText: 'CURRENT_TIMESTAMP(n)', description: '返回系统当前带会话时区信息的时间戳' },
    { label: 'DATEADD', insertText: 'DATEADD(datepart,n,date)', description: '向指定的日期加上一段时间' },
    { label: 'DATEDIFF', insertText: 'DATEDIFF(datepart,date1,date2)', description: '返回跨两个指定日期的日期和时间边界数' },
    { label: 'DATEPART', insertText: 'DATEPART(datepart,date)', description: '返回代表日期的指定部分的整数' },
    { label: 'DAY', insertText: 'DAY(date)', description: '返回日期中的天数' },
    { label: 'DAYNAME', insertText: 'DAYNAME(date)', description: '返回日期的星期名称' },
    { label: 'DAYOFMONTH', insertText: 'DAYOFMONTH(date)', description: '返回日期为所在月份中的第几天' },
    { label: 'DAYOFWEEK', insertText: 'DAYOFWEEK(date)', description: '返回日期为所在星期中的第几天' },
    { label: 'DAYOFYEAR', insertText: 'DAYOFYEAR(date)', description: '返回日期为所在年中的第几天' },
    { label: 'DAYS_BETWEEN', insertText: 'DAYS_BETWEEN(date1,date2)', description: '返回两个日期之间的天数' },
    { label: 'EXTRACT', insertText: 'EXTRACT(时间字段 FROM date)', description: '抽取日期时间或时间间隔类型中某一个字段的值' },
    { label: 'GETDATE', insertText: 'GETDATE(n)', description: '返回系统当前时间戳' },
    { label: 'GREATEST', insertText: 'GREATEST(date {,date})', description: '求一个或多个日期中的最大日期' },
    { label: 'GREAT', insertText: 'GREAT(date1,date2)', description: '求 date1、date2 中的最大日期' },
    { label: 'HOUR', insertText: 'HOUR(time)', description: '返回时间中的小时分量' },
    { label: 'LAST_DAY', insertText: 'LAST_DAY(date)', description: '返回输入日期所在月份最后一天的日期' },
    { label: 'LEAST', insertText: 'LEAST(date {,date})', description: '求一个或多个日期中的最小日期' },
    { label: 'MINUTE', insertText: 'MINUTE(time)', description: '返回时间中的分钟分量' },
    { label: 'MONTH', insertText: 'MONTH(date)', description: '返回日期中的月份分量' },
    { label: 'MONTHNAME', insertText: 'MONTHNAME(date)', description: '返回日期中月分量的名称' },
    { label: 'MONTHS_BETWEEN', insertText: 'MONTHS_BETWEEN(date1,date2)', description: '返回两个日期之间的月份数' },
    { label: 'NEXT_DAY', insertText: 'NEXT_DAY(date1,char2)', description: '返回输入日期指定若干天后的日期' },
    { label: 'NOW', insertText: 'NOW(n)', description: '返回系统当前时间戳' },
    { label: 'QUARTER', insertText: 'QUARTER(date)', description: '返回日期在所处年中的季节数' },
    { label: 'SECOND', insertText: 'SECOND(time)', description: '返回时间中的秒分量' },
    { label: 'ROUND', insertText: 'ROUND(date1[, fmt])', description: '把日期四舍五入到最接近格式元素指定的形式' },
    { label: 'TIMESTAMPADD', insertText: 'TIMESTAMPADD(datepart,n,timestamp)', description: '返回时间戳 timestamp 加上 n 个 datepart 指定的时间段的结果' },
    {
        label: 'TIMESTAMPDIFF',
        insertText: 'TIMESTAMPDIFF(datepart,timestamp1,timestamp2)',
        description: '返回一个表明timestamp2与timestamp1之间的指定 datepart 类型时间间隔的整数',
    },
    { label: 'SYSDATE', insertText: 'SYSDATE()', description: '返回系统的当前日期' },
    { label: 'TO_DATE', insertText: "TO_DATE(CHAR[,fmt[,'nls']])", description: '字符串转换为日期时间数据类型' },
    {
        label: 'FROM_TZ',
        insertText: 'FROM_TZ(timestamp,timezonetz_name])',
        description: '将时间戳类型 timestamp 和时区类型 timezone（或时区名称 tz_name）转化为 timestamp with timezone 类型',
    },
    { label: 'TZ_OFFSET', insertText: 'TZ_OFFSET(timezone|[tz_name])', description: '返回给定的时区或时区名和标准时区(UTC)的偏移量' },
    { label: 'TRUNC', insertText: 'TRUNC(date[,fmt])', description: '把日期截断到最接近格式元素指定的形式' },
    { label: 'WEEK', insertText: 'WEEK(date)', description: '返回日期为所在年中的第几周' },
    { label: 'WEEKDAY', insertText: 'WEEKDAY(date)', description: '返回当前日期的星期值' },
    { label: 'WEEKS_BETWEEN', insertText: 'WEEKS_BETWEEN(date1,date2)', description: '返回两个日期之间相差周数' },
    { label: 'YEAR', insertText: 'YEAR(date)', description: '返回日期的年分量' },
    { label: 'YEARS_BETWEEN', insertText: 'YEARS_BETWEEN(date1,date2)', description: '返回两个日期之间相差年数' },
    { label: 'LOCALTIME', insertText: 'LOCALTIME(n)', description: '返回系统当前时间' },
    { label: 'LOCALTIMESTAMP', insertText: 'LOCALTIMESTAMP(n)', description: '返回系统当前时间戳' },
    { label: 'OVERLAPS', insertText: 'OVERLAPS(start1, end1, start2, end2)', description: '返回两个时间段是否存在重叠' },
    {
        label: 'TO_CHAR',
        insertText: 'TO_CHAR(date[,fmt[,nls]])',
        description: '将日期数据类型 DATE 转换为一个在日期语法 fmt 中指定语法的 VARCHAR 类型字符串。',
    },
    { label: 'SYSTIMESTAMP', insertText: 'SYSTIMESTAMP(n)', description: '返回系统当前带数据库时区信息的时间戳' },
    { label: 'NUMTODSINTERVAL', insertText: 'NUMTODSINTERVAL(dec,interval_unit)', description: '转换一个指定的 DEC 类型到 INTERVAL DAY TO SECOND' },
    { label: 'NUMTOYMINTERVAL', insertText: 'NUMTOYMINTERVAL (dec,interval_unit)', description: '转换一个指定的 DEC 类型值到 INTERVAL YEAR TO MONTH' },
    { label: 'WEEK', insertText: 'WEEK(date, mode)', description: '根据指定的 mode 计算日期为年中的第几周' },
    {
        label: 'UNIX_TIMESTAMP',
        insertText: 'UNIX_TIMESTAMP (datetime)',
        description: "返回自标准时区的'1970-01-01 00:00:00 +0:00'的到本地会话时区的指定时间的秒数差",
    },
    { label: 'FROM_UNIXTIME', insertText: 'FROM_UNIXTIME(unixtime)', description: "返回将自'1970-01-01 00:00:00'的秒数差转成本地会话时区的时间戳类型" },
    {
        label: 'FROM_UNIXTIME',
        insertText: 'FROM_UNIXTIME(unixtime, fmt)',
        description: "将自'1970-01-01 00:00:00'的秒数差转成本地会话时区的指定 fmt 格式的时间串",
    },
    { label: 'SESSIONTIMEZONE', insertText: 'SESSIONTIMEZONE', description: '返回当前会话的时区' },
    { label: 'DBTIMEZONE', insertText: 'DBTIMEZONE', description: '返回当前数据库的时区' },
    { label: 'DATE_FORMAT', insertText: 'DATE_FORMAT(d, format)', description: '以不同的格式显示日期/时间数据' },
    { label: 'TIME_TO_SEC', insertText: 'TIME_TO_SEC(d)', description: '将时间换算成秒' },
    { label: 'SEC_TO_TIME', insertText: 'SEC_TO_TIME(sec)', description: '将秒换算成时间' },
    { label: 'TO_DAYS', insertText: 'TO_DAYS(timestamp)', description: '转换成公元 0 年 1 月 1 日的天数差' },
    { label: 'DATE_ADD', insertText: 'DATE_ADD(datetime, interval)', description: '返回一个日期或时间值加上一个时间间隔的时间值' },
    { label: 'DATE_SUB', insertText: 'DATE_SUB(datetime, interval)', description: '返回一个日期或时间值减去一个时间间隔的时间值' },
    { label: 'SYS_EXTRACT_UTC', insertText: 'SYS_EXTRACT_UTC(d timestamp)', description: '将所给时区信息转换为 UTC 时区信息' },
    { label: 'TO_DSINTERVAL', insertText: 'TO_DSINTERVAL(d timestamp)', description: '转换一个 timestamp 类型值到 INTERVAL DAY TO SECOND' },
    { label: 'TO_YMINTERVAL', insertText: 'TO_YMINTERVAL(d timestamp)', description: '转换一个 timestamp 类型值到 INTERVAL YEAR TO MONTH' },
    // 空值判断函数
    { label: 'COALESCE', insertText: 'COALESCE(n1,n2,…nx)', description: '返回第一个非空的值' },
    { label: 'IFNULL', insertText: 'IFNULL(n1,n2)', description: '当 n1 为非空时，返回 n1；若 n1 为空，则返回 n2' },
    { label: 'ISNULL', insertText: 'ISNULL(n1,n2)', description: '当 n1 为非空时，返回 n1；若 n1 为空，则返回 n2' },
    { label: 'NULLIF', insertText: 'NULLIF(n1,n2)', description: '如果 n1=n2 返回 NULL，否则返回 n1' },
    { label: 'NVL', insertText: 'NVL(n1,n2)', description: '返回第一个非空的值' },
    { label: 'NULL_EQU', insertText: 'NULL_EQU(n1,n2)', description: '返回两个类型相同的值的比较' },
    // 类型转换函数
    { label: 'CAST', insertText: 'CAST(value AS 类型说明)', description: '将 value 转换为指定的类型' },
    {
        label: 'CONVERT',
        insertText: 'CONVERT(类型说明,value)',
        description:
            '用于当 INI 参数 ENABLE_CS_CVT=0 时，将 value 转换为指定的类型；用于当 INI 参数 ENABLE_CS_CVT=1 时，将字符串从原串编码格式转换成目的编码格式',
    },
    {
        label: 'CONVERT',
        insertText: 'CONVERT(char, dest_char_set [,source_char_set ] )',
        description:
            '用于当 INI 参数 ENABLE_CS_CVT=0 时，将 value 转换为指定的类型；用于当 INI 参数 ENABLE_CS_CVT=1 时，将字符串从原串编码格式转换成目的编码格式',
    },
    { label: 'HEXTORAW', insertText: 'HEXTORAW(exp)', description: '将 exp 转换为 BLOB 类型' },
    { label: 'RAWTOHEX', insertText: 'RAWTOHEX(exp)', description: '将 exp 转换为 VARCHAR 类型' },
    { label: 'BINTOCHAR', insertText: 'BINTOCHAR(exp)', description: '将 exp 转换为 CHAR' },
    { label: 'TO_BLOB', insertText: 'TO_BLOB(value)', description: '将 value 转换为 blob' },
    { label: 'UNHEX', insertText: 'UNHEX(exp)', description: '将十六进制的 exp 转换为格式字符串' },
    { label: 'HEX', insertText: 'HEX(exp)', description: '将字符串的 exp 转换为十六进制字符串' },
    // 杂类函数
    { label: 'DECODE', insertText: 'DECODE(exp, search1, result1, … searchn, resultn [,default])', description: '查表译码' },
    { label: 'ISDATE', insertText: 'ISDATE(exp)', description: '判断表达式是否为有效的日期' },
    { label: 'ISNUMERIC', insertText: 'ISNUMERIC(exp)', description: '判断表达式是否为有效的数值' },
    { label: 'DM_HASH', insertText: 'DM_HASH(exp)', description: '根据给定表达式生成 HASH 值' },
    { label: 'LNNVL', insertText: 'LNNVL(condition)', description: '根据表达式计算结果返回布尔值' },
    { label: 'LENGTHB', insertText: 'LENGTHB(value)', description: '返回 value 的字节数' },
    {
        label: 'FIELD',
        insertText: 'FIELD(value, e1, e2, e3, e4...en)',
        description: '返回 value 在列表 e1, e2, e3, e4...en 中的位置序号，不在输入列表时则返回 0',
    },
    { label: 'ORA_HASH', insertText: 'ORA_HASH(exp [,max_bucket [,seed_value]])', description: '为表达式 exp 生成 HASH 桶值' },
];

let dmDialectInfo: DialectInfo;
let dmCompletions: EditorCompletion;
class DMDialect extends SchemaDialectBase {
    getCapabilities(): DialectCapabilities {
        return defineCapabilities({
            defaultIndexType: 'NORMAL',
            sqlSplitOptions: plsqlSplitOptions,
        });
    }

    getInfo(): DialectInfo {
        if (dmDialectInfo) {
            return dmDialectInfo;
        }

        dmDialectInfo = {
            name: 'DM',
            icon: 'icon db/dm',
            defaultPort: 5236,
            formatSqlDialect: 'plsql',
            columnTypes: [...DM_TYPE_LIST].sort((a, b) => a.udtName.localeCompare(b.udtName)),
        };
        return dmDialectInfo;
    }

    /** 编辑器联想词由 monaco 语言定义派生，按需加载并缓存（详见 types.ts 的 DialectInfo 注释） */
    async getEditorCompletions(): Promise<EditorCompletion> {
        if (dmCompletions) {
            return dmCompletions;
        }

        const { language: sqlLanguage } = await import('monaco-editor/languages/definitions/sql/sql.js');
        let { keywords, operators, builtinVariables } = sqlLanguage;
        let functionNames = replaceFunctions.map((a) => a.label);
        let excludeKeywords = new Set(functionNames.concat(operators));

        dmCompletions = {
            keywords: keywords
                .filter((a: string) => !excludeKeywords.has(a)) // 移除已存在的operator、function
                .map((a: string): EditorCompletionItem => ({ label: a, description: 'keyword' }))
                .concat(
                    // 加上自定义的关键字
                    commonCustomKeywords.map((a): EditorCompletionItem => ({
                        label: a,
                        description: 'keyword',
                    }))
                ),
            operators: operators.map((a: string): EditorCompletionItem => ({ label: a, description: 'operator' })),
            functions: replaceFunctions,
            variables: builtinVariables.map((a: string): EditorCompletionItem => ({ label: a, description: 'var' })),
        };
        return dmCompletions;
    }

    getDefaultSelectSql(db: string, table: string, condition: string, orderBy: string, pageNum: number, limit: number) {
        return `SELECT * FROM ${this.quoteIdentifier(table)} ${condition ? 'WHERE ' + condition : ''} ${orderBy ? orderBy : ''} ${this.getPageSql(pageNum, limit)};`;
    }

    getPageSql(pageNum: number, limit: number) {
        return ` OFFSET ${(pageNum - 1) * limit} LIMIT ${limit}`;
    }

    getPreviewSql(sql: string, limit = 1): string {
        return appendLimitSql(sql, limit);
    }

    getPageSnippet(): SqlSnippetTemplate {
        return rownumPageSnippet;
    }

    getDefaultColumns(): ColumnDefinition[] {
        return createDefaultColumns(defaultColumnConfigs.dm);
    }

    // ==================== 默认值格式化钩子（覆写基类的配置方法） ====================

    /** DM 默认值需加引号的类型名 */
    protected getDefaultValueQuotedTypeNames(): string[] {
        return ['char', 'time', 'date', 'text'];
    }

    /** DM 时间/日期列的默认值中不加引号的函数名（基类统一转小写比较） */
    protected getUnquotedDefaultFunctionNames(): string[] {
        return ['current_date', 'sysdate', 'curdate', 'curtime'];
    }

    /** DM 自增列使用 IDENTITY 关键字 */
    genColumnBasicSql(cl: ColumnDefinition): string {
        const length = this.getTypeLengthSql(cl);
        const incr = cl.autoIncrement ? 'IDENTITY' : '';
        // IDENTITY 列不能再带 DEFAULT（DM 报错：自增列不允许默认值）
        const defVal = incr ? '' : this.getDefaultValueSql(cl);
        const name = this.resolveColumnName(cl);
        // 与 Oracle 同源：可空必须显式写 NULL，省略可空性不会撤销既有的 NOT NULL 约束
        return ` ${this.quoteIdentifier(name)} ${cl.type}${length} ${incr} ${cl.nullable ? 'NULL' : 'NOT NULL'} ${defVal} `;
    }

    // ==================== DM 特有的 DDL 方法 ====================

    getCreateTableSql(data: TableEditContext): string {
        let dbTable = buildSchemaTable(this.quoteIdentifier, data.db, data.tableName);

        let createSql = '';
        let tableCommentSql = '';
        let columCommentSql = '';

        // 创建表结构
        let pks = [] as string[];
        let fields: string[] = [];
        data.fields.res.forEach((item: ColumnDefinition) => {
            item.name && fields.push(this.genColumnBasicSql(item));
            if (item.isPrimaryKey) {
                pks.push(this.quoteIdentifier(item.name));
            }
            // 列注释
            if (item.comment) {
                columCommentSql += `COMMENT ON COLUMN ${dbTable}.${this.quoteIdentifier(item.name)} IS '${QuoteEscape(item.comment)}';`;
            }
        });
        // 建表
        const pkClause = pks.length > 0 ? `,\n  PRIMARY KEY (${pks.join(',')})` : '';
        createSql = `CREATE TABLE ${dbTable} (\n  ${fields.join(',\n  ')}${pkClause}\n);`;
        // 表注释
        if (data.tableComment) {
            tableCommentSql = `COMMENT ON TABLE ${dbTable} IS '${QuoteEscape(data.tableComment)}';`;
        }

        return createSql + tableCommentSql + columCommentSql;
    }

    getCreateIndexSql(tableData: TableEditContext): string {
        let dbTable = buildSchemaTable(this.quoteIdentifier, tableData.db, tableData.tableName);

        // 创建索引
        let sql: string[] = [];
        tableData.indexes.res.forEach((a: IndexDefinition) => {
            const cols = a.columnNames.map((c) => this.quoteIdentifier(c)).join(',');
            sql.push(`CREATE ${a.unique ? 'UNIQUE ' : ''}INDEX ${this.quoteIdentifier(a.indexName)} ON ${dbTable} (${cols})`);
        });
        return sql.join(';');
    }

    getDropTableSql(db: string, table: string): string {
        // 必须带 schema 限定，否则会解析到当前登录用户的同名对象
        return `DROP TABLE ${buildSchemaTable(this.quoteIdentifier, db, table)}`;
    }

    getModifyColumnSql(tableData: TableEditContext, tableName: string, changeData: ChangeDiff<ColumnDefinition>): string {
        let dbTable = buildSchemaTable(this.quoteIdentifier, tableData.db, tableName);

        let modifySql = '';
        let dropSql = '';
        let renameSql = '';
        let commentSql = '';

        if (changeData.add.length > 0) {
            changeData.add.forEach((a) => {
                modifySql += `ALTER TABLE ${dbTable} ADD ${this.genColumnBasicSql(a)};`;
                if (a.comment) {
                    commentSql += `COMMENT ON COLUMN ${dbTable}.${this.quoteIdentifier(a.name)} IS '${QuoteEscape(a.comment)}';`;
                }
            });
        }

        if (changeData.upd.length > 0) {
            changeData.upd.forEach((a) => {
                const renamed = !!a.oldName && a.name !== a.oldName;
                const old = tableData.fields.oldFields.find((f) => f.name === (a.oldName || a.name));
                // 修改了字段名
                if (renamed) {
                    renameSql += `ALTER TABLE ${dbTable} RENAME COLUMN ${this.quoteIdentifier(a.oldName!)} TO ${this.quoteIdentifier(a.name)};`;
                }
                // 注释变化（含清空）才下发；DM 空串等同 NULL，可撤销旧注释
                if ((old?.comment ?? '') !== (a.comment ?? '')) {
                    commentSql += `COMMENT ON COLUMN ${dbTable}.${this.quoteIdentifier(a.name)} IS '${QuoteEscape(a.comment)}';`;
                }
                modifySql += `ALTER TABLE ${dbTable} MODIFY ${this.genColumnBasicSql(a)};`;
            });
        }

        if (changeData.del.length > 0) {
            changeData.del.forEach((a) => {
                dropSql += `ALTER TABLE ${dbTable} DROP COLUMN ${this.quoteIdentifier(a.name)};`;
            });
        }

        // 主键按「旧主键 → 新主键」整体求值（复合主键不能只取被改动的那几列，会丢成员）
        const primaryKey = diffPrimaryKey(tableData.fields.oldFields, tableData.fields.res);
        const hasOldPrimaryKey = tableData.fields.oldFields.some((field) => field.isPrimaryKey);
        let dropPkSql = primaryKey.changed && hasOldPrimaryKey ? `ALTER TABLE ${dbTable} DROP PRIMARY KEY;` : '';
        let addPkSql =
            primaryKey.changed && primaryKey.columns.length > 0
                ? `ALTER TABLE ${dbTable} ADD PRIMARY KEY (${primaryKey.columns.map((name) => this.quoteIdentifier(name)).join(',')});`
                : '';

        return dropPkSql + modifySql + dropSql + renameSql + addPkSql + commentSql;
    }

    getModifyIndexSql(tableData: TableEditContext, tableName: string, changeData: ChangeDiff<IndexDefinition>): string {
        let dbTable = buildSchemaTable(this.quoteIdentifier, tableData.db, tableName);
        const schema = extractSchema(tableData.db);

        // 不能直接修改索引名和字段、需要先删后加
        let dropIndexNames: string[] = [];
        let addIndexes: IndexDefinition[] = [];

        if (changeData.upd.length > 0) {
            changeData.upd.forEach((a) => {
                dropIndexNames.push(a.indexName);
                addIndexes.push(a);
            });
        }

        if (changeData.del.length > 0) {
            changeData.del.forEach((a) => {
                dropIndexNames.push(a.indexName);
            });
        }

        if (changeData.add.length > 0) {
            changeData.add.forEach((a) => {
                addIndexes.push(a);
            });
        }

        if (dropIndexNames.length > 0 || addIndexes.length > 0) {
            let sql: string[] = [];
            if (dropIndexNames.length > 0) {
                dropIndexNames.forEach((a) => {
                    const idxRef = schema ? `${this.quoteIdentifier(schema)}.${this.quoteIdentifier(a)}` : this.quoteIdentifier(a);
                    sql.push(`DROP INDEX ${idxRef}`);
                });
            }

            if (addIndexes.length > 0) {
                addIndexes.forEach((a) => {
                    const cols = a.columnNames.map((c) => this.quoteIdentifier(c)).join(',');
                    sql.push(`CREATE ${a.unique ? 'UNIQUE ' : ''}INDEX ${this.quoteIdentifier(a.indexName)} ON ${dbTable} (${cols})`);
                });
            }
            return sql.join(';');
        }
        return '';
    }

    getModifyTableInfoSql(tableData: TableInfoEditContext): string {
        let schema = extractSchema(tableData.db);

        let sql = '';

        if (tableData.oldTableName !== tableData.tableName) {
            let baseTable = `${this.quoteIdentifier(schema)}.${this.quoteIdentifier(tableData.oldTableName)}`;
            sql += `ALTER TABLE ${baseTable} RENAME TO ${this.quoteIdentifier(tableData.tableName)};`;
        }
        if (tableData.oldTableComment !== tableData.tableComment) {
            let baseTable = `${this.quoteIdentifier(schema)}.${this.quoteIdentifier(tableData.tableName)}`;
            sql += `COMMENT ON TABLE ${baseTable} IS '${QuoteEscape(tableData.tableComment)}';`;
        }
        return sql;
    }

    getDataType(columnType: string): DataType {
        return getDefaultDataType(columnType) as DataType;
    }

    wrapValue(columnType: string, value: unknown): string | number {
        return wrapValueDefault(columnType, value) as string | number;
    }

    getBatchInsertPreviewSql(tableName: string, fieldArr: string[], duplicateStrategy: DuplicateStrategy): string {
        // 替换
        //  MERGE INTO t_person T1
        //   USING (
        //   <foreach collection="list" item="item" index="index" separator="UNION ALL">
        //   SELECT
        //   #{item.id} id,
        //   #{item.mc} mc,
        //   #{item.sex} sex,
        //   #{item.age} age
        //   FROM dual
        //   </foreach>
        // ) T2 ON (T1.id = T2.id )
        //   WHEN NOT MATCHED THEN INSERT(id, mc, sex,
        //   age) VALUES
        //   (T2.id, T2.mc, T2.sex, T2.age)
        //   WHEN MATCHED THEN UPDATE
        //   SET T1.mc = T2.mc,T1.sex = T2.sex,T1.age = T2.age

        if (duplicateStrategy == DuplicateStrategy.REPLACE || duplicateStrategy == DuplicateStrategy.IGNORE) {
            // 字段数组生成占位符sql
            let phs = [];
            let values = [];
            for (let i = 0; i < fieldArr.length; i++) {
                phs.push(`? ${fieldArr[i]}`);
                values.push(`T2.${fieldArr[i]}`);
            }
            let placeholder = phs.join(',');
            let sql = `MERGE INTO ${tableName} T1 USING 
        (
         SELECT ${placeholder} FROM dual
        ) T2 ON (T1.id = T2.id) 
        WHEN NOT MATCHED THEN INSERT(${fieldArr.join(',')}) VALUES (${values.join(',')})
        WHEN MATCHED THEN UPDATE SET ${fieldArr.map((a) => `T1.${a} = T2.${a}`).join(',')}`;
            return sql;
        } else {
            let placeholder = '?'.repeat(fieldArr.length).split('').join(',');
            return `INSERT INTO ${tableName} (${fieldArr.join(',')}) VALUES (${placeholder}), (${placeholder});`;
        }
    }
}

registerDbDialect(DbType.dm, new DMDialect());
