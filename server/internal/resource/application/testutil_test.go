package application

import (
	"context"
	accessapp "mayfly-go/internal/access/application"
	"mayfly-go/internal/pkg/config"
	"mayfly-go/internal/resource/domain/entity"
	"mayfly-go/internal/resource/infra/persistence"
	tagapp "mayfly-go/internal/tag/application"
	tagdto "mayfly-go/internal/tag/application/dto"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/global"
	"mayfly-go/pkg/gormx"
	"mayfly-go/pkg/utils/collx"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// fakeTagApp 仅实现资源模块用到的方法（其余方法由嵌入的 nil 接口占位）
type fakeTagApp struct {
	tagapp.TagTreeReader
	paths                        map[string][]string
	saved                        []*tagdto.SaveResourceTag
	accountTags                  tagdto.SimpleTagTrees
	getAccountTagsCalls          int
	lastAccountTagsQuery         *tagentity.TagTreeQuery
	listTagPathsByResourcesCalls int
	lastTagPathResources         map[int8][]string
	listTagPathCalls             int
}

// fakeAccessApp 统一授权门面替身：accessErr 非空时对象级可达拒绝（模拟跨团队越权）
type fakeAccessApp struct {
	accessapp.Access
	accessErr error
}

func (f *fakeAccessApp) CheckByCode(ctx context.Context, resourceType int8, resourceCode string) error {
	return f.accessErr
}

func (f *fakeAccessApp) CheckBranchByCode(ctx context.Context, resourceType int8, resourceCode string) error {
	return f.accessErr
}

func (f *fakeTagApp) ListTagPathByTypeAndCode(ctx context.Context, resourceType int8, resourceCode string) ([]string, error) {
	f.listTagPathCalls++
	if f.paths == nil {
		return nil, nil
	}
	return f.paths[resourceCode], nil
}

// ListTagPathsByResources 模拟批量标签路径查询：按请求的 (type, code) 精确返回对应路径。
func (f *fakeTagApp) ListTagPathsByResources(ctx context.Context, resources map[int8][]string) map[int8]map[string][]string {
	f.listTagPathsByResourcesCalls++
	f.lastTagPathResources = resources
	out := make(map[int8]map[string][]string)
	for typ, codes := range resources {
		for _, code := range codes {
			paths := f.paths[code]
			if len(paths) == 0 {
				continue
			}
			if out[typ] == nil {
				out[typ] = make(map[string][]string)
			}
			out[typ][code] = paths
		}
	}
	return out
}

func (f *fakeTagApp) SaveResourceTag(ctx context.Context, param *tagdto.SaveResourceTag) error {
	f.saved = append(f.saved, param)
	return nil
}

func (f *fakeTagApp) GetVisibleAuthCertHosts(ctx context.Context, accountId uint64, resourceTypes ...tagentity.TagType) map[string][]string {
	types := make([]tagentity.TagType, 0, len(resourceTypes)+1)
	types = append(types, resourceTypes...)
	types = append(types, tagentity.TagTypeAuthCert)
	tags := f.GetAccountTags(ctx, accountId, &tagentity.TagTreeQuery{
		TypePaths: []tagentity.TypePath{tagentity.NewTypePaths(types...)},
	})
	return tags.GetAuthCertHosts()
}

func (f *fakeTagApp) GetAccountTags(ctx context.Context, accountId uint64, query *tagentity.TagTreeQuery) tagdto.SimpleTagTrees {
	f.getAccountTagsCalls++
	f.lastAccountTagsQuery = query
	if query == nil {
		return f.accountTags
	}
	// 与生产实现一致：CodePathPrefixes 为字面前缀，空项视为未限定；
	// TypePaths 仅按末段类型收敛（生产由 buildTypePathFilter 完成完整类型链匹配）
	prefixes := collx.ArrayRemoveBlank(query.CodePathPrefixes)
	var allowedTypes map[tagentity.TagType]struct{}
	if len(query.TypePaths) > 0 {
		allowedTypes = make(map[tagentity.TagType]struct{}, len(query.TypePaths))
		for _, typePath := range query.TypePaths {
			types := typePath.ToTagTypes()
			if len(types) == 0 {
				continue
			}
			allowedTypes[types[len(types)-1]] = struct{}{}
		}
	}
	if len(prefixes) == 0 && allowedTypes == nil {
		return f.accountTags
	}
	out := make(tagdto.SimpleTagTrees, 0, len(f.accountTags))
	for _, t := range f.accountTags {
		if allowedTypes != nil {
			if _, ok := allowedTypes[t.Type]; !ok {
				continue
			}
		}
		if len(prefixes) > 0 {
			matched := false
			for _, prefix := range prefixes {
				if strings.HasPrefix(t.CodePath, prefix) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		out = append(out, t)
	}
	return out
}

// fakeAuthCertApp 内存凭证实现：仅实现资源模块用到的方法
type fakeAuthCertApp struct {
	tagapp.ResourceAuthCert
	certs                                map[string][]*tagentity.ResourceAuthCert // resourceCode -> certs
	relateCall                           int
	lastRelate                           []*tagentity.ResourceAuthCert
	listResourceAuthCertsByResourcesCall int
	lastCertResources                    map[int8][]string
	listResourceAuthCertsCall            int
	completeCall                         int
	findErr                              error
	listByResourcesErr                   error
	publicNames                          map[string]string
}

func (f *fakeAuthCertApp) ListResourceAuthCerts(ctx context.Context, resourceType tagentity.TagType, resourceCode string) ([]*tagentity.ResourceAuthCert, error) {
	f.listResourceAuthCertsCall++
	if f.certs == nil {
		return nil, nil
	}
	return f.certs[resourceCode], nil
}

// GetPublicAuthCertNames 模拟公共凭证可读名解析：仅返回夹具 publicNames 中登记的小写编码。
func (f *fakeAuthCertApp) GetPublicAuthCertNames(_ context.Context, codes []string) (map[string]string, error) {
	out := make(map[string]string)
	for _, code := range codes {
		if name, ok := f.publicNames[strings.ToLower(strings.TrimSpace(code))]; ok {
			out[strings.ToLower(strings.TrimSpace(code))] = name
		}
	}
	return out, nil
}

// ListResourceAuthCertsByResources 模拟批量凭证查询：只返回请求的 (type, code) 名下凭证，
// 并按资源归属补齐字段（与真实查询结果同形）。
func (f *fakeAuthCertApp) ListResourceAuthCertsByResources(ctx context.Context, resources map[int8][]string) (map[int8]map[string][]*tagentity.ResourceAuthCert, error) {
	f.listResourceAuthCertsByResourcesCall++
	if f.listByResourcesErr != nil {
		return nil, f.listByResourcesErr
	}
	f.lastCertResources = resources
	out := make(map[int8]map[string][]*tagentity.ResourceAuthCert)
	for typ, codes := range resources {
		for _, code := range codes {
			list := f.certs[code]
			if len(list) == 0 {
				continue
			}
			copies := make([]*tagentity.ResourceAuthCert, 0, len(list))
			for _, ac := range list {
				if ac == nil {
					continue
				}
				cp := *ac
				if cp.ResourceCode == "" {
					cp.ResourceCode = code
				}
				if cp.ResourceType == 0 {
					cp.ResourceType = typ
				}
				copies = append(copies, &cp)
			}
			if len(copies) == 0 {
				continue
			}
			if out[typ] == nil {
				out[typ] = make(map[string][]*tagentity.ResourceAuthCert)
			}
			out[typ][code] = copies
		}
	}
	return out, nil
}

func (f *fakeAuthCertApp) RelateAuthCert(ctx context.Context, param *tagdto.RelateAuthCert) ([]*tagentity.ResourceAuthCert, error) {
	return f.syncResourceAuthCerts(param)
}

func (f *fakeAuthCertApp) SyncResourceAuthCerts(ctx context.Context, param *tagdto.RelateAuthCert) ([]*tagentity.ResourceAuthCert, error) {
	return f.syncResourceAuthCerts(param)
}

func (f *fakeAuthCertApp) syncResourceAuthCerts(param *tagdto.RelateAuthCert) ([]*tagentity.ResourceAuthCert, error) {
	f.relateCall++
	f.lastRelate = param.AuthCerts
	for _, ac := range param.AuthCerts {
		if ac != nil {
			ac.ResourceCode = param.ResourceCode
			ac.ResourceType = int8(param.ResourceType)
		}
	}
	if f.certs == nil {
		f.certs = map[string][]*tagentity.ResourceAuthCert{}
	}
	if len(param.AuthCerts) == 0 {
		delete(f.certs, param.ResourceCode)
	} else {
		f.certs[param.ResourceCode] = param.AuthCerts
	}
	return param.AuthCerts, nil
}

func (f *fakeAuthCertApp) GetResourceAuthCert(resourceType tagentity.TagType, resourceCode string) (*tagentity.ResourceAuthCert, error) {
	if f.certs == nil || len(f.certs[resourceCode]) == 0 {
		return nil, ErrResourceNotFound
	}
	return f.certs[resourceCode][0], nil
}

func (f *fakeAuthCertApp) FindResourceAuthCert(ctx context.Context, resourceType tagentity.TagType, resourceCode string) (*tagentity.ResourceAuthCert, error) {
	if f.findErr != nil {
		return nil, f.findErr
	}
	if f.certs == nil || len(f.certs[resourceCode]) == 0 {
		return nil, nil
	}
	return f.certs[resourceCode][0], nil
}

func (f *fakeAuthCertApp) GetAuthCert(authCertCode string) (*tagentity.ResourceAuthCert, error) {
	for _, list := range f.certs {
		for _, ac := range list {
			if ac != nil && ac.Code == authCertCode {
				return ac, nil
			}
		}
	}
	return nil, ErrResourceNotFound
}

func (f *fakeAuthCertApp) GetCompleteAuthCert(ctx context.Context, authCertCode string) (*tagentity.ResourceAuthCert, error) {
	f.completeCall++
	for _, list := range f.certs {
		for _, ac := range list {
			if ac != nil && ac.Code == authCertCode {
				return ac, nil
			}
		}
	}
	return nil, ErrResourceNotFound
}

type testEnv struct {
	app     *resourceAppImpl
	tag     *fakeTagApp
	access  *fakeAccessApp
	certs   *fakeAuthCertApp
	db      *gorm.DB
	attrApp *attrDefAppImpl
}

// newTestEnv 初始化内存 SQLite、注册测试类型并组装应用服务。
// 使用容器类型（7）与 Kafka 类型（8）作为夹具，覆盖无凭证与有凭证两类资源。
func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		DisableAutomaticPing: true,
		NamingStrategy:       gormx.MetaNamingStrategy(),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(
		&entity.Resource{},
		&entity.ResourceAttrDef{},
		&entity.ResourceAttrIndex{},
		&entity.ResourceChange{},
		&entity.ResourceTypeState{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	oldDb := global.Db
	global.Db = db
	oldConf := config.Conf
	config.Conf = &config.Config{Aes: config.Aes{Key: "1234567890123456"}}
	t.Cleanup(func() {
		global.Db = oldDb
		config.Conf = oldConf
		resetRegistryForTest()
	})

	resetRegistryForTest()
	registerTestTypes()

	tag := &fakeTagApp{paths: map[string][]string{}}
	access := &fakeAccessApp{}
	certs := &fakeAuthCertApp{certs: map[string][]*tagentity.ResourceAuthCert{}}
	app := &resourceAppImpl{
		resourceRepo: persistence.NewResourceRepo(),
		attrDefRepo:  persistence.NewAttrDefRepo(),
		indexRepo:    persistence.NewAttrIndexRepo(),
		changeRepo:   persistence.NewChangeRepo(),
		stateRepo:    persistence.NewTypeStateRepo(),
		tagApp:       tag,
		tagWriter:    tag,
		authCertApp:  certs,
		accessApp:    access,
	}
	attrApp := &attrDefAppImpl{
		attrDefRepo:  persistence.NewAttrDefRepo(),
		resourceRepo: persistence.NewResourceRepo(),
		indexRepo:    persistence.NewAttrIndexRepo(),
		stateRepo:    persistence.NewTypeStateRepo(),
	}
	return &testEnv{app: app, tag: tag, access: access, certs: certs, db: db, attrApp: attrApp}
}

// registerTestTypes 注册夹具类型：
//   - 7（container）：无凭证、可启停、host+port+variant+tunnel、db 字符串属性、secret 属性 proxyPassword
//   - 8（kafka）：有凭证且要求至少一条凭证
func registerTestTypes() {
	RegisterType(TypeDef{
		Type:         7,
		ModelVersion: 1,
		Label:        "tag.container",
		CodePrefix:   "test_",
		AttrSets:     []string{AttrSetHost, AttrSetHostPort, AttrSetVariant, AttrSetTunnel},
		Variants:     []VariantDef{{Value: "standalone"}, {Value: "cluster", Default: true}},
		Attrs: []AttrDef{
			{Key: "db", Label: "redis.db", DataType: entity.AttrTypeString},
			{Key: "proxyPassword", Label: "proxy.password", DataType: entity.AttrTypeSecret},
		},
		IdentityAttrs: []string{AttrHost, AttrPort, AttrSshTunnelMachineCode},
		Perm:          Perm{Save: "resource:container:save", Delete: "resource:container:del"},
	})
	RegisterType(TypeDef{
		Type:          8,
		ModelVersion:  1,
		Label:         "tag.mq.kafka",
		CodePrefix:    "kafka_",
		AttrSets:      []string{AttrSetHost, AttrSetTunnel},
		Attrs:         []AttrDef{{Key: "saslMechanism", Label: "kafka.sasl", DataType: entity.AttrTypeString}},
		IdentityAttrs: []string{AttrHost, AttrSshTunnelMachineCode},
		Perm:          Perm{Save: "resource:kafka:save", Delete: "resource:kafka:del"},
		Capabilities:  Capabilities{UsesAuthCert: true, RequireAuthCert: true},
	})
}

func int8Ptr(v int8) *int8 { return &v }

func ptr[T any](v T) *T { return &v }
