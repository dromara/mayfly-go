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
		if !tx.Migrator().HasTable(table) || !tx.Migrator().HasColumn(table, col) {
			return 0, nil
		}
		var n int64
		if err := tx.Table(table).Where(col+" = ?", oldId).Count(&n).Error; err != nil {
			return 0, err
		}
		return n, nil
	}
	existsRef := func(table, col string) (bool, error) {
		if !tx.Migrator().HasTable(table) || !tx.Migrator().HasColumn(table, col) {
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
	// 生成全局唯一凭证名（含已删除行也避开）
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
		return fmt.Errorf("failed to generate unique auth cert name for %d/%s", c.typ, c.code)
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
	if tx.Migrator().HasColumn(table, col) {
		return nil
	}
	return tx.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, col, ddl)).Error
}

// dropIndexesOnColumn 删除引用旧列的索引：SQLite 的 DROP COLUMN 要求列未被任何索引引用，
// MySQL/PG 删列也会连带隐式删除索引，统一显式删除保证跨库行为一致。
func dropIndexesOnColumn(tx *gorm.DB, table, col string) error {
	indexes, err := tx.Migrator().GetIndexes(table)
	if err != nil {
		return err
	}
	for _, index := range indexes {
		for _, column := range index.Columns() {
			if column == col {
				if err := dropIndex(tx, table, index.Name()); err != nil {
					return err
				}
				break
			}
		}
	}
	return nil
}

func dropColumn(tx *gorm.DB, table, col string) error {
	if !tx.Migrator().HasColumn(table, col) {
		return nil
	}
	if err := dropIndexesOnColumn(tx, table, col); err != nil {
		return err
	}
	return tx.Exec(fmt.Sprintf("ALTER TABLE %s DROP COLUMN %s", table, col)).Error
}

