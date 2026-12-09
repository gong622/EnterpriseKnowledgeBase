// Package pgvector 提供 pgvector 向量库的 eino Indexer/Retriever 组件。
// Vector 类型定义在 model/knowledge 包（与 GORM 模型同处），此处导出别名方便使用。
package pgvector

import kbmodel "GopherAI/model/knowledge"

// Vector pgvector 向量类型（与 kbmodel.Vector 同一类型，含 Value/Scan/Literal 实现）
type Vector = kbmodel.Vector

// FromFloat64 把 embedding 模型输出的 []float64 转为 Vector
var FromFloat64 = kbmodel.FromFloat64

// VectorLiteral 输出 pgvector 字面量字符串（用于 SQL ?::vector 绑定）
var VectorLiteral = kbmodel.VectorLiteral
