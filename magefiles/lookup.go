package main

import (
	"context"
	"fmt"
	"os"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/identitystore"
	"github.com/magefile/mage/mg"
	"glassier/internal/iam"
)

type Lookup mg.Namespace

// User looks up an AWS Identity Store user by email.
// Usage: mage lookup:user <email>.
func (Lookup) User(ctx context.Context, email string) error {
	region := os.Getenv("AWS_REGION")
	identityStoreID := os.Getenv("AWS_IDENTITY_STORE_ID")

	if identityStoreID == "" {
		return fmt.Errorf("AWS_IDENTITY_STORE_ID environment variable is required")
	}

	awsCfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(region))
	if err != nil {
		return fmt.Errorf("failed to load AWS config: %w", err)
	}

	client := identitystore.NewFromConfig(awsCfg)

	userID, err := iam.LookupUserByEmail(ctx, client, identityStoreID, email)
	if err != nil {
		return err
	}

	fmt.Printf("Email:   %s\n", email)
	fmt.Printf("UserID:  %s\n", userID)

	return nil
}
