// repository/cached_user_repository_test.go
package repository

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	_ "github.com/lib/pq"
	goredis "github.com/redis/go-redis/v9"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/modules/redis"
	"github.com/testcontainers/testcontainers-go/wait"
)

// TestCachedRepository tests the cached user repository with multiple containers
func TestCachedRepository(t *testing.T) {
	// Skip if running short tests
	if testing.Short() {
		t.Skip("Skipping multi-container test in short mode")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	// Start PostgreSQL container directly (no need for custom network for this test)
	postgresContainer, err := postgres.RunContainer(ctx,
		testcontainers.WithImage("postgres:15-alpine"),
		postgres.WithDatabase("testdb"),
		postgres.WithUsername("testuser"),
		postgres.WithPassword("testpass"),
		postgres.WithInitScripts("../migrations/init.sql"),
		testcontainers.WithWaitStrategy(
			wait.ForListeningPort("5432/tcp").WithStartupTimeout(60*time.Second)),
	)
	if err != nil {
		t.Fatalf("Failed to start PostgreSQL container: %v", err)
	}
	defer func() {
		if err := postgresContainer.Terminate(ctx); err != nil {
			t.Logf("Failed to terminate PostgreSQL container: %v", err)
		}
	}()

	// Start Redis container
	redisContainer, err := redis.RunContainer(ctx,
		testcontainers.WithImage("redis:7-alpine"),
		testcontainers.WithWaitStrategy(
			wait.ForListeningPort("6379/tcp").WithStartupTimeout(30*time.Second)),
	)
	if err != nil {
		t.Fatalf("Failed to start Redis container: %v", err)
	}
	defer func() {
		if err := redisContainer.Terminate(ctx); err != nil {
			t.Logf("Failed to terminate Redis container: %v", err)
		}
	}()

	// Setup PostgreSQL connection
	pgConnStr, err := postgresContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("Failed to get PostgreSQL connection string: %v", err)
	}

	pgDB, err := sql.Open("postgres", pgConnStr)
	if err != nil {
		t.Fatalf("Failed to connect to PostgreSQL: %v", err)
	}
	defer pgDB.Close()

	if err = pgDB.Ping(); err != nil {
		t.Fatalf("Failed to ping PostgreSQL: %v", err)
	}

	// Setup Redis connection
	redisHost, err := redisContainer.Host(ctx)
	if err != nil {
		t.Fatalf("Failed to get Redis host: %v", err)
	}

	redisPort, err := redisContainer.MappedPort(ctx, "6379/tcp")
	if err != nil {
		t.Fatalf("Failed to get Redis port: %v", err)
	}

	redisClient := goredis.NewClient(&goredis.Options{
		Addr: fmt.Sprintf("%s:%s", redisHost, redisPort.Port()),
	})
	defer redisClient.Close()

	// Create repositories
	repo := NewUserRepository(pgDB)
	cachedRepo := NewCachedUserRepository(pgDB, redisClient)

	// Test cache miss and population
	t.Run("Cache Miss and Population", func(t *testing.T) {
		// Create a test user
		user, err := repo.Create("cached@example.com", "Cached User")
		if err != nil {
			t.Fatalf("Failed to create test user: %v", err)
		}
		defer repo.Delete(user.ID)

		// First access should be a cache miss and query the database
		fetchedUser, err := cachedRepo.GetByIDCached(ctx, user.ID)
		if err != nil {
			t.Fatalf("Failed to get user by ID cached: %v", err)
		}

		if fetchedUser.Email != "cached@example.com" {
			t.Errorf("Expected email 'cached@example.com', got: %s", fetchedUser.Email)
		}

		// Second access should be a cache hit
		// To verify this, we could modify the user in the database directly
		// and then check if we still get the old data from cache
		_, err = pgDB.Exec("UPDATE users SET name = 'Updated Name' WHERE id = $1", user.ID)
		if err != nil {
			t.Fatalf("Failed to update user directly: %v", err)
		}

		// This should return the cached user with the old name
		cachedUser, err := cachedRepo.GetByIDCached(ctx, user.ID)
		if err != nil {
			t.Fatalf("Failed to get user from cache: %v", err)
		}

		if cachedUser.Name != "Cached User" {
			t.Errorf("Expected cached name 'Cached User', got: %s", cachedUser.Name)
		}

		// After invalidating the cache, we should get the updated user
		err = cachedRepo.InvalidateCache(ctx, user.ID)
		if err != nil {
			t.Fatalf("Failed to invalidate cache: %v", err)
		}

		freshUser, err := cachedRepo.GetByIDCached(ctx, user.ID)
		if err != nil {
			t.Fatalf("Failed to get fresh user: %v", err)
		}

		if freshUser.Name != "Updated Name" {
			t.Errorf("Expected updated name 'Updated Name', got: %s", freshUser.Name)
		}
	})
}