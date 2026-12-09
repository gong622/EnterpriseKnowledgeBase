package knowledge

import (
	"database/sql/driver"
	"fmt"
	"strconv"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// Vector pgvector 列的 GORM 自定义类型
// pgvector 的 vector 类型以字符串 "[1.2,3.4,5.6]" 的形式读写，
// Go 侧用 []float32 承载，实现 driver.Valuer / sql.Scanner 完成双向转换
type Vector []float32

// GormDataType gorm 数据类型名
func (Vector) GormDataType() string {
	return "vector"
}

// GormDBDataType 建表时使用的数据库列类型（维度需与 embedding 模型输出一致）
func (Vector) GormDBDataType(*gorm.DB, *schema.Field) string {
	return "vector(1024)"
}

// Value driver.Valuer: 写库时把 []float32 序列化为 pgvector 字面量
func (v Vector) Value() (driver.Value, error) {
	if v == nil {
		return nil, nil
	}
	return VectorLiteral(v), nil
}

// Scan sql.Scanner: 读库时把 "[1.2,3.4]" 或 []float32 反序列化为 []float32
func (v *Vector) Scan(value interface{}) error {
	switch t := value.(type) {
	case nil:
		*v = nil
	case []float32:
		*v = t
	case []float64:
		vec := make(Vector, len(t))
		for i, x := range t {
			vec[i] = float32(x)
		}
		*v = vec
	case string:
		return v.parse(t)
	case []byte:
		return v.parse(string(t))
	default:
		return fmt.Errorf("knowledge.Vector: unsupported scan type %T", value)
	}
	return nil
}

func (v *Vector) parse(s string) error {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	if s == "" {
		*v = Vector{}
		return nil
	}
	parts := strings.Split(s, ",")
	vec := make(Vector, len(parts))
	for i, p := range parts {
		f, err := strconv.ParseFloat(strings.TrimSpace(p), 32)
		if err != nil {
			return fmt.Errorf("knowledge.Vector: bad element %q: %w", p, err)
		}
		vec[i] = float32(f)
	}
	*v = vec
	return nil
}

// FromFloat64 把 embedding 模型输出的 []float64 转为 Vector
func FromFloat64(src []float64) Vector {
	if src == nil {
		return nil
	}
	vec := make(Vector, len(src))
	for i, x := range src {
		vec[i] = float32(x)
	}
	return vec
}

// VectorLiteral 输出 pgvector 的字面量字符串 "[1.2,3.4]"（用于 SQL 中 ?::vector 绑定）
func VectorLiteral(v Vector) string {
	if v == nil {
		return ""
	}
	var sb strings.Builder
	sb.WriteByte('[')
	for i, x := range v {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(strconv.FormatFloat(float64(x), 'f', -1, 32))
	}
	sb.WriteByte(']')
	return sb.String()
}
