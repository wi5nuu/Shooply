package main

import (
	"context"
	"fmt"
	"log"

	"github.com/jmoiron/sqlx"
	_ "github.com/lib/pq"
	"github.com/redis/go-redis/v9"
	"github.com/shopee-clone/backend/pkg/config"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}

	// DB connection
	dsn := cfg.Database.DSN()
	db, err := sqlx.Connect("postgres", dsn)
	if err != nil {
		log.Fatalf("DB failed: %v", err)
	}
	defer db.Close()

	// Redis connection
	rdb := redis.NewClient(&redis.Options{
		Addr:     cfg.Redis.Addr(), // Uses Host:Port from config
		Password: cfg.Redis.Password,
		DB:       cfg.Redis.DB,
	})

	ctx := context.Background()

	var variants []struct {
		ID    string `db:"id"`
		Stock int    `db:"stock"`
	}
	err = db.SelectContext(ctx, &variants, "SELECT id, stock FROM public.product_variants")
	if err != nil {
		log.Fatalf("Select failed: %v", err)
	}

	fmt.Printf("Warming cache for %d variants...\n", len(variants))
	for _, v := range variants {
		key := "stock:" + v.ID
		err := rdb.Set(ctx, key, v.Stock, 0).Err()
		if err != nil {
			fmt.Printf("❌ Failed for %s: %v\n", v.ID, err)
		} else {
			fmt.Printf("✅ Set %s = %d\n", key, v.Stock)
		}
	}
	fmt.Println("Done!")
}
