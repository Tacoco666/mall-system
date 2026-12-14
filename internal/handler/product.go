package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"mall-backend/internal/dto"
	"mall-backend/internal/service"
	"mall-backend/pkg/errcode"
	"mall-backend/pkg/response"
)

type ProductHandler struct {
	svc *service.ProductService
}

func NewProductHandler(svc *service.ProductService) *ProductHandler {
	return &ProductHandler{svc: svc}
}

// List GET /api/v1/products
func (h *ProductHandler) List(c *gin.Context) {
	var q dto.ListProductQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		response.Fail(c, errcode.New(
			errcode.ErrInvalidParam.Code,
			"参数错误: "+err.Error(),
			http.StatusBadRequest,
		))
		return
	}

	list, total, err := h.svc.List(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, err)
		return
	}

	q.Normalize()
	response.Page(c, list, total, q.Page, q.PageSize)
}

// Get GET /api/v1/products/:id
func (h *ProductHandler) Get(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}

	item, cacheHit, err := h.svc.GetDetail(c.Request.Context(), id)
	if cacheHit {
		c.Header("X-Cache", "HIT")
	} else {
		c.Header("X-Cache", "MISS")
	}

	if err != nil {
		response.Fail(c, err)
		return
	}

	response.OK(c, item)
}

// Create POST /api/v1/products
func (h *ProductHandler) Create(c *gin.Context) {
	var req dto.CreateProductReq
	if !bindJSON(c, &req) {
		return
	}

	item, err := h.svc.Create(c.Request.Context(), req)
	if err != nil {
		response.Fail(c, err)
		return
	}

	response.Created(c, item)
}

// Update PUT /api/v1/products/:id
func (h *ProductHandler) Update(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}

	var req dto.UpdateProductReq
	if !bindJSON(c, &req) {
		return
	}

	item, err := h.svc.Update(c.Request.Context(), id, req)
	if err != nil {
		response.Fail(c, err)
		return
	}

	response.OK(c, item)
}

// Delete DELETE /api/v1/products/:id
func (h *ProductHandler) Delete(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}

	if err := h.svc.Delete(c.Request.Context(), id); err != nil {
		response.Fail(c, err)
		return
	}

	response.OK(c, nil)
}
