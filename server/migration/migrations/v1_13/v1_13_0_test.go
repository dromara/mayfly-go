package v1_13

import (
	"encoding/json"
	"mayfly-go/internal/pkg/config"
	"mayfly-go/internal/pkg/resmodel"
	"mayfly-go/migration/migrations/migrationx"
	"mayfly-go/migration/migrations/migtest"
	"os"
	"testing"
	"time"

	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/model"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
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
	// 夹具模拟升级前旧库：凭证身份列仍名为 name，由 v1.13.0-auth-cert-code-rename 改名为 code
	require.NoError(t, db.Migrator().RenameColumn(&tagentity.ResourceAuthCert{}, "code", "name"))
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
	_, hasNetwork := d1Extra["network"]
	require.False(t, hasNetwork, "db network attr is retired and legacy extra key must be dropped")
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
	require.NoError(t, db.Table("t_tag_tree").Where("type = 5 AND code_path = ?", "tag/4|mo1/5|"+certs[0].Code+"/").First(&certTag).Error)
	require.Equal(t, certs[0].Code, certTag.Code)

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

// 凭证缺省值回填迁移必须幂等：历史行 type NULL/0 与 ciphertext_type NULL/0 统一补 1，
// 已设置的类型保持不变，重跑不报错，缺表/缺列直接跳过。
func TestAuthCertDefaultValuesMigration(t *testing.T) {
	t.Run("backfills missing defaults idempotently", func(t *testing.T) {
		db := setupLegacyDB(t)
		now := time.Now()
		insert := `INSERT INTO t_resource_auth_cert (id, name, resource_code, resource_type, type, username, ciphertext, ciphertext_type, remark, is_deleted, create_time, creator_id, creator, update_time, modifier_id, modifier) VALUES (?, ?, 'kafka_1', 8, ?, 'u', 'c', ?, '', 0, ?, 1, 'admin', ?, 1, 'admin')`
		require.NoError(t, db.Exec(insert, 1, "null_type", nil, 1, now, now).Error)
		require.NoError(t, db.Exec(insert, 2, "zero_both", 0, 0, now, now).Error)
		require.NoError(t, db.Exec(insert, 3, "private", 1, 1, now, now).Error)
		require.NoError(t, db.Exec(insert, 4, "public", 2, -1, now, now).Error)
		require.NoError(t, db.Exec(insert, 5, "privileged", 11, 2, now, now).Error)
		require.NoError(t, db.Exec(insert, 6, "private_default", 12, 1, now, now).Error)

		type certRow struct {
			Id             uint64 `gorm:"column:id"`
			Type           int8   `gorm:"column:type"`
			CiphertextType int8   `gorm:"column:ciphertext_type"`
		}
		load := func() map[uint64]certRow {
			var rows []certRow
			require.NoError(t, db.Table("t_resource_auth_cert").Select("id, type, ciphertext_type").Order("id").Scan(&rows).Error)
			out := make(map[uint64]certRow, len(rows))
			for _, r := range rows {
				out[r.Id] = r
			}
			return out
		}
		want := map[uint64]certRow{
			1: {Id: 1, Type: 1, CiphertextType: 1},
			2: {Id: 2, Type: 1, CiphertextType: 1},
			3: {Id: 3, Type: 1, CiphertextType: 1},
			4: {Id: 4, Type: 2, CiphertextType: -1},
			5: {Id: 5, Type: 11, CiphertextType: 2},
			6: {Id: 6, Type: 12, CiphertextType: 1},
		}

		require.NoError(t, migrateAuthCertDefaultValues(db))
		require.Equal(t, want, load())
		// 迁移重跑不报错、结果不变
		require.NoError(t, migrateAuthCertDefaultValues(db))
		require.Equal(t, want, load())
	})
	t.Run("missing table is no-op", func(t *testing.T) {
		db := migtest.OpenSqlite(t)
		require.NoError(t, migrateAuthCertDefaultValues(db))
		require.False(t, db.Migrator().HasTable("t_resource_auth_cert"))
	})
	t.Run("missing columns is no-op", func(t *testing.T) {
		db := migtest.OpenSqlite(t)
		require.NoError(t, db.Exec("CREATE TABLE t_resource_auth_cert (id integer)").Error)
		require.NoError(t, migrateAuthCertDefaultValues(db))
	})
}

// 凭证 name→code 列改名：旧列存在时改名、并存时搬值删旧列，旧索引替换为 idx_auth_cert_code，重跑幂等。
func TestAuthCertCodeRenameMigration(t *testing.T) {
	t.Run("renames legacy columns and migrates index idempotently", func(t *testing.T) {
		db := migtest.OpenSqlite(t)
		require.NoError(t, db.Exec("CREATE TABLE t_resource_auth_cert (id integer primary key, name varchar(50), resource_code varchar(36))").Error)
		require.NoError(t, db.Exec("CREATE INDEX idx_auth_cert_name ON t_resource_auth_cert (name)").Error)
		require.NoError(t, db.Exec("INSERT INTO t_resource_auth_cert (id, name, resource_code) VALUES (1, 'Prod_Key', 'r1')").Error)
		require.NoError(t, db.Exec("CREATE TABLE t_db (id integer primary key, auth_cert_name varchar(36))").Error)
		require.NoError(t, db.Exec("INSERT INTO t_db (id, auth_cert_name) VALUES (1, 'LegacyCert')").Error)
		require.NoError(t, db.Exec("CREATE TABLE t_machine_exec_task (id integer primary key, auth_cert_name varchar(36))").Error)
		require.NoError(t, db.Exec("INSERT INTO t_machine_exec_task (id, auth_cert_name) VALUES (1, 'LegacyCert')").Error)

		require.NoError(t, migrateAuthCertCodeRename(db))

		require.True(t, db.Migrator().HasColumn("t_resource_auth_cert", "code"))
		require.False(t, db.Migrator().HasColumn("t_resource_auth_cert", "name"))
		require.False(t, db.Migrator().HasIndex("t_resource_auth_cert", "idx_auth_cert_name"))
		require.True(t, db.Migrator().HasIndex("t_resource_auth_cert", "idx_auth_cert_code"))
		var certSeed struct {
			Code string `gorm:"column:code"`
		}
		require.NoError(t, db.Table("t_resource_auth_cert").Where("id = ?", 1).First(&certSeed).Error)
		require.Equal(t, "Prod_Key", certSeed.Code)

		require.True(t, db.Migrator().HasColumn("t_db", "auth_cert_code"))
		require.False(t, db.Migrator().HasColumn("t_db", "auth_cert_name"))
		var dbCert struct {
			AuthCertCode string `gorm:"column:auth_cert_code"`
		}
		require.NoError(t, db.Table("t_db").Where("id = ?", 1).First(&dbCert).Error)
		require.Equal(t, "LegacyCert", dbCert.AuthCertCode)

		require.True(t, db.Migrator().HasColumn("t_machine_exec_task", "auth_cert_code"))
		require.False(t, db.Migrator().HasColumn("t_machine_exec_task", "auth_cert_name"))
		var taskCert struct {
			AuthCertCode string `gorm:"column:auth_cert_code"`
		}
		require.NoError(t, db.Table("t_machine_exec_task").Where("id = ?", 1).First(&taskCert).Error)
		require.Equal(t, "LegacyCert", taskCert.AuthCertCode)

		// 重跑幂等
		require.NoError(t, migrateAuthCertCodeRename(db))
		require.True(t, db.Migrator().HasIndex("t_resource_auth_cert", "idx_auth_cert_code"))
	})

	t.Run("both columns coexist copies legacy values and drops old column", func(t *testing.T) {
		db := migtest.OpenSqlite(t)
		require.NoError(t, db.Exec("CREATE TABLE t_resource_auth_cert (id integer primary key, name varchar(50), code varchar(50))").Error)
		require.NoError(t, db.Exec("INSERT INTO t_resource_auth_cert (id, name, code) VALUES (1, 'old-code', ''), (2, 'old-only', 'keep-code')").Error)
		require.NoError(t, db.Exec("CREATE TABLE t_db (id integer primary key, auth_cert_name varchar(36), auth_cert_code varchar(36))").Error)
		require.NoError(t, db.Exec("INSERT INTO t_db (id, auth_cert_name, auth_cert_code) VALUES (1, 'old-db', NULL)").Error)
		require.NoError(t, db.Exec("CREATE TABLE t_machine_exec_task (id integer primary key, auth_cert_name varchar(36), auth_cert_code varchar(36))").Error)
		require.NoError(t, db.Exec("INSERT INTO t_machine_exec_task (id, auth_cert_name, auth_cert_code) VALUES (1, 'old-task', '')").Error)

		require.NoError(t, migrateAuthCertCodeRename(db))

		require.False(t, db.Migrator().HasColumn("t_resource_auth_cert", "name"))
		type certRow struct {
			Id   uint64 `gorm:"column:id"`
			Code string `gorm:"column:code"`
		}
		var certs []certRow
		require.NoError(t, db.Table("t_resource_auth_cert").Select("id, code").Order("id").Scan(&certs).Error)
		require.Equal(t, []certRow{{Id: 1, Code: "old-code"}, {Id: 2, Code: "keep-code"}}, certs)

		var dbCert struct {
			AuthCertCode string `gorm:"column:auth_cert_code"`
		}
		require.NoError(t, db.Table("t_db").Where("id = ?", 1).First(&dbCert).Error)
		require.Equal(t, "old-db", dbCert.AuthCertCode)
		var taskCert struct {
			AuthCertCode string `gorm:"column:auth_cert_code"`
		}
		require.NoError(t, db.Table("t_machine_exec_task").Where("id = ?", 1).First(&taskCert).Error)
		require.Equal(t, "old-task", taskCert.AuthCertCode)
	})

	t.Run("missing tables is no-op", func(t *testing.T) {
		db := migtest.OpenSqlite(t)
		require.NoError(t, migrateAuthCertCodeRename(db))
	})
}

// MySQL 专属分支 SQL 回归锁：MySQL 8.0.3 之前与 MariaDB 不支持 RENAME COLUMN（测试环境实测 1064），
// MySQL 必须固定走 CHANGE COLUMN 并回填旧列完整定义，不得退回 RENAME COLUMN。
func TestRenameColumnOnMysqlUsesChangeColumn(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	require.NoError(t, err)
	t.Cleanup(func() {
		mock.ExpectClose()
		require.NoError(t, sqlDB.Close())
		require.NoError(t, mock.ExpectationsWereMet())
	})

	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)

	const metaQuery = "SELECT COLUMN_TYPE AS column_type, IS_NULLABLE AS is_nullable, COLUMN_DEFAULT AS column_default, " +
		"EXTRA AS extra, COLUMN_COMMENT AS column_comment, CHARACTER_SET_NAME AS character_set_name, " +
		"COLLATION_NAME AS collation_name FROM information_schema.COLUMNS " +
		"WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = ?"
	metaCols := []string{"column_type", "is_nullable", "column_default", "extra", "column_comment", "character_set_name", "collation_name"}

	// 可空字符串列：保留长度、字符集/排序规则、可空与注释
	mock.ExpectQuery(metaQuery).WithArgs("t_resource_auth_cert", "name").
		WillReturnRows(sqlmock.NewRows(metaCols).AddRow("varchar(50)", "YES", nil, "", "账号名称", "utf8mb4", "utf8mb4_bin"))
	mock.ExpectExec("ALTER TABLE `t_resource_auth_cert` CHANGE COLUMN `name` `code` " +
		"varchar(50) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NULL COMMENT '账号名称'").
		WillReturnResult(sqlmock.NewResult(0, 0))
	require.NoError(t, renameColumn(db, "t_resource_auth_cert", "name", "code"))

	// NOT NULL + 空串默认值：默认值字面量必须加引号
	mock.ExpectQuery(metaQuery).WithArgs("t_machine_exec_task", "auth_cert_name").
		WillReturnRows(sqlmock.NewRows(metaCols).AddRow("varchar(64)", "NO", "", "", "授权凭证名", "utf8mb4", "utf8mb4_general_ci"))
	mock.ExpectExec("ALTER TABLE `t_machine_exec_task` CHANGE COLUMN `auth_cert_name` `auth_cert_code` " +
		"varchar(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci NOT NULL DEFAULT '' COMMENT '授权凭证名'").
		WillReturnResult(sqlmock.NewResult(0, 0))
	require.NoError(t, renameColumn(db, "t_machine_exec_task", "auth_cert_name", "auth_cert_code"))

	// 时间默认值与更新属性：DEFAULT_GENERATED 不得写进 DDL，on update 属性必须保留
	mock.ExpectQuery(metaQuery).WithArgs("t_demo", "updated_at").
		WillReturnRows(sqlmock.NewRows(metaCols).AddRow("datetime", "NO", "CURRENT_TIMESTAMP", "DEFAULT_GENERATED on update CURRENT_TIMESTAMP", "", nil, nil))
	mock.ExpectExec("ALTER TABLE `t_demo` CHANGE COLUMN `updated_at` `modified_at` " +
		"datetime NOT NULL DEFAULT CURRENT_TIMESTAMP on update CURRENT_TIMESTAMP").
		WillReturnResult(sqlmock.NewResult(0, 0))
	require.NoError(t, renameColumn(db, "t_demo", "updated_at", "modified_at"))

	require.NoError(t, mock.ExpectationsWereMet())
}

