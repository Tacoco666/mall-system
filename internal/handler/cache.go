package handler

import (
	"github.com/gin-gonic/gin"

	appcache "mall-backend/pkg/cache"
	"mall-backend/pkg/response"
)

type CacheStatsProvider interface {
	Stats() appcache.ProductCacheStats
}

type CacheHandler struct {
	productCache CacheStatsProvider
}

func NewCacheHandler(productCache CacheStatsProvider) *CacheHandler {
	return &CacheHandler{productCache: productCache}
}

// Stats GET /api/v1/admin/cache/stats
func (h *CacheHandler) Stats(c *gin.Context) {
	if h == nil || h.productCache == nil {
		response.OK(c, appcache.ProductCacheStats{})
		return
	}

	response.OK(c, h.productCache.Stats())
}
