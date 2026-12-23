package v1_13

import (
	"encoding/json"
	"mayfly-go/internal/pkg/config"
	"mayfly-go/internal/pkg/resmodel"
	"mayfly-go/migration/migrations/migrationx"
	"mayfly-go/migration/migrations/migtest"
	"testing"
	"time"

	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/model"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupLegacyDB(t *testing.T) *gorm.DB {
	t.Helper()
	oldConf := config.Conf
	config.Conf = &config.Config{Aes: config.Aes{Key: "1234567890123456"}}
	t.Cleanup(func() { config.Conf = oldConf })

	db := migtest.OpenSqlite(t)
	require.NoError(t, db.AutoMigrate(
		&migrationx.LegacyMachine{},
		&migrationx.LegacyDbInstance{},
		&migrationx.LegacyDb{},
		&migrationx.LegacyRedis{},
		&migrationx.LegacyMongo{},
		&migrationx.LegacyEsInstance{},
		&migrationx.LegacyContainer{},
		&migrationx.LegacyKafka{},
		&migrationx.LegacyMilvus{},
		&tagentity.TagTree{},
		&tagentity.ResourceAuthCert{},
	))
	return db
}

func ptr[T any](v T) *T { return &v }

func baseModel(id uint64, deleted int8) model.Model {
	now := time.Now()
	return model.Model{
		CreateModel: model.CreateModel{
			DeletedModel: model.DeletedModel{IdModel: model.IdModel{Id: id}, IsDeleted: deleted},
			CreateTime:   &now, CreatorId: 1, Creator: "admin",
		},
		UpdateTime: &now, ModifierId: 1, Modifier: "admin",
	}
}

