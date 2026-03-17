package domain

import (
	"encoding/json"
	"time"
)

// Product is the catalog aggregate root.
type Product struct {
	ID          string     `db:"id"`
	SellerID    string     `db:"seller_id"`
	CategoryID  string     `db:"category_id"`
	Name        string     `db:"name"`
	Description string     `db:"description"`
	BasePrice   float64    `db:"base_price"`
	Status      string     `db:"status"` // active, inactive, draft
	IsDeleted   bool       `db:"is_deleted"`
	Rating      float64    `db:"rating"`
	ReviewCount int        `db:"review_count"`
	SoldCount   int        `db:"sold_count"`
	CreatedAt   time.Time  `db:"created_at"`
	UpdatedAt   time.Time  `db:"updated_at"`
	DeletedAt   *time.Time `db:"deleted_at"`

	// Joined relations
	Variants []ProductVariant `db:"-"`
	Images   []ProductImage   `db:"-"`
	Category *Category        `db:"-"`
}

// ProductVariant represents a specific SKU (e.g., Red/XL).
type ProductVariant struct {
	ID         string    `db:"id" json:"id"`
	ProductID  string    `db:"product_id" json:"product_id"`
	SKU        string    `db:"sku" json:"sku"`
	Name       string    `db:"name" json:"name"` // e.g. "Red / XL"
	Price      float64   `db:"price" json:"price"`
	Stock      int       `db:"stock" json:"stock"`
	Attributes *json.RawMessage `db:"attributes" json:"attributes"` // JSONB: {"color":"Red","size":"XL"}
	IsActive   bool      `db:"is_active" json:"is_active"`
	CreatedAt  time.Time `db:"created_at" json:"created_at"`
	UpdatedAt  time.Time `db:"updated_at" json:"updated_at"`
}

// ProductImage holds an image URL for a product.
type ProductImage struct {
	ID        string    `db:"id" json:"id"`
	ProductID string    `db:"product_id" json:"product_id"`
	URL       string    `db:"url" json:"url"`
	IsPrimary bool      `db:"is_primary" json:"is_primary"`
	SortOrder int       `db:"sort_order" json:"sort_order"`
	CreatedAt time.Time `db:"created_at" json:"created_at"`
}

// Category is a self-referential tree (max 3 levels).
type Category struct {
	ID       string     `db:"id" json:"id"`
	ParentID *string    `db:"parent_id" json:"parent_id"`
	Name     string     `db:"name" json:"name"`
	Slug     string     `db:"slug" json:"slug"`
	Level    int        `db:"level" json:"level"` // 1, 2, or 3
	Children []Category `db:"-" json:"children,omitempty"`
}

// ProductFilter defines filtering criteria for product listing.
type ProductFilter struct {
	CategoryID  string   `query:"category_id"`
	SellerID    string   `query:"seller_id"`
	Search      string   `query:"search"`
	MinPrice    *float64 `query:"min_price"`
	MaxPrice    *float64 `query:"max_price"`
	MinRating   *float64 `query:"min_rating"`
	InStock     *bool    `query:"in_stock"`
	Status      string   `query:"status"`
	SortBy      string   `query:"sort_by"`  // price_asc, price_desc, rating, newest, sold
	Cursor      string   `query:"cursor"`   // cursor-based pagination
	Limit       int      `query:"limit"`
}

// ProductListResult is the paginated product list result.
type ProductListResult struct {
	Products   []*ProductResponse
	NextCursor string
	HasMore    bool
}

// ProductResponse is the public-facing product DTO.
type ProductResponse struct {
	ID          string              `json:"id"`
	SellerID    string              `json:"seller_id"`
	Category    *Category           `json:"category,omitempty"`
	Name        string              `json:"name"`
	Description string              `json:"description"`
	BasePrice   float64             `json:"base_price"`
	Status      string              `json:"status"`
	Rating      float64             `json:"rating"`
	ReviewCount int                 `json:"review_count"`
	SoldCount   int                 `json:"sold_count"`
	Variants    []ProductVariant    `json:"variants"`
	Images      []ProductImage      `json:"images"`
	CreatedAt   time.Time           `json:"created_at"`
	UpdatedAt   time.Time           `json:"updated_at"`
}

// CreateProductRequest is the input for creating a product.
type CreateProductRequest struct {
	CategoryID  string                   `json:"category_id" validate:"required,uuid4"`
	Name        string                   `json:"name" validate:"required,min=2,max=255"`
	Description string                   `json:"description" validate:"required,min=10,max=5000"`
	BasePrice   float64                  `json:"base_price" validate:"required,gte=0"`
	Status      string                   `json:"status" validate:"oneof=active inactive draft"`
	Variants    []CreateVariantRequest   `json:"variants" validate:"required,min=1,dive"`
	Images      []CreateImageRequest     `json:"images" validate:"required,min=1,dive"`
}

type CreateVariantRequest struct {
	SKU        string  `json:"sku" validate:"required,min=3,max=50"`
	Name       string  `json:"name" validate:"required,max=100"`
	Price      float64 `json:"price" validate:"required,gte=0"`
	Stock      int     `json:"stock" validate:"gte=0"`
	Attributes *json.RawMessage `json:"attributes"` // JSON string
}

type CreateImageRequest struct {
	URL       string `json:"url" validate:"required,url"`
	IsPrimary bool   `json:"is_primary"`
	SortOrder int    `json:"sort_order"`
}

// UpdateProductRequest is the input for updating a product.
type UpdateProductRequest struct {
	Name        *string  `json:"name" validate:"omitempty,min=2,max=255"`
	Description *string  `json:"description" validate:"omitempty,min=10,max=5000"`
	BasePrice   *float64 `json:"base_price" validate:"omitempty,gte=0"`
	Status      *string  `json:"status" validate:"omitempty,oneof=active inactive draft"`
}

// BulkPriceUpdateRequest is the input for admin bulk price update.
type BulkPriceUpdateRequest struct {
	Updates []PriceUpdate `json:"updates" validate:"required,min=1,dive"`
}

type PriceUpdate struct {
	ProductID string  `json:"product_id" validate:"required,uuid4"`
	BasePrice float64 `json:"base_price" validate:"required,gte=0"`
}