// 凭证 name→code 列改名必须在真实 MySQL 上可用：CREATE TABLE 夹具模拟旧库结构，
// 验证 CHANGE COLUMN 改名后数据、列定义与索引均正确，重跑幂等。
//
//	运行：MAYFLY_IT_MIGRATION_MYSQL_DSN='root:***@tcp(127.0.0.1:3306)/?charset=utf8mb4&loc=Local&parseTime=true' \
//	       go test ./migration/migrations/v1_13/ -run TestAuthCertCodeRenameMigrationOnMysql
func TestAuthCertCodeRenameMigrationOnMysql(t *testing.T) {
	adminDSN := os.Getenv(migtest.ItMysqlDSNEnv)
	if adminDSN == "" {
		t.Skipf("set %s to run auth cert rename against a real mysql", migtest.ItMysqlDSNEnv)
	}
	db, drop := migtest.OpenMysqlTempDB(t, adminDSN)
	defer drop()

	for _, stmt := range []string{
		"CREATE TABLE t_resource_auth_cert (id bigint unsigned NOT NULL AUTO_INCREMENT PRIMARY KEY, name varchar(50) DEFAULT NULL COMMENT '账号名称', resource_code varchar(36) DEFAULT NULL)",
		"CREATE INDEX idx_auth_cert_name ON t_resource_auth_cert (name)",
		"INSERT INTO t_resource_auth_cert (id, name, resource_code) VALUES (1, 'Prod_Key', 'r1')",
		"CREATE TABLE t_db (id bigint unsigned NOT NULL AUTO_INCREMENT PRIMARY KEY, auth_cert_name varchar(255) DEFAULT NULL)",
		"INSERT INTO t_db (id, auth_cert_name) VALUES (1, 'LegacyCert')",
		"CREATE TABLE t_machine_exec_task (id bigint unsigned NOT NULL AUTO_INCREMENT PRIMARY KEY, auth_cert_name varchar(64) NOT NULL)",
		"INSERT INTO t_machine_exec_task (id, auth_cert_name) VALUES (1, 'LegacyCert')",
	} {
		require.NoError(t, db.Exec(stmt).Error, stmt)
	}

	require.NoError(t, migrateAuthCertCodeRename(db))

	require.True(t, columnExists(db, "t_resource_auth_cert", "code"))
	require.False(t, columnExists(db, "t_resource_auth_cert", "name"))
	require.False(t, db.Migrator().HasIndex("t_resource_auth_cert", "idx_auth_cert_name"))
	require.True(t, db.Migrator().HasIndex("t_resource_auth_cert", "idx_auth_cert_code"))

	var certSeed struct {
		Code string `gorm:"column:code"`
	}
	require.NoError(t, db.Table("t_resource_auth_cert").Where("id = ?", 1).First(&certSeed).Error)
	require.Equal(t, "Prod_Key", certSeed.Code)

	// 列定义必须完整保留：CHANGE COLUMN 不得把长度、可空性与注释改丢
	type colMeta struct {
		ColumnType    string `gorm:"column:column_type"`
		IsNullable    string `gorm:"column:is_nullable"`
		ColumnComment string `gorm:"column:column_comment"`
	}
	loadMeta := func(table, column string) colMeta {
		var m colMeta
		require.NoError(t, db.Raw(
			"SELECT COLUMN_TYPE AS column_type, IS_NULLABLE AS is_nullable, COLUMN_COMMENT AS column_comment "+
				"FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = ?",
			table, column,
		).Scan(&m).Error)
		return m
	}
	certMeta := loadMeta("t_resource_auth_cert", "code")
	require.Equal(t, "varchar(50)", certMeta.ColumnType)
	require.Equal(t, "YES", certMeta.IsNullable)
	require.Equal(t, "账号名称", certMeta.ColumnComment)
	taskMeta := loadMeta("t_machine_exec_task", "auth_cert_code")
	require.Equal(t, "varchar(64)", taskMeta.ColumnType)
	require.Equal(t, "NO", taskMeta.IsNullable)

	var dbCert struct {
		AuthCertCode string `gorm:"column:auth_cert_code"`
	}
	require.NoError(t, db.Table("t_db").Where("id = ?", 1).First(&dbCert).Error)
	require.Equal(t, "LegacyCert", dbCert.AuthCertCode)
	var taskCert struct {
		AuthCertCode string `gorm:"column:auth_cert_code"`
	}
	require.NoError(t, db.Table("t_machine_exec_task").Where("id = ?", 1).First(&taskCert).Error)
	require.Equal(t, "LegacyCert", taskCert.AuthCertCode)

	// 重跑幂等
	require.NoError(t, migrateAuthCertCodeRename(db))
	require.True(t, db.Migrator().HasIndex("t_resource_auth_cert", "idx_auth_cert_code"))
}

