package handler

import (
	"github.com/gin-gonic/gin"

	"mall-backend/internal/dto"
	"mall-backend/internal/middleware"
	"mall-backend/internal/service"
	"mall-backend/pkg/errcode"
	"mall-backend/pkg/response"
)

type CartHandler struct {
	svc *service.CartService
}

func NewCartHandler(svc *service.CartService) *CartHandler {
	return &CartHandler{svc: svc}
}

// List GET /api/v1/cart
func (h *CartHandler) List(c *gin.Context) {
	userID := middleware.CurrentUserID(c)
	if userID == 0 {
		response.Fail(c, errcode.ErrUnauthorized)
		return
	}

	cart, err := h.svc.List(c.Request.Context(), userID)
	if err != nil {
		response.Fail(c, err)
		return
	}

	response.OK(c, cart)
}

// Add POST /api/v1/cart/items
func (h *CartHandler) Add(c *gin.Context) {
	userID := middleware.CurrentUserID(c)
	if userID == 0 {
		response.Fail(c, errcode.ErrUnauthorized)
		return
	}

	var req dto.AddCartItemReq
	if !bindJSON(c, &req) {
		return
	}

	item, err := h.svc.Add(c.Request.Context(), userID, req)
	if err != nil {
		response.Fail(c, err)
		return
	}

	response.OK(c, item)
}

// Update PATCH /api/v1/cart/items/:id
func (h *CartHandler) Update(c *gin.Context) {
	userID := middleware.CurrentUserID(c)
	if userID == 0 {
		response.Fail(c, errcode.ErrUnauthorized)
		return
	}

	id, ok := pathID(c)
	if !ok {
		return
	}

	var req dto.UpdateCartItemReq
	if !bindJSON(c, &req) {
		return
	}

	item, err := h.svc.Update(c.Request.Context(), userID, id, req)
	if err != nil {
		response.Fail(c, err)
		return
	}

	response.OK(c, item)
}

// Delete DELETE /api/v1/cart/items/:id
func (h *CartHandler) Delete(c *gin.Context) {
	userID := middleware.CurrentUserID(c)
	if userID == 0 {
		response.Fail(c, errcode.ErrUnauthorized)
		return
	}

	id, ok := pathID(c)
	if !ok {
		return
	}

	if err := h.svc.Delete(c.Request.Context(), userID, id); err != nil {
		response.Fail(c, err)
		return
	}

	response.OK(c, nil)
}
