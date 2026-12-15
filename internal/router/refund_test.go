package router

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mall-backend/internal/dto"
	"mall-backend/internal/model"
	"mall-backend/internal/repository"
	"mall-backend/internal/service"
	"mall-backend/pkg/errcode"
	appjwt "mall-backend/pkg/jwt"
)

func requestRefund(t *testing.T, r http.Handler, method, path, role, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if role != "" {
		token, err := appjwt.Sign(7, role, testJWTSecret, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func checkRefundResponse(t *testing.T, w *httptest.ResponseRecorder, status, code int) json.RawMessage {
	t.Helper()
	var resp struct {
		Code int             `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if w.Code != status || json.Unmarshal(w.Body.Bytes(), &resp) != nil || resp.Code != code {
		t.Fatalf("want HTTP %d, code %d; got HTTP %d: %s", status, code, w.Code, w.Body.String())
	}
	return resp.Data
}

func TestRefundRouteAuthorization(t *testing.T) {
	r := newTestRouter()
	for _, tc := range []struct {
		method, path string
		admin        bool
	}{
		{http.MethodPost, "/api/v1/orders/test-order/refunds", false},
		{http.MethodGet, "/api/v1/orders/test-order/refunds", false},
		{http.MethodGet, "/api/v1/admin/refunds", true},
		{http.MethodPost, "/api/v1/admin/refunds/RF-test/reject", true},
		{http.MethodPost, "/api/v1/admin/refunds/RF-test/approve", true},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			w := requestRefund(t, r, tc.method, tc.path, "", `{}`)
			checkRefundResponse(t, w, http.StatusUnauthorized, errcode.ErrUnauthorized.Code)
			if tc.admin {
				w = requestRefund(t, r, tc.method, tc.path, model.RoleUser, `{}`)
				checkRefundResponse(t, w, http.StatusForbidden, errcode.ErrForbidden.Code)
			}
		})
	}
}

func TestRefundRoutesRejectInvalidInput(t *testing.T) {
	r := newTestRouter()
	for _, tc := range []struct {
		name, method, path, role, body string
	}{
		{"missing reason", http.MethodPost, "/api/v1/orders/test-order/refunds", model.RoleUser, `{}`},
		{"blank reason", http.MethodPost, "/api/v1/orders/test-order/refunds", model.RoleUser, `{"reason":"   "}`},
		{"malformed JSON", http.MethodPost, "/api/v1/orders/test-order/refunds", model.RoleUser, `{`},
		{"invalid status", http.MethodGet, "/api/v1/admin/refunds?status=95", model.RoleAdmin, ""},
		{"invalid page", http.MethodGet, "/api/v1/admin/refunds?page=abc", model.RoleAdmin, ""},
		{"missing rejection remark", http.MethodPost, "/api/v1/admin/refunds/RF-test/reject", model.RoleAdmin, `{}`},
		{"blank approval remark", http.MethodPost, "/api/v1/admin/refunds/RF-test/approve", model.RoleAdmin, `{"admin_remark":"   "}`},
		{"incomplete callback", http.MethodPost, "/api/v1/payments/mock/refund/notify", "", `{}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := requestRefund(t, r, tc.method, tc.path, tc.role, tc.body)
			checkRefundResponse(t, w, http.StatusBadRequest, errcode.ErrInvalidParam.Code)
		})
	}
}

type refundRouteRepo struct {
	service.RefundRepository
	transaction func(context.Context, func(repository.RefundTx) error) error
	history     func(string, uint64) ([]model.OrderRefund, error)
	list        func(*int8, int, int) ([]repository.RefundAdminListRow, map[uint64]string, int64, error)
}

func (r refundRouteRepo) Transaction(ctx context.Context, fn func(repository.RefundTx) error) error {
	return r.transaction(ctx, fn)
}

func (r refundRouteRepo) ListByOrderNoAndUserID(_ context.Context, orderNo string, userID uint64) ([]model.OrderRefund, error) {
	return r.history(orderNo, userID)
}

func (r refundRouteRepo) ListForAdmin(_ context.Context, status *int8, page, size int) ([]repository.RefundAdminListRow, map[uint64]string, int64, error) {
	return r.list(status, page, size)
}

func TestRefundHistoryRouteOwnershipAndEmptyList(t *testing.T) {
	repo := refundRouteRepo{history: func(orderNo string, userID uint64) ([]model.OrderRefund, error) {
		if userID != 7 {
			t.Fatalf("got user ID %d, want JWT user 7", userID)
		}
		if orderNo != "own-order" {
			return nil, repository.ErrNotFound
		}
		return nil, nil
	}}
	r := newTestRouterWithRefundRepo(nil, nil, repo)
	w := requestRefund(t, r, http.MethodGet, "/api/v1/orders/own-order/refunds", model.RoleUser, "")
	data := checkRefundResponse(t, w, http.StatusOK, 0)
	var resp dto.OrderRefundListResp
	if err := json.Unmarshal(data, &resp); err != nil || resp.List == nil || len(resp.List) != 0 || resp.Total != 0 {
		t.Fatalf("want empty list and zero total: %s", data)
	}
	w = requestRefund(t, r, http.MethodGet, "/api/v1/orders/other-order/refunds", model.RoleUser, "")
	checkRefundResponse(t, w, http.StatusNotFound, errcode.ErrOrderNotFound.Code)
}

func TestAdminRefundListRoute(t *testing.T) {
	repo := refundRouteRepo{list: func(status *int8, page, size int) ([]repository.RefundAdminListRow, map[uint64]string, int64, error) {
		if status == nil || *status != model.RefundStatusPending || page != 2 || size != 100 {
			t.Fatalf("unexpected query: status=%v page=%d size=%d", status, page, size)
		}
		return []repository.RefundAdminListRow{{
			RefundNo: "RF-test", OrderNo: "test-order", UserID: 7,
			AmountCents: 9900, Reason: "duplicate", Status: model.RefundStatusPending,
		}}, map[uint64]string{7: "13800138001"}, 101, nil
	}}
	r := newTestRouterWithRefundRepo(nil, nil, repo)
	w := requestRefund(t, r, http.MethodGet, "/api/v1/admin/refunds?status=10&page=2&page_size=999", model.RoleAdmin, "")
	data := checkRefundResponse(t, w, http.StatusOK, 0)
	var resp dto.AdminRefundListResp
	if err := json.Unmarshal(data, &resp); err != nil || resp.Total != 101 || len(resp.List) != 1 {
		t.Fatalf("unexpected list: %s", data)
	}
	item := resp.List[0]
	if item.RefundNo != "RF-test" || item.OrderNo != "test-order" || item.Phone != "13800138001" || item.AmountCents != 9900 {
		t.Fatalf("unexpected refund: %+v", item)
	}
}

type refundRouteTx struct {
	repository.RefundTx
	order   model.Order
	refund  model.OrderRefund
	missing bool
}

func (tx *refundRouteTx) OrderForUpdate(_ context.Context, orderNo string, userID uint64) (*model.Order, error) {
	if orderNo != tx.order.OrderNo || userID != tx.order.UserID {
		return nil, repository.ErrNotFound
	}
	return &tx.order, nil
}

func (tx *refundRouteTx) HasActiveRefund(context.Context, uint64) (bool, error) {
	return false, nil
}

func (tx *refundRouteTx) CreateRefund(_ context.Context, refund *model.OrderRefund) error {
	tx.refund = *refund
	return nil
}

func (tx *refundRouteTx) RefundOrderID(_ context.Context, refundNo string) (uint64, error) {
	if tx.missing || refundNo != tx.refund.RefundNo {
		return 0, repository.ErrNotFound
	}
	return tx.refund.OrderID, nil
}

func (tx *refundRouteTx) OrderByIDForUpdate(context.Context, uint64) (*model.Order, error) {
	return &tx.order, nil
}

func (tx *refundRouteTx) RefundForUpdate(_ context.Context, refundNo string) (*model.OrderRefund, error) {
	if refundNo != tx.refund.RefundNo {
		return nil, repository.ErrNotFound
	}
	return &tx.refund, nil
}

func (tx *refundRouteTx) TransitionRefund(_ context.Context, id uint64, from, to int8, remark string, rejectedAt, refundedAt *time.Time) (bool, error) {
	if id != tx.refund.ID || from != tx.refund.Status {
		return false, nil
	}
	tx.refund.Status, tx.refund.AdminRemark = to, remark
	tx.refund.RejectedAt, tx.refund.RefundedAt = rejectedAt, refundedAt
	return true, nil
}

func TestRefundApplyAndReviewRoutes(t *testing.T) {
	for _, action := range []string{"apply", "approve", "reject"} {
		t.Run(action, func(t *testing.T) {
			tx := &refundRouteTx{
				order:  model.Order{ID: 1, OrderNo: "test-order", UserID: 7, TotalCents: 9900, Status: model.OrderStatusPaid},
				refund: model.OrderRefund{ID: 2, RefundNo: "RF-test", OrderID: 1, UserID: 7, AmountCents: 9900, Status: model.RefundStatusPending},
			}
			repo := refundRouteRepo{transaction: func(ctx context.Context, fn func(repository.RefundTx) error) error {
				return fn(tx)
			}}
			path, role, body := "/api/v1/orders/test-order/refunds", model.RoleUser, `{"reason":" duplicate "}`
			wantStatus := model.RefundStatusPending
			if action != "apply" {
				path, role, body = "/api/v1/admin/refunds/RF-test/"+action, model.RoleAdmin, `{"admin_remark":" checked "}`
				wantStatus = model.RefundStatusProcessing
				if action == "reject" {
					wantStatus = model.RefundStatusRejected
				}
			}
			r := newTestRouterWithRefundRepo(nil, nil, repo)
			w := requestRefund(t, r, http.MethodPost, path, role, body)
			data := checkRefundResponse(t, w, http.StatusOK, 0)
			var resp struct {
				RefundNo string `json:"refund_no"`
				Status   int8   `json:"status"`
			}
			if err := json.Unmarshal(data, &resp); err != nil || resp.RefundNo != tx.refund.RefundNo || resp.Status != wantStatus {
				t.Fatalf("unexpected response: %s", data)
			}
			if tx.order.Status != model.OrderStatusPaid || tx.refund.Status != wantStatus {
				t.Fatalf("unexpected order/refund states: %+v %+v", tx.order, tx.refund)
			}
			if action == "apply" {
				if tx.refund.Reason != "duplicate" || tx.refund.UserID != 7 || tx.refund.AmountCents != 9900 {
					t.Fatalf("unexpected application: %+v", tx.refund)
				}
			} else if tx.refund.AdminRemark != "checked" {
				t.Fatalf("unexpected review remark: %q", tx.refund.AdminRemark)
			}
		})
	}
}

func TestRefundNotifyRouteUsesSignatureWithoutJWT(t *testing.T) {
	tx := &refundRouteTx{missing: true}
	calls := 0
	repo := refundRouteRepo{transaction: func(ctx context.Context, fn func(repository.RefundTx) error) error {
		calls++
		return fn(tx)
	}}
	r := newTestRouterWithRefundRepo(nil, nil, repo)
	body := `{"refund_no":"RF-test","amount_cents":9900,"refunded_at":"2026-12-15T12:00:00+08:00","nonce":"test-nonce","sign":"SIGN"}`
	w := requestRefund(t, r, http.MethodPost, "/api/v1/payments/mock/refund/notify", "", strings.Replace(body, "SIGN", "wrong", 1))
	checkRefundResponse(t, w, http.StatusBadRequest, errcode.ErrPaySignInvalid.Code)
	if calls != 0 {
		t.Fatal("invalid signature reached repository")
	}

	mac := hmac.New(sha256.New, []byte("test-pay-secret"))
	_, _ = mac.Write([]byte("refund|RF-test|9900|2026-12-15T12:00:00+08:00|test-nonce"))
	sign := hex.EncodeToString(mac.Sum(nil))
	w = requestRefund(t, r, http.MethodPost, "/api/v1/payments/mock/refund/notify", "", strings.Replace(body, "SIGN", sign, 1))
	checkRefundResponse(t, w, http.StatusNotFound, errcode.ErrRefundNotFound.Code)
	if calls != 1 {
		t.Fatalf("valid signature reached repository %d times, want 1", calls)
	}
}
