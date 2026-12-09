package aihelper

import (
	"encoding/json"
	"GopherAI/common/rag"
	"GopherAI/common/rabbitmq"
	"GopherAI/model"
	"GopherAI/utils"
	"context"
	"sync"
)

// AIHelper AI助手结构体，包含消息历史和AI模型
type AIHelper struct {
	model    AIModel
	messages []*model.Message
	mu       sync.RWMutex
	//一个会话绑定一个AIHelper
	SessionID string
	saveFunc  func(*model.Message) (*model.Message, error)
}

// NewAIHelper 创建新的AIHelper实例
func NewAIHelper(model_ AIModel, SessionID string) *AIHelper {
	return &AIHelper{
		model:    model_,
		messages: make([]*model.Message, 0),
		//异步推送到消息队列中（引用溯源随消息一并落库留痕）
		saveFunc: func(msg *model.Message) (*model.Message, error) {
			data := rabbitmq.GenerateMessageMQParam(msg)
			err := rabbitmq.RMQMessage.Publish(data)
			return msg, err
		},
		SessionID: SessionID,
	}
}

// addMessage 添加消息到内存中并调用自定义存储函数
func (a *AIHelper) AddMessage(Content string, UserName string, IsUser bool, Save bool) {
	a.AddMessageFull(&model.Message{
		SessionID: a.SessionID,
		Content:   Content,
		UserName:  UserName,
		IsUser:    IsUser,
	}, Save)
}

// AddMessageFull 添加完整消息（含 Citations 留痕字段）到内存并可选持久化
func (a *AIHelper) AddMessageFull(msg *model.Message, Save bool) {
	a.mu.Lock()
	a.messages = append(a.messages, msg)
	a.mu.Unlock()
	if Save {
		a.saveFunc(msg)
	}
}

// SaveMessage 保存消息到数据库（通过回调函数避免循环依赖）
// 通过传入func，自己调用外部的保存函数，即可支持同步异步等多种策略
func (a *AIHelper) SetSaveFunc(saveFunc func(*model.Message) (*model.Message, error)) {
	a.saveFunc = saveFunc
}

// GetMessages 获取所有消息历史
func (a *AIHelper) GetMessages() []*model.Message {
	a.mu.RLock()
	defer a.mu.RUnlock()
	out := make([]*model.Message, len(a.messages))
	copy(out, a.messages)
	return out
}

// citationsJSON 把最近一次检索的引用序列化为 JSON（留痕用，空返回 ""）
func (a *AIHelper) citationsJSON() string {
	cites := a.GetCitations()
	if len(cites) == 0 {
		return ""
	}
	data, err := json.Marshal(cites)
	if err != nil {
		return ""
	}
	return string(data)
}

// 同步生成
func (a *AIHelper) GenerateResponse(userName string, ctx context.Context, userQuestion string) (*model.Message, error) {

	//调用存储函数
	a.AddMessage(userQuestion, userName, true, true)

	a.mu.RLock()
	//将model.Message转化成schema.Message
	messages := utils.ConvertToSchemaMessages(a.messages)
	a.mu.RUnlock()

	//调用模型生成回复
	schemaMsg, err := a.model.GenerateResponse(ctx, messages)
	if err != nil {
		return nil, err
	}

	//将schema.Message转化成model.Message
	modelMsg := utils.ConvertToModelMessage(a.SessionID, userName, schemaMsg)
	modelMsg.Citations = a.citationsJSON()

	//调用存储函数（携带引用留痕）
	a.AddMessageFull(modelMsg, true)

	return modelMsg, nil
}

// 流式生成
func (a *AIHelper) StreamResponse(userName string, ctx context.Context, cb StreamCallback, userQuestion string) (*model.Message, error) {

	//调用存储函数
	a.AddMessage(userQuestion, userName, true, true)

	a.mu.RLock()
	messages := utils.ConvertToSchemaMessages(a.messages)
	a.mu.RUnlock()

	content, err := a.model.StreamResponse(ctx, messages, cb)
	if err != nil {
		return nil, err
	}
	//转化成model.Message（附带引用溯源留痕）
	modelMsg := &model.Message{
		SessionID: a.SessionID,
		UserName:  userName,
		Content:   content,
		IsUser:    false,
		Citations: a.citationsJSON(),
	}

	//调用存储函数（携带引用留痕）
	a.AddMessageFull(modelMsg, true)

	return modelMsg, nil
}

// GetModelType 获取模型类型
func (a *AIHelper) GetModelType() string {
	return a.model.GetModelType()
}

// SetCitationCallback 注册引用溯源回调（仅支持引用的模型如 AliRAGModel 会生效）
func (a *AIHelper) SetCitationCallback(cb func([]rag.Citation)) {
	if s, ok := a.model.(interface {
		SetCitationCallback(func([]rag.Citation))
	}); ok {
		s.SetCitationCallback(cb)
	}
}

// GetCitations 获取最近一次检索的引用列表（不支持引用的模型返回 nil）
func (a *AIHelper) GetCitations() []rag.Citation {
	if s, ok := a.model.(interface {
		GetCitations() []rag.Citation
	}); ok {
		return s.GetCitations()
	}
	return nil
}