// 身份码小写迁移：身份列与引用列全部归一为小写，并删除 code_path_lower 派生列及索引，重跑幂等。
func TestIdentityCodeLowercaseMigration(t *testing.T) {
	t.Run("lowercases identity columns and drops code_path_lower", func(t *testing.T) {
		db := migtest.OpenSqlite(t)
		require.NoError(t, db.Exec("CREATE TABLE t_tag_tree (id integer primary key, code varchar(50), code_path varchar(700), code_path_lower varchar(700))").Error)
		require.NoError(t, db.Exec("CREATE INDEX idx_tag_code_path_lower ON t_tag_tree (code_path_lower)").Error)
		require.NoError(t, db.Exec("INSERT INTO t_tag_tree (id, code, code_path, code_path_lower) VALUES (1, 'RootA', 'RootA/2|Inst1/', ''), (2, 'CertX', 'RootA/2|Inst1/5|CertX/', 'stale')").Error)
		require.NoError(t, db.Exec("CREATE TABLE t_db (id integer primary key, code varchar(32), instance_code varchar(32), auth_cert_code varchar(50))").Error)
		require.NoError(t, db.Exec("INSERT INTO t_db (id, code, instance_code, auth_cert_code) VALUES (1, 'DB_1', 'Inst1', 'CertX')").Error)
		// 无 id 列的引用表走整表无条件更新分支
		require.NoError(t, db.Exec("CREATE TABLE t_resource_policy (scope_ref varchar(255))").Error)
		require.NoError(t, db.Exec("INSERT INTO t_resource_policy (scope_ref) VALUES ('TeamA/1|M1'), ('default/')").Error)
		require.NoError(t, db.Exec("CREATE TABLE t_resource_auth_cert (id integer primary key, code varchar(50), ciphertext varchar(500), ciphertext_type integer)").Error)
		require.NoError(t, db.Exec("INSERT INTO t_resource_auth_cert (id, code, ciphertext, ciphertext_type) VALUES (1, 'PubA', 'ENC+AbCdEf==', -1), (2, 'PrivB', 'ENC+AbCdEf==', 1), (3, 'PubC', 'AbC123', -1)").Error)
		// 无 id 表 + 条件小写分支（模拟带条件的引用表更新）
		require.NoError(t, db.Exec("CREATE TABLE t_ac_ref_no_id (cert_code varchar(50), kind integer)").Error)
		require.NoError(t, db.Exec("INSERT INTO t_ac_ref_no_id (cert_code, kind) VALUES ('RefUpper', -1), ('KeepMe', 1)").Error)

		require.NoError(t, migrateIdentityCodeLowercase(db))

		require.False(t, db.Migrator().HasColumn("t_tag_tree", "code_path_lower"))
		require.False(t, db.Migrator().HasIndex("t_tag_tree", "idx_tag_code_path_lower"))
		type tagRow struct {
			Code     string `gorm:"column:code"`
			CodePath string `gorm:"column:code_path"`
		}
		var tags []tagRow
		require.NoError(t, db.Table("t_tag_tree").Select("code, code_path").Order("id").Scan(&tags).Error)
		require.Equal(t, []tagRow{{Code: "roota", CodePath: "roota/2|inst1/"}, {Code: "certx", CodePath: "roota/2|inst1/5|certx/"}}, tags)

		var dbRow struct {
			Code         string `gorm:"column:code"`
			InstanceCode string `gorm:"column:instance_code"`
			AuthCertCode string `gorm:"column:auth_cert_code"`
		}
		require.NoError(t, db.Table("t_db").Select("code, instance_code, auth_cert_code").Where("id = ?", 1).First(&dbRow).Error)
		require.Equal(t, "db_1", dbRow.Code)
		require.Equal(t, "inst1", dbRow.InstanceCode)
		require.Equal(t, "certx", dbRow.AuthCertCode)

		var scopeRefs []string
		require.NoError(t, db.Table("t_resource_policy").Order("scope_ref").Pluck("scope_ref", &scopeRefs).Error)
		require.Equal(t, []string{"default/", "teama/1|m1"}, scopeRefs)

		// 引用公共凭证的行（ciphertext_type=-1）ciphertext 存的是公共凭证编码需小写；密码密文行必须保持原大小写不变
		type acCipherRow struct {
			Code          string `gorm:"column:code"`
			Ciphertext    string `gorm:"column:ciphertext"`
			CiphertextTyp int    `gorm:"column:ciphertext_type"`
		}
		var acRows []acCipherRow
		require.NoError(t, db.Table("t_resource_auth_cert").Select("code, ciphertext, ciphertext_type").Order("id").Scan(&acRows).Error)
		require.Equal(t, []acCipherRow{
			{Code: "puba", Ciphertext: "enc+abcdef==", CiphertextTyp: -1},
			{Code: "privb", Ciphertext: "ENC+AbCdEf==", CiphertextTyp: 1},
			{Code: "pubc", Ciphertext: "abc123", CiphertextTyp: -1},
		}, acRows)

		// 无 id 表带条件小写分支
		require.NoError(t, lowerColumnValues(db, "t_ac_ref_no_id", "cert_code", "kind = -1"))
		var noIDCodes []string
		require.NoError(t, db.Table("t_ac_ref_no_id").Order("kind ASC").Pluck("cert_code", &noIDCodes).Error)
		require.Equal(t, []string{"refupper", "KeepMe"}, noIDCodes)

		// 重跑幂等
		require.NoError(t, migrateIdentityCodeLowercase(db))
	})

	t.Run("missing tables is no-op", func(t *testing.T) {
		db := migtest.OpenSqlite(t)
		require.NoError(t, migrateIdentityCodeLowercase(db))
	})
}

