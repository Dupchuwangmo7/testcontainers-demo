// repository/cached_user_repository.go
package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"testcontainers-demo/models"
	"time"

	"github.com/redis/go-redis/v9"
)

// CachedUserRepository extends the basic repository with Redis caching
type CachedUserRepository struct {
	db    *sql.DB
	cache *redis.Client
}

// NewCachedUserRepository creates a new cached repository
func NewCachedUserRepository(db *sql.DB, cache *redis.Client) *CachedUserRepository {
	return &CachedUserRepository{
		db:    db,
		cache: cache,
	}
}

// getFromDB retrieves a user from the database
func (r *CachedUserRepository) getFromDB(id int) (*models.User, error) {
	// Reuse the same query as regular repository
	query := "SELECT id, email, name, created_at FROM users WHERE id = $1"

	var user models.User
	err := r.db.QueryRow(query, id).Scan(
		&user.ID,
		&user.Email,
		&user.Name,
		&user.CreatedAt,
	)

	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("user not found")
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get user: %w", err)
	}

	return &user, nil
}

// GetByIDCached retrieves a user by ID with caching
func (r *CachedUserRepository) GetByIDCached(ctx context.Context, id int) (*models.User, error) {
	// Try cache first
	cacheKey := fmt.Sprintf("user:%d", id)
	cached, err := r.cache.Get(ctx, cacheKey).Result()
	
	// If found in cache, deserialize and return
	if err == nil {
		var user models.User
		if err := json.Unmarshal([]byte(cached), &user); err == nil {
			return &user, nil
		}
		// If deserializing fails, continue to DB
	}

	// If not in cache or error, get from database
	user, err := r.getFromDB(id)
	if err != nil {
		return nil, err
	}

	// Store in cache for future requests
	data, err := json.Marshal(user)
	if err == nil {
		r.cache.Set(ctx, cacheKey, data, 5*time.Minute)
	}

	return user, nil
}

// InvalidateCache removes a user from the cache
func (r *CachedUserRepository) InvalidateCache(ctx context.Context, id int) error {
	cacheKey := fmt.Sprintf("user:%d", id)
	return r.cache.Del(ctx, cacheKey).Err()
}