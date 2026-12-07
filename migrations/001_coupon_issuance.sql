CREATE TABLE coupons (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
    name VARCHAR(128) NOT NULL,
    threshold_cents BIGINT NOT NULL,
    discount_cents BIGINT NOT NULL,
    total_count BIGINT NOT NULL,
    issued_count BIGINT NOT NULL DEFAULT 0,
    valid_from DATETIME(3) NOT NULL,
    valid_until DATETIME(3) NOT NULL,
    status TINYINT NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE user_coupons (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
    user_id BIGINT UNSIGNED NOT NULL,
    coupon_id BIGINT UNSIGNED NOT NULL,
    status TINYINT NOT NULL,
    used_order_no VARCHAR(32) NULL,
    used_at DATETIME(3) NULL,
    received_at DATETIME(3) NOT NULL,
    slot_returned BOOLEAN NOT NULL DEFAULT FALSE,
    UNIQUE KEY ux_user_coupon (user_id, coupon_id),
    UNIQUE KEY ux_coupon_order (used_order_no)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
