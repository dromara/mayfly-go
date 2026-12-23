import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

/**
 * 「打开资源工作区」只有一个真源。
 *
 * 真实返工：统一列表的运行期动作（终端/文件/数据操作）开的是 ResourceOp 页签，
 * 而页签只由工作区页渲染。首版我只写了裸 `router.push('/my-resource')`，跳过去却没有定位到那台资源；
 * 首页资源卡用的是 `setCodePath + push` 两步。两处各写一遍就会漂移，故收成一个函数。
 */
const SRC = join(process.cwd(), 'src');
const read = (rel: string) => readFileSync(join(SRC, rel), 'utf-8');

const helper = read('views/ops/resource/op/resourceOp.ts');
const listPage = read('views/ops/resource/manage/ResourceListPage.vue');
const actions = read('views/ops/resource/manage/useResourceListActions.ts');
// 动作装配/工作区跳转已抽到 composable：源码守卫按「页面 + composable」整体扫描
const list = `${listPage}\n${actions}`;
const homeCard = read('views/home/resources/Base.vue');
const homePage = read('views/home/Home.vue');

describe('资源工作区跳转的单一真源', () => {
    it('helper 同时做「写定位 codePath」与「跳工作区路由」', () => {
        expect(helper).toMatch(/export async function openResourceWorkspace\(codePath\?: string, path\?: LocateChild\[\]\)/);
        expect(helper).toMatch(/useAutoOpenResource\(\)\.setTarget\(\{ codePath, path \}\)/);
        expect(helper).toMatch(/router\.push\(\{ path: RESOURCE_OP_PATH \}\)/);
        // 空值必须直接返回，否则会把工作区树定位到空串
        expect(helper).toMatch(/if \(!codePath\) \{\n\s+return;/);
    });

    it('统一列表带上了行的 codePath（不是只跳页不定位）', () => {
        expect(list).toMatch(/openResourceWorkspace\(target\?\.codePath \?\? row\?\.tags\?\.\[0\], target\?\.path\)/);
        expect(list).not.toMatch(/router\.push\(\{ path: RESOURCE_OP_PATH \}\)/);
    });

    it('首页两处也走同一函数，不再手搓 setCodePath + push', () => {
        for (const [name, source] of [
            ['home/resources/Base.vue', homeCard],
            ['home/Home.vue', homePage],
        ]) {
            expect(source, `${name} 应复用 openResourceWorkspace`).toMatch(/openResourceWorkspace\(/);
            expect(source, `${name} 不该再自己写 store 定位两步`).not.toMatch(/setTarget\(/);
        }
    });

    // 有歧义就不替用户决定：唯一候选才执行 handler，其余一律只跳转到资源节点
    it('装配层只在候选唯一时带目标执行 handler', () => {
        expect(list).toMatch(/candidates = await action\.needs\(row\)/);
        expect(list).toMatch(/return candidates\.length === 1 \? candidates\[0\] : null/);
        // 不再弹选择器，也不再因「没有候选」中止动作
        expect(list).not.toMatch(/TargetPicker/);
        expect(list).not.toMatch(/actionNoTarget/);
        // 歧义时到资源节点为止（仅 workspace 动作；非 workspace 无定位兜底，不能在此 return）
        expect(list).toMatch(/if \(action\.scope === 'workspace' && action\.needs && !target\) \{\n\s+return;/);
        // 工作区类动作必须「先跳转定位、再执行 handler」：顺序反了会在凭证坏掉时把人留在原地
        expect(list).toMatch(/if \(action\.scope === 'workspace' && route\.path !== RESOURCE_OP_PATH\) \{\n\s+await locates\(\);/);
    });

    it('各模块的工作区动作都声明了 scope（否则从资源树页点了没反馈）', () => {
        const modules = [
            'views/ops/machine/resource/index.ts',
            'views/ops/db/resource/index.ts',
            'views/ops/redis/resource/index.ts',
            'views/ops/mongo/resource/index.ts',
            'views/ops/es/resource/index.ts',
            'views/ops/docker/resource/index.ts',
            'views/ops/mq/kafka/resource/index.ts',
            'views/ops/milvus/resource/index.ts',
        ];
        for (const rel of modules) {
            expect(read(rel), `${rel} 的工作区动作缺 scope: 'workspace'`).toMatch(/scope: 'workspace'/);
        }
    });

    // 候选要连服务端才列得出的资源（mongo 的库、es 的索引）：取不到 ≠ 没有，不能因此关掉入口
    it('needs 抛错（候选要连服务端才列得出）按无歧义处理：停在资源节点不报错', () => {
        // 先切出 resolveTarget 函数体再找 catch：全文匹配会抓到其它无关的 catch（实测划过）
        const resolveFn = list.match(/const resolveTarget = async[\s\S]*?\n {4}\};/)?.[0] ?? '';
        expect(resolveFn, '没扫到 resolveTarget，判据已失效').toContain('const resolveTarget');
        const catchBody = resolveFn.match(/catch \(e\) \{([\s\S]*?)return null;/)?.[1] ?? '';
        expect(catchBody, 'needs 抛错应返回 null 走只跳转分支').not.toBe('');
        expect(catchBody).toMatch(/console\.warn/);
    });

    it('服务端候选声明了 needs（候选要连服务端才列得出）', () => {
        expect(read('views/ops/mongo/resource/index.ts')).toMatch(/needs: mongoDbTargets/);
        expect(read('views/ops/es/resource/index.ts')).toMatch(/needs: esIndexTargets/);
    });

    it('多目标资源声明了 needs（不再静默取 authCerts[0] / 首个库）', () => {
        // 机器与 milvus 按凭证选、redis 按库号选、db 按库记录选
        // 凭证候选是跨模块同构的，收在统一层工厂里，模块只引用不再各写一份
        expect(read('views/ops/machine/resource/index.ts')).toMatch(/needs: authCertTargets/);
        expect(read('views/ops/milvus/resource/index.ts')).toMatch(/needs: authCertTargets/);
        expect(read('views/ops/resource/model/authCert.ts')).toMatch(/export function authCertTargets/);
        expect(read('views/ops/resource/model/authCert.ts')).toMatch(/buildCodePath\(tagPath, \[\{ type: TagResourceTypeEnum\.AuthCert\.value/);
        expect(read('views/ops/redis/resource/index.ts')).toMatch(/needs: redisDbTargets/);
        expect(read('views/ops/db/resource/index.ts')).toMatch(/needs: dbRecordTargets/);
        // 子层（redis 库号等非 tag 层级）的 locateCode 由 workspaceContract.test.ts 泛化扫描兜住
        expect(read('views/ops/redis/resource/index.ts')).toMatch(/locateCode: \(node\) => String\(node\.params\.db/);
    });

    it('首页资源卡不再为取 codePath 多打一次标签接口', () => {
        // 列表 VO 的 tags[0] 与 tag-trees/query 返回的 codePath 实测同串（真机比对过）
        expect(homeCard).not.toMatch(/tagApi\.listByQuery/);
        expect(homeCard).toMatch(/resource\.tags\?\.\[0\]/);
    });
});
