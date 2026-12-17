package application

// mongo.collection 的结构化模式结构体与 codec。
//
// 对象名是「库.集合」：结构上拆成 database + collection 两个字段（配置页按 库 → 集合
// 两级选择），编译时按「库.集合」拼回判定串；只填集合表示该实例下所有库的同名集合，
// 判定串必须带库通配前缀（"*.<集合>"），否则永远匹配不上运行时对象名「库.集合」。
// 刻意不声明 QualifierSep（判定不拆限定符），因此 Compiled.Qualifier 为空、Tail 为完整名。

import (
	"strings"

	accessentity "mayfly-go/internal/access/domain/entity"
)

type mongoCollectionPattern struct {
	Database   string
	Collection string
}

type mongoCollectionPatternCodec struct{}

func (mongoCollectionPatternCodec) Decode(fields accessentity.PatternFields) (accessentity.PatternValue, error) {
	cleaned, err := accessentity.DecodePatternFields(fields, "database", "collection")
	if err != nil {
		return nil, err
	}
	database := strings.TrimSpace(cleaned["database"])
	collection := strings.TrimSpace(cleaned["collection"])
	if collection == "" {
		return nil, accessentity.PatternFieldRequiredError("collection")
	}
	return mongoCollectionPattern{Database: database, Collection: collection}, nil
}

func (mongoCollectionPatternCodec) Encode(value accessentity.PatternValue) accessentity.PatternFields {
	pattern, ok := value.(mongoCollectionPattern)
	if !ok {
		return accessentity.PatternFields{}
	}
	fields := accessentity.PatternFields{}
	if pattern.Database != "" {
		fields["database"] = pattern.Database
	}
	if pattern.Collection != "" {
		fields["collection"] = pattern.Collection
	}
	return fields
}

func (mongoCollectionPatternCodec) Compile(_ *accessentity.ObjectKind, value accessentity.PatternValue) accessentity.CompiledPattern {
	pattern, _ := value.(mongoCollectionPattern)
	database := strings.TrimSpace(pattern.Database)
	collection := strings.TrimSpace(pattern.Collection)
	// Display 保留用户输入的可读形态（空库时展示裸集合名，也避免正则匹配器把通配前缀当表达式）；
	// Normalized 是判定串：运行时对象名恒为「库.集合」，空库必须写成「*.集合」才能命中。
	display := collection
	normalized := "*." + collection
	if database != "" {
		display = database + "." + collection
		normalized = display
	}
	return accessentity.CompiledPattern{Display: display, Normalized: normalized, Tail: normalized}
}

func (mongoCollectionPatternCodec) Legacy(raw string) accessentity.PatternFields {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return accessentity.PatternFields{}
	}
	// 库名不能包含 '.'，集合名可以：按第一个点拆，最后一个点留给集合名内部
	idx := strings.Index(raw, ".")
	if idx < 0 {
		return accessentity.PatternFields{"collection": raw}
	}
	database := strings.TrimSpace(raw[:idx])
	collection := strings.TrimSpace(raw[idx+1:])
	if collection == "" {
		return accessentity.PatternFields{"collection": raw}
	}
	fields := accessentity.PatternFields{"collection": collection}
	if database != "" {
		fields["database"] = database
	}
	return fields
}
