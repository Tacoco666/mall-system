package db

import (
	"context"
	"time"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"mall-backend/pkg/logger"
)

// Open 建立 MySQL 连接池。
//
// 这里有两个新手最容易忽略的点：
//
//  1. gorm.Open 成功 **不等于** 数据库真的连上了（它是惰性的）。
//     所以下面必须 Ping 一次，否则服务会「启动成功但第一个请求就 500」。
//  2. 连接池参数不设，默认 MaxOpenConns 是「无限制」，
//     压测时会把 MySQL 的连接数打满，然后所有请求一起超时。
//
// debug=true 会打印每条 SQL（开发时有用），生产必须关掉：
// 它既拖慢性能，又会把 SQL 里的明文参数（手机号、密码哈希）写进日志。
func Open(dsn string, debug bool) (*gorm.DB, error) {
	logMode := gormlogger.Warn
	if debug {
		logMode = gormlogger.Info
	}

	gdb, err := gorm.Open(mysql.Open(dsn), &gorm.Config{
		Logger: gormlogger.Default.LogMode(logMode),
		// 把「唯一键冲突」翻译成 gorm.ErrDuplicatedKey，
		// 这样业务层不用去匹配 MySQL 的 1062 错误码。
		TranslateError: true,
	})
	if err != nil {
		return nil, err
	}

	sqlDB, err := gdb.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(50)
	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetConnMaxLifetime(time.Hour)
	sqlDB.SetConnMaxIdleTime(10 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := sqlDB.PingContext(ctx); err != nil {
		return nil, err
	}
	logger.Info("数据库连接成功")
	return gdb, nil
}
