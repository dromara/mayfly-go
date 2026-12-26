import type { AutoFormSelectOption } from '@/components/auto-form';

/**
 * Kafka 压缩/解压算法选项（消费解压与发送压缩共用）。
 *
 * 算法名是协议标识，不做 i18n 翻译（raw 避免撞到同名文案 key）；首项 none 值为空串（不指定算法）。
 */
export const KAFKA_CODEC_OPTIONS: AutoFormSelectOption[] = [
    { label: 'none', value: '', raw: true },
    { label: 'gzip', value: 'gzip', raw: true },
    { label: 'lz4', value: 'lz4', raw: true },
    { label: 'zstd', value: 'zstd', raw: true },
    { label: 'snappy', value: 'snappy', raw: true },
];
