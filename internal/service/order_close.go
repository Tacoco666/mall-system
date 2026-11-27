package service

import (
	"context"
	"fmt"
	"time"

	"mall-backend/internal/model"
	"mall-backend/internal/repository"
	"mall-backend/pkg/logger"
)

const expiredOrderBatchSize = 100

// CloseExpiredOrders processes a single batch, committing each order independently.
func (s *OrderService) CloseExpiredOrders(ctx context.Context) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if !model.CanTransit(model.OrderStatusPending, model.OrderStatusCancelled) {
		return 0, fmt.Errorf("order state machine does not permit timeout cancellation")
	}

	ids, err := s.repo.ListExpiredOrderIDs(ctx, expiredOrderBatchSize)
	if err != nil {
		return 0, fmt.Errorf("list expired orders: %w", err)
	}

	var closed, failed int
	var firstErr error
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return closed, err
		}
		var updated bool
		err := s.repo.Transaction(ctx, func(tx repository.OrderTx) error {
			items, changed, err := tx.CancelExpiredOrder(ctx, id)
			if err != nil || !changed {
				return err
			}
			updated = true
			return restoreOrderInventory(ctx, tx, items)
		})
		if err != nil {
			failed++
			if firstErr == nil {
				firstErr = fmt.Errorf("order %d: %w", id, err)
			}
		} else if updated {
			closed++
		}
	}
	if firstErr != nil {
		return closed, fmt.Errorf("failed to close %d expired orders (first failure: %w)", failed, firstErr)
	}
	return closed, nil
}

// RunOrderCloser blocks until cancellation. The interval is validated by config.
func (s *OrderService) RunOrderCloser(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			closed, err := s.CloseExpiredOrders(ctx)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				logger.Warn("Order timeout sweep failed", "closed", closed, "err", err)
			} else {
				logger.Info("Order timeout sweep finished", "closed", closed)
			}
		}
	}
}
