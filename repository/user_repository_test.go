// repository/user_repository_test.go
package repository

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"testing"
	"time"

	_ "github.com/lib/pq"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

// Global test database connection
var testDB *sql.DB

// TestMain sets up the test environment
// This runs ONCE before all tests in this package
func TestMain(m *testing.M) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	// Create a PostgreSQL container
	postgresContainer, err := postgres.RunContainer(ctx,
		testcontainers.WithImage("postgres:15-alpine"),
		postgres.WithDatabase("testdb"),
		postgres.WithUsername("testuser"),
		postgres.WithPassword("testpass"),
		postgres.WithInitScripts("../migrations/init.sql"),
		// Wait for the listening port instead of relying on a log message and use a longer timeout
		testcontainers.WithWaitStrategy(
			wait.ForListeningPort("5432/tcp").WithStartupTimeout(60*time.Second)),
	)

	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to start container: %v\n", err)
		os.Exit(1)
	}

	// We'll terminate the container explicitly after tests run (defer won't run if we call os.Exit)

	// Get connection string
	connStr, err := postgresContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to get connection string: %v\n", err)
		os.Exit(1)
	}

	// Connect to the database
	testDB, err = sql.Open("postgres", connStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to connect to database: %v\n", err)
		os.Exit(1)
	}

	// Verify connection
	if err = testDB.Ping(); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to ping database: %v\n", err)
		os.Exit(1)
	}

	// Run tests
	code := m.Run()

	// Cleanup: close DB and terminate container before exiting
	if testDB != nil {
		_ = testDB.Close()
	}

	if postgresContainer != nil {
		if err := postgresContainer.Terminate(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "Failed to terminate container: %v\n", err)
		}
	}

	os.Exit(code)
}

// TestGetByID tests retrieving a user by ID
func TestGetByID(t *testing.T) {
	repo := NewUserRepository(testDB)

	// Test case 1: User exists (from init.sql)
	t.Run("User Exists", func(t *testing.T) {
		user, err := repo.GetByID(1)
		if err != nil {
			t.Fatalf("Expected no error, got: %v", err)
		}

		if user.Email != "alice@example.com" {
			t.Errorf("Expected email 'alice@example.com', got: %s", user.Email)
		}

		if user.Name != "Alice Smith" {
			t.Errorf("Expected name 'Alice Smith', got: %s", user.Name)
		}
	})

	// Test case 2: User does not exist
	t.Run("User Not Found", func(t *testing.T) {
		_, err := repo.GetByID(9999)
		if err == nil {
			t.Fatal("Expected error for non-existent user, got nil")
		}
	})
}

// TestGetByEmail tests retrieving a user by email
func TestGetByEmail(t *testing.T) {
	repo := NewUserRepository(testDB)

	t.Run("User Exists", func(t *testing.T) {
		user, err := repo.GetByEmail("bob@example.com")
		if err != nil {
			t.Fatalf("Expected no error, got: %v", err)
		}

		if user.Name != "Bob Johnson" {
			t.Errorf("Expected name 'Bob Johnson', got: %s", user.Name)
		}
	})

	t.Run("User Not Found", func(t *testing.T) {
		_, err := repo.GetByEmail("nonexistent@example.com")
		if err == nil {
			t.Fatal("Expected error for non-existent email, got nil")
		}
	})
}

// TestCreate tests user creation
func TestCreate(t *testing.T) {
	repo := NewUserRepository(testDB)

	t.Run("Create New User", func(t *testing.T) {
		user, err := repo.Create("charlie@example.com", "Charlie Brown")
		if err != nil {
			t.Fatalf("Failed to create user: %v", err)
		}

		if user.ID == 0 {
			t.Error("Expected non-zero ID for created user")
		}

		if user.Email != "charlie@example.com" {
			t.Errorf("Expected email 'charlie@example.com', got: %s", user.Email)
		}

		if user.CreatedAt.IsZero() {
			t.Error("Expected non-zero created_at timestamp")
		}

		// Cleanup: delete the created user
		defer repo.Delete(user.ID)
	})

	t.Run("Create Duplicate Email", func(t *testing.T) {
		// Try to create user with existing email (from init.sql)
		_, err := repo.Create("alice@example.com", "Another Alice")
		if err == nil {
			t.Fatal("Expected error when creating user with duplicate email")
		}
	})
}

