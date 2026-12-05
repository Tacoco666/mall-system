package handler

import (
	"github.com/gin-gonic/gin"

	"mall-backend/internal/dto"
	"mall-backend/internal/middleware"
	"mall-backend/internal/service"
	"mall-backend/pkg/errcode"
	"mall-backend/pkg/response"
)

type CouponHandler struct {
	svc *service.CouponService
}

func NewCouponHandler(svc *service.CouponService) *CouponHandler {
	return &CouponHandler{svc: svc}
}

func (h *CouponHandler) Receive(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	result, err := h.svc.Receive(c.Request.Context(), middleware.CurrentUserID(c), id)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, result)
}

func (h *CouponHandler) Mine(c *gin.Context) {
	var query dto.MyCouponsQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		response.Fail(c, errcode.ErrInvalidParam)
		return
	}
	result, err := h.svc.Mine(c.Request.Context(), middleware.CurrentUserID(c), query)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, result)
}

func (h *CouponHandler) Usable(c *gin.Context) {
	var query dto.UsableCouponsQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		response.Fail(c, errcode.ErrInvalidParam)
		return
	}
	result, err := h.svc.Usable(c.Request.Context(), middleware.CurrentUserID(c), *query.TotalCents)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, result)
}

func (h *CouponHandler) Create(c *gin.Context) {
	var req dto.CreateCouponReq
	if !bindJSON(c, &req) {
		return
	}
	result, err := h.svc.Create(c.Request.Context(), req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Created(c, result)
}

func (h *CouponHandler) SetStatus(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req dto.SetCouponStatusReq
	if !bindJSON(c, &req) {
		return
	}
	if err := h.svc.SetStatus(c.Request.Context(), id, req); err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, gin.H{"id": id, "status": *req.Status})
}
