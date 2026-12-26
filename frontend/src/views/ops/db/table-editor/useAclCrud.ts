import { onMounted, reactive, ref } from 'vue';
import { Msg, useI18nConfirm } from '@/hooks/useI18n';
import { DbInst } from '../db';

/**
 * 访问控制规则面板（表级 / 列级）共用的列表 + 弹窗 CRUD 状态机。
 *
 * 两个面板的接口形状与交互流程完全相同（按 dbCode 查全部规则、新增/编辑共用一个弹窗、
 * 删除前确认、保存/删除后令库的 schema 缓存失效），差异只有接口、表单字段与文案，
 * 经 options 注入；面板只剩模板与字段映射声明。
 */
export interface AclRulePanelOptions<TRow extends { id: number }, TForm extends { id?: number }, TPayload> {
    dbCode: () => string;
    dbName: () => string;
    list: (dbCode: string) => Promise<TRow[]>;
    save: (payload: TPayload) => Promise<unknown>;
    update: (payload: TPayload) => Promise<unknown>;
    remove: (id: number) => Promise<unknown>;
    /** 空表单（「新增」与重置共用；含 id: undefined 以清掉上次编辑的草稿态） */
    createForm: () => TForm;
    /** 行 → 表单（编辑回填；roleIds 必须拷贝，不能与行共享引用） */
    toForm: (row: TRow) => TForm;
    /** 表单 → 请求载荷（补 dbCode / trim 等） */
    toPayload: (form: TForm, dbCode: string) => TPayload;
    /** 必填校验：返回 i18n key 表示失败，null 表示通过 */
    validate: (form: TForm) => string | null;
    deleteConfirm: (row: TRow) => { key: string; params: Record<string, unknown> };
}

export function useAclCrud<TRow extends { id: number }, TForm extends { id?: number }, TPayload>(options: AclRulePanelOptions<TRow, TForm, TPayload>) {
    const rules = ref<TRow[]>([]);
    const loading = ref(false);
    const saving = ref(false);
    const removingId = ref<number | null>(null);
    const formVisible = ref(false);
    const form = reactive(options.createForm()) as TForm;

    const reset = () => {
        Object.assign(form, options.createForm());
    };

    /** 新增：清空表单后开弹窗（与编辑共用同一个弹窗，避免两套录入界面） */
    const openCreate = () => {
        reset();
        formVisible.value = true;
    };

    const load = async () => {
        loading.value = true;
        try {
            rules.value = await options.list(options.dbCode());
        } catch {
            /* 请求层已提示 */
        } finally {
            loading.value = false;
        }
    };

    const edit = (row: TRow) => {
        Object.assign(form, options.toForm(row));
        formVisible.value = true;
    };

    const remove = async (row: TRow) => {
        if (removingId.value !== null) return;
        const { key, params } = options.deleteConfirm(row);
        if (!(await useI18nConfirm(key, params))) {
            return;
        }
        removingId.value = row.id;
        try {
            await options.remove(row.id);
            Msg.deleteSuccess();
            await load();
            DbInst.invalidateSchema(options.dbCode(), options.dbName());
        } catch {
            /* 请求层已提示 */
        } finally {
            removingId.value = null;
        }
    };

    const save = async () => {
        const warningKey = options.validate(form);
        if (warningKey) {
            Msg.warning(warningKey);
            return;
        }
        if (saving.value) return;
        saving.value = true;
        try {
            const payload = options.toPayload(form, options.dbCode());
            if (form.id) {
                await options.update(payload);
            } else {
                await options.save(payload);
            }
            Msg.saveSuccess();
            formVisible.value = false;
            reset();
            await load();
            // 规则变了，表清单/补全的本地缓存必须跟着失效，否则新保护的表还会被提示出来
            DbInst.invalidateSchema(options.dbCode(), options.dbName());
        } catch {
            /* 请求层已提示 */
        } finally {
            saving.value = false;
        }
    };

    onMounted(load);

    return { rules, loading, saving, removingId, formVisible, form, openCreate, edit, remove, save };
}
