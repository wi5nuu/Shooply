package repository

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopee-clone/backend/internal/product/domain"
	apperrors "github.com/shopee-clone/backend/pkg/errors"
)

//go:generate mockery --name=ProductRepository --outpkg=mocks --output=../mocks
type ProductRepository interface {
	Create(ctx context.Context, p *domain.Product) error
	FindByID(ctx context.Context, id string) (*domain.Product, error)
	Update(ctx context.Context, p *domain.Product) error
	SoftDelete(ctx context.Context, id, sellerID string) error
	List(ctx context.Context, filter domain.ProductFilter) (*domain.ProductListResult, error)
	AddVariant(ctx context.Context, v *domain.ProductVariant) error
	UpdateVariant(ctx context.Context, v *domain.ProductVariant) error
	AddImage(ctx context.Context, img *domain.ProductImage) error
	BulkUpdatePrice(ctx context.Context, updates []domain.PriceUpdate) error
	ListCategories(ctx context.Context) ([]*domain.Category, error)
	FindCategoryByID(ctx context.Context, id string) (*domain.Category, error)
}

type productRepository struct {
	db *sqlx.DB
}

func NewProductRepository(db *sqlx.DB) ProductRepository {
	return &productRepository{db: db}
}

func (r *productRepository) Create(ctx context.Context, p *domain.Product) error {
	tx, err := r.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.NamedExecContext(ctx, `
		INSERT INTO products (id, seller_id, category_id, name, description, base_price, status, created_at, updated_at)
		VALUES (:id, :seller_id, :category_id, :name, :description, :base_price, :status, :created_at, :updated_at)
	`, p)
	if err != nil {
		return fmt.Errorf("productRepository.Create insert product: %w", err)
	}

	for _, v := range p.Variants {
		v.ProductID = p.ID
		if _, err := tx.NamedExecContext(ctx, `
			INSERT INTO product_variants (id, product_id, sku, name, price, stock, attributes, is_active, created_at, updated_at)
			VALUES (:id, :product_id, :sku, :name, :price, :stock, :attributes, :is_active, :created_at, :updated_at)
		`, v); err != nil {
			return fmt.Errorf("productRepository.Create insert variant: %w", err)
		}
	}

	for _, img := range p.Images {
		img.ProductID = p.ID
		if _, err := tx.NamedExecContext(ctx, `
			INSERT INTO product_images (id, product_id, url, is_primary, sort_order, created_at)
			VALUES (:id, :product_id, :url, :is_primary, :sort_order, :created_at)
		`, img); err != nil {
			return fmt.Errorf("productRepository.Create insert image: %w", err)
		}
	}

	return tx.Commit()
}

func (r *productRepository) FindByID(ctx context.Context, id string) (*domain.Product, error) {
	var p domain.Product
	err := r.db.GetContext(ctx, &p, `
		SELECT id, seller_id, category_id, name, description, base_price, status,
		       rating, review_count, sold_count, created_at, updated_at, deleted_at
		FROM public.products WHERE id = $1 AND deleted_at IS NULL
	`, id)
	if err != nil {
		if isNotFound(err) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("error in FindByID(id=%s): %w", id, err)
	}

	if err := r.loadRelations(ctx, &p); err != nil {
		return nil, err
	}

	return &p, nil
}

func (r *productRepository) loadRelations(ctx context.Context, p *domain.Product) error {
	var variants []domain.ProductVariant
	if err := r.db.SelectContext(ctx, &variants, `
		SELECT id, product_id, sku, name, price, stock, attributes, is_active, created_at, updated_at
		FROM public.product_variants WHERE product_id = $1 AND is_active = TRUE ORDER BY created_at
	`, p.ID); err != nil {
		return err
	}
	p.Variants = variants

	var images []domain.ProductImage
	if err := r.db.SelectContext(ctx, &images, `
		SELECT id, product_id, url, is_primary, sort_order, created_at
		FROM public.product_images WHERE product_id = $1 ORDER BY sort_order, is_primary DESC
	`, p.ID); err != nil {
		return err
	}
	p.Images = images
	return nil
}