// TestUpdate tests user updates
func TestUpdate(t *testing.T) {
	repo := NewUserRepository(testDB)

	t.Run("Update Existing User", func(t *testing.T) {
		// First, create a user to update
		user, err := repo.Create("david@example.com", "David Davis")
		if err != nil {
			t.Fatalf("Failed to create test user: %v", err)
		}
		defer repo.Delete(user.ID)

		// Update the user
		err = repo.Update(user.ID, "david.updated@example.com", "David Updated")
		if err != nil {
			t.Fatalf("Failed to update user: %v", err)
		}

		// Verify the update
		updatedUser, err := repo.GetByID(user.ID)
		if err != nil {
			t.Fatalf("Failed to retrieve updated user: %v", err)
		}

		if updatedUser.Email != "david.updated@example.com" {
			t.Errorf("Expected email 'david.updated@example.com', got: %s", updatedUser.Email)
		}

		if updatedUser.Name != "David Updated" {
			t.Errorf("Expected name 'David Updated', got: %s", updatedUser.Name)
		}
	})

	t.Run("Update Non-Existent User", func(t *testing.T) {
		err := repo.Update(9999, "nobody@example.com", "Nobody")
		if err == nil {
			t.Fatal("Expected error when updating non-existent user")
		}
	})
}

// TestDelete tests user deletion
func TestDelete(t *testing.T) {
	repo := NewUserRepository(testDB)

	t.Run("Delete Existing User", func(t *testing.T) {
		// Create a user to delete
		user, err := repo.Create("temp@example.com", "Temporary User")
		if err != nil {
			t.Fatalf("Failed to create test user: %v", err)
		}

		// Delete the user
		err = repo.Delete(user.ID)
		if err != nil {
			t.Fatalf("Failed to delete user: %v", err)
		}

		// Verify deletion
		_, err = repo.GetByID(user.ID)
		if err == nil {
			t.Fatal("Expected error when retrieving deleted user")
		}
	})

	t.Run("Delete Non-Existent User", func(t *testing.T) {
		err := repo.Delete(9999)
		if err == nil {
			t.Fatal("Expected error when deleting non-existent user")
		}
	})
}

// TestList tests listing all users
func TestList(t *testing.T) {
	repo := NewUserRepository(testDB)

	users, err := repo.List()
	if err != nil {
		t.Fatalf("Failed to list users: %v", err)
	}

	// Should have at least 2 users from init.sql
	if len(users) < 2 {
		t.Errorf("Expected at least 2 users, got: %d", len(users))
	}

	// Verify first user
	if users[0].Email != "alice@example.com" {
		t.Errorf("Expected first user email 'alice@example.com', got: %s", users[0].Email)
	}
}

