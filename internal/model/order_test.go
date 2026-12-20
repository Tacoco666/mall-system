package model

import "testing"

func TestOrderRefundTransitions(t *testing.T) {
	for _, from := range []int8{
		OrderStatusPaid,
		OrderStatusShipped,
		OrderStatusCompleted,
	} {
		if !CanTransit(from, OrderStatusRefunded) {
			t.Errorf("CanTransit(%d, %d) = false, want true", from, OrderStatusRefunded)
		}
	}

	for _, from := range []int8{
		OrderStatusPending,
		OrderStatusCancelled,
		OrderStatusRefunded,
	} {
		if CanTransit(from, OrderStatusRefunded) {
			t.Errorf("CanTransit(%d, %d) = true, want false", from, OrderStatusRefunded)
		}
	}

	for _, to := range []int8{
		OrderStatusPending,
		OrderStatusPaid,
		OrderStatusShipped,
		OrderStatusCompleted,
		OrderStatusCancelled,
		OrderStatusRefunded,
	} {
		if CanTransit(OrderStatusRefunded, to) {
			t.Errorf("refunded order can transit to %d", to)
		}
	}
}
