package v1_13

import (
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"mayfly-go/internal/pkg/consts"
	"mayfly-go/internal/pkg/resmodel"
	"mayfly-go/migration/migrations/migrationx"
	"mayfly-go/pkg/gormx"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/utils/stringx"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// identityVersion 本批次写入 identity_key 使用的身份算法版本：已记账迁移的行为必须永久
// 锁定在落库当时的版本，读 CurrentIdentityVersion 会让后续算法演进把存量指纹算成另一值
const identityVersion = resmodel.IdentityVersion1

// identityAttrs / identityNormalizers 各类型参与去重指纹的属性 key 与归一化器：引用 resmodel
// 按版本冻结的单源表，与运行时 TypeDef 声明同源（ValidateStartup 逐项比对拦截分叉）
var (
	identityAttrs       = resmodel.BuiltinIdentityAttrs(identityVersion)
	identityNormalizers = resmodel.BuiltinIdentityNormalizers(identityVersion)
)

// 旧 extra 允许的顶层键（container 原样保留不校验）
var allowedExtraKeys = map[int8]map[string]bool{
	1: {"ciphers": true, "keyExchanges": true, "proxyType": true, "proxyAddr": true, "proxyUsername": true, "proxyPassword": true},
	2: {"tlsMode": true, "tlsServerName": true, "tlsUseSystemCA": true, "tlsFingerprint": true, "sid": true, "serviceName": true},
	3: {"db": true},
	6: {"network": true, "version": true},
	8: {"saslMechanism": true},
	9: {"database": true},
}

// 已知可丢弃键：一次性清空指令，历史残留不阻断迁移
var discardExtraKeys = map[int8]map[string]bool{
	1: {"proxyPasswordClear": true},
	2: {"stype": true}, // 早期版本遗留的数据库子类型字段，已无业务语义
}

// 迁移临时 alive_token 高位标记：插入阶段使用（非零且唯一），插入后回填为行 id
const aliveTokenTempFlag uint64 = 1 << 62

// candidate 待写入 t_resource 的统一中间结构
type candidate struct {
	typ     int8
	code    string
	name    string
	variant string
	host    string
	port    int
	tunnel  string
	status  int8
	remark  string
	extra   map[string]any
	secrets map[string]string
	cert    *defaultCert
	deleted bool
	oldId   uint64
	// audit 旧表审计列原值；缺失时由 insertCandidate 回落为迁移时刻与系统账号
	audit LegacyAudit
}

type defaultCert struct {
	username string
	password string
}

func (c *candidate) identityKey() (string, error) {
	keys := identityAttrs[c.typ]
	values := make([]string, len(keys))
	for i, k := range keys {
		switch k {
		case resmodel.AttrKeyHost:
			values[i] = c.host
		case resmodel.AttrKeyPort:
			values[i] = strconv.Itoa(c.port)
		case resmodel.AttrKeyTunnel:
			values[i] = c.tunnel
		default:
			// 冻结表引入了旧表没有来源的属性：静默按空值哈希会让不同资源算出同一指纹
			// （存量资源去重误判），必须报错中止迁移而不是留到升级后暴露
			return "", fmt.Errorf("candidate type %d: identity attr %q has no legacy source", c.typ, k)
		}
	}
	return resmodel.HashIdentity(c.typ, identityVersion, identityNormalizers[c.typ], keys, values)
}

// aliveIdentity 记录存活同身份资源的定位信息（保留者与重复者），用于自动去重日志与冲突提示。
type aliveIdentity struct {
	code   string
	host   string
	port   int
	tunnel string
}

func (a aliveIdentity) String() string {
	return fmt.Sprintf("code=%s host=%q port=%d sshTunnelMachineCode=%q", a.code, a.host, a.port, a.tunnel)
}

func (c *candidate) aliveIdentity() aliveIdentity {
	return aliveIdentity{code: c.code, host: c.host, port: c.port, tunnel: c.tunnel}
}

func demoteDuplicateIdentity(c *candidate, identity string, keeper aliveIdentity, reason string) {
	c.deleted = true
	logx.Warnf("v1.13.0 resource merge: duplicate identity auto-soft-deleted: type=%d identity=%s kept=[%s] demoted=[%s] reason=%s",
		c.typ, identity, keeper, c.aliveIdentity(), reason)
}

// pickIdentityKeeper 同类型同身份的多条存活旧资源只保留一条：被旧表引用更多者优先，
// 引用数相同时保留 oldId 更小（更早创建）者，保证结果确定可复现。
func pickIdentityKeeper(tx *gorm.DB, group []*candidate) (*candidate, error) {
	best := group[0]
	bestScore, err := legacyRefScore(tx, best.typ, best.oldId)
	if err != nil {
		return nil, err
	}
	for _, c := range group[1:] {
		score, err := legacyRefScore(tx, c.typ, c.oldId)
		if err != nil {
			return nil, err
		}
		if score > bestScore || (score == bestScore && c.oldId < best.oldId) {
			best, bestScore = c, score
		}
	}
	return best, nil
}

// legacyRefScore 估算旧资源在旧表中的引用强度，用于重复身份自动择一：
// 被更多子记录/陰道引用的一条保留为存活，避免自动降级把在用资源藏起来。
// 只统计按数字 id 引用资源的旧表（其余关联按 code 存储，无法区分两个候选）。
func legacyRefScore(tx *gorm.DB, typ int8, oldId uint64) (int64, error) {
	countRefs := func(table, col string) (int64, error) {
		if !tx.Migrator().HasTable(table) || !columnExists(tx, table, col) {
			return 0, nil
		}
		var n int64
		if err := tx.Table(table).Where(col+" = ?", oldId).Count(&n).Error; err != nil {
			return 0, err
		}
		return n, nil
	}
	existsRef := func(table, col string) (bool, error) {
		if !tx.Migrator().HasTable(table) || !columnExists(tx, table, col) {
			return false, nil
		}
		var ids []uint64
		if err := tx.Table(table).Where(col+" = ?", oldId).Limit(1).Pluck("id", &ids).Error; err != nil {
			return false, err
		}
		return len(ids) > 0, nil
	}
	switch typ {
	case 1: // machine：子表引用 + 其它资源的隧道引用
		var score int64
		for _, t := range []string{"t_machine_file", "t_machine_script", "t_machine_term_op", "t_machine_probe", "t_machine_exec_task"} {
			n, err := countRefs(t, "machine_id")
			if err != nil {
				return 0, err
			}
			score += n * 10
		}
		if ok, err := existsRef("t_machine_metric", "machine_id"); err != nil {
			return 0, err
		} else if ok {
			score += 10
		}
		for _, t := range []string{"t_machine", "t_db_instance", "t_redis", "t_mongo", "t_es_instance", "t_kafka", "t_milvus"} {
			n, err := countRefs(t, "ssh_tunnel_machine_id")
			if err != nil {
				return 0, err
			}
			score += n
		}
		return score, nil
	case 2: // db_instance：库配置引用权重最高，其余同实例关联表作辅助判据
		var score int64
		n, err := countRefs("t_db", "instance_id")
		if err != nil {
			return 0, err
		}
		score += n * 10
		for _, t := range []string{"t_db_mask_column", "t_db_schema_baseline", "t_db_metric_sample"} {
			if ok, err := existsRef(t, "instance_id"); err != nil {
				return 0, err
			} else if ok {
				score++
			}
		}
		return score, nil
	}
	return 0, nil
}

// migrateResourceMerge 合并 8 类资源到 t_resource（含软删除行）。
//
// 身份去重策略：同一类型下归一化身份相同的多条存活旧资源只保留一条为存活（其余自动
// 降级为软删除行并打 WARN 日志，保留原 code 与全部字段以保证引用回填与删表前 code 集合
// 校验不受影响），不再因存量重复身份中止整批迁移。
//
// 幂等判据：code 已存在于 t_resource 则跳过主行（补齐缺失的默认凭证伴随写入）。
func migrateResourceMerge(tx *gorm.DB) error {
	machineCodeByID := map[uint64]string{}
	if tx.Migrator().HasTable("t_machine") {
		var ms []legacyMachine
		if err := tx.Table("t_machine").Find(&ms).Error; err != nil {
			return err
		}
		for _, m := range ms {
			machineCodeByID[m.Id] = m.Code
		}
	}
	// 全局 code 校验（8 类跨类型、大小写不敏感）与 t_db.code 校验
	if err := validateLegacyCodes(tx); err != nil {
		return err
	}
	// 逐类型读取并转换
	type loader struct {
		typ   int8
		table string
		fn    func(tx *gorm.DB, machineCodeByID map[uint64]string) ([]*candidate, error)
	}
	loaders := []loader{
		{1, "t_machine", loadMachines},
		{2, "t_db_instance", loadDbInstances},
		{3, "t_redis", loadRedis},
		{4, "t_mongo", loadMongo},
		{6, "t_es_instance", loadEs},
		{7, "t_container", loadContainers},
		{8, "t_kafka", loadKafka},
		{9, "t_milvus", loadMilvus},
	}
	// 预载 t_resource 已有存活行：重跑（含中断后恢复）时它们作为该身份的保留者，
	// 后续候选若同身份直接降级，避免撞唯一索引或改变首次已选定的保留者
	aliveIdentities := map[string]aliveIdentity{} // type:identity -> 保留的存活资源
	{
		var existingAlive []struct {
			Type                 int8   `gorm:"column:type"`
			Code                 string `gorm:"column:code"`
			IdentityKey          string `gorm:"column:identity_key"`
			Host                 string `gorm:"column:host"`
			Port                 int    `gorm:"column:port"`
			SshTunnelMachineCode string `gorm:"column:ssh_tunnel_machine_code"`
		}
		if err := tx.Table("t_resource").
			Select("type, code, identity_key, host, port, ssh_tunnel_machine_code").
			Where("is_deleted = 0").
			Find(&existingAlive).Error; err != nil {
			return err
		}
		for _, r := range existingAlive {
			key := fmt.Sprintf("%d:%s", r.Type, r.IdentityKey)
			if _, ok := aliveIdentities[key]; !ok {
				aliveIdentities[key] = aliveIdentity{code: r.Code, host: r.Host, port: r.Port, tunnel: r.SshTunnelMachineCode}
			}
		}
	}
	for _, l := range loaders {
		if !tx.Migrator().HasTable(l.table) {
			continue
		}
		cands, err := l.fn(tx, machineCodeByID)
		if err != nil {
			return err
		}
		identities := make(map[*candidate]string, len(cands))
		groups := map[string][]*candidate{}
		for _, c := range cands {
			identity, err := c.identityKey()
			if err != nil {
				return fmt.Errorf("resource %d/%s identity: %w", c.typ, c.code, err)
			}
			identities[c] = identity
			if c.deleted {
				continue
			}
			key := fmt.Sprintf("%d:%s", c.typ, identity)
			if prev, ok := aliveIdentities[key]; ok && prev.code != c.code {
				demoteDuplicateIdentity(c, identity, prev, "occupied by existing alive resource")
				continue
			}
			groups[identity] = append(groups[identity], c)
		}
		for identity, group := range groups {
			if len(group) <= 1 {
				continue
			}
			keeper, err := pickIdentityKeeper(tx, group)
			if err != nil {
				return err
			}
			keeperInfo := keeper.aliveIdentity()
			for _, c := range group {
				if c != keeper {
					demoteDuplicateIdentity(c, identity, keeperInfo, "duplicate alive identity")
				}
			}
		}
		for _, c := range cands {
			identity := identities[c]
			// 幂等：已存在则跳过主行，仅补齐默认凭证
			var existing []struct {
				Type        int8   `gorm:"column:type"`
				IdentityKey string `gorm:"column:identity_key"`
				IsDeleted   int8   `gorm:"column:is_deleted"`
			}
			if err := tx.Table("t_resource").
				Select("type, identity_key, is_deleted").
				Where("code = ?", c.code).Limit(1).Find(&existing).Error; err != nil {
				return err
			}
			if len(existing) > 0 {
				if c.cert != nil {
					if err := ensureDefaultCert(tx, c); err != nil {
						return err
					}
				}
				continue
			}
			// 仅存活行占用身份键；同身份多条存活已在上面预分组降级为一条
			if !c.deleted {
				key := fmt.Sprintf("%d:%s", c.typ, identity)
				if prev, ok := aliveIdentities[key]; ok {
					demoteDuplicateIdentity(c, identity, prev, "alive identity occupied")
				} else {
					aliveIdentities[key] = c.aliveIdentity()
				}
			}
			if err := insertCandidate(tx, c, identity); err != nil {
				return err
			}
			if c.cert != nil {
				if err := ensureDefaultCert(tx, c); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// validateLegacyCodes 跨 8 张旧表按大小写不敏感校验 code 非空且无重复；同时校验 t_db.code 非空唯一
func validateLegacyCodes(tx *gorm.DB) error {
	tables := []string{"t_machine", "t_db_instance", "t_redis", "t_mongo", "t_es_instance", "t_container", "t_kafka", "t_milvus"}
	seen := map[string]string{}
	for _, table := range tables {
		if !tx.Migrator().HasTable(table) {
			continue
		}
		var rows []struct {
			Code string `gorm:"column:code"`
		}
		if err := tx.Table(table).Select("code").Find(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			if strings.TrimSpace(r.Code) == "" {
				return fmt.Errorf("legacy table %s has empty code", table)
			}
			key := strings.ToLower(r.Code)
			if prev, ok := seen[key]; ok {
				return fmt.Errorf("legacy code conflict (case-insensitive): %q in %s and %s", r.Code, prev, table)
			}
			seen[key] = table
		}
	}
	// t_db.code：SQL/同步/脱敏/基线/工单的唯一业务身份，空值/重复 fail-closed 待消歧
	if tx.Migrator().HasTable("t_db") {
		var dbs []legacyDb
		if err := tx.Table("t_db").Find(&dbs).Error; err != nil {
			return err
		}
		dbSeen := map[string]uint64{}
		var dups []string
		for _, d := range dbs {
			if strings.TrimSpace(d.Code) == "" {
				dups = append(dups, fmt.Sprintf("id=%d(empty)", d.Id))
				continue
			}
			key := strings.ToLower(d.Code)
			if prev, ok := dbSeen[key]; ok {
				dups = append(dups, fmt.Sprintf("id=%d/%d code=%s", prev, d.Id, d.Code))
				continue
			}
			dbSeen[key] = d.Id
		}
		if len(dups) > 0 {
			return fmt.Errorf("t_db.code empty or duplicate, please resolve before upgrade: %s", strings.Join(dups, ", "))
		}
	}
	return nil
}

func insertCandidate(tx *gorm.DB, c *candidate, identity string) error {
	now := time.Now()
	extraJSON, err := json.Marshal(c.extra)
	if err != nil {
		return err
	}
	cipher, keys, err := mergeMigratedSecrets(c.secrets)
	if err != nil {
		return err
	}
	// 审计列保留旧表原值：create_time/creator/update_time/modifier 在 t_resource 上是 not null，
	// 历史行可能为空，此时才回落为迁移时刻与系统账号。
	row := &newResource{
		IsDeleted:            0,
		CreateTime:           orNow(c.audit.CreateTime, now),
		CreatorId:            orUint64(c.audit.CreatorId, 1),
		Creator:              orString(c.audit.Creator, "admin"),
		UpdateTime:           orNow(c.audit.UpdateTime, now),
		ModifierId:           orUint64(c.audit.ModifierId, 1),
		Modifier:             orString(c.audit.Modifier, "admin"),
		Type:                 c.typ,
		Code:                 c.code,
		Name:                 c.name,
		Variant:              c.variant,
		Host:                 c.host,
		Port:                 c.port,
		SshTunnelMachineCode: c.tunnel,
		Status:               c.status,
		IdentityKey:          identity,
		Remark:               c.remark,
		Extra:                string(extraJSON),
		SecretAttrs:          cipher,
		SecretKeys:           keys,
	}
	if c.deleted {
		row.IsDeleted = 1
		row.DeleteTime = orNow(c.audit.DeleteTime, now)
		// 插入阶段必须使用非零且唯一的 alive_token（高位标记 + 旧 id） ，避免与同身份存活行/其他软删行撞唯一索引
		row.AliveToken = aliveTokenTempFlag | (c.oldId & (aliveTokenTempFlag - 1))
	}
	if err := tx.Table("t_resource").Create(row).Error; err != nil {
		return fmt.Errorf("insert resource type=%d code=%s: %w", c.typ, c.code, err)
	}
	if c.deleted {
		if err := tx.Table("t_resource").Where("id = ?", row.Id).Update("alive_token", row.Id).Error; err != nil {
			return err
		}
	}
	return nil
}

func orNow(v *time.Time, fallback time.Time) *time.Time {
	if v != nil {
		return v
	}
	return &fallback
}

func orUint64(v *uint64, fallback uint64) uint64 {
	if v != nil {
		return *v
	}
	return fallback
}

func orString(v *string, fallback string) string {
	if v != nil {
		return *v
	}
	return fallback
}

func mergeMigratedSecrets(secrets map[string]string) (cipher, keys string, err error) {
	if len(secrets) == 0 {
		return "", "", nil
	}
	b, err := json.Marshal(secrets)
	if err != nil {
		return "", "", err
	}
	cipher, err = resmodel.EncryptSecret(string(b))
	if err != nil {
		return "", "", err
	}
	keyList := make([]string, 0, len(secrets))
	for k := range secrets {
		keyList = append(keyList, k)
	}
	sort.Strings(keyList)
	return cipher, strings.Join(keyList, ","), nil
}

// ensureDefaultCert 为 kafka/mongo 生成默认授权凭证并挂到已有标签路径下。
// 幂等：t_resource_migrate_mark 记录 type:code:default-cert，重跑不重新生成随机名。
func ensureDefaultCert(tx *gorm.DB, c *candidate) error {
	markStep := fmt.Sprintf("cert:%d:%s", c.typ, c.code)
	var cnt int64
	if err := tx.Table("t_resource_migrate_mark").Where("step = ?", markStep).Count(&cnt).Error; err != nil {
		return err
	}
	if cnt > 0 {
		return nil
	}
	// 生成全局唯一凭证编码（含已删除行也避开）。本步骤在 name→code 改列名之前执行，SQL 物理列名仍为 name。
	certName := ""
	for i := 0; i < 20; i++ {
		candidateName := stringx.RandLower(10)
		var n int64
		if err := tx.Table("t_resource_auth_cert").Where("name = ?", candidateName).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			certName = candidateName
			break
		}
	}
	if certName == "" {
		return fmt.Errorf("failed to generate unique auth cert code for %d/%s", c.typ, c.code)
	}
	encrypted, err := resmodel.EncryptSecret(c.cert.password)
	if err != nil {
		return err
	}
	now := time.Now()
	if err := tx.Exec(
		"INSERT INTO t_resource_auth_cert (name, resource_code, resource_type, type, username, ciphertext, ciphertext_type, remark, create_time, creator_id, creator, update_time, modifier_id, modifier, is_deleted, delete_time, extra) "+
			"VALUES (?, ?, ?, 12, ?, ?, 1, 'migrated default cert', ?, 1, 'admin', ?, 1, 'admin', 0, NULL, '{}')",
		certName, c.code, c.typ, c.cert.username, encrypted, now, now,
	).Error; err != nil {
		return fmt.Errorf("insert default cert for %d/%s: %w", c.typ, c.code, err)
	}
	// 挂到资源已有标签路径下：tagPath + "5|certName/"
	var tagRows []legacyTagTree
	if tx.Migrator().HasTable("t_tag_tree") {
		if err := tx.Table("t_tag_tree").Where("type = ? AND code = ? AND is_deleted = 0", c.typ, c.code).Find(&tagRows).Error; err != nil {
			return err
		}
	}
	display := c.cert.username
	if display == "" {
		display = certName
	}
	for _, tr := range tagRows {
		newPath := tr.CodePath + fmt.Sprintf("5|%s/", certName)
		var exist int64
		if err := tx.Table("t_tag_tree").Where("type = 5 AND code_path = ?", newPath).Count(&exist).Error; err != nil {
			return err
		}
		if exist > 0 {
			continue
		}
		if err := tx.Exec(
			"INSERT INTO t_tag_tree (type, code, code_path, name, remark, create_time, creator_id, creator, update_time, modifier_id, modifier, is_deleted, delete_time) "+
				"VALUES (5, ?, ?, ?, '', ?, 1, 'admin', ?, 1, 'admin', 0, NULL)",
			certName, newPath, display, now, now,
		).Error; err != nil {
			return fmt.Errorf("insert cert tag node for %d/%s: %w", c.typ, c.code, err)
		}
	}
	return tx.Table("t_resource_migrate_mark").Create(&migrateMark{Step: markStep, Detail: certName}).Error
}

// ---------- 各类型转换 ----------

func parseExtra(raw []byte) (map[string]any, error) {
	out := map[string]any{}
	if len(raw) == 0 {
		return out, nil
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}

// validateExtra 旧 extra 顶层键必须全部落在映射清单内（已知可丢弃键丢弃并记日志）
func validateExtra(typ int8, extra map[string]any) error {
	if typ == 7 { // container：原 extra 原样保留
		return nil
	}
	allowed := allowedExtraKeys[typ]
	discard := discardExtraKeys[typ]
	var unknown []string
	for k := range extra {
		if allowed[k] {
			continue
		}
		if discard[k] {
			delete(extra, k)
			continue
		}
		unknown = append(unknown, k)
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return fmt.Errorf("type=%d has unknown extra keys: %s", typ, strings.Join(unknown, ","))
	}
	return nil
}

// rewriteSshNetwork 将旧 {proto}+ssh:{machineId} 形式按旧机器 id 改写为 {proto}+ssh:{machineCode}
// （与隧道字段一致；未走隧道时保持普通网络协议值不变）
func rewriteSshNetwork(network string, machineCodeByID map[uint64]string) (string, error) {
	idx := strings.Index(network, "+ssh:")
	if idx < 0 {
		return network, nil
	}
	idStr := network[idx+len("+ssh:"):]
	id, err := strconv.ParseUint(idStr, 10, 64)
	if err != nil {
		return "", fmt.Errorf("invalid ssh network %q", network)
	}
	code, ok := machineCodeByID[id]
	if !ok || code == "" {
		return "", fmt.Errorf("ssh network %q references unknown machine id %d", network, id)
	}
	return network[:idx] + "+ssh:" + code, nil
}

func resolveTunnel(typ int8, oldId int, machineCodeByID map[uint64]string) (string, error) {
	if oldId <= 0 {
		return "", nil
	}
	code, ok := machineCodeByID[uint64(oldId)]
	if !ok || code == "" {
		return "", fmt.Errorf("type=%d ssh tunnel machine id=%d not found", typ, oldId)
	}
	return code, nil
}

func loadMachines(tx *gorm.DB, machineCodeByID map[uint64]string) ([]*candidate, error) {
	var rows []legacyMachine
	if err := tx.Table("t_machine").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]*candidate, 0, len(rows))
	for _, r := range rows {
		extra, err := parseExtra(r.Extra)
		if err != nil {
			return nil, fmt.Errorf("machine %s extra: %w", r.Code, err)
		}
		if err := validateExtra(1, extra); err != nil {
			return nil, fmt.Errorf("machine %s: %w", r.Code, err)
		}
		secrets := map[string]string{}
		if rawPwd, ok := extra["proxyPassword"]; ok {
			delete(extra, "proxyPassword")
			if s, ok := rawPwd.(string); ok && s != "" {
				plain, err := resmodel.DecryptSecret(s)
				if err != nil {
					return nil, fmt.Errorf("machine %s proxyPassword decrypt failed: %w", r.Code, err)
				}
				if plain != "" {
					secrets["proxyPassword"] = plain
				}
			}
		}
		for _, key := range []string{"ciphers", "keyExchanges"} {
			v, ok := extra[key]
			if !ok {
				continue
			}
			switch val := v.(type) {
			case string:
				extra[key] = splitCSV(val)
			case []any:
				arr := make([]string, 0, len(val))
				for _, item := range val {
					arr = append(arr, fmt.Sprint(item))
				}
				extra[key] = arr
			case []string:
				// 已是数组
			default:
				return nil, fmt.Errorf("machine %s extra %s has unsupported type", r.Code, key)
			}
		}
		extra["enableRecorder"] = r.EnableRecorder != 0
		variant := protocolToVariant(r.Protocol)
		tunnel, err := resolveTunnel(1, r.SshTunnelMachineId, machineCodeByID)
		if err != nil {
			return nil, fmt.Errorf("machine %s: %w", r.Code, err)
		}
		out = append(out, &candidate{
			typ: 1, code: r.Code, name: r.Name, variant: variant, host: r.Ip, port: r.Port,
			tunnel: tunnel, status: r.Status, remark: r.Remark, extra: extra, secrets: secrets,
			deleted: r.IsDeleted == 1, oldId: r.Id,
			audit: r.LegacyAudit,
		})
	}
	return out, nil
}

func protocolToVariant(p int) string {
	switch p {
	case 1:
		return "ssh"
	case 2:
		return "rdp"
	case 3:
		return "vnc"
	default:
		return "ssh"
	}
}

func splitCSV(s string) []string {
	out := make([]string, 0)
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func loadDbInstances(tx *gorm.DB, machineCodeByID map[uint64]string) ([]*candidate, error) {
	var rows []legacyDbInstance
	if err := tx.Table("t_db_instance").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]*candidate, 0, len(rows))
	for _, r := range rows {
		extra, err := parseExtra(r.Extra)
		if err != nil {
			return nil, fmt.Errorf("db_instance %s extra: %w", r.Code, err)
		}
		if err := validateExtra(2, extra); err != nil {
			return nil, fmt.Errorf("db_instance %s: %w", r.Code, err)
		}
		if r.Network != "" {
			network, err := rewriteSshNetwork(r.Network, machineCodeByID)
			if err != nil {
				return nil, fmt.Errorf("db_instance %s: %w", r.Code, err)
			}
			extra["network"] = network
		}
		if r.Params != nil {
			extra["params"] = *r.Params
		}
		secrets := map[string]string{}
		if strings.TrimSpace(r.TLSMaterialEnc) != "" {
			plain, err := resmodel.DecryptSecret(r.TLSMaterialEnc)
			if err != nil {
				return nil, fmt.Errorf("db_instance %s tls_material decrypt failed: %w", r.Code, err)
			}
			if plain != "" {
				secrets["tlsMaterial"] = plain
			}
		}
		tunnel, err := resolveTunnel(2, r.SshTunnelMachineId, machineCodeByID)
		if err != nil {
			return nil, fmt.Errorf("db_instance %s: %w", r.Code, err)
		}
		remark := ""
		if r.Remark != nil {
			remark = *r.Remark
		}
		out = append(out, &candidate{
			typ: 2, code: r.Code, name: r.Name, variant: r.Type, host: r.Host, port: r.Port,
			tunnel: tunnel, status: 1, remark: remark, extra: extra, secrets: secrets,
			deleted: r.IsDeleted == 1, oldId: r.Id,
			audit: r.LegacyAudit,
		})
	}
	return out, nil
}

func loadRedis(tx *gorm.DB, machineCodeByID map[uint64]string) ([]*candidate, error) {
	var rows []legacyRedis
	if err := tx.Table("t_redis").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]*candidate, 0, len(rows))
	for _, r := range rows {
		extra := map[string]any{}
		if r.Db != "" {
			extra["db"] = r.Db
		}
		tunnel, err := resolveTunnel(3, r.SshTunnelMachineId, machineCodeByID)
		if err != nil {
			return nil, fmt.Errorf("redis %s: %w", r.Code, err)
		}
		out = append(out, &candidate{
			typ: 3, code: r.Code, name: r.Name, variant: r.Mode, host: r.Host, port: 0,
			tunnel: tunnel, status: 1, remark: r.Remark, extra: extra, secrets: map[string]string{},
			deleted: r.IsDeleted == 1, oldId: r.Id,
			audit: r.LegacyAudit,
		})
	}
	return out, nil
}

