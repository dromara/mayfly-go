import { RESOURCE_TYPE_META } from '@/common/resourceTypes.generated';
import { hasPerm } from '@/components/auth/auth';

/**
 * 「可新建资源」判据的单一真源：由类型中心元数据的 Perm.Save 码 + 当前账号权限推导，
 * 首页快捷入口（QuickActions）与就地创建抽屉（Home）共用，避免两处各写一份 any-of 逻辑。
 * 与统一资源管理页 `canCreate = viewableTypes.some(canSaveType)` 同口径（都看能否保存任一类型）。
 */

/** 所有资源类型的保存权限码（manifest 顺序；空 permSave 的类型不计入） */
export const resourceSavePerms: string[] = RESOURCE_TYPE_META.filter((meta) => meta.permSave).map((meta) => meta.permSave);

/** 当前账号是否能新建任一资源类型：决定「新建资源」入口与空态引导按钮显隐 */
export const canCreateAnyResource = (): boolean => resourceSavePerms.some((code) => hasPerm(code));

/**
 * 首个「当前账号可保存」的资源类型值（按 manifest 顺序，机器优先）：作为统一创建抽屉的默认类型，
 * 用户可在抽屉内切换。无可建类型返回 0，由抽屉回落到首个可视类型。
 */
export const firstCreatableResourceType = (): number =>
    RESOURCE_TYPE_META.find((meta) => meta.permSave && hasPerm(meta.permSave))?.value ?? 0;