// List implements cursor-based pagination with full-text search and dynamic filtering.
func (r *productRepository) List(ctx context.Context, filter domain.ProductFilter) (*domain.ProductListResult, error) {
	if filter.Limit <= 0 || filter.Limit > 100 {
		filter.Limit = 20
	}

	var conditions []string
	var args []any
	argIdx := 1

	conditions = append(conditions, "p.deleted_at IS NULL")

	if filter.Status != "" {
		conditions = append(conditions, fmt.Sprintf("p.status = $%d", argIdx))
		args = append(args, filter.Status)
		argIdx++
	} else {
		conditions = append(conditions, "p.status = 'active'")
	}

	if filter.CategoryID != "" {
		conditions = append(conditions, fmt.Sprintf("p.category_id = $%d", argIdx))
		args = append(args, filter.CategoryID)
		argIdx++
	}

	if filter.SellerID != "" {
		conditions = append(conditions, fmt.Sprintf("p.seller_id = $%d", argIdx))
		args = append(args, filter.SellerID)
		argIdx++
	}

	if filter.MinPrice != nil {
		conditions = append(conditions, fmt.Sprintf("p.base_price >= $%d", argIdx))
		args = append(args, *filter.MinPrice)
		argIdx++
	}

	if filter.MaxPrice != nil {
		conditions = append(conditions, fmt.Sprintf("p.base_price <= $%d", argIdx))
		args = append(args, *filter.MaxPrice)
		argIdx++
	}

	if filter.MinRating != nil {
		conditions = append(conditions, fmt.Sprintf("p.rating >= $%d", argIdx))
		args = append(args, *filter.MinRating)
		argIdx++
	}

	if filter.InStock != nil && *filter.InStock {
		conditions = append(conditions, "EXISTS (SELECT 1 FROM product_variants pv WHERE pv.product_id = p.id AND pv.stock > 0 AND pv.is_active)")
	}

	// Full-text search using tsvector GIN index
	if filter.Search != "" {
		conditions = append(conditions, fmt.Sprintf(
			"p.search_vector @@ plainto_tsquery('english', $%d)", argIdx))
		args = append(args, filter.Search)
		argIdx++
	}

	// Cursor-based pagination — decode timestamp+id from base64 cursor
	if filter.Cursor != "" {
		cursorTime, cursorID, err := decodeCursor(filter.Cursor)
		if err == nil {
			conditions = append(conditions, fmt.Sprintf(
				"(p.created_at, p.id) < ($%d, $%d)", argIdx, argIdx+1))
			args = append(args, cursorTime, cursorID)
			argIdx += 2
		}
	}

	where := "WHERE " + strings.Join(conditions, " AND ")

	// Sort order
	orderBy := "p.created_at DESC, p.id DESC"
	switch filter.SortBy {
	case "price_asc":
		orderBy = "p.base_price ASC, p.created_at DESC"
	case "price_desc":
		orderBy = "p.base_price DESC, p.created_at DESC"
	case "rating":
		orderBy = "p.rating DESC, p.review_count DESC"
	case "sold":
		orderBy = "p.sold_count DESC, p.created_at DESC"
	}

	// Fetch limit+1 to determine HasMore
	args = append(args, filter.Limit+1)
	query := fmt.Sprintf(`
		SELECT p.id, p.seller_id, p.category_id, p.name, p.description, p.base_price,
		       p.status, p.rating, p.review_count, p.sold_count, p.created_at, p.updated_at
		FROM products p
		%s
		ORDER BY %s
		LIMIT $%d
	`, where, orderBy, argIdx)

	var products []*domain.Product
	if err := r.db.SelectContext(ctx, &products, query, args...); err != nil {
		return nil, fmt.Errorf("productRepository.List: %w", err)
	}

	hasMore := len(products) > filter.Limit
	if hasMore {
		products = products[:filter.Limit]
	}

	// Load variants and images for each product
	for _, p := range products {
		_ = r.loadRelations(ctx, p)
	}

	var nextCursor string
	if hasMore && len(products) > 0 {
		last := products[len(products)-1]
		nextCursor = encodeCursor(last.CreatedAt, last.ID)
	}

	responses := make([]*domain.ProductResponse, len(products))
	for i, p := range products {
		responses[i] = toResponse(p)
	}

	return &domain.ProductListResult{
		Products:   responses,
		NextCursor: nextCursor,
		HasMore:    hasMore,
	}, nil
}

