package model

import (
	"encoding/json"
	"testing"
)

func TestInt64UnmarshalAcceptsNumberAndString(t *testing.T) {
	cases := []struct {
		raw  string
		want int64
	}{
		{`123`, 123},
		{`"8792981410176040322"`, 8792981410176040322},
		{`8792981410176040322`, 8792981410176040322},
		{`null`, 0},
		{`""`, 0},
		{`" 42 "`, 42},
		{`1e3`, 1000},
	}
	for _, c := range cases {
		var v Int64
		if err := json.Unmarshal([]byte(c.raw), &v); err != nil {
			t.Fatalf("unmarshal %s: %v", c.raw, err)
		}
		if v.Int64() != c.want {
			t.Fatalf("unmarshal %s = %d, want %d", c.raw, v.Int64(), c.want)
		}
	}
}

func TestInt64RejectsInvalid(t *testing.T) {
	for _, raw := range []string{`"abc"`, `{}`, `1.5`, `"NaN"`, `"Infinity"`, `"-Infinity"`, `"9223372036854775808"`, `1e20`, `"1.5e0"`} {
		var v Int64
		if err := json.Unmarshal([]byte(raw), &v); err == nil {
			t.Fatalf("unmarshal %s should fail", raw)
		}
	}
}

// 大于 2^53 的整数不能经 float64 中转（会静默舍入），必须按十进制精确解析
func TestInt64LargeIntegerExactForms(t *testing.T) {
	cases := []struct {
		raw  string
		want int64
	}{
		{`"9007199254740993"`, 9007199254740993},
		{`"9007199254740993.0"`, 9007199254740993},
		{`9007199254740993e0`, 9007199254740993},
	}
	for _, c := range cases {
		var v Int64
		if err := json.Unmarshal([]byte(c.raw), &v); err != nil {
			t.Fatalf("unmarshal %s: %v", c.raw, err)
		}
		if v.Int64() != c.want {
			t.Fatalf("unmarshal %s = %d, want %d", c.raw, v.Int64(), c.want)
		}
	}
}

func TestUint64UnmarshalAndMarshal(t *testing.T) {
	var u Uint64
	if err := json.Unmarshal([]byte(`"9876543210987654368"`), &u); err != nil {
		t.Fatalf("unmarshal string: %v", err)
	}
	if u.Uint64() != 9876543210987654368 {
		t.Fatalf("got %d", u.Uint64())
	}
	if err := json.Unmarshal([]byte(`-1`), &u); err == nil {
		t.Fatal("negative uint64 should fail")
	}
	if err := json.Unmarshal([]byte(`"18446744073709551616"`), &u); err == nil {
		t.Fatal("uint64 overflow should fail")
	}
	for _, raw := range []string{`"NaN"`, `"Infinity"`, `1e30`} {
		var n Uint64
		if err := json.Unmarshal([]byte(raw), &n); err == nil {
			t.Fatalf("unmarshal %s into uint64 should fail", raw)
		}
	}
	b, err := json.Marshal(Uint64(9876543210987654368))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(b) != `"9876543210987654368"` {
		t.Fatalf("marshal = %s, want quoted string", string(b))
	}
}

// 往返契约：前端 json-bigint 会把大整数存成字符串再原样回传，DTO 必须能吃下两种形态
func TestInt64RoundTripKeepsPrecision(t *testing.T) {
	type req struct {
		SchemaVersion *Int64 `json:"schemaVersion"`
	}
	original := req{SchemaVersion: ptrInt64(Int64(8792981410176040322))}
	b, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var back req
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if back.SchemaVersion == nil || back.SchemaVersion.Int64() != 8792981410176040322 {
		t.Fatalf("round trip lost precision: %+v", back)
	}
}

func ptrInt64(v Int64) *Int64 { return &v }
