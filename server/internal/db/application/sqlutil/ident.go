package sqlutil

// IsIdentStart 判断 SQL 标识符首字节（字母、_、$、非 ASCII）。
func IsIdentStart(b byte) bool {
	return b == '_' || b == '$' || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b >= 0x80
}

// IsIdentPart 判断 SQL 标识符后续字节（首字节或数字）。
func IsIdentPart(b byte) bool {
	return IsIdentStart(b) || (b >= '0' && b <= '9')
}