func loadMongo(tx *gorm.DB, machineCodeByID map[uint64]string) ([]*candidate, error) {
	var rows []legacyMongo
	if err := tx.Table("t_mongo").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]*candidate, 0, len(rows))
	for _, r := range rows {
		host, user, pass, hasUser, err := resmodel.SplitMongoUserinfo(r.Uri)
		if err != nil {
			return nil, fmt.Errorf("mongo %s: %w", r.Code, err)
		}
		tunnel, err := resolveTunnel(4, r.SshTunnelMachineId, machineCodeByID)
		if err != nil {
			return nil, fmt.Errorf("mongo %s: %w", r.Code, err)
		}
		var cert *defaultCert
		if hasUser {
			cert = &defaultCert{username: user, password: pass}
		}
		out = append(out, &candidate{
			typ: 4, code: r.Code, name: r.Name, variant: "", host: host, port: 0,
			tunnel: tunnel, status: 1, extra: map[string]any{}, secrets: map[string]string{},
			cert: cert, deleted: r.IsDeleted == 1, oldId: r.Id,
			audit: r.LegacyAudit,
		})
	}
	return out, nil
}

func loadEs(tx *gorm.DB, machineCodeByID map[uint64]string) ([]*candidate, error) {
	var rows []legacyEs
	if err := tx.Table("t_es_instance").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]*candidate, 0, len(rows))
	for _, r := range rows {
		extra := map[string]any{}
		if r.Network != "" {
			network, err := rewriteSshNetwork(r.Network, machineCodeByID)
			if err != nil {
				return nil, fmt.Errorf("es %s: %w", r.Code, err)
			}
			extra["network"] = network
		}
		if r.Version != "" {
			extra["version"] = r.Version
		}
		tunnel, err := resolveTunnel(6, r.SshTunnelMachineId, machineCodeByID)
		if err != nil {
			return nil, fmt.Errorf("es %s: %w", r.Code, err)
		}
		remark := ""
		if r.Remark != nil {
			remark = *r.Remark
		}
		out = append(out, &candidate{
			typ: 6, code: r.Code, name: r.Name, variant: r.Protocol, host: r.Host, port: r.Port,
			tunnel: tunnel, status: 1, remark: remark, extra: extra, secrets: map[string]string{},
			deleted: r.IsDeleted == 1, oldId: r.Id,
			audit: r.LegacyAudit,
		})
	}
	return out, nil
}

func loadContainers(tx *gorm.DB, _ map[uint64]string) ([]*candidate, error) {
	var rows []legacyContainer
	if err := tx.Table("t_container").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]*candidate, 0, len(rows))
	for _, r := range rows {
		extra, err := parseExtra(r.Extra)
		if err != nil {
			return nil, fmt.Errorf("container %s extra: %w", r.Code, err)
		}
		out = append(out, &candidate{
			typ: 7, code: r.Code, name: r.Name, variant: "", host: r.Addr, port: 0,
			tunnel: "", status: 1, remark: r.Remark, extra: extra, secrets: map[string]string{},
			deleted: r.IsDeleted == 1, oldId: r.Id,
			audit: r.LegacyAudit,
		})
	}
	return out, nil
}

func loadKafka(tx *gorm.DB, machineCodeByID map[uint64]string) ([]*candidate, error) {
	var rows []legacyKafka
	if err := tx.Table("t_kafka").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]*candidate, 0, len(rows))
	for _, r := range rows {
		extra := map[string]any{}
		if r.SaslMechanism != nil && *r.SaslMechanism != "" {
			extra["saslMechanism"] = *r.SaslMechanism
		}
		tunnel, err := resolveTunnel(8, r.SshTunnelMachineId, machineCodeByID)
		if err != nil {
			return nil, fmt.Errorf("kafka %s: %w", r.Code, err)
		}
		var cert *defaultCert
		username, password := "", ""
		if r.Username != nil {
			username = *r.Username
		}
		if r.Password != nil {
			password = *r.Password
		}
		if username != "" || password != "" {
			cert = &defaultCert{username: username, password: password}
		}
		out = append(out, &candidate{
			typ: 8, code: r.Code, name: r.Name, variant: "", host: r.Hosts, port: 0,
			tunnel: tunnel, status: 1, extra: extra, secrets: map[string]string{},
			cert: cert, deleted: r.IsDeleted == 1, oldId: r.Id,
			audit: r.LegacyAudit,
		})
	}
	return out, nil
}

func loadMilvus(tx *gorm.DB, machineCodeByID map[uint64]string) ([]*candidate, error) {
	var rows []legacyMilvus
	if err := tx.Table("t_milvus").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]*candidate, 0, len(rows))
	for _, r := range rows {
		extra := map[string]any{}
		if r.Database != "" {
			extra["database"] = r.Database
		}
		tunnel, err := resolveTunnel(9, r.SshTunnelMachineId, machineCodeByID)
		if err != nil {
			return nil, fmt.Errorf("milvus %s: %w", r.Code, err)
		}
		out = append(out, &candidate{
			typ: 9, code: r.Code, name: r.Name, variant: "", host: r.Host, port: 0,
			tunnel: tunnel, status: 1, extra: extra, secrets: map[string]string{},
			deleted: r.IsDeleted == 1, oldId: r.Id,
			audit: r.LegacyAudit,
		})
	}
	return out, nil
}

// 旧资源类型 → 旧表名（引用回填/JSON 改写路由用）
var legacyTableByType = map[int8]string{
	1: "t_machine",
	2: "t_db_instance",
	3: "t_redis",
	4: "t_mongo",
	6: "t_es_instance",
	7: "t_container",
	8: "t_kafka",
	9: "t_milvus",
}

// migrateResourceRefCode 步骤 4：引用表改 code 列（加列 → 回填 → 校验无悬挂 → 删旧列/重建索引 → mark）
func migrateResourceRefCode(tx *gorm.DB) error {
	// 1) machine 子表：machine_id → machine_code（含软删机器；脚本 0/负值 → 空串）
	for _, table := range []string{"t_machine_file", "t_machine_script", "t_machine_term_op", "t_machine_metric", "t_machine_probe", "t_machine_exec_task"} {
		allowZero := table == "t_machine_script"
		if err := migrateRefColumn(tx, table, "machine_id", "machine_code", "t_machine", allowZero); err != nil {
			return err
		}
	}
	// 2) t_db_mask_column：instance_code 回填（按 instance_id 关联 t_db_instance）。
	//    必须在 t_db_mask_column.instance_id 被删除前执行（回填依赖该列）。
	if err := migrateMaskColumn(tx); err != nil {
		return err
	}
	// 3) t_db.instance_id → instance_code
	if err := migrateRefColumn(tx, "t_db", "instance_id", "instance_code", "t_db_instance", false); err != nil {
		return err
	}
	// 4) t_db_metric_sample
	if err := migrateRefColumn(tx, "t_db_metric_sample", "instance_id", "instance_code", "t_db_instance", false); err != nil {
		return err
	}
	// 5) t_db_schema_baseline：instance_code + db_code，重建唯一索引
	if err := migrateSchemaBaseline(tx); err != nil {
		return err
	}
	// 6) t_db_ai_term / t_db_sql / t_db_sql_exec：db_id → db_code
	for _, table := range []string{"t_db_ai_term", "t_db_sql", "t_db_sql_exec"} {
		if err := migrateRefColumn(tx, table, "db_id", "db_code", "t_db", false); err != nil {
			return err
		}
	}
	// 7) 迁移/同步任务：保留已有 code，按旧 id 回填，删除旧 id 列
	if err := migrateTransferAndSyncTasks(tx); err != nil {
		return err
	}
	// 8) 告警事件：resource_id → resource_code（孤儿允许置空）
	if err := migrateAlertEvent(tx); err != nil {
		return err
	}
	// 9) 告警规则 scope_value：数字 id → code（无法解析 fail-closed）
	if err := migrateAlertRuleScope(tx); err != nil {
		return err
	}
	// 10) 标签绑定：独立子步骤（先回填 target_code、建新唯一约束、再切 target_type、最后删旧列）
	if err := migrateLabelBinding(tx); err != nil {
		return err
	}
	// 11) JSON 引用改写（trigger / task / flow / turn item / proposal）
	if err := migrateJSONRefs(tx); err != nil {
		return err
	}
	return nil
}

// ---------- 通用 DDL/回填辅助 ----------

func addColumn(tx *gorm.DB, table, col, ddl string) error {
	if columnExists(tx, table, col) {
		return nil
	}
	return tx.Exec("ALTER TABLE ? ADD COLUMN ? "+ddl, clause.Table{Name: table}, clause.Column{Name: col}).Error
}

// dropColumn 幂等删列：先删引用该列的非主键索引，再按方言引用标识符执行 ALTER TABLE ... DROP COLUMN
// （实现收口在 migrationx，兼容 SQLite / MySQL / PostgreSQL）。
func dropColumn(tx *gorm.DB, table, col string) error {
	return migrationx.DropColumn(tx, table, col)
}

// columnExists 精确判断列是否存在（SQLite 驱动的 HasColumn 按建表 SQL 子串模糊匹配，会把
// resource_code 误判为 code 列，导致按旧/新列存在性分支的迁移走错路径），实现收口在 migrationx。
func columnExists(tx *gorm.DB, table, col string) bool {
	return migrationx.ColumnExists(tx, table, col)
}

func createIndex(tx *gorm.DB, table, name string, unique bool, cols string) error {
	if tx.Migrator().HasIndex(table, name) {
		return nil
	}
	kind := "INDEX"
	if unique {
		kind = "UNIQUE INDEX"
	}
	return tx.Exec(fmt.Sprintf("CREATE %s %s ON %s (%s)", kind, gormx.QuoteIdent(tx, name), gormx.QuoteIdent(tx, table), cols)).Error
}

func dropIndex(tx *gorm.DB, table, name string) error {
	if !tx.Migrator().HasIndex(table, name) {
		return nil
	}
	return tx.Migrator().DropIndex(table, name)
}

