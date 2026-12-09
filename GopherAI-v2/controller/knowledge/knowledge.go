package knowledge

import (
	"GopherAI/common/code"
	"GopherAI/controller"
	"GopherAI/service/knowledge"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
)

type (
	CreateKBRequest struct {
		Name string `json:"name" binding:"required"`
	}
	KBResponse struct {
		controller.Response
		KB any `json:"kb,omitempty"`
	}
	KBListResponse struct {
		controller.Response
		KBs any `json:"kbs,omitempty"`
	}
	DocResponse struct {
		controller.Response
		Doc any `json:"document,omitempty"`
	}
	DocListResponse struct {
		controller.Response
		Docs any `json:"documents,omitempty"`
	}
	CreateKBResponse struct {
		controller.Response
		KB any `json:"kb,omitempty"`
	}
)

func CreateKB(c *gin.Context) {
	res := new(CreateKBResponse)
	username := c.GetString("userName")
	if username == "" {
		c.JSON(http.StatusOK, res.CodeOf(code.CodeInvalidToken))
		return
	}
	req := new(CreateKBRequest)
	if err := c.ShouldBindJSON(req); err != nil {
		c.JSON(http.StatusOK, res.CodeOf(code.CodeInvalidParams))
		return
	}
	kb, err := knowledge.CreateKnowledgeBase(req.Name, username)
	if err != nil {
		log.Println("CreateKB fail ", err)
		c.JSON(http.StatusOK, res.CodeOf(code.CodeServerBusy))
		return
	}
	res.Success()
	res.KB = kb
	c.JSON(http.StatusOK, res)
}

func ListKBs(c *gin.Context) {
	res := new(KBListResponse)
	username := c.GetString("userName")
	if username == "" {
		c.JSON(http.StatusOK, res.CodeOf(code.CodeInvalidToken))
		return
	}
	kbs, err := knowledge.ListKnowledgeBases(username)
	if err != nil {
		log.Println("ListKBs fail ", err)
		c.JSON(http.StatusOK, res.CodeOf(code.CodeServerBusy))
		return
	}
	res.Success()
	res.KBs = kbs
	c.JSON(http.StatusOK, res)
}

func DeleteKB(c *gin.Context) {
	res := new(controller.Response)
	username := c.GetString("userName")
	kbID := c.Param("kbId")
	if username == "" || kbID == "" {
		c.JSON(http.StatusOK, res.CodeOf(code.CodeInvalidParams))
		return
	}
	if err := knowledge.DeleteKnowledgeBase(kbID, username); err != nil {
		log.Println("DeleteKB fail ", err)
		c.JSON(http.StatusOK, res.CodeOf(code.CodeServerBusy))
		return
	}
	res.Success()
	c.JSON(http.StatusOK, res)
}

func UploadDoc(c *gin.Context) {
	res := new(DocResponse)
	username := c.GetString("userName")
	kbID := c.Param("kbId")
	if username == "" || kbID == "" {
		c.JSON(http.StatusOK, res.CodeOf(code.CodeInvalidParams))
		return
	}
	uploadedFile, err := c.FormFile("file")
	if err != nil {
		log.Println("FormFile fail ", err)
		c.JSON(http.StatusOK, res.CodeOf(code.CodeInvalidParams))
		return
	}
	doc, err := knowledge.UploadDocument(username, kbID, uploadedFile)
	if err != nil {
		log.Println("UploadDocument fail ", err)
		c.JSON(http.StatusOK, controller.Response{StatusCode: code.CodeServerBusy, StatusMsg: err.Error()})
		return
	}
	res.Success()
	res.Doc = doc
	c.JSON(http.StatusOK, res)
}

func ListDocs(c *gin.Context) {
	res := new(DocListResponse)
	username := c.GetString("userName")
	kbID := c.Param("kbId")
	if username == "" || kbID == "" {
		c.JSON(http.StatusOK, res.CodeOf(code.CodeInvalidParams))
		return
	}
	docs, err := knowledge.ListDocuments(kbID, username)
	if err != nil {
		log.Println("ListDocs fail ", err)
		c.JSON(http.StatusOK, res.CodeOf(code.CodeServerBusy))
		return
	}
	res.Success()
	res.Docs = docs
	c.JSON(http.StatusOK, res)
}

func GetDocStatus(c *gin.Context) {
	res := new(DocResponse)
	username := c.GetString("userName")
	kbID := c.Param("kbId")
	docID := c.Param("docId")
	if username == "" || kbID == "" || docID == "" {
		c.JSON(http.StatusOK, res.CodeOf(code.CodeInvalidParams))
		return
	}
	doc, err := knowledge.GetDocument(kbID, docID, username)
	if err != nil {
		log.Println("GetDocStatus fail ", err)
		c.JSON(http.StatusOK, res.CodeOf(code.CodeServerBusy))
		return
	}
	res.Success()
	res.Doc = doc
	c.JSON(http.StatusOK, res)
}

func DeleteDoc(c *gin.Context) {
	res := new(controller.Response)
	username := c.GetString("userName")
	kbID := c.Param("kbId")
	docID := c.Param("docId")
	if username == "" || kbID == "" || docID == "" {
		c.JSON(http.StatusOK, res.CodeOf(code.CodeInvalidParams))
		return
	}
	if err := knowledge.DeleteDocument(kbID, docID, username); err != nil {
		log.Println("DeleteDoc fail ", err)
		c.JSON(http.StatusOK, res.CodeOf(code.CodeServerBusy))
		return
	}
	res.Success()
	c.JSON(http.StatusOK, res)
}

type (
	SetACLRequest struct {
		DeptIDs []int64 `json:"deptIds"` // 覆盖式授权；空数组=清除
	}
	ACLResponse struct {
		controller.Response
		DeptIDs []int64 `json:"deptIds,omitempty"`
	}
)

// SetDocACL 覆盖式设置文档跨部门授权
func SetDocACL(c *gin.Context) {
	res := new(ACLResponse)
	username := c.GetString("userName")
	kbID := c.Param("kbId")
	docID := c.Param("docId")
	if username == "" || kbID == "" || docID == "" {
		c.JSON(http.StatusOK, res.CodeOf(code.CodeInvalidParams))
		return
	}
	req := new(SetACLRequest)
	if err := c.ShouldBindJSON(req); err != nil {
		c.JSON(http.StatusOK, res.CodeOf(code.CodeInvalidParams))
		return
	}
	deptIDs, err := knowledge.SetDocumentACL(kbID, docID, username, req.DeptIDs)
	if err != nil {
		log.Println("SetDocACL fail ", err)
		c.JSON(http.StatusOK, controller.Response{StatusCode: code.CodeServerBusy, StatusMsg: err.Error()})
		return
	}
	res.Success()
	res.DeptIDs = deptIDs
	c.JSON(http.StatusOK, res)
}

// GetDocACL 查询文档授权部门
func GetDocACL(c *gin.Context) {
	res := new(ACLResponse)
	username := c.GetString("userName")
	kbID := c.Param("kbId")
	docID := c.Param("docId")
	if username == "" || kbID == "" || docID == "" {
		c.JSON(http.StatusOK, res.CodeOf(code.CodeInvalidParams))
		return
	}
	deptIDs, err := knowledge.GetDocumentACL(kbID, docID, username)
	if err != nil {
		log.Println("GetDocACL fail ", err)
		c.JSON(http.StatusOK, res.CodeOf(code.CodeServerBusy))
		return
	}
	res.Success()
	res.DeptIDs = deptIDs
	c.JSON(http.StatusOK, res)
}
