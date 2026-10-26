package main

// 这是一个**独立的小程序**，不属于服务进程。
// 用法：go run ./scripts/seed
//
// 为什么单独写而不是塞进服务启动流程？
// 因为「造测试数据」是一次性动作，不该每次启动都跑（否则你删掉的数据会一直复活）。

import (
	"fmt"
	"math/rand"

	"mall-backend/internal/config"
	"mall-backend/internal/model"
	"mall-backend/pkg/db"
	"mall-backend/pkg/logger"
	"mall-backend/pkg/money"
)

func main() {
	cfg := config.MustLoad()
	logger.Init("dev")

	gdb, err := db.Open(cfg.DBDSN, true)
	if err != nil {
		panic("数据库连接失败: " + err.Error())
	}
	if err := model.Migrate(gdb); err != nil {
		panic("建表失败: " + err.Error())
	}

	// 固定种子，保证每次生成的 50 条数据完全一样。
	// 用随机种子的话，你排查问题时数据每次都在变，没法复现。
	rnd := rand.New(rand.NewSource(42))

	categories := []model.Category{
		{Name: "手机数码", Sort: 1},
		{Name: "家用电器", Sort: 2},
		{Name: "服饰鞋包", Sort: 3},
		{Name: "图书文娱", Sort: 4},
		{Name: "食品生鲜", Sort: 5},
	}
	for i := range categories {
		if err := gdb.Where("name = ?", categories[i].Name).
			FirstOrCreate(&categories[i]).Error; err != nil {
			panic("写入分类失败: " + err.Error())
		}
	}
	fmt.Printf("分类就绪：%d 个\n", len(categories))

	prefixes := []string{"无线", "便携", "智能", "经典", "轻奢", "专业", "迷你", "旗舰"}
	nouns := []string{"耳机", "水杯", "背包", "台灯", "键盘", "外套", "笔记本", "音箱"}

	created := 0
	for i := 0; i < 50; i++ {
		cat := categories[i%len(categories)]
		name := fmt.Sprintf("%s%s %02d", prefixes[rnd.Intn(len(prefixes))], nouns[rnd.Intn(len(nouns))], i+1)

		p := model.Product{
			CategoryID:  cat.ID,
			Name:        name,
			Description: fmt.Sprintf("%s，正品保障，七天无理由退换。", name),
			// 价格范围 9.90 ~ 999.00 元。注意这里是「分」。
			PriceCents: money.Yuan(int64(10 + rnd.Intn(990))),
			Stock:      rnd.Intn(100) + 1,
			Status:     model.ProductStatusOnSale,
			CoverURL:   fmt.Sprintf("https://picsum.photos/seed/%d/400/400", i),
			Sales:      rnd.Intn(500),
		}
		// 每 10 个商品下架 1 个，方便你测试「已下架商品不能下单」这条规则。
		if i%10 == 9 {
			p.Status = model.ProductStatusOffline
		}

		if err := gdb.Create(&p).Error; err != nil {
			panic("写入商品失败: " + err.Error())
		}
		created++
	}

	fmt.Printf("商品就绪：%d 条（其中 5 条为已下架）\n", created)
	fmt.Println("完成。现在可以 go run ./cmd/server 了。")
}
