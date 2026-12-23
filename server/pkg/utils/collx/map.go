package collx

import (
	"cmp"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"mayfly-go/pkg/utils/anyx"
	"slices"
	"sync"

	"github.com/spf13/cast"
)

// M is a shortcut for map[string]any
type M map[string]any

// Set 设置key对应的值
func (m *M) Set(key string, val any) *M {
	if *m == nil {
		*m = M{}
	}
	(*m)[key] = val
	return m
}

// GetStr 获取key对应的string类型值
func (m M) GetStr(key string) string {
	return cast.ToString(m[key])
}

func (m M) GetStrSlice(key string) []string {
	return cast.ToStringSlice(m[key])
}

// GetInt 获取key对应的int类型值
func (m M) GetInt(key string) int {
	return cast.ToInt(m[key])
}

// GetInt64 获取key对应的int64类型值
func (m M) GetInt64(key string) int64 {
	return cast.ToInt64(m[key])
}

func (m M) GetFloat32(key string) float32 {
	return cast.ToFloat32(m[key])
}

func (m M) GetFloat64(key string) float64 {
	return cast.ToFloat64(m[key])
}

func (m M) GetBool(key string) bool {
	return cast.ToBool(m[key])
}

func (m M) GetM(key string) M {
	if m[key] == nil {
		return M{}
	}
	if v, ok := m[key].(map[string]any); ok {
		return M(v)
	}
	return M{}
}

// Unmarshal 将key对应的值反序列化到target中，target必须是指针类型
func (m M) Unmarshal(key string, target any) error {
	if m[key] == nil {
		return fmt.Errorf("not found key: %s", key)
	}
	val, err := json.Marshal(m[key])
	if err != nil {
		return err
	}
	return json.Unmarshal(val, target)
}

func (m M) Delete(key string) M {
	delete(m, key)
	return m
}

// Copy 复制一个新的map，在有线程并发读写时使用，避免并发读写导致数据不一致
func CopyM(m M) M {
	newMap := make(M)
	for k, v := range m {
		newMap[k] = v
	}
	return newMap
}

/******************* thread-safe map *******************/

// SM 是一个线程安全的 map 实现，基于 sync.Map 并支持泛型
type SM[K comparable, V any] struct {
	m sync.Map
}

// Load 方法返回存储在 map 中键为 k 的值，如果不存在则返回零值和 false
func (sm *SM[K, V]) Load(k K) (V, bool) {
	v, ok := sm.m.Load(k)
	if !ok {
		var zero V
		return zero, false
	}
	return v.(V), true
}

// Store 在 map 中存储键值对
func (sm *SM[K, V]) Store(k K, v V) {
	sm.m.Store(k, v)
}

// LoadOrStore 返回键 k 对应的值，如果不存在则存储指定的值
func (sm *SM[K, V]) LoadOrStore(k K, v V) (actual V, loaded bool) {
	actualVal, loaded := sm.m.LoadOrStore(k, v)
	return actualVal.(V), loaded
}

// LoadAndDelete 从 map 中删除键值对并返回之前的值
func (sm *SM[K, V]) LoadAndDelete(k K) (V, bool) {
	v, ok := sm.m.LoadAndDelete(k)
	if !ok {
		var zero V
		return zero, false
	}
	return v.(V), true
}

// Delete 从 map 中删除键值对
func (sm *SM[K, V]) Delete(k K) {
	sm.m.Delete(k)
}

// Clear 清空 map
func (sm *SM[K, V]) Clear() {
	sm.m.Clear()
}

// Range 遍历 map 中的所有键值对
func (sm *SM[K, V]) Range(f func(k K, v V) bool) {
	sm.m.Range(func(k, v any) bool {
		return f(k.(K), v.(V))
	})
}

// Len 返回 map 中键值对的数量
func (sm *SM[K, V]) Len() int {
	count := 0
	sm.Range(func(_ K, _ V) bool {
		count++
		return true
	})
	return count
}

// Values 返回 map 中所有的值
func (sm *SM[K, V]) Values() []V {
	values := make([]V, 0)
	sm.Range(func(_ K, v V) bool {
		values = append(values, v)
		return true
	})
	return values
}

/******************* M db driver *******************/
// Scan 实现 sql.Scanner：兼容驱动以 []byte（MySQL 等）或 string（SQLite 等 TEXT 列）返回的 JSON。
func (j *M) Scan(value any) error {
	switch v := value.(type) {
	case []byte:
		if len(v) > 0 {
			return json.Unmarshal(v, j)
		}
	case string:
		if v != "" {
			return json.Unmarshal([]byte(v), j)
		}
	}
	return nil
}

func (m M) Value() (driver.Value, error) {
	if m == nil {
		return nil, nil
	}
	return json.Marshal(m)
}

// Clone 深拷贝 map（经 JSON 往返，嵌套对象/数组不与原值共享引用）；nil/空 map 返回空 M。
//
// 用于「先改副本再写回」的场景（如 JSON merge-patch、按定义变更清理属性值），
// 避免原地修改影响入参或被调用方持有的旧值。
func (m M) Clone() M {
	if len(m) == 0 {
		return M{}
	}
	b, err := json.Marshal(m)
	if err != nil {
		return M{}
	}
	var out M
	if err := json.Unmarshal(b, &out); err != nil || out == nil {
		return M{}
	}
	return out
}

/******************* map utils *******************/

// 将偶数个元素转为对应的M (map[string]any)
//
// 偶数索引为key，奇数为value
func Kvs(elements ...any) M {
	myMap := make(map[string]any)

	for i := 0; i < len(elements); i += 2 {
		key := anyx.ToString(elements[i])
		if i+1 < len(elements) {
			value := elements[i+1]
			myMap[key] = value
		} else {
			myMap[key] = nil
		}
	}
	return myMap
}

// MapKeys returns the keys of the map m.
// The keys will be in an indeterminate order.
func MapKeys[M ~map[K]V, K comparable, V any](m M) []K {
	r := make([]K, 0, len(m))
	for k := range m {
		r = append(r, k)
	}
	return r
}

// SortedKeys 返回 map 键的升序切片；传入多个 map 时取并集去重。
// 用于需要稳定输出顺序的场景（审计、对比、日志），避免 map 迭代的随机序造成结果不可复现。
func SortedKeys[M ~map[K]V, K cmp.Ordered, V any](maps ...M) []K {
	seen := make(map[K]struct{})
	out := make([]K, 0)
	for _, m := range maps {
		for k := range m {
			if _, ok := seen[k]; !ok {
				seen[k] = struct{}{}
				out = append(out, k)
			}
		}
	}
	slices.Sort(out)
	return out
}

// Values returns the values of the map m.
// The values will be in an indeterminate order.
func MapValues[M ~map[K]V, K comparable, V any](m M) []V {
	r := make([]V, 0, len(m))
	for _, v := range m {
		r = append(r, v)
	}
	return r
}

// MapMerge maps merge, 若存在重复的key，则以最后的map值为准
func MapMerge[M ~map[K]V, K comparable, V any](maps ...M) M {
	mergedMap := make(M)

	for _, m := range maps {
		for k, v := range m {
			mergedMap[k] = v
		}
	}

	return mergedMap
}