// 全链升级最终形态：从 name 旧列与 code_path_lower 派生列库升级整个 v1.13.0 批次后，
// 只保留 code 与规范索引、code_path_lower 已清理、身份码全部小写。
func TestFullBatchAuthCertCodeAndLowercaseSchema(t *testing.T) {
	db := setupLegacyDB(t)
	seedLegacyFixtures(t, db)
	require.NoError(t, db.Exec("ALTER TABLE t_tag_tree ADD COLUMN code_path_lower varchar(700) NOT NULL DEFAULT ''").Error)
	require.NoError(t, db.Exec("CREATE INDEX idx_tag_code_path_lower ON t_tag_tree (code_path_lower)").Error)
	require.NoError(t, db.Exec("CREATE INDEX idx_auth_cert_name ON t_resource_auth_cert (name)").Error)
	require.NoError(t, db.Exec("UPDATE t_resource_auth_cert SET name = 'MixedCert' WHERE id = (SELECT MIN(id) FROM t_resource_auth_cert)").Error)

	require.NoError(t, migtest.NewChainMigrator(db, Migrations()).Migrate())

	require.True(t, columnExists(db, "t_resource_auth_cert", "code"))
	require.False(t, columnExists(db, "t_resource_auth_cert", "name"))
	require.False(t, db.Migrator().HasIndex("t_resource_auth_cert", "idx_auth_cert_name"))
	require.True(t, db.Migrator().HasIndex("t_resource_auth_cert", "idx_auth_cert_code"))

	require.False(t, columnExists(db, "t_tag_tree", "code_path_lower"))
	require.False(t, db.Migrator().HasIndex("t_tag_tree", "idx_tag_code_path_lower"))

	var upperCert int64
	require.NoError(t, db.Raw("SELECT count(*) FROM t_resource_auth_cert WHERE code <> LOWER(code)").Scan(&upperCert).Error)
	require.Zero(t, upperCert)
	var upperTag int64
	require.NoError(t, db.Raw("SELECT count(*) FROM t_tag_tree WHERE code <> LOWER(code) OR code_path <> LOWER(code_path)").Scan(&upperTag).Error)
	require.Zero(t, upperTag)
}

