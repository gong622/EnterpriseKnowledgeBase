package router

import (
	"GopherAI/controller/knowledge"

	"github.com/gin-gonic/gin"
)

func KnowledgeRouter(r *gin.RouterGroup) {
	r.POST("/kb", knowledge.CreateKB)
	r.GET("/kb", knowledge.ListKBs)
	r.DELETE("/kb/:kbId", knowledge.DeleteKB)
	r.POST("/kb/:kbId/documents", knowledge.UploadDoc)
	r.GET("/kb/:kbId/documents", knowledge.ListDocs)
	r.GET("/kb/:kbId/documents/:docId", knowledge.GetDocStatus)
	r.DELETE("/kb/:kbId/documents/:docId", knowledge.DeleteDoc)
	r.GET("/kb/:kbId/documents/:docId/acl", knowledge.GetDocACL)
	r.PUT("/kb/:kbId/documents/:docId/acl", knowledge.SetDocACL)
}
