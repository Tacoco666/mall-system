package money

import (
	"database/sql/driver"
	"fmt"
	"strconv"
	"strings"
)

// Money 表示金额，单位是「分」。
//
// 为什么不用 float64？
//
//	0.1 + 0.2 != 0.3
//
// 浮点数存不下 0.1 的精确值，金额只要出现 1 分钱的误差，对账就永远对不平。
// 业界做法：内部一律用整数存最小货币单位（分），只在**展示**的那一刻转成元。
//
// 任何涉及钱的代码，都不应该出现 float。
type Money int64

// Yuan 把「元」转成「分」：Yuan(12) == 12 元。
// 传 float 进金额是危险的，所以这里只接受整数元。
func Yuan(v int64) Money { return Money(v * 100) }

// ParseYuan 解析前端传来的「12.34」这种字符串。
//
// 注意：**不要**用 strconv.ParseFloat 再乘 100，
// 12.34 * 100 在浮点下可能得到 1233.9999...，取整就变成了 1233 分（少 1 分钱）。
func ParseYuan(s string) (Money, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("金额不能为空")
	}
	neg := false
	if strings.HasPrefix(s, "-") {
		neg, s = true, s[1:]
	}
	intPart, fracPart, hasFrac := strings.Cut(s, ".")
	if intPart == "" {
		intPart = "0"
	}
	yuan, err := strconv.ParseInt(intPart, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("金额格式错误: %q", s)
	}
	var cents int64
	if hasFrac {
		if len(fracPart) > 2 {
			return 0, fmt.Errorf("金额最多两位小数: %q", s)
		}
		for len(fracPart) < 2 {
			fracPart += "0"
		}
		cents, err = strconv.ParseInt(fracPart, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("金额格式错误: %q", s)
		}
	}
	m := Money(yuan*100 + cents)
	if neg {
		m = -m
	}
	return m, nil
}

// String 返回 "12.34" 这种展示形式。实现了 fmt.Stringer，
// 所以 fmt.Println(m) 不会打印出裸的 1234。
func (m Money) String() string {
	sign := ""
	v := int64(m)
	if v < 0 {
		sign, v = "-", -v
	}
	return fmt.Sprintf("%s%d.%02d", sign, v/100, v%100)
}

// Mul 计算「单价 × 数量」。金额和数量的乘法必须走这里，
// 不要在外面直接 m * Money(qty)——那样语义就乱了。
func (m Money) Mul(qty int) Money { return m * Money(qty) }

func (m Money) Add(o Money) Money { return m + o }

func (m Money) IsZero() bool { return m == 0 }

// Value / Scan 让 GORM（以及 database/sql）能把 Money 存成 BIGINT 再读回来。
// 没有这两个方法，自定义类型落库时会报 "unsupported type"。
func (m Money) Value() (driver.Value, error) { return int64(m), nil }

func (m *Money) Scan(src any) error {
	switch v := src.(type) {
	case nil:
		*m = 0
	case int64:
		*m = Money(v)
	case []byte:
		n, err := strconv.ParseInt(string(v), 10, 64)
		if err != nil {
			return fmt.Errorf("无法把 %q 解析为金额", string(v))
		}
		*m = Money(n)
	case string:
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return fmt.Errorf("无法把 %q 解析为金额", v)
		}
		*m = Money(n)
	default:
		return fmt.Errorf("无法把 %T 解析为金额", src)
	}
	return nil
}
