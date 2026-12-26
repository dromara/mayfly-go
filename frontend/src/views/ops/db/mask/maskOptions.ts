/**
 * 脱敏算法选项（脱敏规则编辑 / 列标签编辑共用）。
 *
 * label 传 i18n key：AutoForm 内部对 option.label 做 $t()，此处预先 t() 会被二次翻译
 * （控制台报缺 key，且切换语言后文案不随之更新）。
 */
export const maskAlgorithmOptions = [
    { label: 'db.maskAlgoFull', value: 'full' },
    { label: 'db.maskAlgoPartial', value: 'partial' },
    { label: 'db.maskAlgoHash', value: 'hash' },
    { label: 'db.maskAlgoRegexReplace', value: 'regexReplace' },
    { label: 'db.maskAlgoPhone', value: 'phone' },
    { label: 'db.maskAlgoEmail', value: 'email' },
    { label: 'db.maskAlgoIdcard', value: 'idcard' },
    { label: 'db.maskAlgoBankCard', value: 'bankCard' },
];
