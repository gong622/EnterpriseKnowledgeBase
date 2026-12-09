package rabbitmq

import (
	"GopherAI/dao/message"
	"GopherAI/model"
	"encoding/json"

	"github.com/streadway/amqp"
)

type MessageMQParam struct {
	SessionID string `json:"session_id"`
	Content   string `json:"content"`
	UserName  string `json:"user_name"`
	IsUser    bool   `json:"is_user"`
	Citations string `json:"citations,omitempty"` // AI 回答的引用溯源 JSON（留痕）
}

func GenerateMessageMQParam(msg *model.Message) []byte {
	param := MessageMQParam{
		SessionID: msg.SessionID,
		Content:   msg.Content,
		UserName:  msg.UserName,
		IsUser:    msg.IsUser,
		Citations: msg.Citations,
	}
	data, _ := json.Marshal(param)
	return data
}

func MQMessage(msg *amqp.Delivery) error {
	var param MessageMQParam
	err := json.Unmarshal(msg.Body, &param)
	if err != nil {
		return err
	}
	newMsg := &model.Message{
		SessionID: param.SessionID,
		Content:   param.Content,
		UserName:  param.UserName,
		IsUser:    param.IsUser,
		Citations: param.Citations,
	}
	//消费者异步插入到数据库中
	message.CreateMessage(newMsg)
	return nil
}
