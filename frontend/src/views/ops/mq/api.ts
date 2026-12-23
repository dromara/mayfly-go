import Api from '@/common/Api';
import type { KafkaTopicDetail, KafkaResourceConfigs, KafkaBroker, KafkaGroup, KafkaGroupMember, KafkaMessage } from './types';

/** Kafka 实例操作参数（统一资源模型：实例身份统一使用 code） */
export interface KafkaOpParam {
    code: string;
    [key: string]: unknown;
}

export const mqApi = {
    kafkaTopicList: Api.newGet<KafkaTopicDetail[], KafkaOpParam>('/mq/kafka/{code}/getTopics'),
    kafkaTopicCreate: Api.newPost<void, KafkaOpParam>('/mq/kafka/{code}/createTopic'),
    // 后端 GetTopicConfig 返回单个 *kadm.ResourceConfigs 对象（{ Name, Configs }），不是数组
    kafkaTopicInfo: Api.newGet<KafkaResourceConfigs, KafkaOpParam>('/mq/kafka/{code}/{topic}/getTopicConfig'),
    kafkaTopicDelete: Api.newDelete<void, KafkaOpParam>('/mq/kafka/{code}/{topic}/deleteTopic'),
    kafkaTopicCreatePartitions: Api.newPost<void, KafkaOpParam>('/mq/kafka/{code}/createPartitions'),
    kafkaTopicProduce: Api.newPost<void, KafkaOpParam>('/mq/kafka/{code}/{topic}/produce'),
    kafkaTopicConsume: Api.newPost<KafkaMessage[], KafkaOpParam>('/mq/kafka/{code}/{topic}/consume'),
    kafkaTopicBrokers: Api.newGet<KafkaBroker[], KafkaOpParam>('/mq/kafka/{code}/getBrokers'),
    // 同 getTopicConfig：返回单个 { Name, Configs } 对象
    kafkaTopicBrokerConfig: Api.newGet<KafkaResourceConfigs, KafkaOpParam>('/mq/kafka/{code}/getBrokerConfig/{brokerId}'),
    kafkaGetGroups: Api.newGet<KafkaGroup[], KafkaOpParam>('/mq/kafka/{code}/getGroups'),
    kafkaDeleteGroup: Api.newDelete<void, KafkaOpParam>('/mq/kafka/{code}/deleteGroup/{group}'),
    kafkaGetGroupMembers: Api.newGet<KafkaGroupMember[], KafkaOpParam>('/mq/kafka/{code}/getGroupMembers/{group}'),
};
