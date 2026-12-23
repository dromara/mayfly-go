/**
 * 下载文件
 * @param url 文件下载地址
 */
export function downloadFile(url: string) {
    // 使用隐藏的 iframe 下载，避免页面闪烁
    const iframe = document.createElement('iframe');
    iframe.style.display = 'none';
    iframe.src = url;
    document.body.appendChild(iframe);

    // 1秒后移除 iframe
    setTimeout(() => {
        document.body.removeChild(iframe);
    }, 1000);
}

/**
 * 以 Blob 触发一次浏览器下载，并在触发后立即释放对象 URL。
 *
 * 不 revoke 会让导出内容驻留内存直到页面刷新（大文件多次导出白占数百 MB）；
 * 页面内所有「内容已在内存里、只需落地成文件」的下载一律走这里，不再各自拼 <a>。
 *
 * @param blob 文件内容
 * @param filename 下载文件名
 */
export function downloadBlob(blob: Blob, filename: string) {
    const url = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = url;
    link.download = filename;
    document.body.appendChild(link);
    link.click();
    document.body.removeChild(link);
    URL.revokeObjectURL(url);
}