func seedLegacyFixtures(t *testing.T, db *gorm.DB) {
	t.Helper()
	encPwd, err := resmodel.EncryptSecret("secret")
	require.NoError(t, err)
	encTLS, err := resmodel.EncryptSecret(`{"ca":"x"}`)
	require.NoError(t, err)

	// 机器：m1 存活；m2 软删且与 m1 同身份（验证仅存活行预检 + 软删行插入即带非零唯一 token）
	require.NoError(t, db.Create(&migrationx.LegacyMachine{
		Model: baseModel(1, 0),
		Code:  "m1", Name: "m1", Protocol: 1, Ip: "10.0.0.1", Port: 22, Status: 1, EnableRecorder: 1,
		ExtraData: model.ExtraData{Extra: map[string]any{
			"ciphers": "a,b", "keyExchanges": "x", "proxyType": "socks5", "proxyPassword": encPwd, "proxyPasswordClear": "true",
		}},
	}).Error)
	require.NoError(t, db.Create(&migrationx.LegacyMachine{
		Model: baseModel(2, 1),
		Code:  "m2", Name: "m2-deleted", Protocol: 2, Ip: "10.0.0.1", Port: 22, Status: 1,
	}).Error)

	// 数据库实例（隧道指向 m1）
	require.NoError(t, db.Create(&migrationx.LegacyDbInstance{
		Model: baseModel(1, 0),
		Code:  "d1", Name: "db1", Type: "mysql", Host: "10.0.0.2", Port: 3306, Network: "tcp",
		Params: ptr("p=1"), Remark: ptr("r"), SshTunnelMachineId: 1, TLSMaterialEnc: encTLS,
		ExtraData: model.ExtraData{Extra: map[string]any{"tlsMode": "verify", "tlsFingerprint": "fp", "sid": "s1", "serviceName": "svc", "stype": 1}},
	}).Error)

	require.NoError(t, db.Create(&migrationx.LegacyRedis{
		Model: baseModel(1, 0),
		Code:  "r1", Name: "r1", Host: "10.0.0.3:6379", Mode: "cluster", Db: "0",
	}).Error)

	require.NoError(t, db.Create(&migrationx.LegacyMongo{
		Model: baseModel(1, 0),
		Code:  "mo1", Name: "mo1", Uri: "mongodb://user:p%40ss@10.0.0.4:27017/db?authSource=admin",
	}).Error)

	require.NoError(t, db.Create(&migrationx.LegacyEsInstance{
		Model: baseModel(1, 0),
		Code:  "e1", Name: "e1", Protocol: "https", Host: "10.0.0.5", Port: 9200, Network: "tcp", Version: "8.0", Remark: ptr("esr"),
	}).Error)

	require.NoError(t, db.Create(&migrationx.LegacyContainer{
		Model: baseModel(1, 0),
		Code:  "c1", Name: "c1", Addr: "unix:///var/run/docker.sock",
		ExtraData: model.ExtraData{Extra: map[string]any{"foo": "bar"}},
	}).Error)

	require.NoError(t, db.Create(&migrationx.LegacyKafka{
		Model: baseModel(1, 0),
		Code:  "k1", Name: "k1", Hosts: "10.0.0.6:9092", Username: ptr("ku"), Password: ptr("kp"), SshTunnelMachineId: 1, SaslMechanism: ptr("PLAIN"),
	}).Error)
	require.NoError(t, db.Create(&migrationx.LegacyKafka{
		Model: baseModel(2, 0),
		Code:  "k2", Name: "k2", Hosts: "10.0.0.8:9092",
	}).Error)

	require.NoError(t, db.Create(&migrationx.LegacyMilvus{
		Model: baseModel(1, 0),
		Code:  "v1", Name: "v1", Host: "10.0.0.7:19530", Database: "default",
	}).Error)

	// t_db 与标签树（资源节点 + 供凭证挂载）
	require.NoError(t, db.Exec("INSERT INTO t_db (id, code, name, instance_id, is_deleted, create_time, creator_id, creator, update_time, modifier_id, modifier) VALUES (1, 'db_a', 'a', 1, 0, ?, 1, 'admin', ?, 1, 'admin'), (2, 'db_b', 'b', 1, 0, ?, 1, 'admin', ?, 1, 'admin')", "2026-01-01", "2026-01-01", "2026-01-01", "2026-01-01").Error)
	now := "2026-01-01"
	require.NoError(t, db.Exec("INSERT INTO t_tag_tree (type, code, code_path, name, remark, create_time, creator_id, creator, update_time, modifier_id, modifier, is_deleted) VALUES (4, 'mo1', 'tag/4|mo1/', 'mo1', '', ?, 1, 'admin', ?, 1, 'admin', 0), (8, 'k1', 'tag/8|k1/', 'k1', '', ?, 1, 'admin', ?, 1, 'admin', 0), (1, 'm1', 'tag/1|m1/', 'm1', '', ?, 1, 'admin', ?, 1, 'admin', 0)", now, now, now, now, now, now).Error)
}

