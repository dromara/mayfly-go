import { PATH_SEP } from '../constants';

export interface FilePathNavItem {
    /** 展示名（最后一段目录名；根节点显示完整 basePath） */
    name: string;
    /** 点击后跳转的绝对路径 */
    path: string;
}

/**
 * 面包屑路径导航（从基础路径 basePath 到当前所在 nowPath）：
 * 最多只能回退到 basePath —— basePath 之上的目录不属于本文件面板的作用域，
 * 不能通过面包屑越权跳出根目录。
 */
export function buildFilePathNav(basePath: string, nowPath: string): FilePathNavItem[] {
    const pathNavs: FilePathNavItem[] = [{ path: basePath, name: basePath }];
    if (basePath === nowPath) {
        return pathNavs;
    }
    const paths = nowPath.split(PATH_SEP).splice(1);
    let current = '';
    for (const path of paths) {
        current = current ? `${current}${PATH_SEP}${path}` : PATH_SEP + path;
        // 最多只能点击到 basePath
        if (current.length <= basePath.length) {
            continue;
        }
        pathNavs.push({ name: path, path: current });
    }
    return pathNavs;
}