// migrateRefColumn 把 table.oldCol（数字 id）改为 table.newCol（资源 code），分批回填、校验无悬挂、删旧列
func migrateRefColumn(tx *gorm.DB, table, oldCol, newCol, refTable string, allowZero bool) error {
	if !tx.Migrator().HasTable(table) {
		return nil
	}
	if !columnExists(tx, table, oldCol) {
		// 旧列已消失：确认新列存在并补建索引
		if columnExists(tx, table, newCol) {
			return createIndex(tx, table, "idx_"+table+"_"+newCol, false, newCol)
		}
		return nil
	}
	if err := addColumn(tx, table, newCol, "varchar(32) NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	cond := fmt.Sprintf("%s = '' AND %s > 0", newCol, oldCol)
	danglingCond := fmt.Sprintf("%s > 0 AND (%s IS NULL OR %s = '')", oldCol, newCol, newCol)
	if allowZero {
		// 公共脚本（历史哨兵 9999999 以及 0/负值）不代表真实机器引用，不参与回填与悬挂校验
		cond = fmt.Sprintf("%s = '' AND %s > 0 AND %s <> 9999999", newCol, oldCol, oldCol)
		danglingCond = fmt.Sprintf("%s > 0 AND %s <> 9999999 AND (%s IS NULL OR %s = '')", oldCol, oldCol, newCol, newCol)
	}
	// 按主键游标分批回填：整表 UPDATE 带相关子查询在 t_machine_metric/t_db_metric_sample
	// 这类大表上会长时锁行并触发语句超时；所有引用表都是 model.Model（自增 id 主键），
	// 缺 id 列属于结构异常，fail-closed 报错而不是静默降级回单条 UPDATE
	if !columnExists(tx, table, "id") {
		return fmt.Errorf("%s missing id primary key, cannot backfill %s in batches", table, newCol)
	}
	const refBatchSize = 5000
	var cursor uint64
	for {
		var upto struct {
			Id uint64 `gorm:"column:max_id"`
		}
		if err := tx.Raw(
			fmt.Sprintf("SELECT COALESCE(MAX(id), 0) AS max_id FROM (SELECT id FROM %s WHERE id > ? ORDER BY id ASC LIMIT %d) t",
				table, refBatchSize), cursor,
		).Scan(&upto).Error; err != nil {
			return err
		}
		if upto.Id == 0 {
			break
		}
		if err := tx.Exec(fmt.Sprintf(
			"UPDATE %s SET %s = COALESCE((SELECT r.code FROM %s r WHERE r.id = %s.%s), '') WHERE id > ? AND id <= ? AND %s",
			table, newCol, refTable, table, oldCol, cond,
		), cursor, upto.Id).Error; err != nil {
			return err
		}
		cursor = upto.Id
	}
	// 悬挂校验：有非零旧引用但未回填上
	var dangling int64
	if err := tx.Raw(fmt.Sprintf(
		"SELECT COUNT(*) FROM %s WHERE %s",
		table, danglingCond,
	)).Scan(&dangling).Error; err != nil {
		return err
	}
	if dangling > 0 {
		return fmt.Errorf("%s has %d dangling %s references, refuse to drop old column", table, dangling, oldCol)
	}
	if err := dropColumn(tx, table, oldCol); err != nil {
		return err
	}
	return createIndex(tx, table, "idx_"+table+"_"+newCol, false, newCol)
}

func migrateMaskColumn(tx *gorm.DB) error {
	if !tx.Migrator().HasTable("t_db_mask_column") {
		return nil
	}
	if !columnExists(tx, "t_db_mask_column", "instance_id") {
		// 旧列已消失：确认新列存在并补建索引（与 migrateRefColumn 同口径，覆盖删列后中断的重跑）
		if columnExists(tx, "t_db_mask_column", "instance_code") {
			return createIndex(tx, "t_db_mask_column", "idx_db_mask_column_instance_code", false, "instance_code")
		}
		return nil
	}
	if err := addColumn(tx, "t_db_mask_column", "instance_code", "varchar(32) NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	// 回填 instance_code
	if err := tx.Exec("UPDATE t_db_mask_column SET instance_code = COALESCE((SELECT code FROM t_db_instance WHERE t_db_instance.id = t_db_mask_column.instance_id), '') WHERE instance_code = '' AND instance_id > 0").Error; err != nil {
		return err
	}
	// db_code 只认 v1.12.5 按「实例 + 允许访问的物理库名」解析的结果；这里不再用 db_name
	// 匹配 t_db.name 回填——资源记录名不是物理库名，拿它兜底会把脱敏标签挂到错误资源上。
	// 校验：悬挂 instance 引用或 db_name 非空但 db_code 仍为空 → fail-closed
	var dangling int64
	if err := tx.Raw("SELECT COUNT(*) FROM t_db_mask_column WHERE instance_id > 0 AND (instance_code IS NULL OR instance_code = '')").Scan(&dangling).Error; err != nil {
		return err
	}
	if dangling > 0 {
		return fmt.Errorf("t_db_mask_column has %d dangling instance references", dangling)
	}
	var unresolved int64
	if err := tx.Raw("SELECT COUNT(*) FROM t_db_mask_column WHERE db_name <> '' AND (db_code IS NULL OR db_code = '')").Scan(&unresolved).Error; err != nil {
		return err
	}
	if unresolved > 0 {
		return fmt.Errorf("t_db_mask_column has %d rows with db_name but unresolved db_code", unresolved)
	}
	if err := dropColumn(tx, "t_db_mask_column", "instance_id"); err != nil {
		return err
	}
	return createIndex(tx, "t_db_mask_column", "idx_db_mask_column_instance_code", false, "instance_code")
}

func migrateSchemaBaseline(tx *gorm.DB) error {
	if !tx.Migrator().HasTable("t_db_schema_baseline") {
		return nil
	}
	if !columnExists(tx, "t_db_schema_baseline", "db_id") && !columnExists(tx, "t_db_schema_baseline", "instance_id") {
		return createIndex(tx, "t_db_schema_baseline", "idx_schema_baseline_scope_code", true, "db_code, db, "+gormx.QuoteIdent(tx, "table"))
	}
	if err := addColumn(tx, "t_db_schema_baseline", "instance_code", "varchar(32) NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := addColumn(tx, "t_db_schema_baseline", "db_code", "varchar(32) NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if columnExists(tx, "t_db_schema_baseline", "instance_id") {
		if err := tx.Exec("UPDATE t_db_schema_baseline SET instance_code = COALESCE((SELECT code FROM t_db_instance WHERE t_db_instance.id = t_db_schema_baseline.instance_id), '') WHERE instance_code = '' AND instance_id > 0").Error; err != nil {
			return err
		}
		var dangling int64
		if err := tx.Raw("SELECT COUNT(*) FROM t_db_schema_baseline WHERE instance_id > 0 AND (instance_code IS NULL OR instance_code = '')").Scan(&dangling).Error; err != nil {
			return err
		}
		if dangling > 0 {
			return fmt.Errorf("t_db_schema_baseline has %d dangling instance references", dangling)
		}
	}
	if columnExists(tx, "t_db_schema_baseline", "db_id") {
		if err := tx.Exec("UPDATE t_db_schema_baseline SET db_code = COALESCE((SELECT code FROM t_db WHERE t_db.id = t_db_schema_baseline.db_id), '') WHERE db_code = '' AND db_id > 0").Error; err != nil {
			return err
		}
		var dangling int64
		if err := tx.Raw("SELECT COUNT(*) FROM t_db_schema_baseline WHERE db_id > 0 AND (db_code IS NULL OR db_code = '')").Scan(&dangling).Error; err != nil {
			return err
		}
		if dangling > 0 {
			return fmt.Errorf("t_db_schema_baseline has %d dangling db references", dangling)
		}
	}
	// 唯一索引从 (db_id, db, table) 重建为 (db_code, db, table)
	if err := dropIndex(tx, "t_db_schema_baseline", "idx_schema_baseline_scope"); err != nil {
		return err
	}
	if err := createIndex(tx, "t_db_schema_baseline", "idx_schema_baseline_scope_code", true, "db_code, db, "+gormx.QuoteIdent(tx, "table")); err != nil {
		return err
	}
	if err := dropColumn(tx, "t_db_schema_baseline", "instance_id"); err != nil {
		return err
	}
	return dropColumn(tx, "t_db_schema_baseline", "db_id")
}

func migrateTransferAndSyncTasks(tx *gorm.DB) error {
	// 迁移任务：src 必填；mode=1 target 必填；mode=2 target 允许为空
	if tx.Migrator().HasTable("t_db_transfer_task") && columnExists(tx, "t_db_transfer_task", "src_db_id") {
		if err := tx.Exec("UPDATE t_db_transfer_task SET src_db_code = COALESCE((SELECT code FROM t_db WHERE t_db.id = t_db_transfer_task.src_db_id), '') WHERE src_db_code = '' AND src_db_id > 0").Error; err != nil {
			return err
		}
		if err := tx.Exec("UPDATE t_db_transfer_task SET target_db_code = COALESCE((SELECT code FROM t_db WHERE t_db.id = t_db_transfer_task.target_db_id), '') WHERE mode = 1 AND target_db_code = '' AND target_db_id > 0").Error; err != nil {
			return err
		}
		var dangling int64
		if err := tx.Raw("SELECT COUNT(*) FROM t_db_transfer_task WHERE (src_db_id > 0 AND (src_db_code IS NULL OR src_db_code = '')) OR (mode = 1 AND target_db_id > 0 AND (target_db_code IS NULL OR target_db_code = ''))").Scan(&dangling).Error; err != nil {
			return err
		}
		if dangling > 0 {
			return fmt.Errorf("t_db_transfer_task has %d dangling db references", dangling)
		}
		if err := dropColumn(tx, "t_db_transfer_task", "src_db_id"); err != nil {
			return err
		}
		if err := dropColumn(tx, "t_db_transfer_task", "target_db_id"); err != nil {
			return err
		}
	}
	// 同步任务：src 与 target 均必填
	if tx.Migrator().HasTable("t_db_data_sync_task") && columnExists(tx, "t_db_data_sync_task", "src_db_id") {
		if err := tx.Exec("UPDATE t_db_data_sync_task SET src_db_code = COALESCE((SELECT code FROM t_db WHERE t_db.id = t_db_data_sync_task.src_db_id), '') WHERE src_db_code = '' AND src_db_id > 0").Error; err != nil {
			return err
		}
		if err := tx.Exec("UPDATE t_db_data_sync_task SET target_db_code = COALESCE((SELECT code FROM t_db WHERE t_db.id = t_db_data_sync_task.target_db_id), '') WHERE target_db_code = '' AND target_db_id > 0").Error; err != nil {
			return err
		}
		var dangling int64
		if err := tx.Raw("SELECT COUNT(*) FROM t_db_data_sync_task WHERE (src_db_id > 0 AND (src_db_code IS NULL OR src_db_code = '')) OR (target_db_id > 0 AND (target_db_code IS NULL OR target_db_code = ''))").Scan(&dangling).Error; err != nil {
			return err
		}
		if dangling > 0 {
			return fmt.Errorf("t_db_data_sync_task has %d dangling db references", dangling)
		}
		if err := dropColumn(tx, "t_db_data_sync_task", "src_db_id"); err != nil {
			return err
		}
		if err := dropColumn(tx, "t_db_data_sync_task", "target_db_id"); err != nil {
			return err
		}
	}
	return nil
}

// lookupLegacyCode 按旧表 id 查 code（含软删行）
func lookupLegacyCode(tx *gorm.DB, typ int8, id uint64) (string, bool) {
	table, ok := legacyTableByType[typ]
	if !ok || !tx.Migrator().HasTable(table) {
		return "", false
	}
	var codes []string
	if err := tx.Table(table).Where("id = ?", id).Limit(1).Pluck("code", &codes).Error; err != nil || len(codes) == 0 {
		return "", false
	}
	return codes[0], codes[0] != ""
}

func migrateAlertEvent(tx *gorm.DB) error {
	if !tx.Migrator().HasTable("t_alert_event") {
		return nil
	}
	if !columnExists(tx, "t_alert_event", "resource_id") {
		return createIndex(tx, "t_alert_event", "idx_alert_event_resource_code", false, "resource_code")
	}
	if err := addColumn(tx, "t_alert_event", "resource_code", "varchar(32) NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	type row struct {
		Id           uint64 `gorm:"column:id"`
		ResourceType int8   `gorm:"column:resource_type"`
		ResourceId   uint64 `gorm:"column:resource_id"`
	}
	var rows []row
	if err := tx.Table("t_alert_event").Select("id, resource_type, resource_id").Find(&rows).Error; err != nil {
		return err
	}
	for _, r := range rows {
		code := ""
		if r.ResourceId > 0 {
			if c, ok := lookupLegacyCode(tx, r.ResourceType, r.ResourceId); ok {
				code = c
			}
			// 历史孤儿事件（源资源已物理删除）允许置空并保留 resource_name 展示
		}
		if err := tx.Table("t_alert_event").Where("id = ?", r.Id).Update("resource_code", code).Error; err != nil {
			return err
		}
	}
	if err := dropColumn(tx, "t_alert_event", "resource_id"); err != nil {
		return err
	}
	// 索引与实体标签（AlertEvent.ResourceCode 单列 index）保持一致：全新库 AutoMigrate 建的是
	// 单列 resource_code 索引，查询（FindActive / GetAlertEventList）也只按 resource_code 过滤
	return createIndex(tx, "t_alert_event", "idx_alert_event_resource_code", false, "resource_code")
}

func migrateAlertRuleScope(tx *gorm.DB) error {
	if !tx.Migrator().HasTable("t_alert_rule") {
		return nil
	}
	type row struct {
		Id           uint64 `gorm:"column:id"`
		ResourceType int8   `gorm:"column:resource_type"`
		ScopeType    int8   `gorm:"column:scope_type"`
		ScopeValue   string `gorm:"column:scope_value"`
	}
	var rows []row
	if err := tx.Table("t_alert_rule").Select("id, resource_type, scope_type, scope_value").Where("scope_type = 1").Find(&rows).Error; err != nil {
		return err
	}
	for _, r := range rows {
		v := strings.TrimSpace(r.ScopeValue)
		if v == "" {
			continue
		}
		table, ok := legacyTableByType[r.ResourceType]
		if !ok {
			return fmt.Errorf("alert rule %d has unsupported resource type %d", r.Id, r.ResourceType)
		}
		// 幂等：已是合法 code（命中旧表 code 集合）则跳过
		var hit int64
		if tx.Migrator().HasTable(table) {
			if err := tx.Table(table).Where("code = ?", v).Count(&hit).Error; err != nil {
				return err
			}
		}
		if hit > 0 {
			continue
		}
		id, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			return fmt.Errorf("alert rule %d scope_value=%q cannot be resolved to code", r.Id, v)
		}
		code, ok := lookupLegacyCode(tx, r.ResourceType, id)
		if !ok {
			return fmt.Errorf("alert rule %d references missing resource type=%d id=%d", r.Id, r.ResourceType, id)
		}
		if err := tx.Table("t_alert_rule").Where("id = ?", r.Id).Update("scope_value", code).Error; err != nil {
			return err
		}
	}
	return nil
}

// migrateLabelBinding 标签绑定专用迁移子步骤：
// 加 target_code → 回填 → 校验无重复 → 建新唯一约束（旧唯一约束存在时先移除）→ 切 target_type='resource' → 删旧列/旧索引。
// 不能原地把 target_type 改为 resource 再删旧列：旧唯一索引 (label_id,target_type,target_id) 下
// 不同资源表相同数字 id（如 machine=7 与 redis=7）会冲突。
func migrateLabelBinding(tx *gorm.DB) error {
	if !tx.Migrator().HasTable("t_label_binding") {
		return nil
	}
	if !columnExists(tx, "t_label_binding", "target_id") {
		// 旧列已消失：确保新唯一索引存在
		if !tx.Migrator().HasIndex("t_label_binding", "idx_lb_unique_code") {
			if err := dropIndex(tx, "t_label_binding", "idx_lb_unique"); err != nil {
				return err
			}
			return createIndex(tx, "t_label_binding", "idx_lb_unique_code", true, "label_id, target_type, target_code")
		}
		return nil
	}
	if err := addColumn(tx, "t_label_binding", "target_code", "varchar(64) NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	var rows []labelBindingRow
	if err := tx.Table("t_label_binding").Select("id, label_id, target_type, target_id, target_code, is_deleted").Find(&rows).Error; err != nil {
		return err
	}
	updates, deleteIds, err := planLabelBindingRewrite(tx, rows)
	if err != nil {
		return err
	}
	// 移除旧唯一索引（若存在），否则不同资源表同数字 id 切 target_type 后会冲突
	if err := dropIndex(tx, "t_label_binding", "idx_lb_unique"); err != nil {
		return err
	}
	for _, u := range updates {
		if err := tx.Table("t_label_binding").Where("id = ?", u.id).Updates(map[string]any{
			"target_type": u.targetType, "target_code": u.targetCode,
		}).Error; err != nil {
			return err
		}
	}
	if len(deleteIds) > 0 {
		if err := tx.Exec("DELETE FROM t_label_binding WHERE id IN ?", deleteIds).Error; err != nil {
			return err
		}
	}
	if err := createIndex(tx, "t_label_binding", "idx_lb_unique_code", true, "label_id, target_type, target_code"); err != nil {
		return err
	}
	return dropColumn(tx, "t_label_binding", "target_id")
}

type labelBindingRow struct {
	Id         uint64 `gorm:"column:id"`
	LabelId    uint64 `gorm:"column:label_id"`
	TargetType string `gorm:"column:target_type"`
	TargetId   uint64 `gorm:"column:target_id"`
	TargetCode string `gorm:"column:target_code"`
	IsDeleted  int8   `gorm:"column:is_deleted"`
}

type labelBindingUpdate struct {
	id         uint64
	targetType string
	targetCode string
}

// planLabelBindingRewrite 把旧绑定行换算为新的 (target_type, target_code)，同键冲突按存活优先去重
func planLabelBindingRewrite(tx *gorm.DB, rows []labelBindingRow) ([]labelBindingUpdate, []uint64, error) {
	oldTypeToNewType := map[string]int8{
		"machine":     1,
		"db_instance": 2,
		"redis":       3,
		"mongo":       4,
		"es_instance": 6,
		"container":   7,
		"kafka":       8,
		"milvus":      9,
	}
	updates := make([]labelBindingUpdate, 0, len(rows))
	deleteIds := make([]uint64, 0)
	type kept struct {
		id      uint64
		deleted bool
	}
	seen := map[string]kept{}
	for _, r := range rows {
		newType := r.TargetType
		newCode := r.TargetCode
		if typ, isResource := oldTypeToNewType[r.TargetType]; isResource {
			if newCode == "" {
				code, ok := lookupLegacyCode(tx, typ, r.TargetId)
				if !ok {
					// 资源目标悬挂绑定：删除并记录（由日志侧体现）
					deleteIds = append(deleteIds, r.Id)
					continue
				}
				newCode = code
			}
			newType = "resource"
		} else if newCode == "" {
			newCode = strconv.FormatUint(r.TargetId, 10)
		}
		key := fmt.Sprintf("%d\x00%s\x00%s", r.LabelId, newType, newCode)
		isDeleted := r.IsDeleted != 0
		if prev, dup := seen[key]; dup {
			// 同 (label, target_type, target_code) 冲突处理：存活行唯一，软删行去重
			switch {
			case !prev.deleted && !isDeleted:
				return nil, nil, fmt.Errorf("label binding conflict after migration: label=%d target=%s/%s ids=[%d,%d]", r.LabelId, newType, newCode, prev.id, r.Id)
			case isDeleted:
				// 当前行是软删重复行：丢弃当前行
				deleteIds = append(deleteIds, r.Id)
				continue
			default:
				// 当前行存活、已保留行软删：丢弃旧软删行，保留当前行
				deleteIds = append(deleteIds, prev.id)
				seen[key] = kept{id: r.Id, deleted: false}
			}
		} else {
			seen[key] = kept{id: r.Id, deleted: isDeleted}
		}
		updates = append(updates, labelBindingUpdate{id: r.Id, targetType: newType, targetCode: newCode})
	}
	return updates, deleteIds, nil
}

// migrateJSONRefs JSON 类引用改写：只改已知路径、保留未知键，使用 UseNumber 防大整数精度丢失。
// 真实历史数据的资源类型是稳定键字符串（machine/db/...），旧芯片 extra 同时带 id 与 code；
// 这里统一解析类型键/数字、写小写 code、清理旧 id/authCertName 键，并对在途数据 fail-closed。
func migrateJSONRefs(tx *gorm.DB) error {
	// 触发器 match_cond：resourceType + resourceIds []number → resourceCodes []string
	if tx.Migrator().HasTable("t_aiops_trigger") && columnExists(tx, "t_aiops_trigger", "match_cond") {
		if err := rewriteTableJSON(tx, "t_aiops_trigger", "match_cond", func(m map[string]any) (bool, error) {
			return rewriteTriggerCond(tx, m)
		}); err != nil {
			return err
		}
	}
	// 触发器内联指令 extra.instructionSegments[].extra：id → code、authCertName → authCertCode
	if tx.Migrator().HasTable("t_aiops_trigger") && columnExists(tx, "t_aiops_trigger", "extra") {
		if err := rewriteTableJSON(tx, "t_aiops_trigger", "extra", func(m map[string]any) (bool, error) {
			return rewriteInstructionSegments(tx, m, true)
		}); err != nil {
			return err
		}
	}
	// 任务 extra.instructionSegments[].extra：id → code、authCertName → authCertCode
	if tx.Migrator().HasTable("t_aiops_task") && columnExists(tx, "t_aiops_task", "extra") {
		if err := rewriteTableJSON(tx, "t_aiops_task", "extra", func(m map[string]any) (bool, error) {
			return rewriteInstructionSegments(tx, m, true)
		}); err != nil {
			return err
		}
	}
	// 流程实例 biz_form：按 biz_type 仅改写 redis/db 工单（避免误改自定义流程的同名字段）
	if err := migrateFlowProcinstJSON(tx, false); err != nil {
		return err
	}
	// AI 历史轮次 payload：仅展示保留原 id 并补写 code（content 为 TurnItem 真实字段名）
	if tx.Migrator().HasTable("t_ai_turn_item") && columnExists(tx, "t_ai_turn_item", "payload") {
		if err := rewriteTableJSON(tx, "t_ai_turn_item", "payload", func(m map[string]any) (bool, error) {
			return rewriteTurnPayload(tx, m)
		}); err != nil {
			return err
		}
	}
	// AI 提案 params：machineId → machineCode、dbId → dbCode，authCertName → authCertCode
	if err := migrateProposalJSON(tx, false); err != nil {
		return err
	}
	// 在途/排队 Run 的已展开指令、事件输入与已批准工具参数
	return migrateActiveRunJSONRefs(tx, false)
}

// rewriteProposalParams 改写提案工具参数中的资源定位键并归一为小写编码：
//   - machineId → machineCode、dbId → dbCode（按旧表 id 查 code）；
//   - authCertName → authCertCode（旧机器动作入参名统一为新入参名）；
//
// 已存在新键时仅在两值大小写不敏感一致时删除旧键；不一致/无法解析时保留原值并记入 unresolved，
// 由调用方按提案状态决定 fail-closed（非终态）或保留告警（历史终态）。
func rewriteProposalParams(tx *gorm.DB, m map[string]any) (changed bool, unresolved []string, err error) {
	rewriteOne := func(oldKey, newKey string, lookup func(uint64) (string, bool)) {
		raw, has := m[oldKey]
		if !has {
			return
		}
		id, ok := jsonUint(raw)
		if !ok {
			unresolved = append(unresolved, oldKey)
			return
		}
		code, ok := lookup(id)
		if !ok {
			unresolved = append(unresolved, oldKey)
			return
		}
		code = strings.ToLower(code)
		if existing, hasNew := m[newKey]; hasNew {
			s, ok := existing.(string)
			if !ok || strings.ToLower(s) != code {
				unresolved = append(unresolved, oldKey)
				return
			}
			delete(m, oldKey)
			changed = true
			return
		}
		m[newKey] = code
		delete(m, oldKey)
		changed = true
	}
	rewriteOne("machineId", "machineCode", func(id uint64) (string, bool) { return lookupLegacyCode(tx, 1, id) })
	rewriteOne("dbId", "dbCode", func(id uint64) (string, bool) { return lookupLegacyCodeByTable(tx, "t_db", id) })
	if raw, has := m["authCertName"]; has {
		name, ok := raw.(string)
		if !ok {
			unresolved = append(unresolved, "authCertName")
		} else {
			code := strings.ToLower(strings.TrimSpace(name))
			if existing, hasCode := m["authCertCode"]; hasCode {
				s, ok := existing.(string)
				if !ok || strings.ToLower(strings.TrimSpace(s)) != code {
					unresolved = append(unresolved, "authCertName")
				} else {
					delete(m, "authCertName")
					if s != code {
						m["authCertCode"] = code
					}
					changed = true
				}
			} else {
				delete(m, "authCertName")
				m["authCertCode"] = code
				changed = true
			}
		}
	}
	// 已是新键的值也归一为规范小写
	for _, key := range []string{"machineCode", "dbCode", "authCertCode"} {
		if s, ok := m[key].(string); ok {
			if low := strings.ToLower(s); low != s {
				m[key] = low
				changed = true
			}
		}
	}
	return changed, unresolved, nil
}

// normalizeProposalParamsLowercase 在旧资源表已删除后对提案参数做无查表归一：
// 小写化已迁移的 code 键并 rename 残留 authCertName；strict 时残留的旧 id 键/冲突参数 fail-closed。
func normalizeProposalParamsLowercase(m map[string]any, strict bool) (bool, error) {
	changed := false
	for _, key := range []string{"machineCode", "dbCode", "authCertCode"} {
		if s, ok := m[key].(string); ok {
			if low := strings.ToLower(s); low != s {
				m[key] = low
				changed = true
			}
		}
	}
	if raw, has := m["authCertName"]; has {
		name, ok := raw.(string)
		if !ok {
			if strict {
				return false, fmt.Errorf("authCertName is not a string")
			}
			logx.Warnf("v1.13.0 json ref lowercase: keep non-string authCertName in historical proposal")
		} else {
			code := strings.ToLower(strings.TrimSpace(name))
			if existing, hasCode := m["authCertCode"]; hasCode {
				s, ok := existing.(string)
				if !ok || strings.ToLower(strings.TrimSpace(s)) != code {
					if strict {
						return false, fmt.Errorf("authCertName conflicts with authCertCode")
					}
					logx.Warnf("v1.13.0 json ref lowercase: keep conflicting authCertName/authCertCode in historical proposal")
				} else {
					delete(m, "authCertName")
					if s != code {
						m["authCertCode"] = code
					}
					changed = true
				}
			} else {
				delete(m, "authCertName")
				m["authCertCode"] = code
				changed = true
			}
		}
	}
	for _, legacy := range []string{"machineId", "dbId"} {
		if _, has := m[legacy]; has {
			if strict {
				return false, fmt.Errorf("legacy parameter %s cannot be resolved after legacy resource tables were dropped", legacy)
			}
			logx.Warnf("v1.13.0 json ref lowercase: historical proposal keeps unresolved legacy parameter %s", legacy)
		}
	}
	return changed, nil
}

// proposalNeedsStrictRewrite 非终态提案（pending/approved/未知）允许被执行，必须改写成功；
// rejected/executed/failed 为历史终态，无法解析时保留原值并告警。
func proposalNeedsStrictRewrite(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "rejected", "executed", "failed":
		return false
	default:
		return true
	}
}

func migrateProposalJSON(tx *gorm.DB, lowercaseOnly bool) error {
	if !tx.Migrator().HasTable("t_aiops_proposal") || !columnExists(tx, "t_aiops_proposal", "params") {
		return nil
	}
	hasStatus := columnExists(tx, "t_aiops_proposal", "status")
	cols := "id, params AS raw"
	if hasStatus {
		cols += ", status"
	}
	var rows []struct {
		Id     uint64 `gorm:"column:id"`
		Raw    string `gorm:"column:raw"`
		Status string `gorm:"column:status"`
	}
	if err := tx.Raw(fmt.Sprintf("SELECT %s FROM t_aiops_proposal WHERE params IS NOT NULL AND params <> ''", cols)).Scan(&rows).Error; err != nil {
		return err
	}
	for _, r := range rows {
		m, err := decodeJSONUseNumber(r.Raw)
		if err != nil {
			logx.Warnf("v1.13.0 proposal params migration: t_aiops_proposal id=%d invalid JSON, keep as-is: %v", r.Id, err)
			continue
		}
		if m == nil {
			continue
		}
		// 缺少 status 列的旧夹具按在途保守处理；真实表必有 status 列
		strict := !hasStatus || proposalNeedsStrictRewrite(r.Status)
		var changed bool
		if lowercaseOnly {
			changed, err = normalizeProposalParamsLowercase(m, strict)
		} else {
			var unresolved []string
			changed, unresolved, err = rewriteProposalParams(tx, m)
			if err == nil && len(unresolved) > 0 {
				if strict {
					err = fmt.Errorf("unresolved legacy params: %s", strings.Join(unresolved, ", "))
				} else {
					logx.Warnf("v1.13.0 proposal %d: historical proposal keeps unresolved legacy params: %v", r.Id, unresolved)
				}
			}
		}
		if err != nil {
			return fmt.Errorf("t_aiops_proposal id=%d: %w", r.Id, err)
		}
		if !changed {
			continue
		}
		b, err := json.Marshal(m)
		if err != nil {
			return err
		}
		if err := tx.Exec("UPDATE t_aiops_proposal SET params = ? WHERE id = ?", string(b), r.Id).Error; err != nil {
			return err
		}
	}
	return nil
}

func decodeJSONUseNumber(raw string) (map[string]any, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	return m, nil
}

// rewriteTableJSON 逐行改写指定 JSON 列；rewrite 返回 (changed, err)
func rewriteTableJSON(tx *gorm.DB, table, col string, rewrite func(m map[string]any) (bool, error)) error {
	// 仅处理非空 JSON（列名白名单：调用方传入固定常量）
	var rows []struct {
		Id  uint64 `gorm:"column:id"`
		Raw string `gorm:"column:raw"`
	}
	if err := tx.Raw(fmt.Sprintf("SELECT id, %s AS raw FROM %s WHERE %s IS NOT NULL AND %s <> ''", col, table, col, col)).Scan(&rows).Error; err != nil {
		return err
	}
	for _, r := range rows {
		m, err := decodeJSONUseNumber(r.Raw)
		if err != nil {
			logx.Warnf("v1.13.0 json ref migration: %s id=%d invalid JSON, keep as-is: %v", table, r.Id, err)
			continue
		}
		if m == nil {
			continue
		}
		changed, err := rewrite(m)
		if err != nil {
			return fmt.Errorf("%s id=%d: %w", table, r.Id, err)
		}
		if !changed {
			continue
		}
		b, err := json.Marshal(m)
		if err != nil {
			return err
		}
		if err := tx.Exec(fmt.Sprintf("UPDATE %s SET %s = ? WHERE id = ?", table, col), string(b), r.Id).Error; err != nil {
			return err
		}
	}
	return nil
}

func jsonUint(v any) (uint64, bool) {
	switch n := v.(type) {
	case json.Number:
		u, err := strconv.ParseUint(n.String(), 10, 64)
		return u, err == nil
	case float64:
		return uint64(n), true
	case string:
		u, err := strconv.ParseUint(n, 10, 64)
		return u, err == nil
	}
	return 0, false
}

func jsonStr(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func jsonStringSlice(v any) ([]string, bool) {
	arr, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		s, ok := item.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

func lowercaseStringSlice(in []string) ([]string, bool) {
	dirty := false
	out := make([]string, len(in))
	for i, s := range in {
		low := strings.ToLower(s)
		if low != s {
			dirty = true
		}
		out[i] = low
	}
	return out, dirty
}

func sameLowerStringSet(a, b []string) bool {
	set := func(in []string) map[string]struct{} {
		m := make(map[string]struct{}, len(in))
		for _, s := range in {
			m[strings.ToLower(s)] = struct{}{}
		}
		return m
	}
	ma, mb := set(a), set(b)
	if len(ma) != len(mb) {
		return false
	}
	for k := range ma {
		if _, ok := mb[k]; !ok {
			return false
		}
	}
	return true
}

// legacyResourceTypeByKey 旧数据资源类型稳定键 → 数值类型（兼容旧标签绑定使用的 *_instance 别名）
var legacyResourceTypeByKey = map[string]int8{
	"machine": 1, "db": 2, "db_instance": 2, "redis": 3, "mongo": 4,
	"es": 6, "es_instance": 6, "container": 7, "kafka": 8, "milvus": 9,
}

// legacyResourceTypeKeyByType 数值类型 → 规范稳定键
var legacyResourceTypeKeyByType = map[int8]string{
	1: "machine", 2: "db", 3: "redis", 4: "mongo",
	6: "es", 7: "container", 8: "kafka", 9: "milvus",
}

// legacyResourceTypeOf 解析旧 JSON 中的资源类型值：稳定键字符串或历史数字/数字字符串。
func legacyResourceTypeOf(v any) (int8, bool) {
	switch t := v.(type) {
	case string:
		key := strings.ToLower(strings.TrimSpace(t))
		if typ, ok := legacyResourceTypeByKey[key]; ok {
			return typ, true
		}
		if id, ok := jsonUint(t); ok && id > 0 && id <= 127 {
			if typ := int8(id); legacyResourceTypeKeyByType[typ] != "" {
				return typ, true
			}
		}
	case json.Number:
		if id, ok := jsonUint(t); ok && id > 0 && id <= 127 {
			if typ := int8(id); legacyResourceTypeKeyByType[typ] != "" {
				return typ, true
			}
		}
	case float64:
		if id, ok := jsonUint(t); ok && id > 0 && id <= 127 {
			if typ := int8(id); legacyResourceTypeKeyByType[typ] != "" {
				return typ, true
			}
		}
	}
	return 0, false
}

func canonicalLegacyResourceType(v any) (int8, string, bool) {
	typ, ok := legacyResourceTypeOf(v)
	if !ok {
		return 0, "", false
	}
	return typ, legacyResourceTypeKeyByType[typ], true
}

// normalizeChipResourceType 将芯片 extra.resourceType 的数字/别名回落规范稳定键；
// failClosed 时对无法识别的数字类型报错。返回 (类型, 是否可知, 是否修改, error)。
func normalizeChipResourceType(extra map[string]any, failClosed bool) (int8, bool, bool, error) {
	rawType, hasType := extra["resourceType"]
	if !hasType {
		return 0, false, false, nil
	}
	switch rawType.(type) {
	case string:
		rawStr := rawType.(string)
		if typ, key, ok := canonicalLegacyResourceType(rawStr); ok {
			if rawStr != key {
				extra["resourceType"] = key
				return typ, true, true, nil
			}
			return typ, true, false, nil
		}
		if _, isNum := jsonUint(strings.TrimSpace(rawStr)); isNum && failClosed {
			return 0, false, false, fmt.Errorf("resource segment has unsupported resourceType %q", rawStr)
		}
	case json.Number, float64:
		if id, ok := jsonUint(rawType); ok && id > 0 && id <= 127 {
			if key, ok := legacyResourceTypeKeyByType[int8(id)]; ok {
				extra["resourceType"] = key
				return int8(id), true, true, nil
			}
		}
		if failClosed {
			return 0, false, false, fmt.Errorf("resource segment has unsupported resourceType %v", rawType)
		}
	}
	return 0, false, false, nil
}

func rewriteTriggerCond(tx *gorm.DB, m map[string]any) (bool, error) {
	changed := false
	var typ int8
	typeKnown := false
	if rawType, hasType := m["resourceType"]; hasType {
		switch rawType.(type) {
		case json.Number, float64:
			id, ok := jsonUint(rawType)
			if !ok || id == 0 || id > 127 {
				return false, fmt.Errorf("match_cond has unsupported numeric resourceType %v", rawType)
			}
			t := int8(id)
			key, ok := legacyResourceTypeKeyByType[t]
			if !ok {
				return false, fmt.Errorf("match_cond has unsupported resourceType %v", rawType)
			}
			typ, typeKnown = t, true
			m["resourceType"] = key
			changed = true
		case string:
			rawStr := rawType.(string)
			s := strings.TrimSpace(rawStr)
			if t, key, ok := canonicalLegacyResourceType(s); ok {
				typ, typeKnown = t, true
				if rawStr != key {
					m["resourceType"] = key
					changed = true
				}
			} else if s != "" {
				// 数字字符串但未知：与数字形态同口径拒绝，避免留下 strict JSON 无法解析的值
				if _, isNum := jsonUint(s); isNum {
					return false, fmt.Errorf("match_cond has unsupported resourceType %q", s)
				}
				// 其它来源自定义字符串类型保留原样（匹配侧 EqualFold 兼容）
			}
		}
	}
	rawIds, hasIds := m["resourceIds"]
	if hasIds {
		ids, ok := rawIds.([]any)
		if !ok {
			return false, fmt.Errorf("match_cond has non-array resourceIds %T", rawIds)
		}
		resolved := make([]string, 0, len(ids))
		if len(ids) > 0 {
			if !typeKnown {
				return false, fmt.Errorf("match_cond has resourceIds without resolvable resourceType, cannot resolve")
			}
			for _, item := range ids {
				id, ok := jsonUint(item)
				if !ok {
					return false, fmt.Errorf("match_cond has non-numeric resourceId %v", item)
				}
				code, ok := lookupLegacyCode(tx, typ, id)
				if !ok {
					return false, fmt.Errorf("match_cond resource type=%d id=%d not found", typ, id)
				}
				resolved = append(resolved, strings.ToLower(code))
			}
		}
		if existing, hasCodes := m["resourceCodes"]; hasCodes {
			existingCodes, ok := jsonStringSlice(existing)
			if !ok {
				return false, fmt.Errorf("match_cond resourceCodes must be a string array")
			}
			if len(ids) > 0 && !sameLowerStringSet(resolved, existingCodes) {
				return false, fmt.Errorf("match_cond resourceIds and resourceCodes conflict")
			}
			delete(m, "resourceIds")
			changed = true
			if normalized, dirty := lowercaseStringSlice(existingCodes); dirty {
				m["resourceCodes"] = normalized
			}
			return changed, nil
		}
		delete(m, "resourceIds")
		if len(resolved) > 0 {
			m["resourceCodes"] = resolved
		}
		changed = true
		return changed, nil
	}
	if existing, hasCodes := m["resourceCodes"]; hasCodes {
		codes, ok := jsonStringSlice(existing)
		if !ok {
			return false, fmt.Errorf("match_cond resourceCodes must be a string array")
		}
		if normalized, dirty := lowercaseStringSlice(codes); dirty {
			m["resourceCodes"] = normalized
			changed = true
		}
	}
	return changed, nil
}

// rewriteTriggerCondLowercase 步骤 21：旧资源表已删除后的规范化——数字/别名 resourceType 转稳定键、
// resourceCodes 小写；仍残留无法解析的 legacy resourceIds 时 fail-closed。
func rewriteTriggerCondLowercase(m map[string]any) (bool, error) {
	changed := false
	if rawType, hasType := m["resourceType"]; hasType {
		if rawStr, isString := rawType.(string); isString {
			if _, key, ok := canonicalLegacyResourceType(rawStr); ok {
				if rawStr != key {
					m["resourceType"] = key
					changed = true
				}
			} else if s := strings.TrimSpace(rawStr); s != "" {
				if _, isNum := jsonUint(s); isNum {
					return false, fmt.Errorf("match_cond has unsupported resourceType %q", s)
				}
			}
		} else {
			switch rawType.(type) {
			case json.Number, float64:
				id, ok := jsonUint(rawType)
				if !ok || id == 0 || id > 127 {
					return false, fmt.Errorf("match_cond has unsupported numeric resourceType %v", rawType)
				}
				key, ok := legacyResourceTypeKeyByType[int8(id)]
				if !ok {
					return false, fmt.Errorf("match_cond has unsupported resourceType %v", rawType)
				}
				m["resourceType"] = key
				changed = true
			}
		}
	}
	if rawIds, hasIds := m["resourceIds"]; hasIds {
		ids, ok := rawIds.([]any)
		if !ok {
			return false, fmt.Errorf("match_cond resourceIds must be an array")
		}
		if len(ids) > 0 {
			return false, fmt.Errorf("match_cond still has legacy resourceIds that cannot be resolved after legacy tables were dropped")
		}
		delete(m, "resourceIds")
		changed = true
	}
	if rawCodes, hasCodes := m["resourceCodes"]; hasCodes {
		codes, ok := jsonStringSlice(rawCodes)
		if !ok {
			return false, fmt.Errorf("match_cond resourceCodes must be a string array")
		}
		if normalized, dirty := lowercaseStringSlice(codes); dirty {
			m["resourceCodes"] = normalized
			changed = true
		}
	}
	return changed, nil
}

func rewriteInstructionSegments(tx *gorm.DB, m map[string]any, failClosed bool) (bool, error) {
	segs, ok := m["instructionSegments"].([]any)
	if !ok {
		return false, nil
	}
	changed := false
	for _, s := range segs {
		seg, ok := s.(map[string]any)
		if !ok {
			continue
		}
		if jsonStr(seg["type"]) != "resource" {
			continue
		}
		extra, ok := seg["extra"].(map[string]any)
		if !ok {
			continue
		}
		if c, err := rewriteInstructionResourceExtra(tx, extra, failClosed); err != nil {
			return false, err
		} else if c {
			changed = true
		}
	}
	return changed, nil
}

// rewriteInstructionResourceExtra 步骤 4 改写单个 type=resource 段 extra：
//   - resourceType 数字/别名规范为稳定键；
//   - code 小写化（旧芯片同时带 id 与 code），仅在 code 为空时按 id 查旧表回填；
//   - 删除历史 id 键（新写入只带 code）；authCertName 统一改名为 authCertCode。
func rewriteInstructionResourceExtra(tx *gorm.DB, extra map[string]any, failClosed bool) (bool, error) {
	changed := false
	typ, typeKnown, c, err := normalizeChipResourceType(extra, failClosed)
	if err != nil {
		return false, err
	}
	if c {
		changed = true
	}
	rawCode, hasCode := extra["code"]
	code := ""
	if hasCode {
		if s, ok := rawCode.(string); ok {
			code = strings.ToLower(strings.TrimSpace(s))
			if code != s {
				extra["code"] = code
				changed = true
			}
		} else if failClosed {
			return false, fmt.Errorf("instruction segment code is not a string")
		}
	}
	if code != "" {
		if _, hasID := extra["id"]; hasID {
			delete(extra, "id")
			changed = true
		}
	} else if idRaw, hasID := extra["id"]; hasID {
		id, ok := jsonUint(idRaw)
		if !ok {
			if failClosed {
				return false, fmt.Errorf("instruction segment has non-numeric resource id %v", idRaw)
			}
		} else if !typeKnown {
			if failClosed {
				return false, fmt.Errorf("instruction segment resource has id without resolvable resourceType")
			}
		} else if code, ok := lookupLegacyCode(tx, typ, id); !ok {
			if failClosed {
				return false, fmt.Errorf("instruction segment resource type=%d id=%d not found", typ, id)
			}
		} else {
			delete(extra, "id")
			extra["code"] = strings.ToLower(code)
			changed = true
		}
	}
	if c, err := rewriteChipAuthCertField(extra, failClosed); err != nil {
		return false, err
	} else if c {
		changed = true
	}
	return changed, nil
}

// rewriteChipAuthCertField 旧芯片 extra.authCertName → authCertCode，并将凭证编码归一为小写。
func rewriteChipAuthCertField(extra map[string]any, failClosed bool) (bool, error) {
	rawName, hasName := extra["authCertName"]
	if hasName {
		name, ok := rawName.(string)
		if !ok {
			if failClosed {
				return false, fmt.Errorf("resource segment authCertName is not a string")
			}
			logx.Warnf("v1.13.0 chip extra: keep non-string authCertName in historical snapshot")
			return false, nil
		}
		code := strings.ToLower(strings.TrimSpace(name))
		if existing, hasCode := extra["authCertCode"]; hasCode {
			s, ok := existing.(string)
			if code != "" && (!ok || strings.ToLower(strings.TrimSpace(s)) != code) {
				if failClosed {
					return false, fmt.Errorf("resource segment authCertName conflicts with authCertCode")
				}
				logx.Warnf("v1.13.0 chip extra: keep conflicting authCertName/authCertCode in historical snapshot")
				return false, nil
			}
			delete(extra, "authCertName")
			if ok && s != code {
				extra["authCertCode"] = code
			}
			return true, nil
		}
		delete(extra, "authCertName")
		extra["authCertCode"] = code
		return true, nil
	}
	if s, ok := extra["authCertCode"].(string); ok {
		if low := strings.ToLower(strings.TrimSpace(s)); low != s {
			extra["authCertCode"] = low
			return true, nil
		}
	}
	return false, nil
}

// rewriteInstructionSegmentsLowercase 步骤 21：旧表已删除后的指令段归一（小写 code、删除 id、rename 凭证键），
// 资源段仍只有 id 而无 code（无法回查）时 fail-closed。
func rewriteInstructionSegmentsLowercase(m map[string]any) (bool, error) {
	segs, ok := m["instructionSegments"].([]any)
	if !ok {
		return false, nil
	}
	changed := false
	for _, s := range segs {
		seg, ok := s.(map[string]any)
		if !ok {
			continue
		}
		if jsonStr(seg["type"]) != "resource" {
			continue
		}
		extra, ok := seg["extra"].(map[string]any)
		if !ok {
			continue
		}
		if _, _, c, err := normalizeChipResourceType(extra, true); err != nil {
			return false, err
		} else if c {
			changed = true
		}
		rawCode, hasCode := extra["code"]
		code := ""
		if hasCode {
			s, ok := rawCode.(string)
			if !ok {
				return false, fmt.Errorf("instruction segment code is not a string")
			}
			code = strings.ToLower(strings.TrimSpace(s))
			if code != s {
				extra["code"] = code
				changed = true
			}
		}
		if code == "" {
			if _, hasID := extra["id"]; hasID {
				return false, fmt.Errorf("instruction segment resource has id without code after legacy tables were dropped")
			}
		}
		if _, hasID := extra["id"]; hasID {
			delete(extra, "id")
			changed = true
		}
		if c, err := rewriteChipAuthCertField(extra, true); err != nil {
			return false, err
		} else if c {
			changed = true
		}
	}
	return changed, nil
}

type flowProcinstJSONRow struct {
	Id      uint64 `gorm:"column:id"`
	Raw     string `gorm:"column:raw"`
	BizType string `gorm:"column:biz_type"`
	Status  int8   `gorm:"column:status"`
}

// flowProcinstNeedsStrictRewrite 未完成/在途流程实例（active/suspended/back/未知）必须改写成功；
// completed/terminated/cancelled 为历史快照，无法解析时保留原值并告警。
func flowProcinstNeedsStrictRewrite(status int8) bool {
	switch status {
	case 2, -2, -3:
		return false
	default:
		return true
	}
}

// migrateFlowProcinstJSON 按 biz_type 路由改写流程实例 biz_form，避免误改自定义流程的同名字段。
func migrateFlowProcinstJSON(tx *gorm.DB, lowercaseOnly bool) error {
	if !tx.Migrator().HasTable("t_flow_procinst") || !columnExists(tx, "t_flow_procinst", "biz_form") {
		return nil
	}
	hasBizType := columnExists(tx, "t_flow_procinst", "biz_type")
	hasStatus := columnExists(tx, "t_flow_procinst", "status")
	cols := "id, biz_form AS raw"
	if hasBizType {
		cols += ", biz_type"
	}
	if hasStatus {
		cols += ", status"
	}
	var rows []flowProcinstJSONRow
	if err := tx.Raw(fmt.Sprintf("SELECT %s FROM t_flow_procinst WHERE biz_form IS NOT NULL AND biz_form <> ''", cols)).Scan(&rows).Error; err != nil {
		return err
	}
	for _, r := range rows {
		m, err := decodeJSONUseNumber(r.Raw)
		if err != nil {
			logx.Warnf("v1.13.0 flow biz_form migration: t_flow_procinst id=%d invalid JSON, keep as-is: %v", r.Id, err)
			continue
		}
		if m == nil {
			continue
		}
		strict := !hasStatus || flowProcinstNeedsStrictRewrite(r.Status)
		var changed bool
		if lowercaseOnly {
			changed, err = rewriteFlowBizFormLowercase(m, r.BizType, hasBizType, strict)
		} else {
			changed, err = rewriteFlowBizForm(tx, m, r.BizType, hasBizType, strict)
		}
		if err != nil {
			idLabel := fmt.Sprintf("t_flow_procinst id=%d", r.Id)
			if hasBizType {
				idLabel += " biz_type=" + r.BizType
			}
			return fmt.Errorf("%s: %w", idLabel, err)
		}
		if !changed {
			continue
		}
		b, err := json.Marshal(m)
		if err != nil {
			return err
		}
		if err := tx.Exec("UPDATE t_flow_procinst SET biz_form = ? WHERE id = ?", string(b), r.Id).Error; err != nil {
			return err
		}
	}
	return nil
}

func rewriteFlowBizForm(tx *gorm.DB, m map[string]any, bizType string, hasBizType, strict bool) (bool, error) {
	if hasBizType {
		switch strings.ToLower(strings.TrimSpace(bizType)) {
		case "redis_run_cmd_flow":
			return rewriteRedisFlowForm(tx, m, strict)
		case "db_sql_exec_flow", "db_export_flow":
			return rewriteDBFlowForm(tx, m, strict)
		default:
			return false, nil
		}
	}
	// 缺少 biz_type 列的旧夹具：依次尝试两类已知键（与旧版改写口径一致）
	changed := false
	if c, err := rewriteRedisFlowForm(tx, m, false); err != nil {
		return false, err
	} else if c {
		changed = true
	}
	if c, err := rewriteDBFlowForm(tx, m, false); err != nil {
		return false, err
	} else if c {
		changed = true
	}
	return changed, nil
}

func rewriteRedisFlowForm(tx *gorm.DB, m map[string]any, strict bool) (bool, error) {
	changed := false
	rawCode, hasCode := m["code"]
	code := ""
	if hasCode {
		s, ok := rawCode.(string)
		if !ok {
			if strict {
				return false, fmt.Errorf("redis flow biz_form code is not a string")
			}
			logx.Warnf("v1.13.0 flow biz_form: historical redis form keeps non-string code")
			return false, nil
		}
		code = strings.ToLower(strings.TrimSpace(s))
		if code != s {
			m["code"] = code
			changed = true
		}
	}
	if code != "" {
		if rawID, hasID := m["id"]; hasID {
			id, ok := jsonUint(rawID)
			if !ok {
				if strict {
					return false, fmt.Errorf("redis flow biz_form has non-numeric legacy id %v", rawID)
				}
				logx.Warnf("v1.13.0 flow biz_form: historical redis form keeps non-numeric id")
				return changed, nil
			}
			resolved, ok := lookupLegacyCode(tx, 3, id)
			if !ok {
				if strict {
					return false, fmt.Errorf("redis flow biz_form legacy id=%d cannot be resolved", id)
				}
				logx.Warnf("v1.13.0 flow biz_form: historical redis form keeps unresolved id=%d", id)
				return changed, nil
			}
			if strings.ToLower(resolved) != code {
				if strict {
					return false, fmt.Errorf("redis flow biz_form id=%d resolves to %s, conflicts with code=%s", id, strings.ToLower(resolved), code)
				}
				logx.Warnf("v1.13.0 flow biz_form: historical redis form id=%d/code=%s conflict", id, code)
				return changed, nil
			}
			delete(m, "id")
			changed = true
		}
		return changed, nil
	}
	rawID, hasID := m["id"]
	if !hasID {
		return changed, nil
	}
	id, ok := jsonUint(rawID)
	if !ok {
		if strict {
			return false, fmt.Errorf("redis flow biz_form has non-numeric legacy id %v", rawID)
		}
		logx.Warnf("v1.13.0 flow biz_form: historical redis form keeps non-numeric id")
		return false, nil
	}
	resolved, ok := lookupLegacyCode(tx, 3, id)
	if !ok {
		if strict {
			return false, fmt.Errorf("redis flow biz_form references missing redis id=%d", id)
		}
		logx.Warnf("v1.13.0 flow biz_form: historical redis form keeps unresolved id=%d", id)
		return false, nil
	}
	delete(m, "id")
	m["code"] = strings.ToLower(resolved)
	return true, nil
}

func rewriteDBFlowForm(tx *gorm.DB, m map[string]any, strict bool) (bool, error) {
	changed := false
	rawCode, hasCode := m["dbCode"]
	code := ""
	if hasCode {
		s, ok := rawCode.(string)
		if !ok {
			if strict {
				return false, fmt.Errorf("db flow biz_form dbCode is not a string")
			}
			logx.Warnf("v1.13.0 flow biz_form: historical db form keeps non-string dbCode")
			return false, nil
		}
		code = strings.ToLower(strings.TrimSpace(s))
		if code != s {
			m["dbCode"] = code
			changed = true
		}
	}
	if code != "" {
		if rawID, hasID := m["dbId"]; hasID {
			id, ok := jsonUint(rawID)
			if !ok {
				if strict {
					return false, fmt.Errorf("db flow biz_form has non-numeric legacy dbId %v", rawID)
				}
				logx.Warnf("v1.13.0 flow biz_form: historical db form keeps non-numeric dbId")
				return changed, nil
			}
			resolved, ok := lookupLegacyCodeByTable(tx, "t_db", id)
			if !ok {
				if strict {
					return false, fmt.Errorf("db flow biz_form legacy dbId=%d cannot be resolved", id)
				}
				logx.Warnf("v1.13.0 flow biz_form: historical db form keeps unresolved dbId=%d", id)
				return changed, nil
			}
			if strings.ToLower(resolved) != code {
				if strict {
					return false, fmt.Errorf("db flow biz_form dbId=%d resolves to %s, conflicts with dbCode=%s", id, strings.ToLower(resolved), code)
				}
				logx.Warnf("v1.13.0 flow biz_form: historical db form dbId=%d/dbCode=%s conflict", id, code)
				return changed, nil
			}
			delete(m, "dbId")
			changed = true
		}
		return changed, nil
	}
	rawID, hasID := m["dbId"]
	if !hasID {
		return changed, nil
	}
	id, ok := jsonUint(rawID)
	if !ok {
		if strict {
			return false, fmt.Errorf("db flow biz_form has non-numeric legacy dbId %v", rawID)
		}
		logx.Warnf("v1.13.0 flow biz_form: historical db form keeps non-numeric dbId")
		return false, nil
	}
	resolved, ok := lookupLegacyCodeByTable(tx, "t_db", id)
	if !ok {
		if strict {
			return false, fmt.Errorf("db flow biz_form references missing t_db id=%d", id)
		}
		logx.Warnf("v1.13.0 flow biz_form: historical db form keeps unresolved dbId=%d", id)
		return false, nil
	}
	delete(m, "dbId")
	m["dbCode"] = strings.ToLower(resolved)
	return true, nil
}

func rewriteFlowBizFormLowercase(m map[string]any, bizType string, hasBizType, strict bool) (bool, error) {
	if hasBizType {
		switch strings.ToLower(strings.TrimSpace(bizType)) {
		case "redis_run_cmd_flow":
			return lowerRedisFlowForm(m, strict)
		case "db_sql_exec_flow", "db_export_flow":
			return lowerDBFlowForm(m, strict)
		default:
			return false, nil
		}
	}
	changed := false
	if c, err := lowerRedisFlowForm(m, strict); err != nil {
		return false, err
	} else if c {
		changed = true
	}
	if c, err := lowerDBFlowForm(m, strict); err != nil {
		return false, err
	} else if c {
		changed = true
	}
	return changed, nil
}

func lowerRedisFlowForm(m map[string]any, strict bool) (bool, error) {
	changed := false
	code := ""
	if s, ok := m["code"].(string); ok {
		code = strings.ToLower(strings.TrimSpace(s))
		if code != s {
			m["code"] = code
			changed = true
		}
	}
	if _, hasID := m["id"]; hasID {
		if code != "" {
			delete(m, "id")
			changed = true
		} else if strict {
			return false, fmt.Errorf("redis flow biz_form still has legacy id that cannot be resolved after legacy tables were dropped")
		} else {
			logx.Warnf("v1.13.0 json ref lowercase: historical redis flow biz_form keeps unresolved legacy id")
		}
	}
	return changed, nil
}

func lowerDBFlowForm(m map[string]any, strict bool) (bool, error) {
	changed := false
	code := ""
	if s, ok := m["dbCode"].(string); ok {
		code = strings.ToLower(strings.TrimSpace(s))
		if code != s {
			m["dbCode"] = code
			changed = true
		}
	}
	if _, hasID := m["dbId"]; hasID {
		if code != "" {
			delete(m, "dbId")
			changed = true
		} else if strict {
			return false, fmt.Errorf("db flow biz_form still has legacy dbId that cannot be resolved after legacy tables were dropped")
		} else {
			logx.Warnf("v1.13.0 json ref lowercase: historical db flow biz_form keeps unresolved legacy dbId")
		}
	}
	return changed, nil
}

// walkTurnResourceExtras 遍历 TurnItem message payload 的资源芯片段 extra：
// TurnItem 真实字段名为 content（历史兼容 segments 键）。
func walkTurnResourceExtras(m map[string]any, fn func(extra map[string]any)) {
	for _, containerKey := range []string{"content", "segments"} {
		segments, ok := m[containerKey].([]any)
		if !ok {
			continue
		}
		for _, s := range segments {
			seg, ok := s.(map[string]any)
			if !ok {
				continue
			}
			segType := jsonStr(seg["type"])
			if segType != "" && segType != "resource" {
				continue
			}
			extra, ok := seg["extra"].(map[string]any)
			if !ok {
				continue
			}
			if segType != "resource" {
				if _, hasType := extra["resourceType"]; !hasType {
					continue
				}
			}
			fn(extra)
		}
	}
}

// rewriteTurnPayload 历史轮次快照仅展示：保留原 id，补写/小写化 code，并 rename authCertName；
// 无法解析只告警不阻断。同时为 tool_call 参数补写 code 键（保留旧 id 键）。
func rewriteTurnPayload(tx *gorm.DB, m map[string]any) (bool, error) {
	changed := false
	walkTurnResourceExtras(m, func(extra map[string]any) {
		typ, typeKnown, c, _ := normalizeChipResourceType(extra, false)
		if c {
			changed = true
		}
		rawCode, hasCode := extra["code"]
		code := ""
		if hasCode {
			if s, ok := rawCode.(string); ok {
				code = strings.ToLower(strings.TrimSpace(s))
				if code != s {
					extra["code"] = code
					changed = true
				}
			}
		}
		if code == "" {
			if idRaw, hasID := extra["id"]; hasID {
				if id, ok := jsonUint(idRaw); ok && typeKnown {
					if resolved, ok := lookupLegacyCode(tx, typ, id); ok {
						extra["code"] = strings.ToLower(resolved)
						changed = true
					} else {
						logx.Warnf("v1.13.0 turn payload: resource type=%d id=%d not found, keep historical snapshot", typ, id)
					}
				}
			}
		}
		if c, err := rewriteChipAuthCertField(extra, false); err != nil {
			logx.Warnf("v1.13.0 turn payload: skip auth cert field normalize: %v", err)
		} else if c {
			changed = true
		}
	})
	if args, ok := m["arguments"].(string); ok && strings.TrimSpace(args) != "" {
		if newArgs, c, err := supplementTurnToolArguments(tx, args); err != nil {
			logx.Warnf("v1.13.0 turn payload: tool arguments supplement skipped: %v", err)
		} else if c {
			m["arguments"] = newArgs
			changed = true
		}
	}
	return changed, nil
}

// rewriteTurnPayloadLowercase 步骤 21：历史轮次快照无查表归一（小写已有 code、rename 凭证键；保留 id）。
func rewriteTurnPayloadLowercase(m map[string]any) (bool, error) {
	changed := false
	walkTurnResourceExtras(m, func(extra map[string]any) {
		if _, _, c, err := normalizeChipResourceType(extra, false); err == nil && c {
			changed = true
		}
		if s, ok := extra["code"].(string); ok && s != "" {
			if low := strings.ToLower(strings.TrimSpace(s)); low != s {
				extra["code"] = low
				changed = true
			}
		}
		if c, err := rewriteChipAuthCertField(extra, false); err == nil && c {
			changed = true
		}
	})
	return changed, nil
}

// supplementTurnToolArguments 历史 tool_call 参数仅展示：保留 machineId/dbId/authCertName 原键，
// 补写小写 machineCode/dbCode/authCertCode，不改旧值；无法解析时不阻断。
func supplementTurnToolArguments(tx *gorm.DB, args string) (string, bool, error) {
	m, err := decodeJSONUseNumber(args)
	if err != nil || m == nil {
		return args, false, err
	}
	changed := false
	add := func(oldKey, newKey string, lookup func(uint64) (string, bool)) {
		raw, has := m[oldKey]
		if !has {
			return
		}
		if existing, hasNew := m[newKey]; hasNew {
			if s, ok := existing.(string); ok {
				if low := strings.ToLower(s); low != s {
					m[newKey] = low
					changed = true
				}
			}
			return
		}
		id, ok := jsonUint(raw)
		if !ok {
			return
		}
		code, ok := lookup(id)
		if !ok {
			return
		}
		m[newKey] = strings.ToLower(code)
		changed = true
	}
	add("machineId", "machineCode", func(id uint64) (string, bool) { return lookupLegacyCode(tx, 1, id) })
	add("dbId", "dbCode", func(id uint64) (string, bool) { return lookupLegacyCodeByTable(tx, "t_db", id) })
	if raw, has := m["authCertName"]; has {
		if _, hasCode := m["authCertCode"]; !hasCode {
			if s, ok := raw.(string); ok {
				m["authCertCode"] = strings.ToLower(strings.TrimSpace(s))
				changed = true
			}
		}
	}
	if !changed {
		return args, false, nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return args, false, err
	}
	return string(b), true, nil
}

// migrateActiveRunJSONRefs 在途/排队 Run 的已展开文本与批准参数改写：
//   - instruction：逐行改写 "[引用资源] 类型: 标签 (id=..., code=..., authCertName=...)" 为
//     code 小写、去掉旧 id、凭证键改 authCertCode；code 缺失时可按旧 id 回查（仅步骤 4 可）。
//   - input：触发事件 JSON 顶层 resourceId → resourceCode。
//   - extra.approvedActions：与提案 params 同口径改写（否则已批工单的执行 Run 仍带旧键）。
//
// 终态历史 Run 保留原样仅展示；无法解析的在途 Run fail-closed 并带出 run id。
func migrateActiveRunJSONRefs(tx *gorm.DB, lowercaseOnly bool) error {
	if !tx.Migrator().HasTable("t_aiops_run") || !columnExists(tx, "t_aiops_run", "status") {
		return nil
	}
	hasInstruction := columnExists(tx, "t_aiops_run", "instruction")
	hasInput := columnExists(tx, "t_aiops_run", "input")
	hasExtra := columnExists(tx, "t_aiops_run", "extra")
	if !hasInstruction && !hasInput && !hasExtra {
		return nil
	}
	cols := "id, status"
	if hasInstruction {
		cols += ", instruction"
	}
	if hasInput {
		cols += ", input"
	}
	if hasExtra {
		cols += ", extra"
	}
	var rows []struct {
		Id          uint64 `gorm:"column:id"`
		Status      string `gorm:"column:status"`
		Instruction string `gorm:"column:instruction"`
		Input       string `gorm:"column:input"`
		Extra       string `gorm:"column:extra"`
	}
	if err := tx.Raw(fmt.Sprintf("SELECT %s FROM t_aiops_run WHERE status IN ('queued','running')", cols)).Scan(&rows).Error; err != nil {
		return err
	}
	allowLookup := !lowercaseOnly
	for _, r := range rows {
		if r.Status != "queued" && r.Status != "running" {
			continue
		}
		updates := make(map[string]any, 3)
		if hasInstruction && strings.TrimSpace(r.Instruction) != "" {
			newInstr, changed, err := rewriteRenderedInstruction(r.Instruction, tx, allowLookup)
			if err != nil {
				return fmt.Errorf("t_aiops_run id=%d instruction: %w", r.Id, err)
			}
			if changed {
				updates["instruction"] = newInstr
			}
		}
		if hasInput && strings.TrimSpace(r.Input) != "" {
			newInput, changed, err := rewriteRunInputRefs(r.Input, tx, allowLookup)
			if err != nil {
				return fmt.Errorf("t_aiops_run id=%d input: %w", r.Id, err)
			}
			if changed {
				updates["input"] = newInput
			}
		}
		if hasExtra && strings.TrimSpace(r.Extra) != "" {
			newExtra, changed, err := rewriteRunExtraApprovedActions(r.Extra, tx, allowLookup)
			if err != nil {
				return fmt.Errorf("t_aiops_run id=%d extra: %w", r.Id, err)
			}
			if changed {
				updates["extra"] = newExtra
			}
		}
		if len(updates) == 0 {
			continue
		}
		if err := tx.Table("t_aiops_run").Where("id = ?", r.Id).Updates(updates).Error; err != nil {
			return err
		}
	}
	return nil
}

func renderedResourceType(typeName string) (int8, bool) {
	switch strings.TrimSpace(typeName) {
	case "机器":
		return 1, true
	case "数据库":
		return 2, true
	}
	if typ, ok := legacyResourceTypeByKey[strings.ToLower(strings.TrimSpace(typeName))]; ok {
		return typ, true
	}
	return 0, false
}

func rewriteRenderedInstruction(text string, tx *gorm.DB, allowLookup bool) (string, bool, error) {
	if !strings.Contains(text, "[引用资源] ") {
		return text, false, nil
	}
	lines := strings.Split(text, "\n")
	changed := false
	for i, line := range lines {
		if !strings.HasPrefix(line, "[引用资源] ") {
			continue
		}
		newLine, c, err := rewriteRenderedResourceLine(line, tx, allowLookup)
		if err != nil {
			return text, false, err
		}
		if c {
			lines[i] = newLine
			changed = true
		}
	}
	if !changed {
		return text, false, nil
	}
	return strings.Join(lines, "\n"), true, nil
}

type renderedIdentityToken struct {
	key   string
	val   string
	hasEq bool
}

func rewriteRenderedResourceLine(line string, tx *gorm.DB, allowLookup bool) (string, bool, error) {
	rest := strings.TrimPrefix(line, "[引用资源] ")
	sep := strings.Index(rest, ": ")
	if sep < 0 {
		return line, false, nil
	}
	typeName := strings.TrimSpace(rest[:sep])
	content := rest[sep+2:]
	open := strings.LastIndex(content, " (")
	if open < 0 || !strings.HasSuffix(content, ")") {
		return line, false, nil
	}
	label := content[:open]
	identity := content[open+2 : len(content)-1]
	if strings.TrimSpace(identity) == "" {
		return line, false, nil
	}
	tokens := strings.Split(identity, ", ")
	parsed := make([]renderedIdentityToken, 0, len(tokens)+1)
	var idVal, codeVal string
	hasID := false
	var authVal string
	hasAuth := false
	authInsertAt := -1
	changed := false
	for _, tok := range tokens {
		key, val, hasEq := strings.Cut(tok, "=")
		if !hasEq {
			parsed = append(parsed, renderedIdentityToken{key: tok})
			continue
		}
		switch key {
		case "id":
			hasID = true
			idVal = strings.TrimSpace(val)
			changed = true // 新渲染只带 code，旧 id token 丢弃
		case "code":
			codeVal = strings.ToLower(strings.TrimSpace(val))
			if codeVal != val {
				changed = true
			}
			parsed = append(parsed, renderedIdentityToken{key: key, val: codeVal, hasEq: true})
		case "authCertName", "authCertCode":
			if !hasAuth {
				hasAuth = true
				authInsertAt = len(parsed)
			}
			v := strings.ToLower(strings.TrimSpace(val))
			if key == "authCertName" || v != val {
				changed = true
			}
			if authVal == "" {
				authVal = v
			} else if v != "" && authVal != v {
				return line, false, fmt.Errorf("resource line has conflicting authCertName/authCertCode values")
			}
		default:
			parsed = append(parsed, renderedIdentityToken{key: key, val: val, hasEq: true})
		}
	}
	if codeVal == "" && hasID && idVal != "" {
		if !allowLookup {
			return line, false, fmt.Errorf("resource reference still has id=%s without code after legacy tables were dropped", idVal)
		}
		typ, ok := renderedResourceType(typeName)
		if !ok {
			return line, false, fmt.Errorf("resource reference type %q cannot be resolved to legacy type", typeName)
		}
		id, ok := jsonUint(idVal)
		if !ok {
			return line, false, fmt.Errorf("resource reference has non-numeric id=%s", idVal)
		}
		resolved, ok := lookupLegacyCode(tx, typ, id)
		if !ok {
			return line, false, fmt.Errorf("resource reference type=%d id=%d not found", typ, id)
		}
		codeVal = strings.ToLower(resolved)
		changed = true
		replaced := false
		for i := range parsed {
			if parsed[i].hasEq && parsed[i].key == "code" && parsed[i].val == "" {
				parsed[i].val = codeVal
				replaced = true
				break
			}
		}
		if !replaced {
			parsed = append([]renderedIdentityToken{{key: "code", val: codeVal, hasEq: true}}, parsed...)
			if authInsertAt >= 0 {
				authInsertAt++
			}
		}
	}
	if hasAuth {
		if authInsertAt < 0 || authInsertAt > len(parsed) {
			authInsertAt = len(parsed)
		}
		parsed = append(parsed, renderedIdentityToken{})
		copy(parsed[authInsertAt+1:], parsed[authInsertAt:])
		parsed[authInsertAt] = renderedIdentityToken{key: "authCertCode", val: authVal, hasEq: true}
	}
	if !changed {
		return line, false, nil
	}
	parts := make([]string, 0, len(parsed))
	for _, t := range parsed {
		if t.hasEq {
			parts = append(parts, t.key+"="+t.val)
		} else {
			parts = append(parts, t.key)
		}
	}
	return "[引用资源] " + typeName + ": " + label + " (" + strings.Join(parts, ", ") + ")", true, nil
}

// rewriteRunInputRefs 改写触发事件输入文本中的事件 JSON（保留前缀/后缀散文）：
// 旧顶层 resourceId 按 resourceType 解析为小写 resourceCode（仅步骤 4 可回查）。
func rewriteRunInputRefs(input string, tx *gorm.DB, allowLookup bool) (string, bool, error) {
	const eventPrefix = "触发事件(JSON):\n"
	if !strings.HasPrefix(input, eventPrefix) {
		return input, false, nil
	}
	rest := input[len(eventPrefix):]
	jsonPart, suffix := rest, ""
	if idx := strings.Index(rest, "\n\n"); idx >= 0 {
		jsonPart = rest[:idx]
		suffix = rest[idx:]
	}
	m, err := decodeJSONUseNumber(jsonPart)
	if err != nil || m == nil {
		return input, false, fmt.Errorf("parse trigger event input JSON: %v", err)
	}
	changed := false
	rawCode, hasCode := m["resourceCode"]
	code := ""
	if hasCode {
		s, ok := rawCode.(string)
		if !ok {
			return input, false, fmt.Errorf("event resourceCode is not a string")
		}
		code = strings.ToLower(strings.TrimSpace(s))
		if code != s {
			m["resourceCode"] = code
			changed = true
		}
	}
	rawID, hasID := m["resourceId"]
	if !hasID {
		if !changed {
			return input, false, nil
		}
		b, err := json.Marshal(m)
		if err != nil {
			return input, false, err
		}
		return eventPrefix + string(b) + suffix, true, nil
	}
	id, ok := jsonUint(rawID)
	if !ok {
		return input, false, fmt.Errorf("event resourceId is non-numeric: %v", rawID)
	}
	changed = true
	if id == 0 {
		delete(m, "resourceId")
		if !hasCode {
			m["resourceCode"] = ""
		}
	} else {
		typ, ok := legacyResourceTypeOf(m["resourceType"])
		if !ok {
			return input, false, fmt.Errorf("event resourceId=%d has no resolvable resourceType", id)
		}
		if !allowLookup {
			return input, false, fmt.Errorf("event still has legacy resourceId=%d and legacy tables were dropped", id)
		}
		resolved, ok := lookupLegacyCode(tx, typ, id)
		if !ok {
			return input, false, fmt.Errorf("event resource type=%d id=%d not found", typ, id)
		}
		low := strings.ToLower(resolved)
		if code != "" && code != low {
			return input, false, fmt.Errorf("event resourceId=%d resolves to %s, conflicts with resourceCode=%s", id, low, code)
		}
		delete(m, "resourceId")
		m["resourceCode"] = low
	}
	b, err := json.Marshal(m)
	if err != nil {
		return input, false, err
	}
	return eventPrefix + string(b) + suffix, true, nil
}

func rewriteRunExtraApprovedActions(raw string, tx *gorm.DB, allowLookup bool) (string, bool, error) {
	m, err := decodeJSONUseNumber(raw)
	if err != nil || m == nil {
		return raw, false, nil
	}
	rawActions, has := m["approvedActions"]
	if !has {
		return raw, false, nil
	}
	actions, ok := rawActions.(map[string]any)
	if !ok {
		return raw, false, fmt.Errorf("run extra approvedActions is not an object")
	}
	changed := false
	for toolName, rawParams := range actions {
		paramsStr, ok := rawParams.(string)
		if !ok {
			continue
		}
		pm, err := decodeJSONUseNumber(paramsStr)
		if err != nil || pm == nil {
			return raw, false, fmt.Errorf("approvedActions[%s] params invalid: %v", toolName, err)
		}
		var c bool
		if allowLookup {
			var unresolved []string
			c, unresolved, err = rewriteProposalParams(tx, pm)
			if err == nil && len(unresolved) > 0 {
				return raw, false, fmt.Errorf("approvedActions[%s] has unresolved legacy params: %s", toolName, strings.Join(unresolved, ", "))
			}
		} else {
			c, err = normalizeProposalParamsLowercase(pm, true)
		}
		if err != nil {
			return raw, false, fmt.Errorf("approvedActions[%s]: %w", toolName, err)
		}
		if !c {
			continue
		}
		b, err := json.Marshal(pm)
		if err != nil {
			return raw, false, err
		}
		actions[toolName] = string(b)
		changed = true
	}
	if !changed {
		return raw, false, nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return raw, false, err
	}
	return string(b), true, nil
}

func lookupLegacyCodeByTable(tx *gorm.DB, table string, id uint64) (string, bool) {
	if !tx.Migrator().HasTable(table) {
		return "", false
	}
	var codes []string
	if err := tx.Table(table).Where("id = ?", id).Limit(1).Pluck("code", &codes).Error; err != nil || len(codes) == 0 {
		return "", false
	}
	return codes[0], codes[0] != ""
}

// migrateResourcePermissions 步骤 5：写入统一资源权限码与属性管理菜单，并按旧权限码映射补授角色。
//
// 资源维护入口保持在「资源-资源树」各类型页签（tag-trees 菜单），不新增资源管理菜单：
//   - 8 类 resource:<key>:save/del 按钮经 migrationx.EnsureResourceTypePermissions 创建，
//     优先挂类型分组节点、分组缺失时回落「我的资源」（/my-resource），再缺失挂根节点；
//   - 属性定义管理作为新能力，在「资源」目录（/tag）下新增 /resource-attr 菜单（缺失时回落根节点）。
func migrateResourcePermissions(tx *gorm.DB) error {
	if !tx.Migrator().HasTable("t_sys_resource") {
		return nil
	}
	// 幂等哨兵：resource:attr:base 与本步骤同批创建。
	// 存在性判定必须含软删行（与 InsertResource 同口径）：管理员删掉该按钮后重放迁移，
	// 按未删除判不存在会重新分配 id 再插一套重复菜单与按钮
	var exists int64
	if err := tx.Table("t_sys_resource").Where("code = ?", "resource:attr:base").Count(&exists).Error; err != nil {
		return err
	}
	if exists > 0 {
		return nil
	}
	var maxId int64
	if err := tx.Raw("SELECT COALESCE(MAX(id), 0) FROM t_sys_resource").Scan(&maxId).Error; err != nil {
		return err
	}
	nextId := func() int64 { maxId++; return maxId }

	// 属性定义管理菜单（type=1）：与资源树/团队同级挂「资源」目录（/tag），缺失时挂根节点
	attrMenuId := nextId()
	attrPid := int64(0)
	attrMenuPath := "ResMgmtAttr/"
	if attrParent, ok := findPermMenu(tx, "/tag"); ok {
		attrPid = attrParent.Id
		attrMenuPath = appendPathSlash(attrParent.UiPath) + "resAttr1/"
	}
	if err := migrationx.InsertResource(tx, migrationx.Resource(attrMenuId, attrPid, attrMenuPath, 1, "menu.resourceAttrManage", "/resource-attr", 30000001,
		`{"component":"ops/resource/attr/ResourceAttrManage","icon":"Setting","isKeepAlive":true,"routeName":"ResourceAttrManage"}`)); err != nil {
		return err
	}
	// 类型清单从 consts 中心元数据派生（只取可观测/可匹配的资源主体），新增类型自动纳入种子，
	// 不再与 consts.go 各维护一份（漏登记会让新类型权限按钮缺失）
	keys := make([]string, 0, len(consts.ResourceTypeMetas()))
	for _, meta := range consts.ResourceTypeMetas() {
		if meta.Subject && meta.Key != "" {
			keys = append(keys, meta.Key)
		}
	}
	// save/del 按钮与后续新增资源类型走同一条路径：优先挂类型分组节点（缺失回落「我的资源」）
	buttons := make([]permButton, 0, len(keys)*2+3)
	for _, key := range keys {
		saveId, delId, err := migrationx.EnsureResourceTypePermissions(tx, key)
		if err != nil {
			return err
		}
		buttons = append(buttons,
			permButton{id: saveId, code: consts.ResourceTypePermCode(key, "save")},
			permButton{id: delId, code: consts.ResourceTypePermCode(key, "del")},
		)
	}
	// EnsureResourceTypePermissions 内部按 MAX(id)+1 取号：重新读取当前最大 id 再分配属性按钮
	if err := tx.Raw("SELECT COALESCE(MAX(id), 0) FROM t_sys_resource").Scan(&maxId).Error; err != nil {
		return err
	}
	attrButtons, err := insertAttrPermButtons(tx, nextId, attrMenuId, attrMenuPath)
	if err != nil {
		return err
	}
	buttons = append(buttons, attrButtons...)
	return grantResourcePermissions(tx, buttons, attrMenuId)
}

// permMenuLoc 权限迁移中定位到的菜单节点
type permMenuLoc struct {
	Id     int64  `gorm:"column:id"`
	UiPath string `gorm:"column:ui_path"`
}

type permButton struct {
	id   int64
	code string
}

// oldResourceSavePerms / oldResourceDelPerms 旧权限码 → 新权限码映射：仅按角色实际拥有的旧码
// 一一映射补授，仅有菜单/查看权限的角色不自动获得写权限
var (
	oldResourceSavePerms = map[string][]string{
		"machine": {"machine:update"}, "db": {"db:save", "db:instance:save"}, "redis": {"redis:save"},
		"mongo": {"mongo:save"}, "es": {"es:instance:save"}, "container": {"container:save"},
		"kafka": {"mq:kafka:save"}, "milvus": {"milvus:save"},
	}
	oldResourceDelPerms = map[string][]string{
		"machine": {"machine:del"}, "db": {"db:del", "db:instance:del"}, "redis": {"redis:del"},
		"mongo": {"mongo:del"}, "es": {"es:instance:del"}, "container": {"container:del"},
		"kafka": {"mq:kafka:del"}, "milvus": {"milvus:del"},
	}
)

// appendPathSlash 为 ui_path 补齐尾斜杠（空串保持为空）
func appendPathSlash(p string) string {
	if p != "" && !strings.HasSuffix(p, "/") {
		return p + "/"
	}
	return p
}

// findPermMenu 按 code 取未删除菜单的 id 与 ui_path（不存在或读取失败返回 ok=false）
func findPermMenu(tx *gorm.DB, code string) (permMenuLoc, bool) {
	var rows []permMenuLoc
	if err := tx.Table("t_sys_resource").Select("id, ui_path").Where("code = ? AND is_deleted = 0", code).Limit(1).Scan(&rows).Error; err != nil || len(rows) == 0 {
		return permMenuLoc{}, false
	}
	return rows[0], true
}

// insertAttrPermButtons 写入属性定义管理页按钮：resource:attr:base 为页面/接口查看权限码，save/del 为写权限
func insertAttrPermButtons(tx *gorm.DB, nextId func() int64, attrMenuId int64, attrMenuPath string) ([]permButton, error) {
	buttons := make([]permButton, 0, 3)
	for _, action := range []string{"base", "save", "del"} {
		code := "resource:attr:" + action
		id := nextId()
		if err := migrationx.InsertResource(tx, migrationx.Resource(id, attrMenuId, attrMenuPath+code+"/", 2,
			"menu.resource.attr."+action, code, 0, "null")); err != nil {
			return nil, err
		}
		buttons = append(buttons, permButton{id: id, code: code})
	}
	return buttons, nil
}

// grantResourcePermissions 授予属性管理菜单与按钮，并按旧资源权限码为存量角色补授
func grantResourcePermissions(tx *gorm.DB, buttons []permButton, attrMenuId int64) error {
	// 属性管理菜单：授予 COMMON 角色，并按「资源」目录/资源树/我的资源/资源基础权限为存量角色补授
	if err := grantToLegacyRoles(tx, attrMenuId, []string{"/tag", "tag-trees", "/my-resource", "resource:base"}); err != nil {
		return err
	}
	// 属性定义查看权限码：随属性管理菜单授予（COMMON + 已拥有该菜单的角色）
	var attrBaseId int64
	for _, b := range buttons {
		if b.code == "resource:attr:base" {
			attrBaseId = b.id
		}
	}
	if err := migrationx.GrantRoleResource(tx, 1, attrBaseId); err != nil {
		return err
	}
	if err := migrationx.GrantResourceToParentRoles(tx, attrMenuId, attrBaseId); err != nil {
		return err
	}
	// 收集拥有任意旧资源写权限码的角色：用于授予属性定义写权限（能维护资源的管理员同样可维护属性定义）
	writerRoleIds, err := permWriterRoleIds(tx)
	if err != nil {
		return err
	}
	for _, b := range buttons {
		parts := strings.Split(b.code, ":")
		if len(parts) != 3 || parts[0] != "resource" || parts[1] == "attr" {
			continue
		}
		key, action := parts[1], parts[2]
		switch action {
		case "save":
			if err := grantRolesByLegacyCodes(tx, oldResourceSavePerms[key], b.id); err != nil {
				return err
			}
		case "del":
			if err := grantRolesByLegacyCodes(tx, oldResourceDelPerms[key], b.id); err != nil {
				return err
			}
		}
	}
	// 属性定义写权限：授予拥有任意旧资源写权限码的角色
	for _, b := range buttons {
		if b.code != "resource:attr:save" && b.code != "resource:attr:del" {
			continue
		}
		for _, roleId := range writerRoleIds {
			if err := migrationx.GrantRoleResource(tx, roleId, b.id); err != nil {
				return err
			}
		}
	}
	return nil
}

// grantToLegacyRoles 授予 COMMON 角色，并按旧菜单/入口权限码为存量角色补授
func grantToLegacyRoles(tx *gorm.DB, resourceId int64, legacyCodes []string) error {
	if err := migrationx.GrantRoleResource(tx, 1, resourceId); err != nil {
		return err
	}
	var roleIds []int64
	if err := tx.Table("t_sys_role_resource rr").
		Joins("JOIN t_sys_resource r ON r.id = rr.resource_id").
		Where("rr.is_deleted = 0 AND r.is_deleted = 0 AND r.code IN ?", legacyCodes).
		Distinct().Pluck("rr.role_id", &roleIds).Error; err != nil {
		return err
	}
	for _, roleId := range roleIds {
		if roleId == 1 {
			continue
		}
		if err := migrationx.GrantRoleResource(tx, roleId, resourceId); err != nil {
			return err
		}
	}
	return nil
}

// permWriterRoleIds 返回拥有任意旧资源写权限码的角色 id
func permWriterRoleIds(tx *gorm.DB) ([]int64, error) {
	allOldWrite := make([]string, 0, 18)
	for _, codes := range oldResourceSavePerms {
		allOldWrite = append(allOldWrite, codes...)
	}
	for _, codes := range oldResourceDelPerms {
		allOldWrite = append(allOldWrite, codes...)
	}
	var writerRoleIds []int64
	if err := tx.Table("t_sys_role_resource rr").
		Joins("JOIN t_sys_resource r ON r.id = rr.resource_id").
		Where("r.code IN ? AND rr.is_deleted = 0 AND r.is_deleted = 0", allOldWrite).
		Distinct().Pluck("rr.role_id", &writerRoleIds).Error; err != nil {
		return nil, err
	}
	return writerRoleIds, nil
}

// grantRolesByLegacyCodes 把新权限码授予持有任一旧权限码的角色
func grantRolesByLegacyCodes(tx *gorm.DB, oldCodes []string, newId int64) error {
	if len(oldCodes) == 0 {
		return nil
	}
	var roleIds []int64
	if err := tx.Table("t_sys_role_resource rr").
		Joins("JOIN t_sys_resource r ON r.id = rr.resource_id").
		Where("r.code IN ? AND rr.is_deleted = 0 AND r.is_deleted = 0", oldCodes).
		Distinct().Pluck("rr.role_id", &roleIds).Error; err != nil {
		return err
	}
	for _, roleId := range roleIds {
		if err := migrationx.GrantRoleResource(tx, roleId, newId); err != nil {
			return err
		}
	}
	return nil
}

// migrateDropLegacy 步骤 6：删表前校验 code 集合与关键字段一致、引用表无悬挂、索引存在，通过后删旧表
func migrateDropLegacy(tx *gorm.DB) error {
	// 删表前导出 (type, 旧id, code) 映射 CSV（仅外部换码参考；失败不阻断迁移）
	if err := exportLegacyIdCodeMap(tx); err != nil {
		logx.Warnf("v1.13.0 migration: export legacy id->code map failed (non-blocking): %v", err)
	}
	// 校验每类旧表与 t_resource code 集合一致（含软删）
	for typ, table := range legacyTableByType {
		if !tx.Migrator().HasTable(table) {
			continue
		}
		var oldCodes []string
		if err := tx.Table(table).Pluck("code", &oldCodes).Error; err != nil {
			return err
		}
		var newCodes []string
		if err := tx.Table("t_resource").Where("type = ?", typ).Pluck("code", &newCodes).Error; err != nil {
			return err
		}
		if len(oldCodes) != len(newCodes) {
			return fmt.Errorf("resource count mismatch for type=%d: legacy=%d new=%d, refuse to drop tables", typ, len(oldCodes), len(newCodes))
		}
		oldSet := map[string]bool{}
		for _, c := range oldCodes {
			oldSet[c] = true
		}
		for _, c := range newCodes {
			if !oldSet[c] {
				return fmt.Errorf("resource code %q missing in legacy table %s, refuse to drop tables", c, table)
			}
		}
	}
	// 关键引用表悬挂校验（fail-closed：任一命中即拒绝删旧表）。旧 id 列此时已被回填步
	// 删除，校验只能基于新 code 列与其指向的 t_resource/t_db 行
	type refCheck struct {
		table  string // 前置存在性检查：表不存在（已删/未建）则跳过
		column string // 前置存在性检查：列不存在则跳过
		desc   string
		sql    string
	}
	for _, c := range []refCheck{
		{
			table: "t_db", column: "instance_code", desc: "t_db.instance_code 未指向 db 实例资源",
			// 只判非空 code 悬空：历史孤儿库行（旧 instance_id=0）回填后仍为空串，
			// 与回填步的悬挂校验同口径（非零引用必须回填上），不新增拦截面
			sql: "SELECT COUNT(*) FROM t_db WHERE instance_code <> '' AND instance_code NOT IN (SELECT code FROM t_resource WHERE type = 2)",
		},
		{
			table: "t_label_binding", column: "target_code", desc: "t_label_binding 存在 resource 目标但 code 为空",
			sql: "SELECT COUNT(*) FROM t_label_binding WHERE target_type = 'resource' AND (target_code IS NULL OR target_code = '')",
		},
	} {
		if !tx.Migrator().HasTable(c.table) || !columnExists(tx, c.table, c.column) {
			continue
		}
		var n int64
		if err := tx.Raw(c.sql).Scan(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return fmt.Errorf("%s: %d rows, refuse to drop legacy tables", c.desc, n)
		}
	}
	// 索引存在性校验（删列已提交但索引未建）
	if tx.Migrator().HasTable("t_label_binding") && !tx.Migrator().HasIndex("t_label_binding", "idx_lb_unique_code") {
		return fmt.Errorf("t_label_binding missing idx_lb_unique_code, refuse to drop tables")
	}
	// 删除旧表与 mark 表
	for _, table := range legacyTableByType {
		if tx.Migrator().HasTable(table) {
			if err := tx.Migrator().DropTable(table); err != nil {
				return err
			}
		}
	}
	if tx.Migrator().HasTable("t_resource_migrate_mark") {
		if err := tx.Migrator().DropTable("t_resource_migrate_mark"); err != nil {
			return err
		}
	}
	return nil
}

// migrateAlertEventDeletePerm 补登「删除告警事件」权限点（alert:event:del）。
//
// 告警接口在权限声明生效后，事件删除必须有对应的可授予资源，否则非超管角色永远拿不到该码——
// 表现为升级后按钮凭空消失。补授范围只取「已拥有事件处置权 alert:event:ack」的角色：
// 它们本来就能通过事件删除接口删除事件，因此这样收敛不改变任何存量账号的实际能力，只是把权限变成可配置。
func migrateAlertEventDeletePerm(tx *gorm.DB) error {
	if !tx.Migrator().HasTable("t_sys_resource") {
		return nil
	}
	const (
		eventMenuId int64 = 1730000004 // 告警事件菜单
		ackResId    int64 = 1730000021 // alert:event:ack
		delResId    int64 = 1730000022 // alert:event:del（本步骤新增）
	)
	if err := migrationx.InsertResource(tx, migrationx.Resource(delResId, eventMenuId, "Alert001/Alrt0003/Evt00003/", 2, "menu.alertEventDelete", "alert:event:del", 30000000, "")); err != nil {
		return err
	}
	var roleIds []int64
	if err := tx.Table("t_sys_role_resource").
		Where("resource_id = ? AND is_deleted = 0", ackResId).
		Pluck("role_id", &roleIds).Error; err != nil {
		return err
	}
	for _, roleId := range roleIds {
		if err := migrationx.GrantRoleResource(tx, roleId, delResId); err != nil {
			return err
		}
	}
	return nil
}

// legacyPermissionCodes 统一资源建模后已无任何强制点、且前端/cli 也不再用作入口码的旧权限码。
//
// 成因：资源（机器/数据库/Redis/Mongo/ES/容器/Kafka/Milvus 实例）的增删改入口从各模块页面迁到
// 统一资源列表后，强制点改读 manifest 里的 resource:<key>:save / resource:<key>:del（见
// consts.ResourceTypeMetas 与 resource/application 的 permissionByCode）。这些旧码既不被路由声明，
// 也不被 handler 内的 requirePerm 引用，留在授权树里会让管理员勾了以为生效。
//
// 不含分组节点（machine / db / mongo / milvus / res:mq / es:base / redis:base / machine:base /
// db:instance / mongo:manage:base / redis:manage / mq:base / res:es / res:mq:kafka）：它们是授权树里
// 若干按钮的父节点，删了会让子节点在树里失去挂载点（ToTrees 按 pid 组树）。
//
// 不含仍在入口档使用的 flow:base，以及仍在路由上强制使用的 account:changeStatus / role:update /
// resource:update / milvus:data:save / milvus:data:del。
var legacyPermissionCodes = []string{
	"authcert",
	"container:save", "container:del",
	"db:del", "db:instance:save", "db:instance:del", "db:sync", "db:transfer", "db:transfer:files",
	"es:instance:save", "es:instance:del",
	"machine:add", "machine:del", "machine:addFile",
	"milvus:save", "milvus:del",
	"mongo:save", "mongo:del",
	"mq:kafka:save", "mq:kafka:del",
	"redis:save", "redis:del",
	"test",
}

// migrateDropLegacyPermissionCodes 删除上述遗留权限点及其角色授权关系。
//
// 先删 t_sys_role_resource 再软删 t_sys_resource：反过来会留下悬挂授权行，「按角色反查资源」
// 取到不存在的 id，界面渲染成空白勾选项。整步幂等：无匹配行时直接返回。
func migrateDropLegacyPermissionCodes(tx *gorm.DB) error {
	if !tx.Migrator().HasTable("t_sys_resource") || !tx.Migrator().HasTable("t_sys_role_resource") {
		return nil
	}
	var ids []int64
	if err := tx.Table("t_sys_resource").Where("code IN ? AND is_deleted = 0", legacyPermissionCodes).Pluck("id", &ids).Error; err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	if err := tx.Exec("DELETE FROM t_sys_role_resource WHERE resource_id IN ?", ids).Error; err != nil {
		return err
	}
	return tx.Table("t_sys_resource").Where("id IN ?", ids).UpdateColumns(map[string]any{
		"is_deleted": 1, "delete_time": time.Now(),
	}).Error
}

// 旧 id → code 映射 CSV：仅供外部调用方（API 调用方、webhook 部署方、脚本）一次性换码参考。
//
// 运行时不得读取该文件：统一资源模型对外只有 code，旧数字 id 不再有任何业务含义。
const (
	// legacyIdCodeMapFile 导出文件名
	legacyIdCodeMapFile = "v1.13.0-resource-id-code-map.csv"
	// legacyIdCodeMapDirEnv 导出目录覆盖环境变量（默认 ./log，与日志目录同口径）
	legacyIdCodeMapDirEnv = "MAYFLY_MIGRATION_MAP_DIR"
)

// legacyTypeKeys 类型数值 → 类型 key（迁移内私有，避免依赖业务常量包）
var legacyTypeKeys = map[int8]string{
	1: "machine", 2: "db", 3: "redis", 4: "mongo",
	6: "es", 7: "container", 8: "kafka", 9: "milvus",
}

// exportLegacyIdCodeMap 在删旧表前把 (type, 旧 id, code, 是否软删) 导出为 CSV。
//
// 幂等：旧表已全部删除（重跑/新装）时直接跳过，不覆盖已有文件。
// 失败不阻断迁移：映射只是外部换码参考，权威数据在 t_resource；失败时打警告并继续，
// 由升级说明提示运维从备份自行比对。
func exportLegacyIdCodeMap(tx *gorm.DB) (retErr error) {
	types := make([]int8, 0, len(legacyTableByType))
	for typ := range legacyTableByType {
		types = append(types, typ)
	}
	sort.Slice(types, func(i, j int) bool { return types[i] < types[j] })

	hasAny := false
	for _, typ := range types {
		if tx.Migrator().HasTable(legacyTableByType[typ]) {
			hasAny = true
			break
		}
	}
	if !hasAny {
		return nil
	}

	dir := os.Getenv(legacyIdCodeMapDirEnv)
	if dir == "" {
		// 单测/集成测试未显式指定目录时不落文件，避免在包目录里留下垃圾产物；
		// 导出本身由 v1_13_csv_test.go 显式设置环境变量后覆盖
		if flag.Lookup("test.v") != nil {
			return nil
		}
		dir = "./log"
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create map dir %s: %w", dir, err)
	}
	path := filepath.Join(dir, legacyIdCodeMapFile)
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("create map file %s: %w", path, err)
	}
	defer func() {
		if cerr := f.Close(); cerr != nil && retErr == nil {
			retErr = fmt.Errorf("close map file %s: %w", path, cerr)
		}
	}()

	w := csv.NewWriter(f)
	if err := w.Write([]string{"type", "type_key", "old_id", "code", "is_deleted"}); err != nil {
		return err
	}
	total := 0
	for _, typ := range types {
		table := legacyTableByType[typ]
		if !tx.Migrator().HasTable(table) {
			continue
		}
		var rows []struct {
			Id        uint64 `gorm:"column:id"`
			Code      string `gorm:"column:code"`
			IsDeleted int8   `gorm:"column:is_deleted"`
		}
		if err := tx.Table(table).Select("id, code, is_deleted").Order("id ASC").Find(&rows).Error; err != nil {
			return fmt.Errorf("read %s: %w", table, err)
		}
		for _, r := range rows {
			record := []string{
				strconv.Itoa(int(typ)),
				legacyTypeKeys[typ],
				strconv.FormatUint(r.Id, 10),
				r.Code,
				strconv.Itoa(int(r.IsDeleted)),
			}
			if err := w.Write(record); err != nil {
				return err
			}
			total++
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return err
	}
	abs, aerr := filepath.Abs(path)
	if aerr != nil {
		abs = path
	}
	logx.Infof("v1.13.0 migration: exported %d legacy id->code rows to %s", total, abs)
	return nil
}

// v1.13.0 统一资源建模后「角色分配权限」歧义收口。
//
// 背景：资源实例的增删改入口迁到统一资源列表（my-resource）后，旧「资源树(tagTree)」下仍残留一批
// 与 my-resource 同名的类型分组码（machine / db:instance / mongo:manage:base / res:es / res:mq /
// res:mq:kafka / milvus / redis:manage / 裸 db），既不被后端强制、也不被前端入口引用，管理员在授权树
// 里会看到两三个「机器」「数据库」却不知勾哪个生效；同时 v1.13 删掉了若干父菜单（机器列表 / 各数据操作菜单），
// 把子权限按钮留成了孤儿（父节点不在树里 → ToTrees 不渲染 → 非 admin 永远授不到 → 功能静默坏）。
//
// 本步骤统一收口为「每类资源只在 my-resource 下有一处授权入口」：
//   - 孤儿按钮重挂到对应类型的 my-resource 节点下；
//   - 仍被强制的旧子码（machine:update / db:save）一并迁入 my-resource 类型节点；
//   - 删除确认无强制 / 无入口引用的旧分组码及其角色授权；
//   - 把裸英文 / 硬编码中文 / 与码同名的按钮名改为 i18n key（见 i18n/{zh-cn,en}/menu.ts）；
//   - 兜底清理父节点已不存在的孤儿资源行及其角色授权（授权树不渲染的死数据）。
//
// 幂等：重挂用「当前父不同才更新」；改名用精确 name 匹配；删码只作用于仍存活的行。
// 失败关闭：待重挂节点的父锚点缺失、待删死分组下仍有存活子节点时返回错误中止迁移，
// 不把节点误挂根节点、也不让子权限变成孤儿；待重挂的子节点本身不存在时跳过（历史库可能没有该按钮）。
func migrateConsolidateResourcePermissions(tx *gorm.DB) error {
	if !tx.Migrator().HasTable("t_sys_resource") {
		return nil
	}
	// ---------- 1. 重挂孤儿 / 迁移仍被强制的旧子码 ----------
	if err := consolidateReparentPermissions(tx); err != nil {
		return err
	}
	// ---------- 2. mongo 码归一：my-resource 节点 code mongo -> mongo:base ----------
	if err := consolidateMongoPermissionCode(tx); err != nil {
		return err
	}
	// ---------- 3. 改名：裸英文 / 硬编码中文 / 与码同名 -> i18n key ----------
	if err := consolidateRenamePermissions(tx); err != nil {
		return err
	}
	// ---------- 4. 删除确认无强制 / 无入口引用的旧分组码 ----------
	if err := consolidateDeleteDeadGroups(tx); err != nil {
		return err
	}
	// ---------- 5. 清理孤儿资源（父节点已被删 / 不存在，且非根节点） ----------
	return consolidateDeleteOrphanResources(tx)
}

type permResourceNode struct {
	Id     int64  `gorm:"column:id"`
	Pid    int64  `gorm:"column:pid"`
	UiPath string `gorm:"column:ui_path"`
	Name   string `gorm:"column:name"`
	Code   string `gorm:"column:code"`
	Weight int    `gorm:"column:weight"`
}

// findLivePermResource 按 code 取未删除资源行（多条时按 id 最小保证确定性）；不存在返回 ok=false
func findLivePermResource(tx *gorm.DB, code string) (permResourceNode, bool, error) {
	var rows []permResourceNode
	if err := tx.Table("t_sys_resource").Select("id, pid, ui_path, name, code, weight").
		Where("code = ? AND is_deleted = 0", code).Order("id ASC").Limit(1).Scan(&rows).Error; err != nil {
		return permResourceNode{}, false, err
	}
	if len(rows) == 0 {
		return permResourceNode{}, false, nil
	}
	return rows[0], true, nil
}

// updatePermResourceNode 更新资源行并统一写入修改人与修改时间
func updatePermResourceNode(tx *gorm.DB, id int64, cols map[string]any) error {
	cols["update_time"] = time.Now()
	cols["modifier_id"] = 1
	cols["modifier"] = "admin"
	return tx.Table("t_sys_resource").Where("id = ?", id).UpdateColumns(cols).Error
}

// consolidateReparentPermissions 重挂孤儿 / 迁移仍被强制的旧子码。
// code -> 期望父 code。子节点不存在时跳过（历史库可能没有该按钮）；
// 父锚点缺失时报错中止（不误挂根节点，避免制造新孤儿）。
// 声明顺序即处理顺序：父级（machine:task / machine:probe）先落到 machine:base，
// 其子按钮随后解析父节点时父已存活。
func consolidateReparentPermissions(tx *gorm.DB) error {
	reparent := []struct{ code, parentCode string }{
		{"machine:task", "machine:base"},
		{"machine:task:run", "machine:task"},
		{"machine:task:del", "machine:task"},
		{"machine:probe", "machine:base"},
		{"machine:probe:save", "machine:probe"},
		{"machine:probe:del", "machine:probe"},
		{"machine:probe:run", "machine:probe"},
		{"machine:service:view", "machine:base"},
		{"machine:service:manage", "machine:base"},
		{"machine:update", "machine:base"},
		{"db:exec", "db:base"},
		{"db:save", "db:base"},
		{"redis:data", "redis:base"},
	}
	for _, rp := range reparent {
		node, ok, err := findLivePermResource(tx, rp.code)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		parent, ok, err := findLivePermResource(tx, rp.parentCode)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("consolidate perms: parent %q not found for %q", rp.parentCode, rp.code)
		}
		if node.Pid == parent.Id {
			continue // 已在目标父下
		}
		newPath := appendPathSlash(parent.UiPath) + rp.code + "/"
		if err := updatePermResourceNode(tx, node.Id, map[string]any{
			"pid": parent.Id, "ui_path": newPath,
		}); err != nil {
			return err
		}
	}
	return nil
}

// consolidateMongoPermissionCode 把 my-resource 节点的 code 从 mongo 归一为 mongo:base。
// FE 入口与 entryOnly 均用 mongo:base，但 my-resource 下节点码却是 mongo，导致 mongo:base 只能挂在
// 已删父菜单上成为孤儿。先把它上面的角色授权转移到 my-resource 节点，再删孤儿并重命名节点。
func consolidateMongoPermissionCode(tx *gorm.DB) error {
	mongoNode, hasMongo, err := findLivePermResource(tx, "mongo")
	if err != nil {
		return err
	}
	if !hasMongo {
		return nil
	}
	var orphanIds []int64
	if err := tx.Table("t_sys_resource").Where("code = ? AND is_deleted = 0 AND id <> ?", "mongo:base", mongoNode.Id).
		Pluck("id", &orphanIds).Error; err != nil {
		return err
	}
	if len(orphanIds) > 0 && tx.Migrator().HasTable("t_sys_role_resource") {
		// 旧 mongo:base 上已授给自定义角色的访问权限必须迁到新节点，否则升级后非 admin 丢 MongoDB 入口
		var roleIds []int64
		if err := tx.Table("t_sys_role_resource").Where("resource_id IN ? AND is_deleted = 0", orphanIds).
			Pluck("role_id", &roleIds).Error; err != nil {
			return err
		}
		for _, roleId := range roleIds {
			if err := migrationx.GrantRoleResource(tx, roleId, mongoNode.Id); err != nil {
				return err
			}
		}
	}
	// 旧锚点下若还有存活子节点（如 resource:mongo:save/del），先迁到归一后的节点，
	// 否则它们会随旧锚点被删而在后续孤儿清理里一起消失
	var childRows []struct {
		Id   int64  `gorm:"column:id"`
		Code string `gorm:"column:code"`
	}
	if err := tx.Table("t_sys_resource").Select("id, code").Where("pid IN ? AND is_deleted = 0", orphanIds).Scan(&childRows).Error; err != nil {
		return err
	}
	for _, c := range childRows {
		if err := updatePermResourceNode(tx, c.Id, map[string]any{
			"pid": mongoNode.Id, "ui_path": appendPathSlash(mongoNode.UiPath) + c.Code + "/",
		}); err != nil {
			return err
		}
	}
	if err := deleteResourcesByIds(tx, orphanIds); err != nil {
		return err
	}
	return updatePermResourceNode(tx, mongoNode.Id, map[string]any{
		"code": "mongo:base", "name": "menu.mongo",
	})
}

// consolidateRenamePermissions 把裸英文 / 硬编码中文 / 与码同名的按钮名改为 i18n key。
// 仅当当前 name 精确等于旧值时才改，避免二次运行或人工改名后误伤。
func consolidateRenamePermissions(tx *gorm.DB) error {
	renames := []struct {
		code, oldName, newName string
	}{
		{"redis:base", "Redis", "menu.redis"},
		{"es:base", "Es", "menu.es"},
		{"mq:base", "MQ", "menu.mq"},
		{"milvus:base", "Milvus", "menu.milvus"},
		{"mq:kafka:base", "mq:kafka", "menu.mqKafka"},
		{"kafka:topic:create", "topic create", "menu.kafkaTopicCreate"},
		{"kafka:topic:delete", "topic delete", "menu.kafkaTopicDelete"},
		{"kafka:topic:produce", "topic produce", "menu.kafkaTopicProduce"},
		{"kafka:topic:consume", "topic consume", "menu.kafkaTopicConsume"},
		{"kafka:group:delete", "group delete", "menu.kafkaGroupDelete"},
		{"es:data:save", "es.dataSave", "menu.esDataSave"},
		{"es:data:del", "es.dataDel", "menu.esDataDel"},
		{"milvus:data:save", "milvus-数据保存", "menu.milvusDataSave"},
		{"milvus:data:del", "milvus-数据删除", "menu.milvusDataDel"},
		{"/ai", "AI", "menu.ai"},
	}
	for _, rn := range renames {
		node, ok, err := findLivePermResource(tx, rn.code)
		if err != nil {
			return err
		}
		if !ok || node.Name != rn.oldName {
			continue
		}
		if err := updatePermResourceNode(tx, node.Id, map[string]any{"name": rn.newName}); err != nil {
			return err
		}
	}
	return nil
}

// consolidateDeleteDeadGroups 删除确认无强制 / 无入口引用的旧分组码。
// 这些码经步骤 1 已迁走存活子节点（machine:update / db:save），此刻成为无子空壳；且经全仓核对：
// 后端无 RequiredPermission 引用、前端无 v-auth/perm 引用。删除它们消除授权树里的重名歧义。
// 删前校验：若分组下还挂着自定义/漏迁的存活子节点，直接失败关闭——软删父节点会让子权限成孤儿。
func consolidateDeleteDeadGroups(tx *gorm.DB) error {
	deadGroupCodes := []string{
		"machine",      // 旧 tagTree 机器分组壳（machine:update 已迁 machine:base）
		"db:instance",  // 旧 tagTree 数据库分组壳（db:save 已迁 db:base）
		"db",           // 裸 db（无任何强制 / 引用）
		"redis:manage", // 旧 redis 管理壳（写码已废弃）
		"mongo:manage:base",
		"res:es",
		"res:mq",
		"res:mq:kafka",
		"milvus",
		"machine-op", // 机器操作审计页已下线
	}
	var deadIds []int64
	if err := tx.Table("t_sys_resource").Where("code IN ? AND is_deleted = 0", deadGroupCodes).
		Pluck("id", &deadIds).Error; err != nil {
		return err
	}
	if err := ensureNoLiveChildren(tx, deadIds); err != nil {
		return err
	}
	return deleteResourcesByIds(tx, deadIds)
}

// consolidateDeleteOrphanResources 清理孤儿资源（父节点已被删 / 不存在，且非根节点）。
// 孤儿行在授权树里既不渲染也无法被授予（ToTrees 按存活 pid 组树），是彻底的死数据；
// 存量库里常见的是「手工新建了一套菜单后又删了父分组」留下的重复码残行（如重复的告警菜单）。
// 从根（pid=0）做可达性遍历：不可达的行含悬挂父引用、祖先链断裂与成环，连同角色授权一并软删。
func consolidateDeleteOrphanResources(tx *gorm.DB) error {
	var allRows []struct {
		Id  int64 `gorm:"column:id"`
		Pid int64 `gorm:"column:pid"`
	}
	if err := tx.Table("t_sys_resource").Select("id, pid").Where("is_deleted = 0").Scan(&allRows).Error; err != nil {
		return err
	}
	childrenOf := make(map[int64][]int64, len(allRows))
	for _, r := range allRows {
		childrenOf[r.Pid] = append(childrenOf[r.Pid], r.Id)
	}
	reachable := make(map[int64]bool, len(allRows))
	queue := append([]int64(nil), childrenOf[0]...)
	for i := 0; i < len(queue); i++ {
		id := queue[i]
		if reachable[id] {
			continue
		}
		reachable[id] = true
		queue = append(queue, childrenOf[id]...)
	}
	var orphanIds []int64
	for _, r := range allRows {
		if r.Pid != 0 && !reachable[r.Id] {
			orphanIds = append(orphanIds, r.Id)
		}
	}
	return deleteResourcesByIds(tx, orphanIds)
}

// ensureNoLiveChildren 确认待删分组下没有存活子节点（死分组之间互挂不算），
// 避免软删父节点后把自定义子权限变成 ToTrees 不渲染的孤儿。
func ensureNoLiveChildren(tx *gorm.DB, parentIds []int64) error {
	if len(parentIds) == 0 {
		return nil
	}
	deadSet := make(map[int64]bool, len(parentIds))
	for _, id := range parentIds {
		deadSet[id] = true
	}
	var children []struct {
		Id   int64  `gorm:"column:id"`
		Code string `gorm:"column:code"`
	}
	if err := tx.Table("t_sys_resource").Select("id, code").
		Where("pid IN ? AND is_deleted = 0", parentIds).Find(&children).Error; err != nil {
		return err
	}
	var live []string
	for _, ch := range children {
		if !deadSet[ch.Id] {
			live = append(live, ch.Code)
		}
	}
	if len(live) > 0 {
		sort.Strings(live)
		return fmt.Errorf("consolidate perms: refuse to delete group resources with live children: %s", strings.Join(live, ", "))
	}
	return nil
}

// deleteResourcesByIds 先删角色授权再软删资源，避免悬挂授权渲染成空白勾选项（与步骤 legacy 删除同口径）。
func deleteResourcesByIds(tx *gorm.DB, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	if tx.Migrator().HasTable("t_sys_role_resource") {
		if err := tx.Exec("DELETE FROM t_sys_role_resource WHERE resource_id IN ?", ids).Error; err != nil {
			return err
		}
	}
	return tx.Table("t_sys_resource").Where("id IN ?", ids).UpdateColumns(map[string]any{
		"is_deleted": 1, "delete_time": time.Now(),
	}).Error
}

// migrateRemoveDeadTeamTagSave 清理死权限码 team:tag:save。
//
// 背景：团队「标签授权」是团队详情里的内嵌动作，后端没有任何接口以 team:tag:save 作为强制点，
// 前端也没有任何按钮/入口引用它（标签树增删改走 tag:save / tag:del，团队成员与团队本身走
// team:member:save / team:save 等）。该码仅作为历史种子留在「团队」菜单下，管理员在授权树里
// 勾选它不会产生任何效果，只会造成「已授权却依然无权」的错觉。
//
// 幂等：只处理仍存活的 team:tag:save 行；先校验无存活子节点、删角色授权再软删资源
// （与 consolidate 同一口径），重跑时查不到存活行直接返回。
func migrateRemoveDeadTeamTagSave(tx *gorm.DB) error {
	if !tx.Migrator().HasTable("t_sys_resource") {
		return nil
	}
	var ids []int64
	if err := tx.Table("t_sys_resource").Where("code = ? AND is_deleted = 0", "team:tag:save").
		Pluck("id", &ids).Error; err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	if err := ensureNoLiveChildren(tx, ids); err != nil {
		return err
	}
	if tx.Migrator().HasTable("t_sys_role_resource") {
		if err := tx.Exec("DELETE FROM t_sys_role_resource WHERE resource_id IN ?", ids).Error; err != nil {
			return err
		}
	}
	return tx.Table("t_sys_resource").Where("id IN ?", ids).UpdateColumns(map[string]any{
		"is_deleted": 1, "delete_time": time.Now(),
	}).Error
}

const (
	// 新增的容器分组节点在「我的资源」下的排序值：落在 ES(1768730024) 与消息队列(1773365853) 之间，
	// 与资源类型清单的展示顺序保持一致
	containerGroupWeight = 1768730030
	// 资源保存/删除按钮排在所属分组子项最前（存量分组子项最小 weight 为 -1）
	groupPermSaveWeight = -3
	groupPermDelWeight  = -2
)

// migrateGroupResourcePermissions v1.13.0 统一资源权限按钮归组。
//
// 背景：v1.13 把 8 类统一资源的保存/删除权限 resource:<key>:save/del 平铺在「我的资源」菜单下，
// 与下方已有的类型分组节点（machine:base / db:base / ...）并列：授权树顶层多出 16 个按钮，
// 「我的资源」还得分不清「机器-保存」和「机器」分组的关系。分组节点本身就是该类型权限的天然归属，
// 按钮应挂在各自分组之下，与已有 operation 权限同处一棵子树。
//
// 本步骤：
//  1. 补齐容器分组节点 container:base（其余 7 类分组节点由历史种子提供，容器缺失）；
//  2. 把 16 个 resource:<key>:save/del 挂到各自类型分组节点下（Kafka → mq:kafka:base），权重置前；
//  3. 把仍挂在「资源树」菜单下、受 Docker 接口强制的 container 操作权限迁入容器分组并改名「容器-操作」，
//     避免授权树出现两个同名「容器」；
//  4. 修分组子项 ui_path：前缀不落在父路径下或同组重复会让「停用分组」按前缀级联误伤其它按钮；
//  5. 给原先只授了按钮的角色补授所属分组节点，保证角色权限详情树（按 pid 组树）仍能渲染该按钮。
//
// 幂等：按 code 查重、只在字段有差异时更新；角色授权走 GrantRoleResource 幂等复活/跳过。
// 容错：/my-resource 菜单缺失（已被人工删除）时整步跳过；某类型分组节点缺失时仅跳过该类型归组，
// 不把按钮挂到不存在的父节点上。
func migrateGroupResourcePermissions(tx *gorm.DB) error {
	if !tx.Migrator().HasTable("t_sys_resource") {
		return nil
	}
	// ---------- 1. 定位「我的资源」菜单，补齐容器分组节点 ----------
	myResource, ok, err := findLivePermResource(tx, "/my-resource")
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	containerAnchor, err := ensureContainerPermAnchor(tx, myResource, appendPathSlash(myResource.UiPath))
	if err != nil {
		return err
	}

	// ---------- 2. resource:<key>:save/del 归入各自类型分组 ----------
	// 记录被重挂的 (子节点, 分组节点) 以便第 5 步补授父节点
	anchors, moved, err := groupResourceSaveDelPerms(tx, containerAnchor)
	if err != nil {
		return err
	}

	// ---------- 3. 容器操作权限（code=container）迁入容器分组并改名 ----------
	moved, err = moveContainerOpPerm(tx, containerAnchor, moved)
	if err != nil {
		return err
	}

	// ---------- 4. 分组子项 ui_path 自愈 ----------
	// 存量数据里 es:data:save/del 共用同一路径、mongo:data:del 的路径前缀落在 es 分组下：
	// ui_path 按前缀级联启停（UpdateByUiPathLike），这类错位会让停用 ES 分组顺带停掉 mongo 按钮。
	// 统一重建为「父路径 + code + /」（code 全局唯一，不会撞车）。
	for _, anchor := range anchors {
		if err := normalizeGroupChildUiPaths(tx, anchor.Id, appendPathSlash(anchor.UiPath)); err != nil {
			return err
		}
	}

	// ---------- 5. 给已授按钮的角色补授分组节点 ----------
	// 角色权限详情树按 pid 组树：子节点已授而父节点未授时该按钮不渲染；授权树勾选子项本身也会
	// 自动半选保存父节点，这里把存量数据补齐到同一口径。
	return grantMovedChildrenAnchors(tx, moved)
}

type movedPermPair struct{ childId, anchorId int64 }

// ensureContainerPermAnchor 确保容器分组节点存在：其余 7 类分组节点由历史种子提供，容器缺失
func ensureContainerPermAnchor(tx *gorm.DB, myResource permResourceNode, myResourcePath string) (permResourceNode, error) {
	containerAnchorCode := migrationx.ResourceTypeGroupAnchorCode("container")
	containerAnchor, hasContainerAnchor, err := findLivePermResource(tx, containerAnchorCode)
	if err != nil {
		return permResourceNode{}, err
	}
	if hasContainerAnchor {
		return containerAnchor, nil
	}
	var maxId int64
	if err := tx.Raw("SELECT COALESCE(MAX(id), 0) FROM t_sys_resource").Scan(&maxId).Error; err != nil {
		return permResourceNode{}, err
	}
	if err := migrationx.InsertResource(tx, migrationx.Resource(maxId+1, myResource.Id,
		myResourcePath+containerAnchorCode+"/", 2, "menu.container", containerAnchorCode, containerGroupWeight, "null")); err != nil {
		return permResourceNode{}, err
	}
	containerAnchor, hasContainerAnchor, err = findLivePermResource(tx, containerAnchorCode)
	if err != nil {
		return permResourceNode{}, err
	}
	if !hasContainerAnchor {
		return permResourceNode{}, fmt.Errorf("group resource perms: anchor %q not created", containerAnchorCode)
	}
	return containerAnchor, nil
}

// groupResourceSaveDelPerms 把 resource:<key>:save/del 挂到各自类型分组节点下（Kafka → mq:kafka:base），
// 权重置前；返回需要做 ui_path 自愈的分组节点与被重挂的 (子节点, 分组节点) 对。
// 某类型分组节点缺失时仅跳过该类型归组，不把按钮挂到不存在的父节点上。
func groupResourceSaveDelPerms(tx *gorm.DB, containerAnchor permResourceNode) ([]permResourceNode, []movedPermPair, error) {
	anchors := make([]permResourceNode, 0, 9)
	seenAnchor := map[int64]bool{}
	trackAnchor := func(n permResourceNode) {
		if !seenAnchor[n.Id] {
			seenAnchor[n.Id] = true
			anchors = append(anchors, n)
		}
	}
	trackAnchor(containerAnchor)
	moved := make([]movedPermPair, 0, 18)
	for _, meta := range consts.ResourceTypeMetas() {
		if !meta.Subject || meta.Key == "" {
			continue
		}
		anchorCode := migrationx.ResourceTypeGroupAnchorCode(meta.Key)
		anchor, ok, err := findLivePermResource(tx, anchorCode)
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			continue
		}
		trackAnchor(anchor)
		anchorPath := appendPathSlash(anchor.UiPath)
		for _, action := range []string{"save", "del"} {
			code := consts.ResourceTypePermCode(meta.Key, action)
			weight := groupPermSaveWeight
			if action == "del" {
				weight = groupPermDelWeight
			}
			node, ok, err := findLivePermResource(tx, code)
			if err != nil {
				return nil, nil, err
			}
			if !ok {
				continue
			}
			moved = append(moved, movedPermPair{childId: node.Id, anchorId: anchor.Id})
			wantPath := anchorPath + code + "/"
			if node.Pid == anchor.Id && node.UiPath == wantPath && node.Weight == weight {
				continue
			}
			if err := updatePermResourceNode(tx, node.Id, map[string]any{
				"pid": anchor.Id, "ui_path": wantPath, "weight": weight,
			}); err != nil {
				return nil, nil, err
			}
		}
	}
	return anchors, moved, nil
}

// moveContainerOpPerm 把容器操作权限（code=container）迁入容器分组并改名「容器-操作」。
// 该节点挂在「资源树」菜单下且沿用菜单展示名「容器」，与新建的容器分组同名；
// 迁入分组并改名后，所有容器相关权限收敛在同一棵子树里。
func moveContainerOpPerm(tx *gorm.DB, containerAnchor permResourceNode, moved []movedPermPair) ([]movedPermPair, error) {
	op, ok, err := findLivePermResource(tx, "container")
	if err != nil {
		return nil, err
	}
	if !ok {
		return moved, nil
	}
	moved = append(moved, movedPermPair{childId: op.Id, anchorId: containerAnchor.Id})
	cols := map[string]any{}
	wantPath := appendPathSlash(containerAnchor.UiPath) + "container/"
	if op.Pid != containerAnchor.Id {
		cols["pid"] = containerAnchor.Id
	}
	if op.UiPath != wantPath {
		cols["ui_path"] = wantPath
	}
	if op.Name == "menu.container" {
		cols["name"] = "menu.containerOp"
	}
	if len(cols) > 0 {
		if err := updatePermResourceNode(tx, op.Id, cols); err != nil {
			return nil, err
		}
	}
	return moved, nil
}

// grantMovedChildrenAnchors 给已授按钮的角色补授所属分组节点
func grantMovedChildrenAnchors(tx *gorm.DB, moved []movedPermPair) error {
	if !tx.Migrator().HasTable("t_sys_role_resource") {
		return nil
	}
	seenPair := map[movedPermPair]bool{}
	for _, m := range moved {
		if seenPair[m] {
			continue
		}
		seenPair[m] = true
		var roleIds []int64
		if err := tx.Table("t_sys_role_resource").Where("resource_id = ? AND is_deleted = 0", m.childId).
			Pluck("role_id", &roleIds).Error; err != nil {
			return err
		}
		for _, roleId := range roleIds {
			if err := migrationx.GrantRoleResource(tx, roleId, m.anchorId); err != nil {
				return err
			}
		}
	}
	return nil
}

// normalizeGroupChildUiPaths 修正分组下直接子节点的 ui_path：前缀不落在父路径下、或同组重复的，
// 统一重建为「父路径 + code + /」。无法生成合法路径（code 为空）的子项保持原样。
func normalizeGroupChildUiPaths(tx *gorm.DB, parentId int64, parentPath string) error {
	type childRow struct {
		Id     int64  `gorm:"column:id"`
		Code   string `gorm:"column:code"`
		UiPath string `gorm:"column:ui_path"`
	}
	var children []childRow
	if err := tx.Table("t_sys_resource").Select("id, code, ui_path").
		Where("pid = ? AND is_deleted = 0", parentId).Scan(&children).Error; err != nil {
		return err
	}
	pathCount := make(map[string]int, len(children))
	for _, c := range children {
		pathCount[c.UiPath]++
	}
	for _, c := range children {
		if c.Code == "" {
			continue
		}
		badPrefix := !strings.HasPrefix(c.UiPath, parentPath)
		duplicated := pathCount[c.UiPath] > 1
		if !badPrefix && !duplicated {
			continue
		}
		want := parentPath + c.Code + "/"
		if c.UiPath == want {
			continue
		}
		if err := updatePermResourceNode(tx, c.Id, map[string]any{"ui_path": want}); err != nil {
			return err
		}
	}
	return nil
}

// configPageMenuCodes 原先按超管硬闸处理的配置页面：数据脱敏、授权策略。
//
// 两页现在与其它管理页同形：菜单 + 挂在菜单下的按钮权限码，后端路由声明强制码，默认不授予
// 任何非超管角色（由管理员在授权树里显式分配），超管照旧旁路所有码。
var configPageMenuCodes = []string{"db-mask", "access-policies"}

type configPageButton struct {
	id     int64
	code   string
	name   string
	weight int
	// uiPathSeg 父菜单 ui_path 下的 8 位路径段（与存量按钮的 ui_path 形态一致）
	uiPathSeg string
}

type configPagePerm struct {
	menuCode string
	buttons  []configPageButton
}

// 权限码与按钮一一对应：
//   - 查看档（xxx）供列表/种类/试算/诊断等只读接口；
//   - 保存档（xxx:save）供保存/启停；
//   - 删除档（xxx:del）供删除。
//
// 数据脱敏不复用 db:save：后者是数据库常规管理能力，带它不应顺带获得全局脱敏规则的改配置权。
var configPagePerms = []configPagePerm{
	{
		menuCode: "db-mask",
		buttons: []configPageButton{
			{id: 1789300001, code: "db:mask", name: "menu.dbMaskRuleBase", weight: 9999999, uiPathSeg: "MaskBase"},
			{id: 1789300002, code: "db:mask:save", name: "menu.dbMaskRuleSave", weight: 40000000, uiPathSeg: "MaskSave"},
			{id: 1789300003, code: "db:mask:del", name: "menu.dbMaskRuleDelete", weight: 40000001, uiPathSeg: "MaskDel0"},
		},
	},
	{
		menuCode: "access-policies",
		buttons: []configPageButton{
			{id: 1789300004, code: "access:policy", name: "menu.accessPolicyBase", weight: 9999999, uiPathSeg: "AclBase0"},
			{id: 1789300005, code: "access:policy:save", name: "menu.accessPolicySave", weight: 40000000, uiPathSeg: "AclSave0"},
			{id: 1789300006, code: "access:policy:del", name: "menu.accessPolicyDelete", weight: 40000001, uiPathSeg: "AclDel00"},
		},
	},
}

// migrateConfigPagePermissionCodes 把数据脱敏 / 授权策略纳入统一权限码模型。
//
// 背景：两页最初在后端 handler 里用 requireAdmin 硬闸（仅超管可访问），菜单靠 meta.adminOnly
// 从普通账号与授权树里隐藏。这违背整站统一的「菜单 + 按钮码」授权模型：授权树看不到入口，
// 无法把「脱敏配置」「策略配置」委托给任意角色。现统一为：
//  1. 去掉两条菜单 meta 上的 adminOnly 标记（历史版本用它隐藏菜单，此处收口清理）；
//  2. 幂等补齐 6 个按钮码（挂在各自菜单下 type=2）：db:mask / db:mask:save / db:mask:del、
//     access:policy / access:policy:save / access:policy:del；
//  3. 从 COMMON% 公共基线角色撤销这两页菜单及其按钮的授权，并剪掉因此变空的容器分组
//     （如 /dbms：v1.12 种子连同 db-mask 一起授给了 COMMON）——普通账号默认看不到这两页，
//     需要时由管理员在授权树显式授予。
//
// 幂等：meta 已无标记跳过；按钮按 code 查存活行跳过；COMMON 清理反复执行无副作用。
func migrateConfigPagePermissionCodes(tx *gorm.DB) error {
	if !tx.Migrator().HasTable("t_sys_resource") {
		return nil
	}
	var menus []configPageMenuRow
	if err := tx.Table("t_sys_resource").
		Select("id, pid, COALESCE(ui_path, '') AS ui_path, COALESCE(code, '') AS code, COALESCE(meta, '') AS meta").
		Where("type = ? AND is_deleted = 0 AND code IN ?", 1, configPageMenuCodes).
		Scan(&menus).Error; err != nil {
		return err
	}
	// 1. 去掉 adminOnly 标记（保留 meta 其它字段）
	if err := stripAdminOnlyMenuMeta(tx, menus); err != nil {
		return err
	}
	// 2. 幂等补齐按钮权限码（按 code 查存活行；已存在则跳过）
	buttonCodes := configPageButtonCodes()
	if err := ensureConfigPagePermButtons(tx, menus, buttonCodes); err != nil {
		return err
	}
	// 3. COMMON 公共基线：撤销两页菜单与按钮授权，再剪掉因此变空的容器分组
	return pruneCommonConfigPageGrants(tx, menus, buttonCodes)
}

type configPageMenuRow struct {
	Id     int64  `gorm:"column:id"`
	Pid    int64  `gorm:"column:pid"`
	UiPath string `gorm:"column:ui_path"`
	Code   string `gorm:"column:code"`
	Meta   string `gorm:"column:meta"`
}

// configPageButtonCodes 返回两页菜单下全部按钮权限码
func configPageButtonCodes() []string {
	buttonCodes := make([]string, 0, 6)
	for _, p := range configPagePerms {
		for _, b := range p.buttons {
			buttonCodes = append(buttonCodes, b.code)
		}
	}
	return buttonCodes
}

// stripAdminOnlyMenuMeta 去掉菜单 meta 上的 adminOnly 标记（保留 meta 其它字段）
func stripAdminOnlyMenuMeta(tx *gorm.DB, menus []configPageMenuRow) error {
	now := time.Now()
	for _, m := range menus {
		if !isAdminOnlyMeta(m.Meta) {
			continue
		}
		clean, err := removeAdminOnlyMeta(m.Meta)
		if err != nil {
			return err
		}
		if err := tx.Table("t_sys_resource").Where("id = ?", m.Id).
			UpdateColumns(map[string]any{"meta": clean, "modifier_id": 1, "modifier": "admin", "update_time": now}).Error; err != nil {
			return err
		}
	}
	return nil
}

// ensureConfigPagePermButtons 幂等补齐按钮权限码（按 code 查存活行；已存在则跳过）
func ensureConfigPagePermButtons(tx *gorm.DB, menus []configPageMenuRow, buttonCodes []string) error {
	menuByCode := make(map[string]configPageMenuRow, len(menus))
	for _, m := range menus {
		menuByCode[m.Code] = m
	}
	var existingCodes []string
	if err := tx.Table("t_sys_resource").Where("is_deleted = 0 AND code IN ?", buttonCodes).
		Pluck("code", &existingCodes).Error; err != nil {
		return err
	}
	exists := make(map[string]bool, len(existingCodes))
	for _, c := range existingCodes {
		exists[c] = true
	}
	for _, p := range configPagePerms {
		menu, ok := menuByCode[p.menuCode]
		if !ok {
			// 菜单已被人工删除：不把按钮挂到不存在的父节点上
			continue
		}
		base := menu.UiPath
		if base != "" && !strings.HasSuffix(base, "/") {
			base += "/"
		}
		for _, b := range p.buttons {
			if exists[b.code] {
				continue
			}
			if err := migrationx.InsertResource(tx, migrationx.Resource(b.id, menu.Id, base+b.uiPathSeg+"/", 2, b.name, b.code, b.weight, "")); err != nil {
				return err
			}
		}
	}
	return nil
}

// pruneCommonConfigPageGrants 从 COMMON 公共基线角色撤销两页菜单与按钮授权，并剪掉因此变空的容器分组
func pruneCommonConfigPageGrants(tx *gorm.DB, menus []configPageMenuRow, buttonCodes []string) error {
	if !tx.Migrator().HasTable("t_sys_role_resource") || !tx.Migrator().HasTable("t_sys_role") {
		return nil
	}
	var roleIds []int64
	if err := tx.Table("t_sys_role").Where("code LIKE ? AND is_deleted = 0", "COMMON%").
		Pluck("id", &roleIds).Error; err != nil {
		return err
	}
	if len(roleIds) == 0 {
		return nil
	}
	cleanIds := make([]int64, 0, len(menus)+len(buttonCodes))
	for _, m := range menus {
		cleanIds = append(cleanIds, m.Id)
	}
	var buttonIds []int64
	if err := tx.Table("t_sys_resource").Where("is_deleted = 0 AND code IN ?", buttonCodes).
		Pluck("id", &buttonIds).Error; err != nil {
		return err
	}
	cleanIds = append(cleanIds, buttonIds...)
	if len(cleanIds) > 0 {
		if err := tx.Exec("DELETE FROM t_sys_role_resource WHERE role_id IN ? AND resource_id IN ?", roleIds, cleanIds).Error; err != nil {
			return err
		}
	}
	return pruneCommonEmptyGroups(tx, roleIds)
}

// pruneCommonEmptyGroups 撤销 COMMON 公共角色手里「在全量菜单中是容器、但已不再持有任何被授权
// 后代菜单」的分组授权（如 /dbms：原先只为挂 db-mask 而被一起授予）。
//
// 只处理 COMMON% 公共基线角色：自定义角色怎么授权由管理员自己决定，菜单下发侧另有
// vo.AccountResourceVOList.NormalizeMenus 兜底空分组渲染。
func pruneCommonEmptyGroups(tx *gorm.DB, roleIds []int64) error {
	type menuRow struct {
		Id  int64 `gorm:"column:id"`
		Pid int64 `gorm:"column:pid"`
	}
	var menus []menuRow
	if err := tx.Table("t_sys_resource").Select("id, pid").
		Where("type = ? AND is_deleted = 0", 1).Scan(&menus).Error; err != nil {
		return err
	}
	menuIdSet := make(map[int64]struct{}, len(menus))
	parentOf := make(map[int64]int64, len(menus))
	hasChild := make(map[int64]bool, len(menus))
	for _, m := range menus {
		menuIdSet[m.Id] = struct{}{}
		parentOf[m.Id] = m.Pid
		if m.Pid != 0 {
			hasChild[m.Pid] = true
		}
	}
	type grantRow struct {
		RoleId     int64 `gorm:"column:role_id"`
		ResourceId int64 `gorm:"column:resource_id"`
	}
	var grants []grantRow
	if err := tx.Table("t_sys_role_resource").Select("role_id, resource_id").
		Where("role_id IN ? AND is_deleted = 0", roleIds).Scan(&grants).Error; err != nil {
		return err
	}
	heldByRole := make(map[int64]map[int64]struct{})
	for _, g := range grants {
		if _, ok := menuIdSet[g.ResourceId]; !ok {
			continue
		}
		set := heldByRole[g.RoleId]
		if set == nil {
			set = make(map[int64]struct{})
			heldByRole[g.RoleId] = set
		}
		set[g.ResourceId] = struct{}{}
	}
	for roleId, held := range heldByRole {
		var drop []int64
		for removed := true; removed; {
			removed = false
			for id := range held {
				if !hasChild[id] {
					continue
				}
				if roleHoldsDescendant(held, id, parentOf, len(menus)) {
					continue
				}
				delete(held, id)
				drop = append(drop, id)
				removed = true
			}
		}
		if len(drop) == 0 {
			continue
		}
		if err := tx.Exec("DELETE FROM t_sys_role_resource WHERE role_id = ? AND resource_id IN ?", roleId, drop).Error; err != nil {
			return err
		}
	}
	return nil
}

// roleHoldsDescendant 判断菜单集合中是否存在 id 的后代（沿每个节点的父链向上回溯）
func roleHoldsDescendant(held map[int64]struct{}, id int64, parentOf map[int64]int64, maxSteps int) bool {
	for other := range held {
		if other == id {
			continue
		}
		steps := 0
		for p := parentOf[other]; p != 0 && steps < maxSteps; p = parentOf[p] {
			if p == id {
				return true
			}
			steps++
		}
	}
	return false
}

// isAdminOnlyMeta 解析历史 adminOnly 标记（无法解析的脏 meta 视为未标记）
func isAdminOnlyMeta(meta string) bool {
	if meta == "" || meta == "null" {
		return false
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(meta), &m); err != nil {
		return false
	}
	v, _ := m["adminOnly"].(bool)
	return v
}

// removeAdminOnlyMeta 从菜单 meta 中摘掉 adminOnly 字段，其余字段原样保留；
// 脏 meta 无法解析时原样返回（不阻断迁移，由人工处理）
func removeAdminOnlyMeta(meta string) (string, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(meta), &m); err != nil || m == nil {
		return meta, nil
	}
	delete(m, "adminOnly")
	b, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// migrateResourceTables 建五张新表 + 辅助 mark 表，并把 t_tag_tree.name 扩为 varchar(255)
func migrateResourceTables(tx *gorm.DB) error {
	if err := tx.AutoMigrate(
		&newResource{},
		&newAttrDef{},
		&newAttrIndex{},
		&newChange{},
		&newTypeState{},
		&migrateMark{},
	); err != nil {
		return err
	}
	if tx.Migrator().HasTable("t_tag_tree") && columnExists(tx, "t_tag_tree", "name") {
		// SQLite 动态类型不校验 varchar 长度，无需扩列；且 glebarez/sqlite 的 AlterColumn 会重建整张表，
		// 丢失 t_tag_tree 已有的 idx_tag_code / idx_tag_code_path 索引，因此跳过。
		if tx.Dialector.Name() != "sqlite" {
			if err := tx.Migrator().AlterColumn(&legacyTagTree{}, "name"); err != nil {
				return err
			}
		}
	}
	return nil
}

// migrateAttrIndex 检索索引生成入口：本期内置属性均不可检索，索引表为纯派生数据，
// 迁移期直接清空（重跑幂等），后续由资源保存/属性定义变更按需重建
func migrateAttrIndex(tx *gorm.DB) error {
	if tx.Migrator().HasTable("t_resource_attr_index") {
		if err := tx.Exec("DELETE FROM t_resource_attr_index").Error; err != nil {
			return err
		}
	}
	return nil
}

// migratePostgresTurnItemExtraText 补齐 PostgreSQL 侧 t_ai_turn_item.extra 的容量：
// v1.12.2 的扩列只对 MySQL 执行（ALTER ... MODIFY COLUMN mediumtext），PG 建表沿用
// ExtraData 的 varchar(2000) 会硬性拦截超长中断事件快照，这里按需扩为 text。
// SQLite 动态类型无长度上限、MySQL 已在 v1.12.2 扩为 mediumtext，均无需处理。
func migratePostgresTurnItemExtraText(tx *gorm.DB) error {
	if tx.Dialector.Name() != "postgres" || !tx.Migrator().HasTable("t_ai_turn_item") || !columnExists(tx, "t_ai_turn_item", "extra") {
		return nil
	}
	var dataType string
	err := tx.Raw("SELECT data_type FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = ? AND column_name = ?",
		"t_ai_turn_item", "extra").Row().Scan(&dataType)
	if err != nil {
		return err
	}
	if strings.EqualFold(dataType, "text") {
		return nil
	}
	return tx.Exec("ALTER TABLE t_ai_turn_item ALTER COLUMN extra TYPE text").Error
}

// migrateAuthCertResourceIndex 为 t_resource_auth_cert 补建 (resource_code, resource_type) 索引：
// 旧表除主键外无任何索引，按资源查凭证（单条详情/批量列表）均会全表扫描；
// 与实体 gorm tag 同名索引保持一致，全新库由 initdb AutoMigrate 直接建出。
func migrateAuthCertResourceIndex(tx *gorm.DB) error {
	if !tx.Migrator().HasTable("t_resource_auth_cert") {
		return nil
	}
	return createIndex(tx, "t_resource_auth_cert", "idx_auth_cert_resource", false, "resource_code, resource_type")
}

// migrateAuthCertDefaultValues 回填 t_resource_auth_cert 历史行缺失的缺省枚举值：
// 旧版资源保存关联凭证时未显式补默认值，漏传会落库 type=0/NULL 或 ciphertext_type=0（非法枚举）；
// 统一按新增默认口径补为普通私有凭证(1) + 密码密文(1)，已设置的类型不改动，按主键游标分批幂等更新。
func migrateAuthCertDefaultValues(tx *gorm.DB) error {
	if !tx.Migrator().HasTable("t_resource_auth_cert") {
		return nil
	}
	cols := []struct {
		name string
		cond string
	}{
		{name: "type", cond: "type IS NULL OR type = 0"},
		{name: "ciphertext_type", cond: "ciphertext_type IS NULL OR ciphertext_type = 0"},
	}
	const batchSize = 5000
	hasID := columnExists(tx, "t_resource_auth_cert", "id")
	for _, col := range cols {
		if !columnExists(tx, "t_resource_auth_cert", col.name) {
			continue
		}
		if !hasID {
			if err := tx.Exec(fmt.Sprintf("UPDATE t_resource_auth_cert SET %s = 1 WHERE %s", col.name, col.cond)).Error; err != nil {
				return err
			}
			continue
		}
		var cursor uint64
		for {
			var upto struct {
				Id uint64 `gorm:"column:max_id"`
			}
			if err := tx.Raw(
				fmt.Sprintf("SELECT COALESCE(MAX(id), 0) AS max_id FROM (SELECT id FROM t_resource_auth_cert WHERE id > ? ORDER BY id ASC LIMIT %d) t", batchSize), cursor,
			).Scan(&upto).Error; err != nil {
				return err
			}
			if upto.Id == 0 {
				break
			}
			if err := tx.Exec(
				fmt.Sprintf("UPDATE t_resource_auth_cert SET %s = 1 WHERE id > ? AND id <= ? AND (%s)", col.name, col.cond),
				cursor, upto.Id,
			).Error; err != nil {
				return err
			}
			cursor = upto.Id
		}
	}
	return nil
}

// migrateAuthCertCodeRename 把授权凭证身份字段 name 统一改名为 code：
// t_resource_auth_cert.name → code，引用列 t_db/t_machine_exec_task.auth_cert_name → auth_cert_code，
// 并把索引 idx_auth_cert_name 迁移为 idx_auth_cert_code。各表按旧列/新列存在性幂等处理。
func migrateAuthCertCodeRename(tx *gorm.DB) error {
	if err := renameColumnIfExists(tx, "t_resource_auth_cert", "name", "code"); err != nil {
		return err
	}
	if err := renameColumnIfExists(tx, "t_db", "auth_cert_name", "auth_cert_code"); err != nil {
		return err
	}
	if err := renameColumnIfExists(tx, "t_machine_exec_task", "auth_cert_name", "auth_cert_code"); err != nil {
		return err
	}
	if tx.Migrator().HasTable("t_resource_auth_cert") && columnExists(tx, "t_resource_auth_cert", "code") {
		if err := dropIndex(tx, "t_resource_auth_cert", "idx_auth_cert_name"); err != nil {
			return err
		}
		if !tx.Migrator().HasIndex("t_resource_auth_cert", "idx_auth_cert_code") {
			return createIndex(tx, "t_resource_auth_cert", "idx_auth_cert_code", false, "code")
		}
	}
	return nil
}

// renameColumnIfExists 幂等改名：旧列存在且新列不存在时改名；两列并存时搬值后删旧列，
// 保证迁移后只保留新列且可重跑。
func renameColumnIfExists(tx *gorm.DB, table, oldCol, newCol string) error {
	if !tx.Migrator().HasTable(table) {
		return nil
	}
	hasOld := columnExists(tx, table, oldCol)
	hasNew := columnExists(tx, table, newCol)
	switch {
	case hasOld && !hasNew:
		return renameColumn(tx, table, oldCol, newCol)
	case hasOld && hasNew:
		if err := tx.Exec(fmt.Sprintf("UPDATE %s SET %s = %s WHERE %s IS NULL OR %s = ''", table, newCol, oldCol, newCol, newCol)).Error; err != nil {
			return err
		}
		return dropColumn(tx, table, oldCol)
	}
	return nil
}

// renameColumn 跨方言改列名（MySQL 走 CHANGE COLUMN，SQLite/PostgreSQL 走 RENAME COLUMN），
// 实现收口在 migrationx 供各版本迁移共用；本地保留薄封装供测试直接调用。
func renameColumn(tx *gorm.DB, table, oldCol, newCol string) error {
	return migrationx.RenameColumn(tx, table, oldCol, newCol)
}

// migrateIdentityCodeLowercase 把资源身份码与 codePath（含授权凭证 code）统一归一为小写，
// 并删除 code_path_lower 派生列：小写成为 code_path 协议唯一规范形态，前缀查询直接命中 idx_tag_code_path。
// 引用表必须同步归一，否则权限作用域、告警范围、库/机器关联按 code 查不到。
func migrateIdentityCodeLowercase(tx *gorm.DB) error {
	if err := validateAuthCertLowercaseUnique(tx); err != nil {
		return err
	}
	for _, col := range identityLowercaseColumns {
		if err := lowerColumnValues(tx, col.table, col.column, ""); err != nil {
			return err
		}
	}
	// ciphertext 列对密码/私钥密文是加密串（大小写敏感，不可整体 LOWER），
	// 仅 ciphertext_type = -1（引用公共凭证）的行其 ciphertext 存的是公共凭证编码。
	if err := lowerColumnValues(tx, "t_resource_auth_cert", "ciphertext", "ciphertext_type = -1"); err != nil {
		return err
	}
	if tx.Migrator().HasTable("t_tag_tree") {
		if err := dropColumn(tx, "t_tag_tree", "code_path_lower"); err != nil {
			return err
		}
	}
	return nil
}

// validateAuthCertLowercaseUnique 凭证编码即将整体小写化：若不区分大小写已存在重复的存活凭证
// （MySQL 默认大小写不敏感会阻止写入，但 SQLite/PG 历史上可能产生），小写后将出现同名歧义
// （运行期按 code 定位必然拒绝），必须在改写前 fail-closed 列出待消歧编码。
func validateAuthCertLowercaseUnique(tx *gorm.DB) error {
	if !tx.Migrator().HasTable("t_resource_auth_cert") || !columnExists(tx, "t_resource_auth_cert", "code") {
		return nil
	}
	where := ""
	if columnExists(tx, "t_resource_auth_cert", "is_deleted") {
		where = " WHERE is_deleted = 0"
	}
	var rows []struct {
		Code string `gorm:"column:code"`
		N    int    `gorm:"column:n"`
	}
	if err := tx.Raw("SELECT LOWER(code) AS code, COUNT(*) AS n FROM t_resource_auth_cert" + where + " GROUP BY LOWER(code) HAVING COUNT(*) > 1").Scan(&rows).Error; err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}
	dups := make([]string, 0, len(rows))
	for _, r := range rows {
		dups = append(dups, fmt.Sprintf("%s(%d)", r.Code, r.N))
	}
	sort.Strings(dups)
	return fmt.Errorf("t_resource_auth_cert has case-insensitive duplicate code, please resolve before upgrade: %s", strings.Join(dups, ", "))
}

// identityLowercaseColumns 资源身份码/codePath/凭证编码及其引用列的单一清单
var identityLowercaseColumns = []struct {
	table  string
	column string
}{
	{"t_tag_tree", "code"},
	{"t_tag_tree", "code_path"},
	{"t_resource", "code"},
	{"t_resource", "ssh_tunnel_machine_code"},
	{"t_resource_auth_cert", "code"},
	{"t_resource_auth_cert", "resource_code"},
	{"t_resource_attr_index", "resource_code"},
	{"t_resource_change", "resource_code"},
	{"t_resource_op_log", "code_path"},
	{"t_resource_op_log", "resource_code"},
	{"t_resource_policy", "scope_ref"},
	{"t_alert_event", "resource_code"},
	{"t_alert_rule", "scope_value"},
	{"t_alert_silence", "scope_value"},
	{"t_label_binding", "target_code"},
	{"t_db", "code"},
	{"t_db", "instance_code"},
	{"t_db", "auth_cert_code"},
	{"t_db_ai_term", "db_code"},
	{"t_db_data_sync_task", "src_db_code"},
	{"t_db_data_sync_task", "target_db_code"},
	{"t_db_mask_column", "db_code"},
	{"t_db_mask_column", "instance_code"},
	{"t_db_metric_sample", "instance_code"},
	{"t_db_schema_baseline", "instance_code"},
	{"t_db_schema_baseline", "db_code"},
	{"t_db_sql", "db_code"},
	{"t_db_sql_exec", "db_code"},
	{"t_db_transfer_task", "src_db_code"},
	{"t_db_transfer_task", "target_db_code"},
	{"t_machine_cron_job_exec", "machine_code"},
	{"t_machine_exec_task", "auth_cert_code"},
	{"t_machine_exec_task", "machine_code"},
	{"t_machine_file", "machine_code"},
	{"t_machine_metric", "machine_code"},
	{"t_machine_probe", "machine_code"},
	{"t_machine_script", "machine_code"},
	{"t_machine_term_op", "machine_code"},
}

// lowerColumnValues 分批把 table.column 归一为小写；extraWhere 非空时仅处理满足该条件的行。
// 无条件 SET 赋值保证在 MySQL ai_ci 等大小写不敏感排序规则下也能真正改写，且重复执行幂等。
func lowerColumnValues(tx *gorm.DB, table, column, extraWhere string) error {
	if !tx.Migrator().HasTable(table) || !columnExists(tx, table, column) {
		return nil
	}
	whereSuffix := ""
	if extraWhere != "" {
		whereSuffix = " AND (" + extraWhere + ")"
	}
	if !columnExists(tx, table, "id") {
		updateSQL := fmt.Sprintf("UPDATE %s SET %s = LOWER(%s)", table, column, column)
		if extraWhere != "" {
			updateSQL += " WHERE " + extraWhere
		}
		return tx.Exec(updateSQL).Error
	}
	const batchSize = 5000
	var cursor uint64
	for {
		var upto struct {
			Id uint64 `gorm:"column:max_id"`
		}
		batchQuery := fmt.Sprintf("SELECT COALESCE(MAX(id), 0) AS max_id FROM (SELECT id FROM %s WHERE id > ? ORDER BY id ASC LIMIT %d) t", table, batchSize)
		if err := tx.Raw(batchQuery, cursor).Scan(&upto).Error; err != nil {
			return err
		}
		if upto.Id == 0 {
			break
		}
		if err := tx.Exec(
			fmt.Sprintf("UPDATE %s SET %s = LOWER(%s) WHERE id > ? AND id <= ?%s", table, column, column, whereSuffix),
			cursor, upto.Id,
		).Error; err != nil {
			return err
		}
		cursor = upto.Id
	}
	return nil
}

// migrateOpLogCodePathSize 把 t_resource_op_log.code_path 扩为 varchar(700)，与标签 codePath 上限对齐。
// SQLite 动态类型不校验长度且 glebarez/sqlite 的 AlterColumn 会重建表丢索引，直接跳过。
func migrateOpLogCodePathSize(tx *gorm.DB) error {
	const table, column = "t_resource_op_log", "code_path"
	if !tx.Migrator().HasTable(table) || !columnExists(tx, table, column) {
		return nil
	}
	switch tx.Dialector.Name() {
	case "mysql":
		return tx.Exec("ALTER TABLE ? MODIFY COLUMN ? varchar(700) NOT NULL",
			clause.Table{Name: table}, clause.Column{Name: column}).Error
	case "postgres":
		return tx.Exec("ALTER TABLE ? ALTER COLUMN ? TYPE varchar(700)",
			clause.Table{Name: table}, clause.Column{Name: column}).Error
	default:
		return nil
	}
}

// tunnelIdentityRow 隧道身份重算的私有扫描行
type tunnelIdentityRow struct {
	Id          uint64 `gorm:"column:id"`
	Type        int8   `gorm:"column:type"`
	Code        string `gorm:"column:code"`
	Host        string `gorm:"column:host"`
	Port        int    `gorm:"column:port"`
	Tunnel      string `gorm:"column:ssh_tunnel_machine_code"`
	IdentityKey string `gorm:"column:identity_key"`
	IsDeleted   int8   `gorm:"column:is_deleted"`
}

// modelRefScore 统计统一资源模型下按 code 引用某资源的子记录强度，用于隧道编码小写化后
// 撞身份时择一保留（与 legacyRefScore 口径一致：machine 专属子表权重 10、db 库配置权重 10，
// 标签绑定/授权凭证/其它资源的隧道引用按 1 计；不区分整型 id，统一按已小写化后的 code 匹配）。
func modelRefScore(tx *gorm.DB, typ int8, code string) (int64, error) {
	count := func(table, col, extraWhere string, args ...any) (int64, error) {
		if code == "" || !tx.Migrator().HasTable(table) || !columnExists(tx, table, col) {
			return 0, nil
		}
		q := tx.Table(table).Where(col+" = ?", code)
		if extraWhere != "" {
			q = q.Where(extraWhere, args...)
		}
		var n int64
		if err := q.Count(&n).Error; err != nil {
			return 0, err
		}
		return n, nil
	}
	exists := func(table, col string) (bool, error) {
		n, err := count(table, col, "")
		return n > 0, err
	}

	var score int64
	// 通用引用：标签绑定（仅资源类型）与授权凭证
	lbWhere := ""
	var lbArgs []any
	if columnExists(tx, "t_label_binding", "target_type") {
		lbWhere = "target_type = ?"
		lbArgs = []any{"resource"}
	}
	n, err := count("t_label_binding", "target_code", lbWhere, lbArgs...)
	if err != nil {
		return 0, err
	}
	score += n
	certWhere := ""
	var certArgs []any
	if columnExists(tx, "t_resource_auth_cert", "resource_type") {
		certWhere = "resource_type = ?"
		certArgs = []any{typ}
	}
	n, err = count("t_resource_auth_cert", "resource_code", certWhere, certArgs...)
	if err != nil {
		return 0, err
	}
	score += n
	switch typ {
	case 1: // machine：子表引用 + 其它资源的隧道引用
		for _, t := range []string{"t_machine_file", "t_machine_script", "t_machine_term_op", "t_machine_probe", "t_machine_exec_task", "t_machine_cron_job_exec"} {
			n, err := count(t, "machine_code", "")
			if err != nil {
				return 0, err
			}
			score += n * 10
		}
		if ok, err := exists("t_machine_metric", "machine_code"); err != nil {
			return 0, err
		} else if ok {
			score += 10
		}
		n, err := count("t_resource", "ssh_tunnel_machine_code", "type <> 1")
		if err != nil {
			return 0, err
		}
		score += n
	case 2: // db_instance：库配置引用权重最高，其余同实例关联表作辅助判据
		n, err := count("t_db", "instance_code", "")
		if err != nil {
			return 0, err
		}
		score += n * 10
		for _, t := range []string{"t_db_mask_column", "t_db_schema_baseline", "t_db_metric_sample"} {
			if ok, err := exists(t, "instance_code"); err != nil {
				return 0, err
			} else if ok {
				score++
			}
		}
	}
	return score, nil
}

// migrateTunnelIdentityRecompute 重算含 ssh 隧道属性的资源 identity_key：
// 步骤 2 写入指纹时隧道编码尚未小写化，步骤 17 只小写化了列值，导致存量行的身份指纹与运行时不一致；
// 这里按当前列值重算，重算后存活行身份撞车时与步骤 2 同口径：被引用更多者优先保留，引用数相同时保留最小 id；
// 其余按软删约定（alive_token=行 id）降级并留 WARN 日志。
func migrateTunnelIdentityRecompute(tx *gorm.DB) error {
	if !tx.Migrator().HasTable("t_resource") ||
		!columnExists(tx, "t_resource", "identity_key") ||
		!columnExists(tx, "t_resource", "ssh_tunnel_machine_code") ||
		!columnExists(tx, "t_resource", "alive_token") {
		return nil
	}
	tunnelTypes := make([]int8, 0, len(identityAttrs))
	for typ, keys := range identityAttrs {
		for _, k := range keys {
			if k == resmodel.AttrKeyTunnel {
				tunnelTypes = append(tunnelTypes, typ)
				break
			}
		}
	}
	if len(tunnelTypes) == 0 {
		return nil
	}

	const batchSize = 5000
	var rows []tunnelIdentityRow
	var cursor uint64
	for {
		var batch []tunnelIdentityRow
		if err := tx.Table("t_resource").
			Select("id, type, code, host, port, ssh_tunnel_machine_code, identity_key, is_deleted").
			Where("id > ? AND type IN ?", cursor, tunnelTypes).
			Order("id ASC").
			Limit(batchSize).
			Find(&batch).Error; err != nil {
			return err
		}
		if len(batch) == 0 {
			break
		}
		rows = append(rows, batch...)
		cursor = batch[len(batch)-1].Id
	}
	if len(rows) == 0 {
		return nil
	}

	type recomputeItem struct {
		row    tunnelIdentityRow
		newKey string
	}
	items := make([]recomputeItem, 0, len(rows))
	// 存活行按重算后的 (type, identity_key) 分组：未变化的存活行也必须入组，避免变化行撞上已占用的身份
	aliveGroups := make(map[string][]recomputeItem)
	for _, row := range rows {
		newKey, err := (&candidate{typ: row.Type, host: row.Host, port: row.Port, tunnel: row.Tunnel}).identityKey()
		if err != nil {
			return fmt.Errorf("tunnel identity recompute resource %d/%s: %w", row.Type, row.Code, err)
		}
		item := recomputeItem{row: row, newKey: newKey}
		if row.IsDeleted == 0 {
			groupKey := fmt.Sprintf("%d:%s", row.Type, newKey)
			aliveGroups[groupKey] = append(aliveGroups[groupKey], item)
		}
		if newKey == row.IdentityKey {
			continue
		}
		items = append(items, item)
	}
	if len(items) == 0 {
		return nil
	}

	// 先降级撞身份的存活行（alive_token 置为行 id 脱离唯一索引的存活槽），再更新剩余行指纹
	demoted := make(map[uint64]struct{})
	now := time.Now()
	for _, group := range aliveGroups {
		if len(group) <= 1 {
			continue
		}
		scores := make(map[uint64]int64, len(group))
		for _, g := range group {
			s, err := modelRefScore(tx, g.row.Type, g.row.Code)
			if err != nil {
				return fmt.Errorf("tunnel identity recompute ref score resource %d/%s: %w", g.row.Type, g.row.Code, err)
			}
			scores[g.row.Id] = s
		}
		sort.Slice(group, func(i, j int) bool {
			si, sj := scores[group[i].row.Id], scores[group[j].row.Id]
			if si != sj {
				return si > sj
			}
			return group[i].row.Id < group[j].row.Id
		})
		keeper := group[0].row
		for _, dup := range group[1:] {
			row := dup.row
			if err := tx.Exec(
				"UPDATE t_resource SET is_deleted = 1, delete_time = ?, alive_token = ?, identity_key = ? WHERE id = ?",
				now, row.Id, dup.newKey, row.Id,
			).Error; err != nil {
				return err
			}
			demoted[row.Id] = struct{}{}
			logx.Warnf("v1.13.0 tunnel identity recompute: duplicate identity auto-soft-deleted: type=%d identity=%s kept code=%s(id=%d,refScore=%d) demoted code=%s(id=%d,refScore=%d)",
				row.Type, dup.newKey, keeper.Code, keeper.Id, scores[keeper.Id], row.Code, row.Id, scores[row.Id])
		}
	}
	for _, item := range items {
		if _, ok := demoted[item.row.Id]; ok {
			continue
		}
		if err := tx.Table("t_resource").Where("id = ?", item.row.Id).Update("identity_key", item.newKey).Error; err != nil {
			return err
		}
	}
	return nil
}

// migrateDbNetworkExtraDrop 清理数据库资源（type=2）extra 中已下线的 network 键：
// 网络协议不再是可配置属性（直连固定 tcp，SSH 隧道由隧道字段表达），
// 历史迁移写入的普通协议值与 {proto}+ssh:{code} 均已无消费方。
func migrateDbNetworkExtraDrop(tx *gorm.DB) error {
	if !tx.Migrator().HasTable("t_resource") || !columnExists(tx, "t_resource", "extra") {
		return nil
	}
	var rows []struct {
		Id  uint64 `gorm:"column:id"`
		Raw string `gorm:"column:raw"`
	}
	if err := tx.Raw("SELECT id, extra AS raw FROM t_resource WHERE type = ? AND extra IS NOT NULL AND extra <> ''", 2).Scan(&rows).Error; err != nil {
		return err
	}
	for _, r := range rows {
		m, err := decodeJSONUseNumber(r.Raw)
		if err != nil || m == nil {
			continue
		}
		if _, ok := m["network"]; !ok {
			continue
		}
		delete(m, "network")
		b, err := json.Marshal(m)
		if err != nil {
			return err
		}
		if err := tx.Exec("UPDATE t_resource SET extra = ? WHERE id = ?", string(b), r.Id).Error; err != nil {
			return err
		}
	}
	return nil
}

// migrateJSONRefCodeLowercase 把 JSON 引用列中的资源/凭证编码补齐为小写规范形态，
// 并清理旧步骤残留的 legacy 键（幂等；可修复已完成旧版步骤 4 的库）。
// 步骤 17 只小写化了 SQL 列，不覆盖 JSON 列，故需要独立步骤并在旧表删除后仍可运行。
func migrateJSONRefCodeLowercase(tx *gorm.DB) error {
	if tx.Migrator().HasTable("t_aiops_trigger") && columnExists(tx, "t_aiops_trigger", "match_cond") {
		if err := rewriteTableJSON(tx, "t_aiops_trigger", "match_cond", rewriteTriggerCondLowercase); err != nil {
			return err
		}
	}
	for _, table := range []string{"t_aiops_trigger", "t_aiops_task"} {
		if tx.Migrator().HasTable(table) && columnExists(tx, table, "extra") {
			if err := rewriteTableJSON(tx, table, "extra", rewriteInstructionSegmentsLowercase); err != nil {
				return err
			}
		}
	}
	if err := migrateFlowProcinstJSON(tx, true); err != nil {
		return err
	}
	if tx.Migrator().HasTable("t_ai_turn_item") && columnExists(tx, "t_ai_turn_item", "payload") {
		if err := rewriteTableJSON(tx, "t_ai_turn_item", "payload", rewriteTurnPayloadLowercase); err != nil {
			return err
		}
	}
	if err := migrateProposalJSON(tx, true); err != nil {
		return err
	}
	return migrateActiveRunJSONRefs(tx, true)
}