// TestResourceMergePreservesAuditColumns 旧表审计列必须原值迁入 t_resource。
// 夹具默认把 creator/modifier 都写成 admin、时同写 now，分不出「保留原值」与「硬编码回落」，
// 这里用一组互不相同的值把两者区分开。
func TestResourceMergePreservesAuditColumns(t *testing.T) {
	db := setupLegacyDB(t)

	created := time.Date(2021, 3, 4, 5, 6, 7, 0, time.UTC)
	updated := time.Date(2022, 7, 8, 9, 10, 11, 0, time.UTC)
	deletedAt := time.Date(2023, 11, 12, 13, 14, 15, 0, time.UTC)

	require.NoError(t, db.Create(&migrationx.LegacyMachine{
		Model: model.Model{
			CreateModel: model.CreateModel{
				DeletedModel: model.DeletedModel{IdModel: model.IdModel{Id: 1}, IsDeleted: 0},
				CreateTime:   &created, CreatorId: 42, Creator: "alice",
			},
			UpdateTime: &updated, ModifierId: 43, Modifier: "bob",
		},
		Code: "m-audit", Name: "m-audit", Protocol: 1, Ip: "10.9.0.1", Port: 22, Status: 1,
	}).Error)

	require.NoError(t, db.Create(&migrationx.LegacyMachine{
		Model: model.Model{
			CreateModel: model.CreateModel{
				DeletedModel: model.DeletedModel{IdModel: model.IdModel{Id: 2}, IsDeleted: 1, DeleteTime: &deletedAt},
				CreateTime:   &created, CreatorId: 42, Creator: "alice",
			},
			UpdateTime: &updated, ModifierId: 43, Modifier: "bob",
		},
		Code: "m-audit-del", Name: "m-audit-del", Protocol: 1, Ip: "10.9.0.2", Port: 22, Status: 1,
	}).Error)

	require.NoError(t, migtest.NewChainMigrator(db, Migrations()).Migrate())

	var alive newResource
	require.NoError(t, db.Table("t_resource").Where("code = ?", "m-audit").First(&alive).Error)
	require.NotNil(t, alive.CreateTime)
	require.Equal(t, created.UTC(), alive.CreateTime.UTC())
	require.Equal(t, uint64(42), alive.CreatorId)
	require.Equal(t, "alice", alive.Creator)
	require.NotNil(t, alive.UpdateTime)
	require.Equal(t, updated.UTC(), alive.UpdateTime.UTC())
	require.Equal(t, uint64(43), alive.ModifierId)
	require.Equal(t, "bob", alive.Modifier)
	require.Nil(t, alive.DeleteTime)

	var softDeleted newResource
	require.NoError(t, db.Table("t_resource").Where("code = ?", "m-audit-del").First(&softDeleted).Error)
	require.Equal(t, int8(1), softDeleted.IsDeleted)
	require.NotNil(t, softDeleted.DeleteTime)
	require.Equal(t, deletedAt.UTC(), softDeleted.DeleteTime.UTC())
	require.Equal(t, uint64(42), softDeleted.CreatorId)
	require.Equal(t, "alice", softDeleted.Creator)
}

// TestResourceMergeAuditFallbackOnNull 历史行审计列为空时回落为迁移时刻与系统账号，
// 且不得因 t_resource 的 not null 约束写库失败。
//
// 真实 MySQL 上 creator/creator_id/modifier/modifier_id 是可空列，而 AutoMigrate 夹具按
// model.Model 建出的是 not null，故这里手动重建一张可空的 t_machine 再跑迁移。
func TestResourceMergeAuditFallbackOnNull(t *testing.T) {
	db := setupLegacyDB(t)
	require.NoError(t, db.Exec("DROP TABLE t_machine").Error)
	require.NoError(t, db.Exec(
		"CREATE TABLE t_machine ("+
			"id integer PRIMARY KEY, code text, name text, protocol integer, ip text, port integer, "+
			"status integer, remark text, ssh_tunnel_machine_id integer, enable_recorder integer, extra text, "+
			"is_deleted integer NOT NULL DEFAULT 0, delete_time datetime, "+
			"create_time datetime, creator_id integer, creator text, "+
			"update_time datetime, modifier_id integer, modifier text)").Error)
	require.NoError(t, db.Exec(
		"INSERT INTO t_machine (id, code, name, protocol, ip, port, status, is_deleted, create_time, creator_id, creator, update_time, modifier_id, modifier, extra) "+
			"VALUES (1, 'm-null', 'm-null', 1, '10.9.1.1', 22, 1, 0, NULL, NULL, NULL, NULL, NULL, NULL, '{}')").Error)

	require.NoError(t, migtest.NewChainMigrator(db, Migrations()).Migrate())

	var row newResource
	require.NoError(t, db.Table("t_resource").Where("code = ?", "m-null").First(&row).Error)
	require.NotNil(t, row.CreateTime)
	require.NotNil(t, row.UpdateTime)
	require.Equal(t, uint64(1), row.CreatorId)
	require.Equal(t, "admin", row.Creator)
	require.Equal(t, uint64(1), row.ModifierId)
	require.Equal(t, "admin", row.Modifier)
}