// 冻结表引入旧表没有来源的身份属性时必须报错中止迁移：静默按空值参与哈希会让不 同资源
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

// TestMigrateOpLogCodePathSize SQLite 下跳过扩列（动态类型无长度限制且不重建表丢索引），缺表幂等
func TestMigrateOpLogCodePathSize(t *testing.T) {
	db := migtest.OpenSqlite(t)
	require.NoError(t, migrateOpLogCodePathSize(db))
	require.NoError(t, db.Exec("CREATE TABLE t_resource_op_log (id integer primary key, code_path varchar(255) NOT NULL DEFAULT '')").Error)
	require.NoError(t, migrateOpLogCodePathSize(db))
}

// TestMigrateTunnelIdentityRecompute 隧道列小写后重算存量指纹：旧指纹更新、撞车保留最小 id 并软删其余、重跑幂等
func TestMigrateTunnelIdentityRecompute(t *testing.T) {
	db := migtest.OpenSqlite(t)
	require.NoError(t, db.AutoMigrate(&newResource{}))
	now := time.Now()
	makeRow := func(id uint64, code, tunnel, key string) *newResource {
		return &newResource{
			Id: id, Type: 1, Code: code, Host: "10.0.0.1", Port: 22,
			SshTunnelMachineCode: tunnel, IdentityKey: key,
			CreateTime: &now, CreatorId: 1, Creator: "admin",
			UpdateTime: &now, ModifierId: 1, Modifier: "admin",
		}
	}
	keyWith := func(tunnel string) string {
		key, err := (&candidate{typ: 1, host: "10.0.0.1", port: 22, tunnel: tunnel}).identityKey()
		require.NoError(t, err)
		return key
	}

	oldKey := keyWith("MachineA")
	newKey := keyWith("machinea")
	require.NotEqual(t, oldKey, newKey)
	require.NoError(t, db.Create(makeRow(10, "m_stale", "machinea", oldKey)).Error)
	// 撞车：id 较小行持有大写隧道旧指纹，id 较大行已占用小写隧道身份
	dupOldKey := keyWith("MachineB")
	dupKey := keyWith("machineb")
	require.NotEqual(t, dupOldKey, dupKey)
	require.NoError(t, db.Create(makeRow(20, "m_keep", "machineb", dupOldKey)).Error)
	require.NoError(t, db.Create(makeRow(21, "m_dup", "machineb", dupKey)).Error)

	require.NoError(t, migrateTunnelIdentityRecompute(db))

	var stale, keep, dup newResource
	require.NoError(t, db.First(&stale, 10).Error)
	require.Equal(t, newKey, stale.IdentityKey)
	require.Zero(t, stale.IsDeleted)
	require.NoError(t, db.First(&keep, 20).Error)
	require.Equal(t, dupKey, keep.IdentityKey)
	require.Zero(t, keep.IsDeleted)
	require.NoError(t, db.First(&dup, 21).Error)
	require.Equal(t, int8(1), dup.IsDeleted)
	require.Equal(t, uint64(21), dup.AliveToken)
	require.Equal(t, dupKey, dup.IdentityKey)
	require.NotNil(t, dup.DeleteTime)

	// 重跑幂等：指纹与软删状态均不再变化
	require.NoError(t, migrateTunnelIdentityRecompute(db))
	var after []newResource
	require.NoError(t, db.Order("id ASC").Find(&after).Error)
	require.Len(t, after, 3)
	require.Equal(t, []string{newKey, dupKey, dupKey}, []string{after[0].IdentityKey, after[1].IdentityKey, after[2].IdentityKey})
	require.Equal(t, []int8{0, 0, 1}, []int8{after[0].IsDeleted, after[1].IsDeleted, after[2].IsDeleted})
	require.Equal(t, []uint64{0, 0, 21}, []uint64{after[0].AliveToken, after[1].AliveToken, after[2].AliveToken})
}

