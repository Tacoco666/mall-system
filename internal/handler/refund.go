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

type RefundHandler struct {
	svc *service.RefundService
}

func NewRefundHandler(svc *service.RefundService) *RefundHandler {
	return &RefundHandler{svc: svc}
}

// Apply POST /api/v1/orders/:id/refunds; :id is the order number.
func (h *RefundHandler) Apply(c *gin.Context) {
	userID := middleware.CurrentUserID(c)
	if userID == 0 {
		response.Fail(c, errcode.ErrUnauthorized)
		return
	}

	var req dto.ApplyRefundReq
	if !bindJSON(c, &req) {
		return
	}
	result, err := h.svc.Apply(c.Request.Context(), userID, strings.TrimSpace(c.Param("id")), req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, result)
}

// List GET /api/v1/orders/:id/refunds.
func (h *RefundHandler) List(c *gin.Context) {
	userID := middleware.CurrentUserID(c)
	if userID == 0 {
		response.Fail(c, errcode.ErrUnauthorized)
		return
	}

	result, err := h.svc.List(c.Request.Context(), userID, strings.TrimSpace(c.Param("id")))
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, result)
}

// AdminList GET /api/v1/admin/refunds.
func (h *RefundHandler) AdminList(c *gin.Context) {
	var q dto.AdminRefundListQuery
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

// Reject POST /api/v1/admin/refunds/:id/reject; :id is the refund number.
func (h *RefundHandler) Reject(c *gin.Context) {
	var req dto.ReviewRefundReq
	if !bindJSON(c, &req) {
		return
	}
	result, err := h.svc.Reject(c.Request.Context(), strings.TrimSpace(c.Param("id")), req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, result)
}

// Approve POST /api/v1/admin/refunds/:id/approve.
func (h *RefundHandler) Approve(c *gin.Context) {
	var req dto.ReviewRefundReq
	if !bindJSON(c, &req) {
		return
	}
	result, err := h.svc.Approve(c.Request.Context(), strings.TrimSpace(c.Param("id")), req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, result)
}

// MockNotify POST /api/v1/payments/mock/refund/notify.
func (h *RefundHandler) MockNotify(c *gin.Context) {
	var req dto.RefundNotifyReq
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
