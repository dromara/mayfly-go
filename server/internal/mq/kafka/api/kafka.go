package api

import (
	"mayfly-go/internal/mq/kafka/application"
	"mayfly-go/internal/mq/kafka/imsg"
	"mayfly-go/internal/mq/kafka/kfm"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/req"
)

type Kafka struct {
	kafkaApp application.Kafka `inject:"T"`
}

func (k *Kafka) ReqConfs() *req.Confs {
	createTopicPerm := req.NewPermission("kafka:topic:create")
	deleteTopicPerm := req.NewPermission("kafka:topic:delete")
	deleteGroupPerm := req.NewPermission("kafka:group:delete")
	producePerm := req.NewPermission("kafka:topic:produce")
	consumePerm := req.NewPermission("kafka:topic:consume")

	reqs := [...]*req.Conf{
		req.NewGet(":code/getTopics", k.GetTopics),
		//CreateTopics 创建主题
		req.NewPost(":code/createTopic", k.CreateTopic).RequiredPermission(createTopicPerm).Log(req.NewLogSaveI(imsg.LogKafkaCreateTopic)),

		req.NewDelete(":code/:topic/deleteTopic", k.DeleteTopic).RequiredPermission(deleteTopicPerm).Log(req.NewLogSaveI(imsg.LogKafkaDeleteTopic)),

		req.NewGet(":code/:topic/getTopicConfig", k.GetTopicConfig),
		// CreatePartitions 添加分区
		// 读写消息与加分区同样要码：同文件的 createTopic/deleteTopic/deleteGroup 都已声明，
		// 这三条漏了就等于「能进 Kafka 页就能往生产队列写数据」
		req.NewPost(":code/createPartitions", k.CreatePartitions).RequiredPermission(createTopicPerm),
		req.NewPost(":code/:topic/produce", k.Produce).RequiredPermission(producePerm),
		req.NewPost(":code/:topic/consume", k.Consume).RequiredPermission(consumePerm),

		// 获取集群信息
		req.NewGet(":code/getBrokers", k.GetBrokers),

		// GetBrokerConfig 获取Broker配置
		req.NewGet(":code/getBrokerConfig/:brokerId", k.GetBrokerConfig),

		// GetGroups 获取消费组信息
		req.NewGet(":code/getGroups", k.GetGroups),
		req.NewGet(":code/getGroupMembers/:group", k.GetGroupMembers),
		req.NewDelete(":code/deleteGroup/:group", k.DeleteGroup).RequiredPermission(deleteGroupPerm).Log(req.NewLogSaveI(imsg.LogKafkaDeleteGroup)),
	}

	return req.NewConfs("mq/kafka", reqs[:]...)
}

func (k *Kafka) GetTopics(rc *req.Ctx) {
	code := k.GetKafkaCode(rc)

	conn, err := k.kafkaApp.GetKafkaConn(rc, code)
	if err != nil {
		rc.Error = err
		return
	}

	rc.ResData, rc.Error = conn.GetTopicDetails()

}
func (k *Kafka) CreateTopic(rc *req.Ctx) {
	code := k.GetKafkaCode(rc)

	param := rc.BindJson[kfm.CreateTopicParam]()
	conn, err := k.kafkaApp.GetKafkaConn(rc, code)
	if err != nil {
		rc.Error = err
		return
	}
	rc.Error = conn.CreateTopic(param)

}
func (k *Kafka) DeleteTopic(rc *req.Ctx) {
	code := k.GetKafkaCode(rc)
	topic := rc.PathParam("topic")
	conn, err := k.kafkaApp.GetKafkaConn(rc, code)
	if err != nil {
		rc.Error = err
		return
	}
	rc.Error = conn.DeleteTopic(topic)
}

func (k *Kafka) GetTopicConfig(rc *req.Ctx) {
	code := k.GetKafkaCode(rc)
	topic := rc.PathParam("topic")
	conn, err := k.kafkaApp.GetKafkaConn(rc, code)
	if err != nil {
		rc.Error = err
		return
	}
	rc.ResData, rc.Error = conn.GetTopicConfig(topic)
}
func (k *Kafka) CreatePartitions(rc *req.Ctx) {
	code := k.GetKafkaCode(rc)
	param := rc.BindJson[kfm.CreatePartitionsParam]()

	conn, err := k.kafkaApp.GetKafkaConn(rc, code)
	if err != nil {
		rc.Error = err
		return
	}
	rc.Error = conn.CreatePartitions(param)

}
func (k *Kafka) Produce(rc *req.Ctx) {
	code := k.GetKafkaCode(rc)
	topic := rc.PathParam("topic")

	param := rc.BindJson[kfm.ProduceMessageParam]()
	param.Topic = topic

	conn, err := k.kafkaApp.GetKafkaConn(rc, code)
	if err != nil {
		rc.Error = err
		return
	}

	rc.Error = conn.ProduceMessage(rc.MetaCtx, param)

}
func (k *Kafka) Consume(rc *req.Ctx) {
	code := k.GetKafkaCode(rc)
	topic := rc.PathParam("topic")

	conn, err := k.kafkaApp.GetKafkaConn(rc, code)
	if err != nil {
		rc.Error = err
		return
	}

	param := rc.BindJson[kfm.ConsumeMessageParam]()
	param.Topic = topic

	rc.ResData, rc.Error = conn.ConsumeMessage(rc.MetaCtx, param)
}
func (k *Kafka) GetBrokers(rc *req.Ctx) {
	code := k.GetKafkaCode(rc)
	conn, err := k.kafkaApp.GetKafkaConn(rc, code)
	if err != nil {
		rc.Error = err
		return
	}
	rc.ResData = conn.GetBrokers()
}
func (k *Kafka) GetBrokerConfig(rc *req.Ctx) {
	code := k.GetKafkaCode(rc)
	brokerId := rc.PathParamInt("brokerId")
	conn, err := k.kafkaApp.GetKafkaConn(rc, code)
	if err != nil {
		rc.Error = err
		return
	}
	rc.ResData, rc.Error = conn.GetBrokerConfig(brokerId)
}

func (k *Kafka) GetGroups(rc *req.Ctx) {
	code := k.GetKafkaCode(rc)
	conn, err := k.kafkaApp.GetKafkaConn(rc, code)
	if err != nil {
		rc.Error = err
		return
	}
	rc.ResData, rc.Error = conn.GetConsumerGroups()
}
func (k *Kafka) GetGroupMembers(rc *req.Ctx) {
	code := k.GetKafkaCode(rc)
	group := rc.PathParam("group")
	conn, err := k.kafkaApp.GetKafkaConn(rc, code)
	if err != nil {
		rc.Error = err
		return
	}
	rc.ResData, rc.Error = conn.GetGroupMembers(group)
}
func (k *Kafka) DeleteGroup(rc *req.Ctx) {
	code := k.GetKafkaCode(rc)
	group := rc.PathParam("group")
	conn, err := k.kafkaApp.GetKafkaConn(rc, code)
	if err != nil {
		rc.Error = err
		return
	}
	rc.Error = conn.DeleteGroup(group)
}

// 获取请求路径上的kafka code
func (k *Kafka) GetKafkaCode(rc *req.Ctx) string {
	code := rc.PathParam("code")
	biz.NotEmpty(code, "kafka code is required")
	return code
}
