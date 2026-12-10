//go:build !cgo

// 非 CGO 环境的降级实现：ONNX Runtime 推理需要 CGO，无法编译时
// 图像识别功能禁用（返回明确错误），保证服务其余部分（RAG 问答等）可正常构建运行。
package image

import (
	"fmt"

	stdimage "image"
)

// ImageRecognizer 非 CGO 环境下的占位结构
type ImageRecognizer struct{}

// errNoCGO 统一的降级错误
var errNoCGO = fmt.Errorf("图像识别依赖 ONNX Runtime（需要 CGO 环境），当前构建已禁用该功能")

// NewImageRecognizer 非 CGO 环境直接返回降级错误
func NewImageRecognizer(modelPath, labelPath string, inputH, inputW int) (*ImageRecognizer, error) {
	return nil, errNoCGO
}

func (r *ImageRecognizer) Close() {}

func (r *ImageRecognizer) PredictFromFile(imagePath string) (string, error) {
	return "", errNoCGO
}

func (r *ImageRecognizer) PredictFromBuffer(buf []byte) (string, error) {
	return "", errNoCGO
}

func (r *ImageRecognizer) PredictFromImage(img stdimage.Image) (string, error) {
	return "", errNoCGO
}