// TestFindByNamePattern tests finding users by name pattern
func TestFindByNamePattern(t *testing.T) {
	repo := NewUserRepository(testDB)

	// Create test users with specific patterns in their names
	smithUser, err := repo.Create("john@example.com", "John Smith")
	if err != nil {
		t.Fatalf("Failed to create test user: %v", err)
	}
	defer repo.Delete(smithUser.ID)

	johnsonUser, err := repo.Create("sarah@example.com", "Sarah Johnson")
	if err != nil {
		t.Fatalf("Failed to create test user: %v", err)
	}
	defer repo.Delete(johnsonUser.ID)

	// Test case 1: Find users with "Smith" in their name
	t.Run("Find Smith Pattern", func(t *testing.T) {
		users, err := repo.FindByNamePattern("%Smith%")
		if err != nil {
			t.Fatalf("Failed to find users by pattern: %v", err)
		}

		// Should find at least 2 users (Alice Smith from init.sql and John Smith)
		if len(users) < 2 {
			t.Errorf("Expected at least 2 Smith users, got: %d", len(users))
		}

		// Check if both expected users are found
		foundAlice := false
		foundJohn := false
		for _, user := range users {
			if user.Email == "alice@example.com" {
				foundAlice = true
			}
			if user.Email == "john@example.com" {
				foundJohn = true
			}
		}

		if !foundAlice {
			t.Errorf("Expected to find Alice Smith")
		}
		if !foundJohn {
			t.Errorf("Expected to find John Smith")
		}
	})

	// Test case 2: Find users with "Johnson" in their name
	t.Run("Find Johnson Pattern", func(t *testing.T) {
		users, err := repo.FindByNamePattern("%Johnson%")
		if err != nil {
			t.Fatalf("Failed to find users by pattern: %v", err)
		}

		// Should find at least 2 users (Bob Johnson from init.sql and Sarah Johnson)
		if len(users) < 2 {
			t.Errorf("Expected at least 2 Johnson users, got: %d", len(users))
		}

		// Check if both expected users are found
		foundBob := false
		foundSarah := false
		for _, user := range users {
			if user.Email == "bob@example.com" {
				foundBob = true
			}
			if user.Email == "sarah@example.com" {
				foundSarah = true
			}
		}

		if !foundBob {
			t.Errorf("Expected to find Bob Johnson")
		}
		if !foundSarah {
			t.Errorf("Expected to find Sarah Johnson")
		}
	})

	// Test case 3: No matches
	t.Run("No Matches", func(t *testing.T) {
		users, err := repo.FindByNamePattern("%Nonexistent%")
		if err != nil {
			t.Fatalf("Failed to find users by pattern: %v", err)
		}

		if len(users) > 0 {
			t.Errorf("Expected no users, got: %d", len(users))
		}
	})
}

// TestCountUsers tests counting users
func TestCountUsers(t *testing.T) {
	repo := NewUserRepository(testDB)

	// Count initial users (should have at least 2 from init.sql)
	initialCount, err := repo.CountUsers()
	if err != nil {
		t.Fatalf("Failed to count users: %v", err)
	}

	if initialCount < 2 {
		t.Errorf("Expected at least 2 initial users, got: %d", initialCount)
	}

	// Add a new user
	user, err := repo.Create("count@example.com", "Count User")
	if err != nil {
		t.Fatalf("Failed to create test user: %v", err)
	}
	defer repo.Delete(user.ID)

	// Count after adding a user
	newCount, err := repo.CountUsers()
	if err != nil {
		t.Fatalf("Failed to count users: %v", err)
	}

	if newCount != initialCount+1 {
		t.Errorf("Expected %d users after adding one, got: %d", initialCount+1, newCount)
	}

	// Delete the user
	err = repo.Delete(user.ID)
	if err != nil {
		t.Fatalf("Failed to delete test user: %v", err)
	}

	// Count after deleting the user
	finalCount, err := repo.CountUsers()
	if err != nil {
		t.Fatalf("Failed to count users: %v", err)
	}

	if finalCount != initialCount {
		t.Errorf("Expected %d users after deleting one, got: %d", initialCount, finalCount)
	}
}

