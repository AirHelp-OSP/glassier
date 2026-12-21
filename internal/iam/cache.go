package iam

import (
	"context"
	"fmt"
	"time"

	"github.com/dgraph-io/ristretto/v2"
)

// GroupMembershipCache provides cached group membership lookups.
type GroupMembershipCache interface {
	IsGroupMember(ctx context.Context, userEmail, groupName string) (bool, error)
}

// GroupMembershipProvider is the subset of Provider needed by the cache.
type GroupMembershipProvider interface {
	IsGroupMember(ctx context.Context, userEmail, groupName string) (bool, error)
}

type ristrettoCache struct {
	provider GroupMembershipProvider
	cache    *ristretto.Cache[string, bool]
	ttl      time.Duration
}

func NewGroupMembershipCache(provider GroupMembershipProvider, ttl time.Duration) (GroupMembershipCache, error) {
	cache, err := ristretto.NewCache(&ristretto.Config[string, bool]{
		NumCounters: 1e4,
		MaxCost:     1e3,
		BufferItems: 64,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create group membership cache: %w", err)
	}
	return &ristrettoCache{
		provider: provider,
		cache:    cache,
		ttl:      ttl,
	}, nil
}

func (c *ristrettoCache) IsGroupMember(ctx context.Context, userEmail, groupName string) (bool, error) {
	key := cacheKey(userEmail, groupName)

	if val, found := c.cache.Get(key); found {
		return val, nil
	}

	result, err := c.provider.IsGroupMember(ctx, userEmail, groupName)
	if err != nil {
		return false, err
	}

	c.cache.SetWithTTL(key, result, 1, c.ttl)
	return result, nil
}

// Wait blocks until ristretto's async write buffer has been drained.
func (c *ristrettoCache) Wait() {
	c.cache.Wait()
}

func cacheKey(email, group string) string {
	return fmt.Sprintf("group_member:%s:%s", email, group)
}
