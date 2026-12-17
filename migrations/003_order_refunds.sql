CREATE TABLE order_refunds (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
    refund_no VARCHAR(32) NOT NULL,
    order_id BIGINT UNSIGNED NOT NULL,
    user_id BIGINT UNSIGNED NOT NULL,
    amount_cents BIGINT NOT NULL,
    reason VARCHAR(255) NOT NULL,
    admin_remark VARCHAR(255) NOT NULL DEFAULT '',
    status TINYINT NOT NULL DEFAULT 10,
    rejected_at DATETIME(3) NULL,
    refunded_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL,
    updated_at DATETIME(3) NOT NULL,
    UNIQUE KEY uni_order_refunds_refund_no (refund_no),
    KEY idx_order_refunds_order_id (order_id),
    KEY idx_order_refunds_user_id (user_id),
    KEY idx_order_refunds_status (status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
