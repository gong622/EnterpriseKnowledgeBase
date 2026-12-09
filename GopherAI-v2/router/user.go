package router

import (
	"GopherAI/controller/user"

	"github.com/gin-gonic/gin"
)

func RegisterUserRouter(r *gin.RouterGroup) {
	{
		r.POST("/register", user.Register)
		r.POST("/login", user.Login)
		r.POST("/captcha", user.HandleCaptcha)
	}
}

// RegisterUserAuthRouter 需要登录态的用户接口
func RegisterUserAuthRouter(r *gin.RouterGroup) {
	r.GET("/profile", user.GetProfile)
	r.PUT("/profile/dept", user.UpdateDept)
}
