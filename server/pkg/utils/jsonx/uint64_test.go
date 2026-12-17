package jsonx

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestUint64AcceptsNumberAndString 前端 json-bigint(storeAsString) 会把超过 2^53 的
// uint64 回传成字符串；解码必须两种形态等价，否则带大 id 的编辑请求在绑定阶段直接 500。
func TestUint64AcceptsNumberAndString(t *testing.T) {
	type payload struct {
		Id  Uint64     `json:"id"`
		Ids Uint64List `json:"ids"`
	}
	cases := []struct {
		name string
		in   string
		want payload
	}{
		{"数字形态", `{"id":42,"ids":[1,2]}`, payload{Id: 42, Ids: Uint64List{1, 2}}},
		{
			"字符串形态（大 id 保精度）",
			`{"id":"9876543210987654348","ids":["9876543210987654348","1"]}`,
			payload{Id: 9876543210987654348, Ids: Uint64List{9876543210987654348, 1}},
		},
		{"混合形态", `{"id":7,"ids":[7,"9876543210987654348",8]}`, payload{Id: 7, Ids: Uint64List{7, 9876543210987654348, 8}}},
		{"null 与缺省", `{"id":null,"ids":null}`, payload{}},
		{"空数组", `{"id":1,"ids":[]}`, payload{Id: 1, Ids: Uint64List{}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got payload
			require.NoError(t, json.Unmarshal([]byte(tc.in), &got))
			require.Equal(t, tc.want.Id, got.Id)
			require.Equal(t, []uint64(tc.want.Ids), []uint64(got.Ids))
		})
	}
}

// TestUint64RejectsInvalid 非法值必须显式报错而不是静默归零：
// 一个写错的主体 id 被当成 0 会让策略命中「不存在的主体」或落到全员分支。
func TestUint64RejectsInvalid(t *testing.T) {
	var u Uint64
	require.Error(t, json.Unmarshal([]byte(`"abc"`), &u))
	require.Error(t, json.Unmarshal([]byte(`-1`), &u))

	var list Uint64List
	require.Error(t, json.Unmarshal([]byte(`{}`), &list), "对象不是数组")
	require.Error(t, json.Unmarshal([]byte(`[1,"x"]`), &list))

	// 溢出必须报错：截断成回绕值会指向完全无关的记录
	require.Error(t, json.Unmarshal([]byte(`"18446744073709551616"`), &u))
}

// TestUint64MarshalKeepsNumberForm 输出仍是数字形态：解宽只放宽解码侧，
// 线上契约不因此分裂成两种写法。
func TestUint64MarshalKeepsNumberForm(t *testing.T) {
	type payload struct {
		Id  Uint64     `json:"id"`
		Ids Uint64List `json:"ids"`
	}
	out, err := json.Marshal(payload{Id: 3, Ids: Uint64List{4, 5}})
	require.NoError(t, err)
	require.JSONEq(t, `{"id":3,"ids":[4,5]}`, string(out))
}