// TestMigrateTunnelIdentityRecomputePrefersReferenced 撞身份去重与步骤 2 同口径：
// 被业务子表引用更多者优先保留（即使 id 更大），引用数相同时才按最小 id。
func TestMigrateTunnelIdentityRecomputePrefersReferenced(t *testing.T) {
	db := migtest.OpenSqlite(t)
	require.NoError(t, db.AutoMigrate(&newResource{}))
	require.NoError(t, db.Exec("CREATE TABLE t_machine_file (id integer primary key, machine_code varchar(64))").Error)
	now := time.Now()
	makeRow := func(id uint64, code, tunnel, key string) *newResource {
		return &newResource{
			Id: id, Type: 1, Code: code, Host: "10.0.0.2", Port: 22,
			SshTunnelMachineCode: tunnel, IdentityKey: key,
			CreateTime: &now, CreatorId: 1, Creator: "admin",
			UpdateTime: &now, ModifierId: 1, Modifier: "admin",
		}
	}
	keyWith := func(tunnel string) string {
		key, err := (&candidate{typ: 1, host: "10.0.0.2", port: 22, tunnel: tunnel}).identityKey()
		require.NoError(t, err)
		return key
	}
	oldKey := keyWith("MachineC")
	newKey := keyWith("machinec")
	require.NotEqual(t, oldKey, newKey)
	// id 较小者无引用且持小写指纹；id 较大者持大写旧指纹但被 2 条 machine_file 引用
	require.NoError(t, db.Create(makeRow(30, "m_plain", "machinec", newKey)).Error)
	require.NoError(t, db.Create(makeRow(31, "m_ref", "machinec", oldKey)).Error)
	for i := 0; i < 2; i++ {
		require.NoError(t, db.Exec("INSERT INTO t_machine_file (id, machine_code) VALUES (?, ?)", i+1, "m_ref").Error)
	}

	require.NoError(t, migrateTunnelIdentityRecompute(db))

	var plain, ref newResource
	require.NoError(t, db.First(&plain, 30).Error)
	require.Equal(t, int8(1), plain.IsDeleted)
	require.Equal(t, uint64(30), plain.AliveToken)
	require.Equal(t, newKey, plain.IdentityKey)
	require.NotNil(t, plain.DeleteTime)
	require.NoError(t, db.First(&ref, 31).Error)
	require.Zero(t, ref.IsDeleted)
	require.Zero(t, ref.AliveToken)
	require.Equal(t, newKey, ref.IdentityKey)

	// 重跑幂等
	require.NoError(t, migrateTunnelIdentityRecompute(db))
	var after []newResource
	require.NoError(t, db.Order("id ASC").Find(&after).Error)
	require.Len(t, after, 2)
	require.Equal(t, []int8{1, 0}, []int8{after[0].IsDeleted, after[1].IsDeleted})
	require.Equal(t, []uint64{30, 0}, []uint64{after[0].AliveToken, after[1].AliveToken})
	require.Equal(t, []string{newKey, newKey}, []string{after[0].IdentityKey, after[1].IdentityKey})
}

