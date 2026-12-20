package errcode

import (
	"errors"
	"fmt"
	"net/http"
)

// Error 是业务错误。它同时携带三样东西：
//
//	Code     —— 给前端看的业务码（前端靠它判断该弹什么提示）
//	Message  —— 给人看的提示文案
//	HTTPCode —— 给 HTTP 层用的状态码
//
// 为什么要区分「业务码」和「HTTP 状态码」？
// 因为 HTTP 状态码只有几十个，表达不了「库存不足」「订单状态不允许取消」这类细分原因，
// 而前端必须能精确区分。业界通行做法是：HTTP 状态码表达大类，业务码表达细分。
type Error struct {
	Code     int
	Message  string
	HTTPCode int
}

func (e *Error) Error() string {
	return fmt.Sprintf("[%d] %s", e.Code, e.Message)
}

func New(code int, message string, httpCode int) *Error {
	return &Error{Code: code, Message: message, HTTPCode: httpCode}
}

// 错误码分段约定（必须遵守，否则项目一大就会乱）：
//
//	0        成功
//	10xxx    通用 / 参数 / 鉴权
//	20xxx    用户
//	30xxx    商品 / 库存
//	40xxx    购物车
//	50xxx    订单 / 支付
//	60xxx    优惠券
//
// 新增错误时先想清楚属于哪一段，不要随手写 40001。
var (
	ErrInternal     = New(10000, "服务器内部错误", http.StatusInternalServerError)
	ErrInvalidParam = New(10001, "参数错误", http.StatusBadRequest)
	ErrUnauthorized = New(10002, "未登录或登录已过期", http.StatusUnauthorized)
	ErrForbidden    = New(10003, "没有权限执行该操作", http.StatusForbidden)
	ErrNotFound     = New(10004, "资源不存在", http.StatusNotFound)
	ErrTooManyReq   = New(10005, "请求过于频繁，请稍后再试", http.StatusTooManyRequests)

	ErrUserExists    = New(20001, "该手机号已注册", http.StatusConflict)
	ErrUserNotFound  = New(20002, "用户不存在", http.StatusNotFound)
	ErrPasswordWrong = New(20003, "手机号或密码错误", http.StatusUnauthorized)

	ErrProductNotFound  = New(30001, "商品不存在", http.StatusNotFound)
	ErrProductOffline   = New(30002, "商品已下架", http.StatusConflict)
	ErrStockNotEnough   = New(30003, "库存不足", http.StatusConflict)
	ErrCategoryExists   = New(30004, "分类名已存在", http.StatusConflict)
	ErrCategoryNotEmpty = New(30005, "该分类下还有商品，不能删除", http.StatusConflict)

	ErrCartItemNotFound = New(40001, "购物车中没有该商品", http.StatusNotFound)
	ErrCartEmpty        = New(40002, "购物车为空，无法下单", http.StatusBadRequest)

	ErrOrderNotFound  = New(50001, "订单不存在", http.StatusNotFound)
	ErrOrderStatus    = New(50002, "订单状态不允许该操作", http.StatusConflict)
	ErrOrderNotYours  = New(50003, "不能操作他人的订单", http.StatusForbidden)
	ErrPaySignInvalid = New(50004, "支付签名校验失败", http.StatusBadRequest)
	ErrRefundExists   = New(50005, "该订单已有退款申请", http.StatusConflict)
	ErrRefundNotFound = New(50006, "退款记录不存在", http.StatusNotFound)
	ErrRefundStatus   = New(50007, "退款状态不允许该操作", http.StatusConflict)

	ErrCouponNotFound    = New(60001, "优惠券不存在", http.StatusNotFound)
	ErrCouponSoldOut     = New(60002, "优惠券已领完", http.StatusConflict)
	ErrCouponReceived    = New(60003, "已领取过该优惠券", http.StatusConflict)
	ErrCouponUnavailable = New(60004, "优惠券不可用", http.StatusConflict)
	ErrCouponThreshold   = New(60005, "未满足优惠券使用门槛", http.StatusBadRequest)
	ErrCouponInactive    = New(60006, "优惠券已停用或不在有效期", http.StatusConflict)
)

// From 把任意 error 归一化成 *Error。
//
// 约定：业务代码只返回上面定义的错误；没有匹配上的（例如数据库报错）
// 一律当成 500，且**不要把原始错误暴露给前端**——原始错误可能含表名、SQL、
// 甚至密码，只应该写进日志。
func From(err error) *Error {
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return ErrInternal
}
