package dto

import (
	"encoding/json"
	"mayfly-go/pkg/model"
	"strings"
	"testing"
)

// 前端用 json-bigint（storeAsString）解析响应，大整数会以字符串形态回传；
// DTO 必须同时接受数字与字符串，并且序列化时把 64 位整数输出为字符串，避免任何一端丢精度。
func TestSaveReqAcceptsStringSchemaVersion(t *testing.T) {
	body := `{"type":1,"name":"m","variant":"ssh","host":"10.0.0.1","port":22,"schemaVersion":"8792981410176040322"}`
	var req SaveReq
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if req.SchemaVersion == nil || req.SchemaVersion.Int64() != 8792981410176040322 {
		t.Fatalf("schemaVersion lost precision: %+v", req.SchemaVersion)
	}

	// 数字形态同样可用
	var num SaveReq
	if err := json.Unmarshal([]byte(`{"type":1,"schemaVersion":12}`), &num); err != nil {
		t.Fatalf("unmarshal number: %v", err)
	}
	if num.SchemaVersion.Int64() != 12 {
		t.Fatalf("schemaVersion = %d", num.SchemaVersion.Int64())
	}
}

func TestAttrDefSaveReqAcceptsStringId(t *testing.T) {
	var req AttrDefSaveReq
	if err := json.Unmarshal([]byte(`{"id":"9876543210987654368","attrKey":"env"}`), &req); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if req.Id.Uint64() != 9876543210987654368 {
		t.Fatalf("id lost precision: %d", req.Id.Uint64())
	}
}

func TestResourceVOSerializesBigIntsAsString(t *testing.T) {
	sv := model.Int64(8792981410176040322)
	b, err := json.Marshal(&ResourceVO{Code: "c1", SchemaVersion: sv})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(b), `"schemaVersion":"8792981410176040322"`) {
		t.Fatalf("schemaVersion must be serialized as string: %s", string(b))
	}
}