// TestMigrateDbNetworkExtraDrop 数据库资源 extra 的 network 键被移除且保留其余键；
// 其他类型（es 仍声明 network）不受影响；缺表与重跑均幂等。
func TestMigrateDbNetworkExtraDrop(t *testing.T) {
	// 缺表幂等：不报错
	empty := migtest.OpenSqlite(t)
	require.NoError(t, migrateDbNetworkExtraDrop(empty))

	db := migtest.OpenSqlite(t)
	require.NoError(t, db.AutoMigrate(&newResource{}))
	now := time.Now()
	makeRow := func(id uint64, typ int8, code, extra string) *newResource {
		return &newResource{
			Id: id, Type: typ, Code: code, IdentityKey: "id_" + code, Host: "10.0.0.1", Port: 3306,
			Extra:      extra,
			CreateTime: &now, CreatorId: 1, Creator: "admin",
			UpdateTime: &now, ModifierId: 1, Modifier: "admin",
		}
	}
	require.NoError(t, db.Create(makeRow(1, 2, "db1", `{"network":"mysql+ssh:m1","params":"p=1"}`)).Error)
	require.NoError(t, db.Create(makeRow(2, 2, "db2", `{"params":"p=2"}`)).Error)
	require.NoError(t, db.Create(makeRow(3, 2, "db3", ``)).Error)
	require.NoError(t, db.Create(makeRow(4, 6, "es1", `{"network":"tcp","version":"8.0"}`)).Error)

	require.NoError(t, migrateDbNetworkExtraDrop(db))

	decode := func(id uint64) map[string]any {
		var r newResource
		require.NoError(t, db.First(&r, id).Error)
		m := map[string]any{}
		if r.Extra != "" {
			require.NoError(t, json.Unmarshal([]byte(r.Extra), &m))
		}
		return m
	}
	db1Extra := decode(1)
	_, hasNetwork := db1Extra["network"]
	require.False(t, hasNetwork)
	require.Equal(t, "p=1", db1Extra["params"])
	require.Equal(t, "p=2", decode(2)["params"])
	require.Empty(t, decode(3))
	esExtra := decode(4)
	require.Equal(t, "tcp", esExtra["network"])
	require.Equal(t, "8.0", esExtra["version"])

	// 重跑幂等：结果不变
	require.NoError(t, migrateDbNetworkExtraDrop(db))
	require.Equal(t, db1Extra, decode(1))
	require.Equal(t, esExtra, decode(4))
}
