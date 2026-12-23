/**
 * 内置模板数据定义（表/列/索引模板的静态数据）。
 *
 * i18n 约定（与「模板直接持 key」的设计一致）：
 * 下面所有可翻译字段（name / description / tags / 列 comment / 索引 comment）
 * 一律存放 **i18n key**（如 `db.tplColPriId`），而非中文字面量；展示前由
 * `TemplateService.localizeTemplate()` 统一 `t(key)` 翻译。
 *
 * 这样做的目的是消除历史上的「中文串 → key」反查表（COMMENT_I18N）：
 * 反查表以中文字面量为键，一旦数据里的中文改动就会静默失配、退回显示原始中文，
 * 且无法覆盖未登记的注释（如字典/审计表列、全部索引注释），在非中文语言下中英混排。
 * 改为直接持 key 后，模板即自描述，新增模板只需补数据与对应 i18n 词条，无需回填任何映射表。
 */


/** 内置模板数据（可翻译字段均为 i18n key，需经 localizeTemplate 后方可展示） */

import type { TableTemplate } from '../../types/schema';
import { userTableTemplate } from './templates/userTableTemplate';
import { logTableTemplate } from './templates/logTableTemplate';
import { configTableTemplate } from './templates/configTableTemplate';
import { dictionaryTableTemplate } from './templates/dictionaryTableTemplate';
import { auditTableTemplate } from './templates/auditTableTemplate';

/** 内置模板数据（可翻译字段均为 i18n key，需经 localizeTemplate 后方可展示） */
export const builtinTemplateData: TableTemplate[] = [
    userTableTemplate,
    logTableTemplate,
    configTableTemplate,
    dictionaryTableTemplate,
    auditTableTemplate,
];