func TestResourceMergeMigration(t *testing.T) {
	db := setupLegacyDB(t)
	seedLegacyFixtures(t, db)

	ms := Migrations()
	m := migtest.NewChainMigrator(db, ms)
	require.NoError(t, m.Migrate())

	// t_tag_tree.name 已扩为 255（SQLite 重建表后列仍在）
	require.True(t, db.Migrator().HasColumn(&legacyTagTree{}, "name"))

	// machine：字段映射 + 密文解密并入 secret_attrs + 已知可丢弃键
	var m1 newResource
	require.NoError(t, db.Table("t_resource").Where("code = ?", "m1").First(&m1).Error)
	require.Equal(t, int8(1), m1.Type)
	require.Equal(t, "ssh", m1.Variant)
	require.Equal(t, "10.0.0.1", m1.Host)
	require.Equal(t, 22, m1.Port)
	require.Equal(t, int8(1), m1.Status)
	var m1Extra map[string]any
	require.NoError(t, json.Unmarshal([]byte(m1.Extra), &m1Extra))
	require.Equal(t, []any{"a", "b"}, m1Extra["ciphers"])
	require.Equal(t, []any{"x"}, m1Extra["keyExchanges"])
	require.Equal(t, "socks5", m1Extra["proxyType"])
	require.Equal(t, true, m1Extra["enableRecorder"])
	_, hasPwd := m1Extra["proxyPassword"]
	require.False(t, hasPwd, "proxyPassword must be removed from extra")
	_, hasClear := m1Extra["proxyPasswordClear"]
	require.False(t, hasClear, "proxyPasswordClear must be discarded")
	require.Equal(t, "proxyPassword", m1.SecretKeys)
	secrets := decryptSecretsForTest(t, m1.SecretAttrs)
	require.Equal(t, "secret", secrets["proxyPassword"])
	// 身份与 resmodel 重算一致
	expectIdentity, err := resmodel.HashIdentity(1, resmodel.IdentityVersion1, "", []string{"host", "port", "sshTunnelMachineCode"}, []string{"10.0.0.1", "22", ""})
	require.NoError(t, err)
	require.Equal(t, expectIdentity, m1.IdentityKey)

	// 软删行：is_deleted=1 且 alive_token=id（与存活行同身份不冲突）
	var m2 newResource
	require.NoError(t, db.Table("t_resource").Where("code = ?", "m2").First(&m2).Error)
	require.Equal(t, int8(1), m2.IsDeleted)
	require.Equal(t, m2.Id, m2.AliveToken)
	require.NotZero(t, m2.AliveToken)

	// db 实例：variant/extra/secret/tunnel
	var d1 newResource
	require.NoError(t, db.Table("t_resource").Where("code = ?", "d1").First(&d1).Error)
	require.Equal(t, "mysql", d1.Variant)
	require.Equal(t, "m1", d1.SshTunnelMachineCode)
	require.Equal(t, "r", d1.Remark)
	var d1Extra map[string]any
	require.NoError(t, json.Unmarshal([]byte(d1.Extra), &d1Extra))
	require.Equal(t, "tcp", d1Extra["network"])
	require.Equal(t, "p=1", d1Extra["params"])
	require.Equal(t, "verify", d1Extra["tlsMode"])
	require.Equal(t, "s1", d1Extra["sid"])
	require.Equal(t, "svc", d1Extra["serviceName"])
	_, hasStype := d1Extra["stype"]
	require.False(t, hasStype, "legacy stype must be discarded")
	require.Equal(t, "tlsMaterial", d1.SecretKeys)
	require.Equal(t, `{"ca":"x"}`, decryptSecretsForTest(t, d1.SecretAttrs)["tlsMaterial"])

	// redis
	var r1 newResource
	require.NoError(t, db.Table("t_resource").Where("code = ?", "r1").First(&r1).Error)
	require.Equal(t, "cluster", r1.Variant)
	require.Equal(t, 0, r1.Port)
	var r1Extra map[string]any
	require.NoError(t, json.Unmarshal([]byte(r1.Extra), &r1Extra))
	require.Equal(t, "0", r1Extra["db"])

	// mongo：host 去掉 userinfo + 默认凭证（口令已解码）
	var mo1 newResource
	require.NoError(t, db.Table("t_resource").Where("code = ?", "mo1").First(&mo1).Error)
	require.Equal(t, "mongodb://10.0.0.4:27017/db?authSource=admin", mo1.Host)
	var certs []legacyAuthCert
	require.NoError(t, db.Table("t_resource_auth_cert").Where("resource_code = ? AND resource_type = 4", "mo1").Find(&certs).Error)
	require.Len(t, certs, 1)
	require.Equal(t, int8(12), certs[0].Type)
	require.Equal(t, int8(1), certs[0].CiphertextType)
	require.Equal(t, "user", certs[0].Username)
	plain, err := resmodel.DecryptSecret(certs[0].Ciphertext)
	require.NoError(t, err)
	require.Equal(t, "p@ss", plain)
	// 凭证节点挂在资源已有标签路径下
	var certTag legacyTagTree
	require.NoError(t, db.Table("t_tag_tree").Where("type = 5 AND code_path = ?", "tag/4|mo1/5|"+certs[0].Name+"/").First(&certTag).Error)
	require.Equal(t, certs[0].Name, certTag.Code)

	// es / container / kafka / milvus
	var e1 newResource
	require.NoError(t, db.Table("t_resource").Where("code = ?", "e1").First(&e1).Error)
	require.Equal(t, "https", e1.Variant)
	require.Equal(t, 9200, e1.Port)
	require.Equal(t, "esr", e1.Remark)
	var c1 newResource
	require.NoError(t, db.Table("t_resource").Where("code = ?", "c1").First(&c1).Error)
	require.Equal(t, "unix:///var/run/docker.sock", c1.Host)
	var c1Extra map[string]any
	require.NoError(t, json.Unmarshal([]byte(c1.Extra), &c1Extra))
	require.Equal(t, "bar", c1Extra["foo"])
	var k1 newResource
	require.NoError(t, db.Table("t_resource").Where("code = ?", "k1").First(&k1).Error)
	require.Equal(t, "10.0.0.6:9092", k1.Host)
	require.Equal(t, "m1", k1.SshTunnelMachineCode)
	var k1Extra map[string]any
	require.NoError(t, json.Unmarshal([]byte(k1.Extra), &k1Extra))
	require.Equal(t, "PLAIN", k1Extra["saslMechanism"])
	var kafkaCerts []legacyAuthCert
	require.NoError(t, db.Table("t_resource_auth_cert").Where("resource_code = ? AND resource_type = 8", "k1").Find(&kafkaCerts).Error)
	require.Len(t, kafkaCerts, 1)
	require.Equal(t, "ku", kafkaCerts[0].Username)
	// 无账号 kafka 不建凭证
	var k2Certs int64
	db.Table("t_resource_auth_cert").Where("resource_code = ?", "k2").Count(&k2Certs)
	require.Zero(t, k2Certs)
	var v1 newResource
	require.NoError(t, db.Table("t_resource").Where("code = ?", "v1").First(&v1).Error)
	var v1Extra map[string]any
	require.NoError(t, json.Unmarshal([]byte(v1.Extra), &v1Extra))
	require.Equal(t, "default", v1Extra["database"])

	// 总行数：m1,m2,d1,r1,mo1,e1,c1,k1,k2,v1 = 10
	var total int64
	db.Table("t_resource").Count(&total)
	require.Equal(t, int64(10), total)

	// 幂等重跑：不重复插入、不重新生成凭证
	require.NoError(t, ms[0].Migrate(db))
	require.NoError(t, ms[1].Migrate(db))
	var total2 int64
	db.Table("t_resource").Count(&total2)
	require.Equal(t, total, total2)
	var certCount int64
	db.Table("t_resource_auth_cert").Where("resource_code IN ?", []string{"mo1", "k1"}).Count(&certCount)
	require.Equal(t, int64(2), certCount)
}

