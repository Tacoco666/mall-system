package cache

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeProductCacheStore struct {
	values map[string]string
	ttls   map[string]time.Duration
}

func newFakeProductCacheStore() *fakeProductCacheStore {
	return &fakeProductCacheStore{
		values: make(map[string]string),
		ttls:   make(map[string]time.Duration),
	}
}

func (s *fakeProductCacheStore) Get(_ context.Context, key string) (string, error) {
	value, ok := s.values[key]
	if !ok {
		return "", ErrCacheMiss
	}
	return value, nil
}

func (s *fakeProductCacheStore) Set(
	_ context.Context,
	key string,
	value string,
	ttl time.Duration,
) error {
	s.values[key] = value
	s.ttls[key] = ttl
	return nil
}

func (s *fakeProductCacheStore) Delete(_ context.Context, key string) error {
	if _, ok := s.values[key]; !ok {
		return errors.New("key does not exist")
	}
	delete(s.values, key)
	delete(s.ttls, key)
	return nil
}

func TestSetProductAddsTTLJitter(t *testing.T) {
	store := newFakeProductCacheStore()
	cache := &ProductCache{
		store:     store,
		normalTTL: 5 * time.Minute,
		emptyTTL:  time.Minute,
	}

	if err := cache.SetProduct(context.Background(), 1, []byte(`{"id":1}`)); err != nil {
		t.Fatal(err)
	}

	ttl := store.ttls[ProductDetailKey(1)]
	if ttl < 5*time.Minute || ttl > 6*time.Minute {
		t.Fatalf("TTL out of range: %v", ttl)
	}
}

func TestEmptyProductUsesShortTTLAndIsRecognized(t *testing.T) {
	store := newFakeProductCacheStore()
	cache := &ProductCache{
		store:     store,
		normalTTL: 5 * time.Minute,
		emptyTTL:  time.Minute,
	}

	if err := cache.SetEmpty(context.Background(), 999); err != nil {
		t.Fatal(err)
	}

	if got := store.ttls[ProductDetailKey(999)]; got != time.Minute {
		t.Fatalf("empty TTL = %v, want %v", got, time.Minute)
	}

	value, state, err := cache.GetProduct(context.Background(), 999)
	if err != nil {
		t.Fatal(err)
	}
	if state != ProductCacheEmptyHit {
		t.Fatalf("state = %v, want empty hit", state)
	}
	if value != nil {
		t.Fatalf("empty cache value should be nil, got %q", value)
	}

	stats := cache.Stats()
	if stats.Hits != 1 || stats.EmptyHits != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestProductCacheMiss(t *testing.T) {
	cache := &ProductCache{
		store:     newFakeProductCacheStore(),
		normalTTL: 5 * time.Minute,
		emptyTTL:  time.Minute,
	}

	value, state, err := cache.GetProduct(context.Background(), 123)
	if err != nil {
		t.Fatal(err)
	}
	if state != ProductCacheMiss {
		t.Fatalf("state = %v, want miss", state)
	}
	if value != nil {
		t.Fatalf("miss value should be nil, got %q", value)
	}
	if got := cache.Stats().Misses; got != 1 {
		t.Fatalf("misses = %d, want 1", got)
	}
}
