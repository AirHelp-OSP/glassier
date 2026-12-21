package iam_test

import (
	"context"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"glassier/internal/iam"
)

type cacheWaiter interface {
	Wait()
}

func waitForCacheFlush(c iam.GroupMembershipCache) {
	c.(cacheWaiter).Wait()
}

type callTrackingProvider struct {
	callCount atomic.Int32
	result    bool
	err       error
}

func (p *callTrackingProvider) IsGroupMember(_ context.Context, _, _ string) (bool, error) {
	p.callCount.Add(1)
	return p.result, p.err
}

var _ = Describe("GroupMembershipCache", func() {
	var (
		ctx      context.Context
		provider *callTrackingProvider
		cache    iam.GroupMembershipCache
	)

	BeforeEach(func() {
		ctx = context.Background()
		provider = &callTrackingProvider{result: true}
		var err error
		cache, err = iam.NewGroupMembershipCache(provider, 1*time.Hour)
		Expect(err).NotTo(HaveOccurred())
	})

	It("delegates to the underlying provider on cache miss", func() {
		result, err := cache.IsGroupMember(ctx, "alice@example.com", "Admin")
		Expect(err).NotTo(HaveOccurred())
		Expect(result).To(BeTrue())
		Expect(provider.callCount.Load()).To(Equal(int32(1)))
	})

	It("returns cached result on subsequent calls", func() {
		_, _ = cache.IsGroupMember(ctx, "alice@example.com", "Admin")
		waitForCacheFlush(cache)
		result, err := cache.IsGroupMember(ctx, "alice@example.com", "Admin")
		Expect(err).NotTo(HaveOccurred())
		Expect(result).To(BeTrue())
		Expect(provider.callCount.Load()).To(Equal(int32(1)))
	})

	It("caches different keys independently", func() {
		_, _ = cache.IsGroupMember(ctx, "alice@example.com", "Admin")
		waitForCacheFlush(cache)
		_, _ = cache.IsGroupMember(ctx, "bob@example.com", "Admin")
		Expect(provider.callCount.Load()).To(Equal(int32(2)))
	})

	It("does not cache errors", func() {
		provider.err = context.DeadlineExceeded
		_, _ = cache.IsGroupMember(ctx, "alice@example.com", "Admin")
		waitForCacheFlush(cache)

		provider.err = nil
		provider.result = true
		result, err := cache.IsGroupMember(ctx, "alice@example.com", "Admin")
		Expect(err).NotTo(HaveOccurred())
		Expect(result).To(BeTrue())
		Expect(provider.callCount.Load()).To(Equal(int32(2)))
	})

	It("caches false results", func() {
		provider.result = false
		_, _ = cache.IsGroupMember(ctx, "alice@example.com", "Admin")
		waitForCacheFlush(cache)

		result, err := cache.IsGroupMember(ctx, "alice@example.com", "Admin")
		Expect(err).NotTo(HaveOccurred())
		Expect(result).To(BeFalse())
		Expect(provider.callCount.Load()).To(Equal(int32(1)))
	})
})