func decryptSecretsForTest(t *testing.T, cipher string) map[string]string {
	t.Helper()
	if cipher == "" {
		return map[string]string{}
	}
	plain, err := resmodel.DecryptSecret(cipher)
	require.NoError(t, err)
	out := map[string]string{}
	require.NoError(t, json.Unmarshal([]byte(plain), &out))
	return out
}

func TestResourceMergeValidationFailClosed(t *testing.T) {
	t.Run("alive identity conflict auto-keeps one and soft-deletes duplicates", func(t *testing.T) {
		db := setupLegacyDB(t)
		now := "2026-01-01"
		require.NoError(t, db.Exec("INSERT INTO t_machine (id, code, name, protocol, ip, port, status, is_deleted, create_time, creator_id, creator, update_time, modifier_id, modifier, extra) VALUES (1, 'a1', 'a1', 1, '10.0.0.1', 22, 1, 0, ?, 1, 'admin', ?, 1, 'admin', '{}'), (2, 'a2', 'a2', 1, '10.0.0.1', 22, 1, 0, ?, 1, 'admin', ?, 1, 'admin', '{}')", now, now, now, now).Error)
		require.NoError(t, db.Exec("INSERT INTO t_db (id, code, name, instance_id, is_deleted, create_time, creator_id, creator, update_time, modifier_id, modifier) VALUES (1, 'db_a', 'a', 0, 0, ?, 1, 'admin', ?, 1, 'admin')", now, now).Error)
		require.NoError(t, migtest.NewChainMigrator(db, Migrations()).Migrate())
		// 两条机器同身份且都无引用：保留 oldId 更小的 a1，a2 自动降级为软删除行（code 仍在 t_resource，保证引用/删表校验通过）
		var rows []newResource
		require.NoError(t, db.Table("t_resource").Where("type = ? AND code IN ?", 1, []string{"a1", "a2"}).Order("code ASC").Find(&rows).Error)
		require.Len(t, rows, 2)
		require.Equal(t, "a1", rows[0].Code)
		require.Equal(t, int8(0), rows[0].IsDeleted)
		require.Equal(t, uint64(0), rows[0].AliveToken)
		require.Equal(t, "a2", rows[1].Code)
		require.Equal(t, int8(1), rows[1].IsDeleted)
		require.NotNil(t, rows[1].DeleteTime)
		require.Equal(t, rows[1].Id, rows[1].AliveToken)
	})
	t.Run("duplicate db instance keeps the one referenced by t_db", func(t *testing.T) {
		db := setupLegacyDB(t)
		now := "2026-01-01"
		// 两条 db 实例归一化后同身份（原始 host 仅尾随空白不同）；db_code_6 被 t_db 引用，即使 oldId 更大也应保留为存活
		require.NoError(t, db.Exec("INSERT INTO t_db_instance (id, code, name, type, host, port, network, ssh_tunnel_machine_id, is_deleted, create_time, creator_id, creator, update_time, modifier_id, modifier) VALUES (5, 'db_code_5', 'd5', 'mysql', '10.0.0.2', 3306, 'tcp', 0, 0, ?, 1, 'admin', ?, 1, 'admin'), (6, 'db_code_6', 'd6', 'mysql', ' 10.0.0.2 ', 3306, 'tcp', 0, 0, ?, 1, 'admin', ?, 1, 'admin')", now, now, now, now).Error)
		require.NoError(t, db.Exec("INSERT INTO t_db (id, code, name, instance_id, is_deleted, create_time, creator_id, creator, update_time, modifier_id, modifier) VALUES (1, 'dbname_x', 'x', 6, 0, ?, 1, 'admin', ?, 1, 'admin')", now, now).Error)
		require.NoError(t, migtest.NewChainMigrator(db, Migrations()).Migrate())
		var kept newResource
		require.NoError(t, db.Table("t_resource").Where("type = 2 AND code = ?", "db_code_6").First(&kept).Error)
		require.Equal(t, int8(0), kept.IsDeleted)
		var demoted newResource
		require.NoError(t, db.Table("t_resource").Where("type = 2 AND code = ?", "db_code_5").First(&demoted).Error)
		require.Equal(t, int8(1), demoted.IsDeleted)
		require.Equal(t, demoted.Id, demoted.AliveToken)
		// 引用回填仍指向被保留的实例 code（软删行保留 code 不会造成悬挂）
		var dbRow struct {
			InstanceCode string `gorm:"column:instance_code"`
		}
		require.NoError(t, db.Table("t_db").Select("instance_code").Where("code = ?", "dbname_x").First(&dbRow).Error)
		require.Equal(t, "db_code_6", dbRow.InstanceCode)
	})
	t.Run("unknown extra key", func(t *testing.T) {
		db := setupLegacyDB(t)
		now := "2026-01-01"
		require.NoError(t, db.Exec("INSERT INTO t_machine (id, code, name, protocol, ip, port, status, is_deleted, create_time, creator_id, creator, update_time, modifier_id, modifier, extra) VALUES (1, 'a1', 'a1', 1, '10.0.0.1', 22, 1, 0, ?, 1, 'admin', ?, 1, 'admin', '{\"weird\":\"x\"}')", now, now).Error)
		require.NoError(t, db.Exec("INSERT INTO t_db (id, code, name, instance_id, is_deleted, create_time, creator_id, creator, update_time, modifier_id, modifier) VALUES (1, 'db_a', 'a', 0, 0, ?, 1, 'admin', ?, 1, 'admin')", now, now).Error)
		err := migtest.NewChainMigrator(db, Migrations()).Migrate()
		require.Error(t, err)
		require.Contains(t, err.Error(), "unknown extra keys")
	})
	t.Run("t_db code duplicate", func(t *testing.T) {
		db := setupLegacyDB(t)
		now := "2026-01-01"
		require.NoError(t, db.Exec("INSERT INTO t_db (id, code, name, instance_id, is_deleted, create_time, creator_id, creator, update_time, modifier_id, modifier) VALUES (1, 'dup', 'a', 0, 0, ?, 1, 'admin', ?, 1, 'admin'), (2, 'DUP', 'b', 0, 0, ?, 1, 'admin', ?, 1, 'admin')", now, now, now, now).Error)
		err := migtest.NewChainMigrator(db, Migrations()).Migrate()
		require.Error(t, err)
		require.Contains(t, err.Error(), "t_db.code empty or duplicate")
	})
	t.Run("dangling tunnel", func(t *testing.T) {
		db := setupLegacyDB(t)
		now := "2026-01-01"
		require.NoError(t, db.Exec("INSERT INTO t_machine (id, code, name, protocol, ip, port, status, ssh_tunnel_machine_id, is_deleted, create_time, creator_id, creator, update_time, modifier_id, modifier, extra) VALUES (1, 'a1', 'a1', 1, '10.0.0.1', 22, 1, 99, 0, ?, 1, 'admin', ?, 1, 'admin', '{}')", now, now).Error)
		require.NoError(t, db.Exec("INSERT INTO t_db (id, code, name, instance_id, is_deleted, create_time, creator_id, creator, update_time, modifier_id, modifier) VALUES (1, 'db_a', 'a', 0, 0, ?, 1, 'admin', ?, 1, 'admin')", now, now).Error)
		err := migtest.NewChainMigrator(db, Migrations()).Migrate()
		require.Error(t, err)
		require.Contains(t, err.Error(), "ssh tunnel machine id=99 not found")
	})
}

