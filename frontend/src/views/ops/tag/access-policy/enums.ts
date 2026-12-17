import { EnumValue } from '@/common/Enum';

// 授权策略的启用/禁用：取值与后端 entity.PolicyStatus* 同形（1/-1）。
// 禁用不取 0：筛选表单里零值就是「没选」，与「选了禁用」分不开（后端同样拿零值跳过条件）
export const AccessPolicyStatusEnum = {
    Enable: EnumValue.of(1, 'common.enable').tagTypeSuccess(),
    Disable: EnumValue.of(-1, 'common.disable').tagTypeDanger(),
};
