package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/google/uuid"
	"github.com/shopee-clone/backend/pkg/config"
	"github.com/shopee-clone/backend/pkg/database"
	"golang.org/x/crypto/bcrypt"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}

	db, err := database.NewPostgres(cfg.Database)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	ctx := context.Background()

	fmt.Println("🌱 Seeding database...")

	// 1. Seed Users
	adminID := uuid.New().String()
	sellerID := uuid.New().String()
	userID := uuid.New().String()

	pass, _ := bcrypt.GenerateFromPassword([]byte("password123"), 12)

	users := []struct {
		ID       string `db:"id"`
		Email    string `db:"email"`
		Password string `db:"password_hash"`
		Name     string `db:"full_name"`
		Role     string `db:"role"`
	}{
		{adminID, "admin@shopee.com", string(pass), "Admin User", "admin"},
		{sellerID, "seller@shopee.com", string(pass), "Elite Seller", "seller"},
		{userID, "user@shopee.com", string(pass), "Happy Buyer", "user"},
	}

	for _, u := range users {
		_, err = db.NamedExecContext(ctx, `INSERT INTO users (id, email, password_hash, full_name, role, is_verified) 
			VALUES (:id, :email, :password_hash, :full_name, :role, true) ON CONFLICT (email) DO NOTHING`, u)
		if err != nil {
			log.Printf("Error seeding user %s: %v", u.Email, err)
		}
	}

	// 2. Seed Categories
	catID := uuid.New().String()
	_, err = db.ExecContext(ctx, `INSERT INTO categories (id, name, slug, level) VALUES ($1, $2, $3, $4) ON CONFLICT (slug) DO NOTHING`, 
		catID, "Electronics", "electronics", 1)

	// 3. Seed Products
	for i := 1; i <= 5; i++ {
		pID := uuid.New().String()
		name := fmt.Sprintf("Premium Gadget %d", i)
		_, err = db.ExecContext(ctx, `INSERT INTO products (id, seller_id, category_id, name, description, base_price, status) 
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, 
			pID, sellerID, catID, name, "High-end electronic device with advanced features.", 999.99*float64(i), "active")
		
		// Variants
		for j := 1; j <= 2; j++ {
			vID := uuid.New().String()
			sku := fmt.Sprintf("SKU-%d-%d", i, j)
			vName := fmt.Sprintf("Variant %d", j)
			_, err = db.ExecContext(ctx, `INSERT INTO product_variants (id, product_id, sku, name, price, stock) 
				VALUES ($1, $2, $3, $4, $5, $6)`, 
				vID, pID, sku, vName, 999.99*float64(i), 100)
			
			// Stock
			_, err = db.ExecContext(ctx, `INSERT INTO stocks (variant_id, quantity) VALUES ($1, $2)`, vID, 100)
		}
	}

	// 4. Seed Vouchers
	_, err = db.ExecContext(ctx, `INSERT INTO vouchers (code, type, value, min_spend, quota, start_date, end_date) 
		VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT (code) DO NOTHING`, 
		"SHOPEE10", "percentage", 10.00, 100.00, 1000, time.Now(), time.Now().AddDate(0, 1, 0))

	fmt.Println("✅ Seeding complete!")
}