// 凭证索引迁移必须幂等：缺索引时补建，已存在或表不存在时不报错，保证重跑安全。
func TestAuthCertResourceIndexMigration(t *testing.T) {
	t.Run("creates index idempotently", func(t *testing.T) {
		db := setupLegacyDB(t)
		if db.Migrator().HasIndex("t_resource_auth_cert", "idx_auth_cert_resource") {
			require.NoError(t, db.Migrator().DropIndex("t_resource_auth_cert", "idx_auth_cert_resource"))
		}
		require.False(t, db.Migrator().HasIndex("t_resource_auth_cert", "idx_auth_cert_resource"))

		require.NoError(t, migrateAuthCertResourceIndex(db))
		require.True(t, db.Migrator().HasIndex("t_resource_auth_cert", "idx_auth_cert_resource"))
		// 迁移重跑不重复建索引、不报错
		require.NoError(t, migrateAuthCertResourceIndex(db))
	})
	t.Run("missing table is no-op", func(t *testing.T) {
		db := migtest.OpenSqlite(t)
		require.NoError(t, migrateAuthCertResourceIndex(db))
		require.False(t, db.Migrator().HasTable("t_resource_auth_cert"))
	})
}

// 冻结表引入旧表没有来源的身份属性时必须报错中止迁移：静默按空值参与哈希会让不同资源
// 算出同一指纹（存量资源去重误判），且只在升级后才暴露
func TestCandidateIdentityKeyFailsOnUnknownAttr(t *testing.T) {
	oldAttrs, oldNormalizers := identityAttrs, identityNormalizers
	t.Cleanup(func() { identityAttrs, identityNormalizers = oldAttrs, oldNormalizers })

	identityAttrs = map[int8][]string{1: {resmodel.AttrKeyHost, "network"}}
	identityNormalizers = map[int8]string{1: ""}
	_, err := (&candidate{typ: 1, host: "10.0.0.1"}).identityKey()
	require.ErrorContains(t, err, "no legacy source")
}

