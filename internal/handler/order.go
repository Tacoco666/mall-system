package handler

import (
	"strings"

	"github.com/gin-gonic/gin"

	"mall-backend/internal/dto"
	"mall-backend/internal/middleware"
	"mall-backend/internal/service"
	"mall-backend/pkg/errcode"
	"mall-backend/pkg/response"
)

type OrderHandler struct {
	svc *service.OrderService
}

func NewOrderHandler(svc *service.OrderService) *OrderHandler {
	return &OrderHandler{svc: svc}
}

// Preview POST /api/v1/orders/preview
func (h *OrderHandler) Preview(c *gin.Context) {
	userID := middleware.CurrentUserID(c)
	if userID == 0 {
		response.Fail(c, errcode.ErrUnauthorized)
		return
	}

	var req dto.PreviewOrderReq
	if !bindJSON(c, &req) {
		return
	}

	result, err := h.svc.Preview(c.Request.Context(), userID, req)
	if err != nil {
		response.Fail(c, err)
		return
	}

	response.OK(c, result)
}

// Create POST /api/v1/orders
func (h *OrderHandler) Create(c *gin.Context) {
	userID := middleware.CurrentUserID(c)
	if userID == 0 {
		response.Fail(c, errcode.ErrUnauthorized)
		return
	}

	var req dto.CreateOrderReq
	if !bindJSON(c, &req) {
		return
	}

	result, err := h.svc.Create(c.Request.Context(), userID, req)
	if err != nil {
		response.Fail(c, err)
		return
	}

	response.OK(c, result)
}

// List GET /api/v1/orders
func (h *OrderHandler) List(c *gin.Context) {
	userID := middleware.CurrentUserID(c)
	if userID == 0 {
		response.Fail(c, errcode.ErrUnauthorized)
		return
	}

	var q dto.ListOrderQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		response.Fail(c, errcode.ErrInvalidParam)
		return
	}

	result, err := h.svc.List(c.Request.Context(), userID, q)
	if err != nil {
		response.Fail(c, err)
		return
	}

	response.OK(c, result)
}

func (h *OrderHandler) AdminList(c *gin.Context) {
	var q dto.AdminOrderListQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		response.Fail(c, errcode.ErrInvalidParam)
		return
	}

	result, err := h.svc.AdminList(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, result)
}

// Get GET /api/v1/orders/:id
// 路由里的 :id 按接口协议实际传的是订单号，不是数据库自增 ID。
func (h *OrderHandler) Get(c *gin.Context) {
	userID := middleware.CurrentUserID(c)
	if userID == 0 {
		response.Fail(c, errcode.ErrUnauthorized)
		return
	}

	orderNo := strings.TrimSpace(c.Param("id"))
	if orderNo == "" {
		response.Fail(c, errcode.ErrInvalidParam)
		return
	}

	result, err := h.svc.Get(c.Request.Context(), userID, orderNo)
	if err != nil {
		response.Fail(c, err)
		return
	}

	response.OK(c, result)
}

// Cancel POST /api/v1/orders/:id/cancel
func (h *OrderHandler) Cancel(c *gin.Context) {
	userID := middleware.CurrentUserID(c)
	if userID == 0 {
		response.Fail(c, errcode.ErrUnauthorized)
		return
	}

	orderNo := strings.TrimSpace(c.Param("id"))
	if orderNo == "" {
		response.Fail(c, errcode.ErrInvalidParam)
		return
	}

	result, err := h.svc.Cancel(c.Request.Context(), userID, orderNo)
	if err != nil {
		response.Fail(c, err)
		return
	}

	response.OK(c, result)
}
func (h *OrderHandler) Ship(c *gin.Context) {
	orderNo := strings.TrimSpace(c.Param("id"))
	if orderNo == "" {
		response.Fail(c, errcode.ErrInvalidParam)
		return
	}

	result, err := h.svc.Ship(c.Request.Context(), orderNo)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, result)
}

func (h *OrderHandler) Confirm(c *gin.Context) {
	orderNo := strings.TrimSpace(c.Param("id"))
	if orderNo == "" {
		response.Fail(c, errcode.ErrInvalidParam)
		return
	}

	result, err := h.svc.Confirm(c.Request.Context(), middleware.CurrentUserID(c), orderNo)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, result)
}

func (h *OrderHandler) MockNotify(c *gin.Context) {
	var req dto.PaymentNotifyReq
	if !bindJSON(c, &req) {
		return
	}
	result, err := h.svc.MockNotify(c.Request.Context(), req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, result)
}