func (r *productRepository) Update(ctx context.Context, p *domain.Product) error {
	p.UpdatedAt = time.Now()
	_, err := r.db.NamedExecContext(ctx, `
		UPDATE products SET name = :name, description = :description, base_price = :base_price,
		status = :status, updated_at = :updated_at
		WHERE id = :id AND deleted_at IS NULL
	`, p)
	return err
}

func (r *productRepository) SoftDelete(ctx context.Context, id, sellerID string) error {
	result, err := r.db.ExecContext(ctx,
		`UPDATE products SET deleted_at = NOW(), updated_at = NOW() WHERE id = $1 AND seller_id = $2 AND deleted_at IS NULL`,
		id, sellerID)
	if err != nil {
		return err
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return apperrors.ErrNotFound
	}
	return nil
}

func (r *productRepository) AddVariant(ctx context.Context, v *domain.ProductVariant) error {
	_, err := r.db.NamedExecContext(ctx, `
		INSERT INTO product_variants (id, product_id, sku, name, price, stock, attributes, is_active, created_at, updated_at)
		VALUES (:id, :product_id, :sku, :name, :price, :stock, :attributes, :is_active, :created_at, :updated_at)
	`, v)
	return err
}

func (r *productRepository) UpdateVariant(ctx context.Context, v *domain.ProductVariant) error {
	v.UpdatedAt = time.Now()
	_, err := r.db.NamedExecContext(ctx, `
		UPDATE product_variants SET price = :price, is_active = :is_active, updated_at = :updated_at
		WHERE id = :id AND product_id = :product_id
	`, v)
	return err
}

func (r *productRepository) AddImage(ctx context.Context, img *domain.ProductImage) error {
	_, err := r.db.NamedExecContext(ctx, `
		INSERT INTO product_images (id, product_id, url, is_primary, sort_order, created_at)
		VALUES (:id, :product_id, :url, :is_primary, :sort_order, :created_at)
	`, img)
	return err
}

func (r *productRepository) BulkUpdatePrice(ctx context.Context, updates []domain.PriceUpdate) error {
	tx, err := r.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for _, u := range updates {
		if _, err := tx.ExecContext(ctx,
			`UPDATE products SET base_price = $1, updated_at = NOW() WHERE id = $2`,
			u.BasePrice, u.ProductID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *productRepository) ListCategories(ctx context.Context) ([]*domain.Category, error) {
	var cats []*domain.Category
	err := r.db.SelectContext(ctx, &cats,
		`SELECT id, parent_id, name, slug, level FROM categories ORDER BY level, name`)
	return cats, err
}

func (r *productRepository) FindCategoryByID(ctx context.Context, id string) (*domain.Category, error) {
	var cat domain.Category
	err := r.db.GetContext(ctx, &cat,
		`SELECT id, parent_id, name, slug, level FROM categories WHERE id = $1`, id)
	if err != nil {
		if isNotFound(err) {
			return nil, apperrors.ErrNotFound
		}
		return nil, err
	}
	return &cat, nil
}

// Cursor helpers
func encodeCursor(t time.Time, id string) string {
	raw := fmt.Sprintf("%s|%s", t.UTC().Format(time.RFC3339Nano), id)
	return base64.URLEncoding.EncodeToString([]byte(raw))
}

func decodeCursor(cursor string) (time.Time, string, error) {
	data, err := base64.URLEncoding.DecodeString(cursor)
	if err != nil {
		return time.Time{}, "", err
	}
	parts := strings.SplitN(string(data), "|", 2)
	if len(parts) != 2 {
		return time.Time{}, "", fmt.Errorf("invalid cursor")
	}
	t, err := time.Parse(time.RFC3339Nano, parts[0])
	return t, parts[1], err
}

func isNotFound(err error) bool {
	return err != nil && err.Error() == "sql: no rows in result set"
}

func toResponse(p *domain.Product) *domain.ProductResponse {
	return &domain.ProductResponse{
		ID:          p.ID,
		SellerID:    p.SellerID,
		Name:        p.Name,
		Description: p.Description,
		BasePrice:   p.BasePrice,
		Status:      p.Status,
		Rating:      p.Rating,
		ReviewCount: p.ReviewCount,
		SoldCount:   p.SoldCount,
		Variants:    p.Variants,
		Images:      p.Images,
		CreatedAt:   p.CreatedAt,
		UpdatedAt:   p.UpdatedAt,
	}
}
