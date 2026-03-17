package service

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/shopee-clone/backend/internal/product/domain"
	"github.com/shopee-clone/backend/internal/product/repository"
	"github.com/shopee-clone/backend/pkg/cache"
	apperrors "github.com/shopee-clone/backend/pkg/errors"
	"github.com/shopee-clone/backend/pkg/telemetry"
)

const (
	productCacheTTL     = 5 * time.Minute
	productListCacheTTL = 2 * time.Minute
)

//go:generate mockery --name=ProductService --outpkg=mocks --output=../mocks
type ProductService interface {
	Create(ctx context.Context, sellerID string, req *domain.CreateProductRequest) (*domain.ProductResponse, error)
	GetByID(ctx context.Context, id string) (*domain.ProductResponse, error)
	Update(ctx context.Context, id, sellerID string, req *domain.UpdateProductRequest) (*domain.ProductResponse, error)
	Delete(ctx context.Context, id, sellerID string) error
	List(ctx context.Context, filter domain.ProductFilter) (*domain.ProductListResult, error)
	BulkUpdatePrice(ctx context.Context, req *domain.BulkPriceUpdateRequest) error
	ListCategories(ctx context.Context) ([]*domain.Category, error)
}

type productService struct {
	repo  repository.ProductRepository
	cache *cache.Client
}

func NewProductService(repo repository.ProductRepository, cache *cache.Client) ProductService {
	return &productService{repo: repo, cache: cache}
}

func (s *productService) Create(ctx context.Context, sellerID string, req *domain.CreateProductRequest) (*domain.ProductResponse, error) {
	now := time.Now().UTC()
	p := &domain.Product{
		ID:          uuid.New().String(),
		SellerID:    sellerID,
		CategoryID:  req.CategoryID,
		Name:        req.Name,
		Description: req.Description,
		BasePrice:   req.BasePrice,
		Status:      req.Status,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	for i, v := range req.Variants {
		_ = i
		p.Variants = append(p.Variants, domain.ProductVariant{
			ID:         uuid.New().String(),
			ProductID:  p.ID,
			SKU:        v.SKU,
			Name:       v.Name,
			Price:      v.Price,
			Stock:      v.Stock,
			Attributes: v.Attributes,
			IsActive:   true,
			CreatedAt:  now,
			UpdatedAt:  now,
		})
	}

	for i, img := range req.Images {
		_ = i
		p.Images = append(p.Images, domain.ProductImage{
			ID:        uuid.New().String(),
			ProductID: p.ID,
			URL:       img.URL,
			IsPrimary: img.IsPrimary,
			SortOrder: img.SortOrder,
			CreatedAt: now,
		})
	}

	if err := s.repo.Create(ctx, p); err != nil {
		return nil, err
	}

	resp, err := s.repo.FindByID(ctx, p.ID)
	if err != nil {
		return nil, err
	}

	return toResponse(resp), nil
}

func (s *productService) GetByID(ctx context.Context, id string) (*domain.ProductResponse, error) {
	cacheKey := cache.ProductKey(id)

	// Cache-aside: try cache first
	var cached domain.ProductResponse
	if err := s.cache.Get(ctx, cacheKey, &cached); err == nil {
		telemetry.RecordCacheOperation("get", "hit")
		return &cached, nil
	} else if !cache.IsNil(err) {
		log.Warn().Err(err).Msg("Cache get error, falling back to DB")
	}

	telemetry.RecordCacheOperation("get", "miss")

	// Fetch from DB
	log.Debug().Str("id", id).Msg("Fetching product from DB")
	p, err := s.repo.FindByID(ctx, id)
	if err != nil {
		log.Error().Err(err).Str("id", id).Msg("Repository FindByID failed")
		return nil, err
	}
	if p == nil {
		log.Warn().Str("id", id).Msg("Product not found in DB")
		return nil, apperrors.ErrNotFound
	}

	log.Debug().Str("id", id).Msg("Product found, mapping to response")
	resp := toResponse(p)

	// Populate cache asynchronously
	go func() {
		if err := s.cache.Set(context.Background(), cacheKey, resp, productCacheTTL); err != nil {
			log.Warn().Err(err).Str("product_id", id).Msg("Failed to cache product")
		}
	}()

	return resp, nil
}

func (s *productService) Update(ctx context.Context, id, sellerID string, req *domain.UpdateProductRequest) (*domain.ProductResponse, error) {
	p, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}

	// Ownership validation
	if p.SellerID != sellerID {
		return nil, apperrors.ErrForbidden
	}

	if req.Name != nil {
		p.Name = *req.Name
	}
	if req.Description != nil {
		p.Description = *req.Description
	}
	if req.BasePrice != nil {
		p.BasePrice = *req.BasePrice
	}
	if req.Status != nil {
		p.Status = *req.Status
	}

	if err := s.repo.Update(ctx, p); err != nil {
		return nil, err
	}

	// Explicit cache invalidation
	_ = s.cache.Delete(ctx, cache.ProductKey(id))

	resp, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return toResponse(resp), nil
}

func (s *productService) Delete(ctx context.Context, id, sellerID string) error {
	if err := s.repo.SoftDelete(ctx, id, sellerID); err != nil {
		return err
	}
	_ = s.cache.Delete(ctx, cache.ProductKey(id))
	return nil
}

func (s *productService) List(ctx context.Context, filter domain.ProductFilter) (*domain.ProductListResult, error) {
	// Cache list only for simple queries (no filters beyond category/cursor)
	if filter.Search == "" && filter.SellerID == "" && filter.MinPrice == nil &&
		filter.MaxPrice == nil && filter.MinRating == nil && filter.InStock == nil {
		cacheKey := buildListCacheKey(filter)
		var cached domain.ProductListResult
		if err := s.cache.Get(ctx, cacheKey, &cached); err == nil {
			telemetry.RecordCacheOperation("list", "hit")
			return &cached, nil
		}
		telemetry.RecordCacheOperation("list", "miss")

		result, err := s.repo.List(ctx, filter)
		if err != nil {
			return nil, err
		}

		go func() {
			_ = s.cache.Set(context.Background(), cacheKey, result, productListCacheTTL)
		}()
		return result, nil
	}

	return s.repo.List(ctx, filter)
}

func (s *productService) BulkUpdatePrice(ctx context.Context, req *domain.BulkPriceUpdateRequest) error {
	if err := s.repo.BulkUpdatePrice(ctx, req.Updates); err != nil {
		return err
	}
	// Invalidate all affected product caches
	for _, u := range req.Updates {
		_ = s.cache.Delete(ctx, cache.ProductKey(u.ProductID))
	}
	return nil
}

func (s *productService) ListCategories(ctx context.Context) ([]*domain.Category, error) {
	return s.repo.ListCategories(ctx)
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

func buildListCacheKey(filter domain.ProductFilter) string {
	data, _ := json.Marshal(map[string]any{
		"category_id": filter.CategoryID,
		"sort_by":     filter.SortBy,
		"limit":       filter.Limit,
		"cursor":      filter.Cursor,
	})
	return fmt.Sprintf("%s%x", cache.KeyPrefixProductList, data)
}