// 指纹必须按冻结表的属性列与归一化器计算（与运行时同源），而不是在迁移里写死默认值
func TestCandidateIdentityKeyFollowsFrozenTables(t *testing.T) {
	oldAttrs, oldNormalizers := identityAttrs, identityNormalizers
	t.Cleanup(func() { identityAttrs, identityNormalizers = oldAttrs, oldNormalizers })

	// 不带逗号的单个地址：默认归一化器只去首尾空白（保留大写），host_list 会转小写
	keys := []string{resmodel.AttrKeyHost, resmodel.AttrKeyPort, resmodel.AttrKeyTunnel}
	values := []string{"HOST-A", "22", ""}
	identityAttrs = map[int8][]string{1: keys}
	cand := &candidate{typ: 1, host: "HOST-A", port: 22}

	identityNormalizers = map[int8]string{1: ""}
	withDefault, err := cand.identityKey()
	require.NoError(t, err)
	expectDefault, err := resmodel.HashIdentity(1, identityVersion, "", keys, values)
	require.NoError(t, err)
	require.Equal(t, expectDefault, withDefault)

	identityNormalizers = map[int8]string{1: "host_list"}
	withHostList, err := cand.identityKey()
	require.NoError(t, err)
	expectHostList, err := resmodel.HashIdentity(1, identityVersion, "host_list", keys, values)
	require.NoError(t, err)
	require.Equal(t, expectHostList, withHostList)
	// 两张表都必须真正参与计算：归一化器分叉时指纹必须跟着变
	require.NotEqual(t, withDefault, withHostList)
}