func createIndex(tx *gorm.DB, table, name string, unique bool, cols string) error {
	if tx.Migrator().HasIndex(table, name) {
		return nil
	}
	kind := "INDEX"
	if unique {
		kind = "UNIQUE INDEX"
	}
	return tx.Exec(fmt.Sprintf("CREATE %s %s ON %s (%s)", kind, name, table, cols)).Error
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
	if !tx.Migrator().HasColumn(table, oldCol) {
		// 旧列已消失：确认新列存在并补建索引
		if tx.Migrator().HasColumn(table, newCol) {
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
	if !tx.Migrator().HasColumn(table, "id") {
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
	if !tx.Migrator().HasColumn("t_db_mask_column", "instance_id") {
		// 旧列已消失：确认新列存在并补建索引（与 migrateRefColumn 同口径，覆盖删列后中断的重跑）
		if tx.Migrator().HasColumn("t_db_mask_column", "instance_code") {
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
	if !tx.Migrator().HasColumn("t_db_schema_baseline", "db_id") && !tx.Migrator().HasColumn("t_db_schema_baseline", "instance_id") {
		return createIndex(tx, "t_db_schema_baseline", "idx_schema_baseline_scope_code", true, "db_code, db, "+gormx.QuoteIdent(tx, "table"))
	}
	if err := addColumn(tx, "t_db_schema_baseline", "instance_code", "varchar(32) NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := addColumn(tx, "t_db_schema_baseline", "db_code", "varchar(32) NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if tx.Migrator().HasColumn("t_db_schema_baseline", "instance_id") {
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
	if tx.Migrator().HasColumn("t_db_schema_baseline", "db_id") {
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
	if tx.Migrator().HasTable("t_db_transfer_task") && tx.Migrator().HasColumn("t_db_transfer_task", "src_db_id") {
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
	if tx.Migrator().HasTable("t_db_data_sync_task") && tx.Migrator().HasColumn("t_db_data_sync_task", "src_db_id") {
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
	if !tx.Migrator().HasColumn("t_alert_event", "resource_id") {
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
	if !tx.Migrator().HasColumn("t_label_binding", "target_id") {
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

// migrateJSONRefs JSON 类引用改写：只改已知路径、保留未知键，使用 UseNumber 防大整数精度丢失
func migrateJSONRefs(tx *gorm.DB) error {
	// 触发器 match_cond：resourceType + resourceIds []number → resourceCodes []string
	if tx.Migrator().HasTable("t_aiops_trigger") && tx.Migrator().HasColumn("t_aiops_trigger", "match_cond") {
		if err := rewriteTableJSON(tx, "t_aiops_trigger", "match_cond", func(m map[string]any) (bool, error) {
			return rewriteTriggerCond(tx, m)
		}); err != nil {
			return err
		}
	}
	// 任务 extra.instructionSegments[].extra.id → code
	if tx.Migrator().HasTable("t_aiops_task") && tx.Migrator().HasColumn("t_aiops_task", "extra") {
		if err := rewriteTableJSON(tx, "t_aiops_task", "extra", func(m map[string]any) (bool, error) {
			return rewriteInstructionSegments(tx, m, true)
		}); err != nil {
			return err
		}
	}
	// 流程实例 biz_form：redis_run_cmd_flow 的 id → code；db_sql_exec_flow / db_export_flow 的 dbId → dbCode
	if tx.Migrator().HasTable("t_flow_procinst") && tx.Migrator().HasColumn("t_flow_procinst", "biz_form") {
		if err := rewriteTableJSON(tx, "t_flow_procinst", "biz_form", func(m map[string]any) (bool, error) {
			return rewriteFlowBizForm(tx, m)
		}); err != nil {
			return err
		}
	}
	// AI 历史轮次 payload：仅展示保留原 id 并补写 code
	if tx.Migrator().HasTable("t_ai_turn_item") && tx.Migrator().HasColumn("t_ai_turn_item", "payload") {
		if err := rewriteTableJSON(tx, "t_ai_turn_item", "payload", func(m map[string]any) (bool, error) {
			return rewriteTurnPayload(tx, m)
		}); err != nil {
			return err
		}
	}
	// AI 提案 params：machineId → machineCode、dbId → dbCode（可解析才改写，历史终态无法解析保留）
	if tx.Migrator().HasTable("t_aiops_proposal") && tx.Migrator().HasColumn("t_aiops_proposal", "params") {
		if err := rewriteTableJSON(tx, "t_aiops_proposal", "params", func(m map[string]any) (bool, error) {
			return rewriteProposalParams(tx, m)
		}); err != nil {
			return err
		}
	}
	return nil
}

// rewriteProposalParams 工具参数中的 machineId/dbId 改写为 machineCode/dbCode：
// 已存在新键时仅在两值一致时删除旧键（不一致保留两者原样，不覆盖已有新键）；
// 旧 id 无法解析时保留原值（历史终态提案不参与执行）。
func rewriteProposalParams(tx *gorm.DB, m map[string]any) (bool, error) {
	changed := false
	rewriteOne := func(oldKey, newKey string, lookup func(uint64) (string, bool)) {
		v, has := m[oldKey]
		if !has {
			return
		}
		id, ok := jsonUint(v)
		if !ok {
			return
		}
		code, ok := lookup(id)
		if !ok {
			return
		}
		if existing, hasNew := m[newKey]; hasNew {
			s, ok := existing.(string)
			if !ok || s != code {
				return // 新旧并存且不一致：保留两者原样，不覆盖调用方已写入的新键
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
	return changed, nil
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
		if err != nil || m == nil {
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

func rewriteTriggerCond(tx *gorm.DB, m map[string]any) (bool, error) {
	if _, has := m["resourceCodes"]; has {
		return false, nil // 已改写（幂等）
	}
	rawIds, hasIds := m["resourceIds"]
	if !hasIds {
		return false, nil
	}
	ids, ok := rawIds.([]any)
	if !ok || len(ids) == 0 {
		return false, nil
	}
	rtNum, ok := jsonUint(m["resourceType"])
	if !ok {
		return false, fmt.Errorf("match_cond has resourceIds without resourceType, cannot resolve")
	}
	codes := make([]string, 0, len(ids))
	for _, item := range ids {
		id, ok := jsonUint(item)
		if !ok {
			return false, fmt.Errorf("match_cond has non-numeric resourceId %v", item)
		}
		code, ok := lookupLegacyCode(tx, int8(rtNum), id)
		if !ok {
			return false, fmt.Errorf("match_cond resource type=%d id=%d not found", rtNum, id)
		}
		codes = append(codes, code)
	}
	delete(m, "resourceIds")
	m["resourceCodes"] = codes
	return true, nil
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
		if jsonStr(extra["code"]) != "" {
			continue
		}
		id, ok := jsonUint(extra["id"])
		if !ok {
			continue
		}
		rtNum, ok := jsonUint(extra["resourceType"])
		if !ok {
			if failClosed {
				return false, fmt.Errorf("instruction segment resource has id without resourceType")
			}
			continue
		}
		code, ok := lookupLegacyCode(tx, int8(rtNum), id)
		if !ok {
			if failClosed {
				return false, fmt.Errorf("instruction segment resource type=%d id=%d not found", rtNum, id)
			}
			continue
		}
		delete(extra, "id")
		extra["code"] = code
		changed = true
	}
	return changed, nil
}

func rewriteFlowBizForm(tx *gorm.DB, m map[string]any) (bool, error) {
	changed := false
	// redis_run_cmd_flow：id → code
	if idVal, has := m["id"]; has {
		if id, ok := jsonUint(idVal); ok {
			if code, ok := lookupLegacyCode(tx, 3, id); ok {
				delete(m, "id")
				m["code"] = code
				changed = true
			}
		}
	}
	// db_sql_exec_flow / db_export_flow：dbId → dbCode（t_db 表独立编号，按表查 code）
	if dbIdVal, has := m["dbId"]; has {
		if id, ok := jsonUint(dbIdVal); ok {
			if code, ok := lookupLegacyCodeByTable(tx, "t_db", id); ok {
				delete(m, "dbId")
				m["dbCode"] = code
				changed = true
			}
		}
	}
	return changed, nil
}

func rewriteTurnPayload(tx *gorm.DB, m map[string]any) (bool, error) {
	changed := false
	// 仅处理 ContentSegment.extra.id：保留原 id 并补写 code
	segments, ok := m["segments"].([]any)
	if !ok {
		return false, nil
	}
	for _, s := range segments {
		seg, ok := s.(map[string]any)
		if !ok {
			continue
		}
		extra, ok := seg["extra"].(map[string]any)
		if !ok {
			continue
		}
		if jsonStr(extra["code"]) != "" {
			continue
		}
		id, ok := jsonUint(extra["id"])
		if !ok {
			continue
		}
		rtNum, ok := jsonUint(extra["resourceType"])
		if !ok {
			continue
		}
		if code, ok := lookupLegacyCode(tx, int8(rtNum), id); ok {
			extra["code"] = code
			changed = true
		}
	}
	return changed, nil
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
		if !tx.Migrator().HasTable(c.table) || !tx.Migrator().HasColumn(c.table, c.column) {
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
	if tx.Migrator().HasTable("t_tag_tree") && tx.Migrator().HasColumn(&legacyTagTree{}, "name") {
		if err := tx.Migrator().AlterColumn(&legacyTagTree{}, "name"); err != nil {
			return err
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
	if tx.Dialector.Name() != "postgres" || !tx.Migrator().HasTable("t_ai_turn_item") || !tx.Migrator().HasColumn("t_ai_turn_item", "extra") {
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
