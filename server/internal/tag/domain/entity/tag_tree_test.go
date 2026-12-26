package entity

import (
	"mayfly-go/internal/pkg/consts"
	"reflect"
	"testing"
)

func TestCodePathParsing(t *testing.T) {
	cp := CodePath("tag1/tag2/1|xx/11|yy/111|zz/")
	if got := cp.GetTag(); got != "tag1/tag2/" {
		t.Fatalf("GetTag = %q, want tag1/tag2/", got)
	}
	if got := cp.GetParent(0); got != "tag1/tag2/1|xx/11|yy/" {
		t.Fatalf("GetParent(0) = %q", got)
	}
	wantAll := []string{"tag1/", "tag1/tag2/", "tag1/tag2/1|xx/", "tag1/tag2/1|xx/11|yy/", "tag1/tag2/1|xx/11|yy/111|zz/"}
	if got := cp.GetAllPath(); !reflect.DeepEqual(got, wantAll) {
		t.Fatalf("GetAllPath = %v, want %v", got, wantAll)
	}
	if got := cp.GetCode(TagType(11)); got != "yy" {
		t.Fatalf("GetCode(11) = %q, want yy", got)
	}
}

func TestCodePathGetParent(t *testing.T) {
	cp := CodePath("test/test1/test2/")
	cases := []struct {
		name  string
		level int
		want  CodePath
	}{
		{name: "immediate parent", level: 0, want: "test/test1/"},
		{name: "grandparent", level: 1, want: "test/"},
		{name: "beyond root", level: 2, want: ""},
		{name: "negative treated as 0", level: -1, want: "test/test1/"},
	}
	for _, tc := range cases {
		if got := cp.GetParent(tc.level); got != tc.want {
			t.Fatalf("%s: GetParent(%d) = %q, want %q", tc.name, tc.level, got, tc.want)
		}
	}
	// 根路径没有父路径，不得返回自身
	if got := CodePath("test/").GetParent(0); got != "" {
		t.Fatalf("root GetParent(0) = %q, want empty", got)
	}
}

func TestCodePathIsRoot(t *testing.T) {
	if !CodePath("tag1/").IsRoot() {
		t.Fatal("single segment path must be root")
	}
	if CodePath("tag1/sub/").IsRoot() {
		t.Fatal("nested path must not be root")
	}
	if CodePath("").IsRoot() {
		t.Fatal("empty path must not be root")
	}
}

// TestTagTypeAliasesMatchResourceTypes TagType 别名与 consts 资源类型常量一致性契约测试：
// 防止别名漂移导致标签树类型判断与资源权限判断串类型
func TestTagTypeAliasesMatchResourceTypes(t *testing.T) {
	mappings := map[string]struct {
		tagType TagType
		want    int8
	}{
		"TagTypeMachine":    {TagTypeMachine, consts.ResourceTypeMachine},
		"TagTypeDbInstance": {TagTypeDbInstance, consts.ResourceTypeDbInstance},
		"TagTypeRedis":      {TagTypeRedis, consts.ResourceTypeRedis},
		"TagTypeMongo":      {TagTypeMongo, consts.ResourceTypeMongo},
		"TagTypeAuthCert":   {TagTypeAuthCert, consts.ResourceTypeAuthCert},
		"TagTypeEsInstance": {TagTypeEsInstance, consts.ResourceTypeEsInstance},
		"TagTypeContainer":  {TagTypeContainer, consts.ResourceTypeContainer},
		"TagTypeMqKafka":    {TagTypeMqKafka, consts.ResourceTypeMqKafka},
		"TagTypeMilvus":     {TagTypeMilvus, consts.ResourceTypeMilvus},
		"TagTypeDb":         {TagTypeDb, consts.ResourceTypeDbName},
	}

	for name, m := range mappings {
		if int8(m.tagType) != m.want {
			t.Errorf("%s = %d, 与 consts.ResourceType 常量值 %d 不一致", name, int8(m.tagType), m.want)
		}
	}
}

func TestCodePathEmptyBoundaries(t *testing.T) {
	for _, cp := range []CodePath{"", "/"} {
		if got := cp.GetParent(0); got != "" {
			t.Fatalf("GetParent(%q) = %q, want empty", cp, got)
		}
		if got := cp.GetPathSections(); got != nil {
			t.Fatalf("GetPathSections(%q) = %#v, want nil", cp, got)
		}
		if got := cp.GetAllPath(); len(got) != 0 {
			t.Fatalf("GetAllPath(%q) = %v, want empty", cp, got)
		}
	}
	if got := (PathSections{}).ToCodePath(); got != "" {
		t.Fatalf("empty PathSections.ToCodePath() = %q, want empty", got)
	}
	// 空路径不得成为匹配全部路径的前缀，空目标也不得被判为可访问
	if CodePath("").CanAccess("tag1/") {
		t.Fatal("empty codePath must not grant access")
	}
	if CodePath("tag1/").CanAccess("") {
		t.Fatal("empty target must not be accessible")
	}
}

func TestAppendResource(t *testing.T) {
	// 纯标签路径追加资源段
	if got := CodePath("tag1/tag2/").AppendResource(TagTypeMachine, "m1"); got != CodePath("tag1/tag2/1|m1/") {
		t.Errorf("unexpected codePath: %s", got)
	}
	// 资源路径继续追加子资源段
	if got := CodePath("tag1/1|m1/").AppendResource(TagTypeAuthCert, "ac1"); got != CodePath("tag1/1|m1/5|ac1/") {
		t.Errorf("unexpected codePath: %s", got)
	}
}

func TestAppendTag(t *testing.T) {
	if got := CodePath("").AppendTag("root"); got != CodePath("root/") {
		t.Errorf("root append unexpected codePath: %s", got)
	}
	if got := CodePath("root/").AppendTag("child"); got != CodePath("root/child/") {
		t.Errorf("child append unexpected codePath: %s", got)
	}
}