// TestGetRecentUsers tests retrieving recently created users
func TestGetRecentUsers(t *testing.T) {
	repo := NewUserRepository(testDB)

	// Create a new user
	user, err := repo.Create("recent@example.com", "Recent User")
	if err != nil {
		t.Fatalf("Failed to create test user: %v", err)
	}
	defer repo.Delete(user.ID)

	// Get users created in the last 1 day (should include our new user)
	recentUsers, err := repo.GetRecentUsers(1)
	if err != nil {
		t.Fatalf("Failed to get recent users: %v", err)
	}

	// Should find our newly created user
	foundRecent := false
	for _, u := range recentUsers {
		if u.Email == "recent@example.com" {
			foundRecent = true
			break
		}
	}

	if !foundRecent {
		t.Errorf("Expected to find recently created user in results")
	}

	// Users should be in reverse chronological order (newest first)
	if len(recentUsers) > 1 {
		for i := 0; i < len(recentUsers)-1; i++ {
			if recentUsers[i].CreatedAt.Before(recentUsers[i+1].CreatedAt) {
				t.Errorf("Users not sorted by created_at DESC: %v before %v", 
					recentUsers[i].CreatedAt, recentUsers[i+1].CreatedAt)
				break
			}
		}
	}
}

// TestTransferUserData tests the transaction-based user data transfer
func TestTransferUserData(t *testing.T) {
	repo := NewUserRepository(testDB)

	// Create two users for the transfer
	source, err := repo.Create("source@example.com", "Source User")
	if err != nil {
		t.Fatalf("Failed to create source user: %v", err)
	}
	defer repo.Delete(source.ID)

	destination, err := repo.Create("destination@example.com", "Destination User")
	if err != nil {
		t.Fatalf("Failed to create destination user: %v", err)
	}
	defer repo.Delete(destination.ID)

	// Test successful transfer
	t.Run("Successful Transfer", func(t *testing.T) {
		err := repo.TransferUserData(source.ID, destination.ID)
		if err != nil {
			t.Fatalf("Failed to transfer user data: %v", err)
		}

		// Verify source user has been updated
		updatedSource, err := repo.GetByID(source.ID)
		if err != nil {
			t.Fatalf("Failed to get updated source user: %v", err)
		}
		if updatedSource.Name != "Source User (transferred)" {
			t.Errorf("Expected source name 'Source User (transferred)', got: %s", updatedSource.Name)
		}

		// Verify destination user has source's name
		updatedDest, err := repo.GetByID(destination.ID)
		if err != nil {
			t.Fatalf("Failed to get updated destination user: %v", err)
		}
		if updatedDest.Name != "Source User" {
			t.Errorf("Expected destination name 'Source User', got: %s", updatedDest.Name)
		}
	})

	// Test transfer with non-existent source user
	t.Run("Non-existent Source User", func(t *testing.T) {
		err := repo.TransferUserData(9999, destination.ID)
		if err == nil {
			t.Fatal("Expected error when transferring from non-existent user, got nil")
		}
	})

	// Test transfer with non-existent destination user
	t.Run("Non-existent Destination User", func(t *testing.T) {
		err := repo.TransferUserData(source.ID, 9999)
		if err == nil {
			t.Fatal("Expected error when transferring to non-existent user, got nil")
		}
	})
}

// TestTransactionRollback tests that changes are rolled back when a transaction fails
func TestTransactionRollback(t *testing.T) {
	repo := NewUserRepository(testDB)

	// Count users before
	countBefore, err := repo.CountUsers()
	if err != nil {
		t.Fatalf("Failed to count users: %v", err)
	}

	// Start a transaction that will be rolled back
	tx, err := testDB.Begin()
	if err != nil {
		t.Fatalf("Failed to begin transaction: %v", err)
	}

	// Create user in transaction
	_, err = tx.Exec("INSERT INTO users (email, name) VALUES ($1, $2)",
		"tx@example.com", "TX User")
	if err != nil {
		t.Fatalf("Failed to insert user in transaction: %v", err)
	}

	// Rollback transaction
	err = tx.Rollback()
	if err != nil {
		t.Fatalf("Failed to rollback transaction: %v", err)
	}

	// Verify count is unchanged
	countAfter, err := repo.CountUsers()
	if err != nil {
		t.Fatalf("Failed to count users after rollback: %v", err)
	}

	if countAfter != countBefore {
		t.Errorf("Expected count %d after rollback, got: %d", countBefore, countAfter)
	}
}