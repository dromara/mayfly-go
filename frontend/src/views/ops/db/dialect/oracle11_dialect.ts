/** oracle 11g 及以前的版本的一些语法兼容 */
import { DbType } from './dbType';
import { registerDbDialectVersion } from './registry';
import type { DialectInfo, ColumnDefinition, TableEditContext } from './types';
import { OracleDialect } from './oracle_dialect';

let oracle11DialectInfo: DialectInfo;

class Oracle11Dialect extends OracleDialect {
    getInfo(): DialectInfo {
        if (oracle11DialectInfo) {
            return oracle11DialectInfo;
        }

        oracle11DialectInfo = { ...super.getInfo(), name: 'Oracle11x' };
        return oracle11DialectInfo;
    }

    // ==================== Oracle 11g 差异：不支持 IDENTITY，使用序列 + 触发器 ====================

    /** 11g 列 DDL：忽略自增配置（不生成 IDENTITY），自增由序列单独处理 */
    private genOracle11ColumnSql(cl: ColumnDefinition, data?: TableEditContext): string {
        const length = this.getTypeLengthSql(cl);
        let defVal = this.getDefaultValueSql(cl);
        // 自增列使用序列 NEXTVAL 作为默认值
        if (cl.autoIncrement && data) {
            defVal = ` DEFAULT ${data.tableName}_${cl.name}_SEQ.NEXTVAL`;
        }
        const name = this.resolveColumnName(cl);
        // 与基类一致：可空必须显式写 NULL（NOT NULL 是列约束，省略不会撤销）
        return ` ${this.quoteIdentifier(name)} ${cl.type}${length} ${defVal} ${cl.nullable ? 'NULL' : 'NOT NULL'} `;
    }

    /** 基类 genColumnBasicSql 的 11g 适配：无 data 上下文时忽略自增序列 */
    genColumnBasicSql(cl: ColumnDefinition): string {
        return this.genOracle11ColumnSql(cl);
    }

    /** 建表列 DDL：改用 11g 专属列 DDL（含序列默认值） */
    protected createTableColumnSql(cl: ColumnDefinition, data: TableEditContext): string {
        return this.genOracle11ColumnSql(cl, data);
    }

    getOtherCreateTableSql(data: TableEditContext): string {
        // 通过字段自增信息创建自增序列（每条语句必须自带分号，否则多条语句会粘连）
        let result = '';
        data.fields.res.forEach((field: ColumnDefinition) => {
            if (field.autoIncrement) {
                const seqName = `${data.tableName}_${field.name}_SEQ`;
                result += `CREATE SEQUENCE ${seqName} START WITH 1 INCREMENT BY 1 CACHE 20;\n`;
            }
        });
        return result;
    }
}

// 版本特化方言：仅当实例版本为 11 时命中，其余 Oracle 版本走基础方言
registerDbDialectVersion(DbType.oracle + '11', new Oracle11Dialect());
